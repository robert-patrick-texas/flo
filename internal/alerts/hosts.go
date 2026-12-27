package alerts

import (
	"cmp"
	"context"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/robert-patrick-texas/flo/internal/alerts/words"
	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/format"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/ranges"
)

// watching is the time that a rule about contact looks at: an alert closes an hour after the last contact. After a stop of the
// worker it looks back further, and a day at most.
const (
	watching = time.Hour
	farBack  = 24 * time.Hour
)

// watched is one entry of the list of watched and threat ranges.
type watched struct {
	id            int64
	prefix        netip.Prefix
	class, reason string
	in, out       float64 // bytes to it, and from it
}

func (w *watched) key() string { return "range:" + w.prefix.String() }

// contacts is the rule: contact with a watched or threat range. It reads the counted traffic. What only a router outside the
// firewall saw did not come in: the page Security counts it.
func (e *Engine) contacts(ctx context.Context, r *rule, f *found) error {
	list, err := e.watchedRanges(ctx, r, f)
	if err != nil {
		return err
	}
	from := f.to.Add(-watching)
	if !r.checkedTo.IsZero() && r.checkedTo.Before(from) {
		from = r.checkedTo
	}
	if first := f.to.Add(-farBack); from.Before(first) {
		from = first
	}
	if len(list) == 0 { // nothing is watched, or no more
		return nil
	}
	var chosen []string
	for _, w := range list {
		chosen = append(chosen, w.prefix.String())
	}
	enough, all := true, true
	for _, end := range []string{"src", "dst"} {
		about := []model.Term{{Field: end + ".class", Values: []string{"threat", "watched"}}}
		if len(r.c.Ranges) > 0 { // the other ranges must not take the place of these
			about = append(about, model.Term{Field: end + ".address", Values: chosen})
		}
		a, err := e.ask(ctx, r, model.Query{Selection: about, Time: apitypes.TimeRange{From: from, To: f.to},
			View: apitypes.QueryViewCounted, Kind: apitypes.QueryKindRanking, GroupBy: []string{end + ".range"}, Limit: perQuestion})
		if err != nil {
			return err
		}
		enough, all = enough && value(a.Info.Coverage.Share) >= sound, all && a.Rest.Count == 0
		e.touch(list, a.Rows, end == "src")
	}
	if !enough {
		f.cannot(noHour)
	}
	if !all {
		f.cannot("More than " + format.Count(perQuestion) + " ranges had contact, and flo judged those with the most traffic. Let the rule name its ranges, or make another one for the rest.")
	}
	for _, w := range list {
		switch {
		case w.in+w.out > 0:
			f.causes = append(f.causes, e.contact(r, w, from, f.to))
		case !enough || !all:
			f.hold[w.key()] = true
		}
	}
	slices.SortStableFunc(f.causes, func(a, b cause) int { return cmp.Compare(b.value, a.value) })
	return nil
}

const noHour = "Flows are missing in the time that this rule looks at, so flo may not see every cause. Look at Data quality."

// touch adds each row to the entries that hold its range. The range of a row can lie inside an entry.
func (e *Engine) touch(list []*watched, rows []model.Row, from bool) {
	bytes := map[string]float64{}
	for i := range rows {
		bytes[rows[i].Key[0].Id] = sum(&rows[i])
	}
	for id, prefix := range e.prefixes(bytes) {
		for _, w := range list {
			if !ranges.Holds(w.prefix, prefix) {
				continue
			}
			if from {
				w.out += bytes[id]
			} else {
				w.in += bytes[id]
			}
		}
	}
}

// prefixes gives the prefixes of some ranges by their number. It goes through all ranges once: there can be 100,000.
func (e *Engine) prefixes(of map[string]float64) map[string]netip.Prefix {
	wanted, out := map[uint32]string{}, map[string]netip.Prefix{}
	for id := range of {
		if n, err := strconv.ParseUint(id, 10, 32); err == nil {
			wanted[uint32(n)] = id
		}
	}
	s := e.o.Settings.Current()
	for i := range s.Ranges {
		if id, there := wanted[s.Ranges[i].Number]; there {
			out[id] = s.Ranges[i].Prefix
		}
	}
	return out
}

// watchedRanges reads the entries in force that a rule is about. An entry ends with its day in UTC, as in the published settings.
func (e *Engine) watchedRanges(ctx context.Context, r *rule, f *found) (list []*watched, err error) {
	rows, err := e.o.DB.Query(ctx, `SELECT id, prefix, class, reason FROM watch_range
		WHERE deleted_at IS NULL AND disabled_at IS NULL AND (expires IS NULL OR expires >= $1::date) AND ($2::bigint[] IS NULL OR id = ANY($2)) ORDER BY id`,
		f.to.UTC().Format(time.DateOnly), r.c.Ranges)
	if err != nil {
		return nil, away(err)
	}
	defer rows.Close()
	for rows.Next() {
		w := &watched{}
		if err := rows.Scan(&w.id, &w.prefix, &w.class, &w.reason); err != nil {
			return nil, away(err)
		}
		list = append(list, w)
	}
	if n := len(r.c.Ranges) - len(list); len(r.c.Ranges) > 0 && n > 0 {
		f.cannot(format.Plural(n, "chosen range") + " of this rule is no longer watched, or has expired.")
	}
	return list, away(rows.Err())
}

func (e *Engine) contact(r *rule, w *watched, from, to time.Time) cause {
	about := apitypes.Focus{Selection: []apitypes.Term{{Field: "address", Values: []string{w.prefix.String()}}}}
	c := cause{key: w.key(), since: from, title: "Contact with the " + w.class + " range " + w.prefix.String(), value: w.in + w.out, page: explore, focus: about,
		about: []apitypes.Ref{{Kind: "range", Id: w.prefix.String(), Name: w.prefix.String(), Detail: w.reason}}}
	c.why = words.Amount(w.in, apitypes.MeasureBytes) + " went to it and " + words.Amount(w.out, apitypes.MeasureBytes) + " came from it since " + e.clock(from, to) + "."
	if w.reason != "" {
		c.why += " It is on the list because: " + strings.TrimSuffix(w.reason, ".") + "."
	}
	c.more = func(ctx context.Context) (string, error) {
		who, err := e.partners(ctx, r, w, about, from, to)
		if err != nil || w.class != "threat" {
			return who, err
		}
		passed, err := e.passed(ctx, r, w, about, from, to)
		return sentences(who, passed), err
	}
	c.outdated = func(more string) bool { return w.out > 0 && strings.Contains(more, blocked) }
	return c
}

// partners names the hosts that had the most contact with a range.
func (e *Engine) partners(ctx context.Context, r *rule, w *watched, about apitypes.Focus, from, to time.Time) (string, error) {
	a, err := e.ask(ctx, r, model.Query{Selection: about.Selection, Time: apitypes.TimeRange{From: from, To: to},
		View: apitypes.QueryViewCounted, Kind: apitypes.QueryKindRanking, GroupBy: []string{"far.host"}, Limit: 3})
	if err != nil || len(a.Rows) == 0 {
		return "", err
	}
	var names []string
	for i := range a.Rows {
		names = append(names, hostName(a.Rows[i].Key[0]))
	}
	s := "The other end: " + strings.Join(names, ", ")
	if a.Rest.Count > 0 {
		s += " and " + format.Plural(a.Rest.Count, "more host")
	}
	return s + ".", nil
}

func hostName(k apitypes.Key) string {
	if k.Name == "" || k.Name == k.Id {
		return k.Id
	}
	return k.Name + " (" + k.Id + ")"
}

const blocked = "No router outside the firewall saw it, so the firewall seems to have stopped it. Look at the host."

// passed says whether the firewall let the traffic with an address outside through: docs/design/addresses.md, "Did the block
// work?". What answers got through, also when it took a way out that has no router outside in flo. There is no verdict when a
// router outside the firewall is missing: that looks the same as a block.
func (e *Engine) passed(ctx context.Context, r *rule, w *watched, about apitypes.Focus, from, to time.Time) (string, error) {
	if w.out > 0 {
		return "Traffic came from it too, so the firewall did not stop it.", nil
	}
	a, err := e.ask(ctx, r, model.Query{Selection: about.Selection, Time: apitypes.TimeRange{From: from, To: to}, View: apitypes.QueryViewOutside, Kind: apitypes.QueryKindTotal})
	switch {
	case err != nil || a.Info.Coverage.Status == apitypes.CoverageStatusNone:
		return "", err
	case sum(&a.Total) > 0:
		return "Routers on both sides of the firewall saw it: it was not blocked.", nil
	case a.Info.Coverage.Status != apitypes.CoverageStatusComplete:
		return "", nil
	}
	return blocked, nil
}

// fanEvery is how often flo counts the contacts of all hosts: it reads an hour of records for that.
const fanEvery = 5 * time.Minute

// scanner is a host with the other ends of the conversations that it began.
type scanner struct {
	key apitypes.Key
	n   int64
}

// fanOut is the rule: a host that begins conversations with unusually many others.
func (e *Engine) fanOut(ctx context.Context, r *rule, f *found) error {
	view, terms, err := e.viewOf(ctx, r)
	if err != nil {
		return err
	}
	from := f.to.Add(-time.Hour)
	hosts, err := e.scanners(ctx, r, f, view, from)
	if err == nil && r.c.Minimum > 0 {
		hosts, err = e.senders(ctx, r, view, hosts, from, f.to)
	}
	if err != nil {
		return err
	}
	for _, h := range hosts {
		id := h.key.Id
		f.causes = append(f.causes, cause{key: "host:" + id, since: from, title: hostName(h.key) + " contacts " + format.Plural(h.n, "host") + " in an hour", value: float64(h.n), limit: float64(r.c.Contacts),
			why:   "It began conversations with " + format.Plural(h.n, "other host") + " from " + e.clock(from, f.to) + " to " + e.clock(f.to, f.to) + ". The limit is " + format.Count(float64(r.c.Contacts)) + ".",
			about: []apitypes.Ref{{Kind: "host", Id: id, Name: hostName(h.key), Detail: h.key.Detail}}, page: explore,
			focus: apitypes.Focus{Selection: append(slices.Clone(terms), apitypes.Term{Field: "host", Values: []string{id}}), Direction: apitypes.FocusDirectionOut}})
	}
	return nil
}

// ends are the hosts that can begin conversations: those of field sites, those of data centers, and those outside or at a place
// that nobody knows. Each question has only one of them as its near end: a server in a data center that looks at every site is the
// far end for all of them, unless the question says otherwise.
var ends = []apitypes.Term{
	{Field: "near.site_kind", Values: []string{"field"}},
	{Field: "near.site_kind", Values: []string{"data-center", "gateway"}},
	{Field: "near.site", Values: []string{refOf("", model.SiteOutside, "").Id, refOf("", model.SiteUnknown, "").Id}},
}

// scanners gives the hosts with enough contacts, the most first.
func (e *Engine) scanners(ctx context.Context, r *rule, f *found, view apitypes.QueryView, from time.Time) (list []*scanner, err error) {
	for _, near := range ends {
		q := r.between(from, f.to)
		a, err := e.ask(ctx, r, model.Query{Selection: slices.Concat(q.Selection, []model.Term{near, {Field: "initiator", Values: []string{"near"}}}), Search: q.Search, Time: q.Time, Direction: apitypes.QueryDirectionOut,
			View: view, Kind: apitypes.QueryKindRanking, Measure: apitypes.MeasureHosts, GroupBy: []string{"near.host"}, Limit: perQuestion})
		if err != nil {
			return nil, err
		}
		gap := value(a.Info.Coverage.Share) < sound
		if gap {
			f.cannot(noHour)
		}
		if gap || a.Rest.Count > 0 && int64(value(a.Rows[len(a.Rows)-1].Out)) >= r.c.Contacts {
			for key := range r.open { // a host that is not in the answer can have more contacts than flo saw
				f.hold[key] = true
			}
		}
		for i := range a.Rows {
			if n := int64(value(a.Rows[i].Out)); n >= r.c.Contacts {
				list = append(list, &scanner{key: a.Rows[i].Key[0], n: n})
			}
		}
	}
	slices.SortFunc(list, func(a, b *scanner) int { return cmp.Or(cmp.Compare(b.n, a.n), cmp.Compare(a.key.Id, b.key.Id)) })
	return list, nil
}

// senders keeps the hosts that sent enough bytes in the traffic of the rule. It asks for all of them together.
func (e *Engine) senders(ctx context.Context, r *rule, view apitypes.QueryView, hosts []*scanner, from, to time.Time) ([]*scanner, error) {
	sent := map[string]float64{}
	for part := range slices.Chunk(hosts, perQuestion) {
		var ids []string
		for _, h := range part {
			ids = append(ids, h.key.Id)
		}
		f := r.between(from, to)
		f.Direction = apitypes.FocusDirectionOut
		q := question(f, view, apitypes.QueryKindRanking)
		q.Selection = append(slices.Clone(q.Selection), model.Term{Field: "near.host", Values: ids})
		q.GroupBy, q.Limit = []string{"near.host"}, perQuestion
		a, err := e.ask(ctx, r, q)
		if err != nil {
			return nil, err
		}
		for i := range a.Rows {
			sent[a.Rows[i].Key[0].Id] = value(a.Rows[i].Out)
		}
	}
	return slices.DeleteFunc(hosts, func(h *scanner) bool { return sent[h.key.Id] < r.c.Minimum }), nil
}
