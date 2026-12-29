package exporter

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"math"
	"slices"
	"time"

	"github.com/robert-patrick-texas/flo/internal/counting"
	"github.com/robert-patrick-texas/flo/internal/decode"
	"github.com/robert-patrick-texas/flo/internal/model"
)

const (
	grace      = 2000 // ms after the end of a minute, for packets that are on their way to a worker
	stateEvery = 5    // minutes
	maxUnsent  = 120  // minutes of measures that wait while the spool takes nothing
	maxUnknown = 200  // fields that flo does not know, of one domain
)

// round is the work for one minute: its own measures, and those of the minutes before it that have changed.
type round struct {
	minute, begin int64
	window        []int64
	plan          *plan
	rows          map[int64][]model.RouterRows // of the window, sorted by router
	from          map[int64]map[uint32]bool    // sites that records came from
	tens          [6]uint32
	health        model.Health
}

// Tick sends the measures of each minute that is over. Call it every second. With the clock of the traffic, Receive
// calls it.
func (g *Group) Tick() {
	g.ticking.Lock()
	defer g.ticking.Unlock()
	now := g.Clock.Now().UnixMilli()
	wait := int64(grace)
	if g.traffic != nil {
		wait = 0
	}
	closed := (now-wait)/minute - 1
	g.mu.RLock()
	ended := g.closed
	g.mu.RUnlock()
	if !ended {
		g.checkClock(now)
	}
	if closed > g.done && !ended { // after its end flod measures nothing: the next one takes over the open minute
		for _, r := range g.sorted() {
			r.mu.Lock()
			r.giveUp(now - g.wait.Load())
			r.mu.Unlock()
		}
		// What the flod before this one measured and never sent.
		for m := g.before.Done + 1; m <= min(g.before.Minute, g.begin.Load()-1, closed); m++ {
			g.minute(m, g.before.Begin)
		}
		g.before.Done = max(g.before.Done, g.before.Minute)
		for m := max(g.done+1, closed-day); m <= closed; m++ {
			g.minute(m, g.begin.Load())
		}
		g.done = closed
		g.bury()
	}
	g.send()
}

func (g *Group) minute(m, begin int64) {
	t := &round{minute: m, begin: begin, plan: g.plan.Load(), rows: map[int64][]model.RouterRows{}, from: map[int64]map[uint32]bool{}}
	for w := max(begin, m-kept+1); w <= m; w++ {
		t.window = append(t.window, w)
		t.from[w] = map[uint32]bool{}
	}
	for _, r := range g.sorted() {
		r.mu.Lock()
		r.collect(t)
		r.mu.Unlock()
	}
	g.cover(t)
	c := &t.health.Collector
	c.Time, c.Settings, c.Peak10s = m*60, t.plan.version, slices.Max(t.tens[:])
	for _, r := range t.rows[m] {
		for i := range r.Rows {
			row := &r.Rows[i]
			c.Packets += row.Packets
			c.Records += row.Records
			c.Broken += row.Broken
			c.NotStored += row.NotStored
		}
	}
	t.health.Senders, c.Unknown = g.senders.minute(m)
	if g.Collector != nil {
		g.Collector(c)
	}
	if len(g.unsent) == maxUnsent { // or the clock went ahead: then the spool takes them
		g.send()
	}
	if len(g.unsent) == maxUnsent {
		g.unsent = g.unsent[1:]
		g.fault(faultUnsent, "the spool has taken no measures for 2 hours, and the oldest are given up: the time before that shows as a time without a collector")
	}
	g.unsent = append(g.unsent, t.health)
}

// send gives the measures to the spool, the oldest first. What it does not take waits for the next call.
func (g *Group) send() {
	for len(g.unsent) > 0 {
		if err := g.Health.PutHealth(context.Background(), g.unsent[0]); err != nil {
			g.fault(faultHealth, "the measures of the routers cannot be stored: "+err.Error())
			return
		}
		g.unsent = g.unsent[1:]
	}
}

// collect adds the measures of one router.
func (r *Router) collect(t *round) {
	now := (t.minute + 1) * minute
	if !r.gone {
		r.mark(t.plan, t.window[0], t.minute)
	}
	ids := slices.Sorted(maps.Keys(r.domains))
	sampling := uint32(0)
	for _, d := range r.domains {
		if d.expire() {
			_, changed := d.highest()
			d.News = d.News || changed
		}
		if t.minute == t.begin {
			d.Away = r.silent || d.Silent
		}
		if t.minute-d.Last/minute < silent {
			d.Echo = d.echoes()
		}
		sampling = max(sampling, d.Sampling)
	}
	rated := r.rated()
	if len(ids) > 0 {
		r.compare(t.plan, now)
		r.listen(t.minute)
	}
	for _, w := range t.window {
		if _, there := r.parts[w]; !there {
			continue
		}
		if r.ports.unmetered(w, now) {
			r.unmetered[w] = true
		}
		r.rows(t, ids, w, sampling, rated)
		for s := range r.from[w] {
			t.from[w][s] = true
		}
	}
	_, there := r.parts[t.minute]
	for _, id := range ids {
		d := r.domains[id]
		if c := d.Minutes[t.minute]; c != nil && there {
			for i, n := range c.Tens {
				t.tens[i] += n
			}
		}
		if there && decode.Reads(d.Version) && (d.News || t.minute-d.Told >= stateEvery) {
			s := r.state(d, now)
			t.health.States = append(t.health.States, s)
			r.slow(d, s.ActiveMs, now)
			d.times.next(now)
			d.News, d.Told = false, t.minute
		}
	}
	r.forget(t.minute)
	if t.minute >= r.stopped {
		r.stopped = 0
	}
	t.health.Events = append(t.health.Events, r.events...)
	t.health.Interfaces = append(t.health.Interfaces, r.news...)
	r.events, r.news = nil, nil
}

// rows adds the rows of one minute. The newest one says whether the router went silent.
func (r *Router) rows(t *round, ids []uint32, w int64, sampling uint32, rated map[uint64]bool) {
	x := r.parts[w]
	mine := model.RouterRows{RouterPart: x}
	ids = slices.DeleteFunc(slices.Clone(ids), func(id uint32) bool { return w < r.domains[id].First/minute })
	reporting := slices.ContainsFunc(ids, func(id uint32) bool { return r.domains[id].reporting(w, t.minute, t.begin) })
	for _, id := range ids {
		d := r.domains[id]
		row, c := d.row(w, t.minute, t.begin)
		if reporting && (d.Mean == 0 || d.Echo) {
			row.Reporting = true // nothing is missing without it
		} else if reporting && w == t.minute && row.Reporting == d.Silent {
			r.partSilence(d, w)
		}
		row.Router, row.Site, row.Unmetered = r.id, x.Site, r.unmetered[w] || r.noAnswers(w)
		if row.Sampling == 0 {
			row.Sampling = sampling // some routers say it in one domain for all of them
		}
		lacking := r.uncounted(d, w, c, rated, w <= t.minute-silent)
		row.Records, row.Broken = row.Records-min(row.Records, lacking), row.Broken+lacking
		t.add(&mine, row, &d.sent)
	}
	if len(mine.Rows) == 0 { // accepted, and it never sent
		t.add(&mine, model.RouterMinute{Time: w * 60, Router: r.id, Site: x.Site}, &r.sent)
	} else if w == t.minute {
		r.silence(w, reporting)
	}
	t.rows[w] = append(t.rows[w], mine)
}

// add keeps a row, and sends it when it differs from what was sent before.
func (t *round) add(to *model.RouterRows, row model.RouterMinute, sent *map[int64]model.RouterMinute) {
	m := row.Time / 60
	to.Rows = append(to.Rows, row)
	if *sent == nil {
		*sent = map[int64]model.RouterMinute{}
	}
	if (*sent)[m] != row {
		(*sent)[m] = row
		t.health.Routers = append(t.health.Routers, row)
	}
}

// newest gives the domain that sent last.
func (r *Router) newest() *domain {
	last := &domain{}
	for _, d := range r.domains {
		if d.Last > last.Last {
			last = d
		}
	}
	return last
}

// silence reports a router that went silent, or came back.
func (r *Router) silence(m int64, reporting bool) {
	if reporting != r.silent {
		return
	}
	last := r.newest()
	r.silent = !reporting
	if r.silent {
		r.event(last, (m-silent+1)*minute, model.EventSilent, "No packet came from this time on. What the router counts is missing from the totals.")
		return
	}
	r.event(last, m*minute, model.EventBack, "The router sends again.")
}

// partSilence reports a part of a router, such as a line card, that went silent while others send, or came back.
func (r *Router) partSilence(d *domain, m int64) {
	if d.Silent = !d.Silent; d.Silent {
		r.event(d, (m-silent+1)*minute, model.EventSilent, fmt.Sprintf("No packet came from observation domain %d, such as a line card, from this time on. The others still send. What it counts is missing from the totals.", d.ID))
		return
	}
	r.event(d, m*minute, model.EventBack, fmt.Sprintf("Observation domain %d sends again.", d.ID))
}

// forget drops what is too old: closed minutes, and a domain that was silent for a day while the router was not.
func (r *Router) forget(m int64) {
	oldest := m - kept - silent
	newest := int64(0)
	for _, d := range r.domains {
		newest = max(newest, d.Last)
	}
	for id, d := range r.domains {
		drop(d.Minutes, oldest)
		drop(d.sent, oldest)
		if d.Last/minute < m-day && newest/minute >= m-day {
			r.event(d, d.Last, model.EventDomain, "This part of the router was silent for a day. flo forgets it until it sends again.")
			delete(r.domains, id)
			r.decoder.Templates.Forget(id)
		}
	}
	drop(r.sent, oldest)
	drop(r.from, oldest)
	drop(r.parts, oldest)
	drop(r.unmetered, oldest)
	drop(r.deaf, oldest-counting.AnswerTime)
}

func drop[V any](m map[int64]V, oldest int64) {
	for k := range m {
		if k < oldest {
			delete(m, k)
		}
	}
}

// state says what flo learned about one domain until a time.
func (r *Router) state(d *domain, at int64) model.RouterState {
	s := model.RouterState{Router: r.id, Domain: d.ID, Format: decode.FormatName(d.Version), First: time.UnixMilli(d.First).UTC(), Last: time.UnixMilli(d.Last).UTC(),
		Templates: []model.TemplateSeen{}, Unknown: []model.FieldSeen{}, Sampling: d.Sampling, Egress: d.Egress, ArrivesToo: r.unlike.Too, NotLeaving: r.unlike.Mute, Undirected: r.unlike.Blind, Repeats: d.repeats(), Options: append([]string{}, d.Options...)}
	if r.unlike.Since > 0 {
		s.NotLeavingSince = r.unlike.Since / 1000
	}
	s.ActiveMs, s.IdleMs = d.times.seen(d.repeats())
	if d.times.young(at, d.Timeouts[0]) { // the values from before hold
		s.ActiveMs, s.IdleMs = max(s.ActiveMs, d.Timeouts[0]), cmp.Or(s.IdleMs, d.Timeouts[1])
	}
	if d.repeats() { // it has no long flow now, and nothing else tells its timeout
		s.ActiveMs = cmp.Or(s.ActiveMs, d.Timeouts[0])
	}
	d.Timeouts = [2]int64{s.ActiveMs, s.IdleMs}
	var mine []*decode.Template
	every := int64(math.MaxInt64)
	for _, t := range r.decoder.Templates.List() {
		if t.Domain != d.ID || t.Version != d.Version {
			continue
		}
		mine = append(mine, t)
		seen := model.TemplateSeen{ID: t.ID, Since: time.UnixMilli(t.Since).UTC()}
		for i, f := range slices.Concat(t.Scopes, t.Fields) {
			field := model.FieldSeen{Vendor: f.Pen, Number: f.Type, Name: decode.FieldName(f), Length: f.Length}
			if i < len(t.Scopes) && t.Version == decode.V9 {
				field.Name = decode.ScopeName(f.Type)
			}
			seen.Fields = append(seen.Fields, field)
			same := func(x model.FieldSeen) bool { return x.Vendor == field.Vendor && x.Number == field.Number }
			if field.Name == "" && len(s.Unknown) < maxUnknown && !slices.ContainsFunc(s.Unknown, same) {
				s.Unknown = append(s.Unknown, field)
			}
		}
		s.Templates = append(s.Templates, seen)
		if t.Every > 0 {
			every = min(every, t.Every)
		}
	}
	if every < math.MaxInt64 {
		s.TemplateS = (every + 500) / 1000
	}
	s.Missing = decode.MissingFields(mine)
	slices.SortFunc(s.Unknown, func(a, b model.FieldSeen) int {
		return cmp.Or(cmp.Compare(a.Vendor, b.Vendor), cmp.Compare(a.Number, b.Number))
	})
	return s
}
