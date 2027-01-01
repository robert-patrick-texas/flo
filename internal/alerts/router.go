package alerts

import (
	"cmp"
	"context"
	"slices"
	"strconv"
	"time"

	"github.com/ClickHouse/ch-go/proto"

	"github.com/robert-patrick-texas/flo/internal/alerts/words"
	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/format"
	"github.com/robert-patrick-texas/flo/internal/jobs"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/query"
)

// health is what flod measured of one router in some minutes.
type health struct {
	minutes, reported uint64    // with a row, and with a packet
	last              time.Time // the end of the last minute with a packet. Zero: none
	records, lost     uint64
}

// routers is the rule: silent, or losing records.
func (e *Engine) routers(ctx context.Context, r *rule, f *found) error {
	silent, losing := time.Duration(r.c.SilentMinutes)*time.Minute, time.Duration(words.Losing(&r.c))*time.Minute
	var quiet, loss map[uint32]health
	var err error
	if silent > 0 {
		if quiet, err = e.measured(ctx, f.to.Add(-silent), f.to); err == nil {
			err = e.heard(ctx, quiet, f.to)
		}
	}
	if err == nil && r.c.Percent > 0 {
		loss, err = e.measured(ctx, f.to.Add(-losing), f.to)
	}
	if err != nil {
		return err
	}
	s := e.o.Settings.Current()
	unmeasured := false
	for i := range s.Routers {
		x := &s.Routers[i]
		if x.Retired || len(r.c.Routers) > 0 && !slices.Contains(r.c.Routers, int64(x.ID)) {
			continue
		}
		if silent > 0 {
			unmeasured = e.silence(r, f, x, quiet[x.ID]) || unmeasured
		}
		if r.c.Percent > 0 {
			unmeasured = e.loss(r, f, x, loss[x.ID]) || unmeasured
		}
	}
	if unmeasured && !s.Fresh(f.to) {
		held, err := jobs.Held(ctx, e.o.DB, f.to, f.to)
		if err != nil {
			return away(err)
		}
		why := "The collector measured nothing in some of the last minutes"
		if held {
			why = "A correction of stored flows holds up what the collector measures"
		}
		f.cannot(why + ", so flo does not know the state of every router.")
	}
	// The longest silence first, then the greatest loss.
	slices.SortStableFunc(f.causes, func(a, b cause) int { return cmp.Compare(b.value, a.value) })
	return nil
}

// silence judges whether a router is silent. A router that never sent anything is not set up yet: Data quality shows it.
func (e *Engine) silence(r *rule, f *found, x *model.Router, h health) (unmeasured bool) {
	key := "silent:" + strconv.FormatUint(uint64(x.ID), 10)
	minutes := uint64(r.c.SilentMinutes)
	switch {
	case h.reported > 0 && h.last.After(f.to.Add(-silenceGap)):
		return false // it is back
	case h.reported > 0 || h.minutes < minutes || h.last.IsZero():
		f.hold[key] = true
		return h.minutes == 0
	}
	long := int64(f.to.Sub(h.last).Minutes())
	f.causes = append(f.causes, cause{key: key, since: h.last, title: x.Name + " is silent", value: float64(long), limit: float64(minutes),
		why:   "It has sent nothing since " + e.clock(h.last, f.to) + ", for " + words.Minutes(long) + ". Its traffic is missing in every total.",
		more:  func(ctx context.Context) (string, error) { return e.moved(ctx, h.last, f.to) },
		about: routerRefs(e.o.Settings.Current(), x.ID), page: "/routers/" + strconv.FormatUint(uint64(x.ID), 10), focus: routerFocus(x.ID)})
	return false
}

// silenceGap is how new a packet must be for a router to be back: flod says that a router reports for 3 minutes after one.
const silenceGap = 3 * time.Minute

// loss judges the share of records that a router lost on the way.
func (e *Engine) loss(r *rule, f *found, x *model.Router, h health) (unmeasured bool) {
	key := "loss:" + strconv.FormatUint(uint64(x.ID), 10)
	all := h.records + h.lost
	if all == 0 {
		f.hold[key] = true
		return h.minutes == 0
	}
	share := float64(h.lost) / float64(all)
	if share*100 <= r.c.Percent {
		return false
	}
	f.causes = append(f.causes, cause{key: key, since: f.to.Add(-time.Duration(words.Losing(&r.c)) * time.Minute), title: x.Name + " loses records", value: share * 100, limit: r.c.Percent,
		why:   format.Percent(share) + " of its records did not arrive, or could not be read, in the last " + words.Minutes(words.Losing(&r.c)) + ". Every total with its traffic is too low.",
		about: routerRefs(e.o.Settings.Current(), x.ID), page: "/routers/" + strconv.FormatUint(uint64(x.ID), 10), focus: routerFocus(x.ID)})
	return false
}

func routerFocus(id uint32) apitypes.Focus {
	return apitypes.Focus{Selection: []apitypes.Term{{Field: "router", Values: []string{strconv.FormatUint(uint64(id), 10)}}}}
}

// clock writes a moment in the zone of flo, with the day when it is not that of now.
func (e *Engine) clock(t, now time.Time) string {
	t, now = t.In(e.o.Zone()), now.In(e.o.Zone())
	if t.YearDay() == now.YearDay() && t.Year() == now.Year() {
		return t.Format("15:04")
	}
	return t.Format("January 2, 15:04")
}

// measured gives what each router did in a period.
func (e *Engine) measured(ctx context.Context, from, to time.Time) (map[uint32]health, error) {
	var router proto.ColUInt32
	var minutes, reported, last, records, lost proto.ColUInt64
	out, a := map[uint32]health{}, &query.Args{}
	err := e.read(ctx, `SELECT router, uniqExact(time) AS minutes, uniqExactIf(time, reporting) AS reported, toUInt64(maxIf(time, reporting)) AS last,
			sum(records) AS records, sum(lost_records + no_template + broken) AS lost
		FROM router_1m FINAL WHERE time >= `+a.Moment(from)+` AND time < `+a.Moment(to)+` GROUP BY router`, a,
		proto.Results{{Name: "router", Data: &router}, {Name: "minutes", Data: &minutes}, {Name: "reported", Data: &reported}, {Name: "last", Data: &last}, {Name: "records", Data: &records}, {Name: "lost", Data: &lost}},
		func(i int) {
			out[router[i]] = health{minutes[i], reported[i], minuteAfter(last[i]), records[i], lost[i]}
		})
	return out, err
}

func minuteAfter(seconds uint64) time.Time {
	if seconds == 0 {
		return time.Time{}
	}
	return time.Unix(int64(seconds), 0).UTC().Add(time.Minute)
}

// longSilence is how far back flo looks for the last packet of a router. contract/query.md has the same 31 days.
const longSilence = 31 * 24 * time.Hour

// heard adds when the routers that were quiet all the time sent for the last time.
func (e *Engine) heard(ctx context.Context, all map[uint32]health, to time.Time) error {
	var ids []uint32
	for id, h := range all {
		if h.reported == 0 {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	var router proto.ColUInt32
	var last proto.ColUInt64
	a := &query.Args{}
	return e.read(ctx, `SELECT router, toUInt64(max(time)) AS last FROM router_1m FINAL
			WHERE router IN `+a.Numbers(ids)+` AND time >= `+a.Moment(to.Add(-longSilence))+` AND time < `+a.Moment(to)+` AND reporting GROUP BY router`, a,
		proto.Results{{Name: "router", Data: &router}, {Name: "last", Data: &last}},
		func(i int) {
			h := all[router[i]]
			h.last = minuteAfter(last[i])
			all[router[i]] = h
		})
}

// moved says when a new address began to send at about the time when a router fell silent: a router that was replaced, or
// that sends from another address now, looks like this.
func (e *Engine) moved(ctx context.Context, silent, to time.Time) (string, error) {
	const around = 10 * time.Minute
	var n proto.ColUInt64
	count, a := uint64(0), &query.Args{}
	err := e.read(ctx, `SELECT toUInt64(count()) AS n FROM (SELECT address, min(time) AS first FROM sender_1m FINAL
			WHERE time >= `+a.Moment(silent.Add(-24*time.Hour))+` AND time < `+a.Moment(to)+` GROUP BY address HAVING first >= `+a.Moment(silent.Add(-around))+`)`, a,
		proto.Results{{Name: "n", Data: &n}}, func(i int) { count = n[i] })
	if err != nil || count == 0 {
		return "", err
	}
	return "A sender that flo does not know began at about the same time. The router may send from another address now. An admin sees it in the list of waiting senders.", nil
}

// read runs one SELECT with the limits and the line of every question. each is called for every row.
func (e *Engine) read(ctx context.Context, sql string, a *query.Args, result proto.Results, each func(i int)) error {
	return e.o.Query.Read(ctx, model.Viewer{Key: "alerts"}, sql, a, result, func(rows int) error {
		for i := range rows {
			each(i)
		}
		return nil
	})
}
