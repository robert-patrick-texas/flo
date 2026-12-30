// Package security says what the page Security shows about watched and threat ranges: who had to do with them, and whether the
// firewall stopped it. docs/design/addresses.md, "Did the block work?", has the rule. The figures come from internal/query.
package security

import (
	"cmp"
	"context"
	"net/netip"
	"slices"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/audit"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/query"
	"github.com/robert-patrick-texas/flo/internal/settings"
)

// Page answers for the page Security.
type Page struct {
	Questions *query.Querier
	Settings  *settings.Store
	Now       func() time.Time
}

// mostContacts is how many rows one answer has: contract/openapi/security.yaml.
const mostContacts = 1000

// Contacts lists who had to do with the ranges in force. To read the list of them goes to the audit (D-26).
func (p *Page) Contacts(ctx context.Context, who audit.Actor, in apitypes.Focus) (*apitypes.Contacts, error) {
	list, err := p.inForce(ctx, who)
	if err != nil {
		return nil, err
	}
	var prefixes, threats []netip.Prefix
	for i := range list {
		prefixes = append(prefixes, list[i].prefix)
		if list[i].Class == apitypes.WatchRangeClassThreat {
			threats = append(threats, list[i].prefix)
		}
	}
	entries := indexOf(prefixes)
	seen, j, err := seenBy(ctx, p.Questions, p.Settings.Current(), p.Now(), who.Viewer, in, prefixes, threats)
	if err != nil {
		return nil, err
	}
	out := &apitypes.Contacts{Items: []apitypes.Contact{}, Ranges: int64(len(list)), Info: seen.Info}
	for i := range seen.List {
		t := &seen.List[i]
		w := holds(list, entries, netip.MustParseAddr(t.Far.Address))
		if w == nil { // it was taken from the list a moment ago
			continue
		}
		if t.Out.Flows > 0 && in.Direction != apitypes.FocusDirectionIn { // the verdict needs both directions, whatever was asked
			verdict, why := j.out(t)
			out.Items = append(out.Items, contact(w, t, &t.Out, apitypes.ContactDirectionOut, verdict, why))
		}
		if t.In.Flows > 0 && in.Direction != apitypes.FocusDirectionOut {
			verdict, why := j.in(t)
			out.Items = append(out.Items, contact(w, t, &t.In, apitypes.ContactDirectionIn, verdict, why))
		}
	}
	slices.SortStableFunc(out.Items, func(a, b apitypes.Contact) int {
		return cmp.Or(cmp.Compare(a.Watch.Class, b.Watch.Class), cmp.Compare(rank[a.Verdict], rank[b.Verdict]), b.Last.Compare(a.Last)) // threat comes before watched, which is allowed
	})
	if len(out.Items) > mostContacts {
		out.Items = out.Items[:mostContacts]
		out.Info.Coverage.Notes = append(slices.Clone(out.Info.Coverage.Notes), "There are more contacts than these. Choose a shorter period, or select less.")
	}
	return out, nil
}

// seenBy gives the contacts with some ranges, and who judges them.
func seenBy(ctx context.Context, q *query.Querier, s *model.Settings, now time.Time, v model.Viewer, in apitypes.Focus, prefixes, threats []netip.Prefix) (*query.Touches, *judge, error) {
	seen, err := q.Touches(ctx, v, in, prefixes, threats)
	if err != nil {
		return nil, nil, err
	}
	j := newJudge(s, seen.Part, now)
	j.whole, j.late, err = q.Whole(ctx, v, j.needs(seen.List), seen.Info.From, seen.Info.To.Add(model.Settle))
	return seen, j, err
}

// Passed is the verdict about all contacts with one range together, for an alert: through as soon as one got through, and stopped
// (tried or blocked) only when that is known of each, to the last minute.
func Passed(ctx context.Context, q *query.Querier, s *model.Settings, now time.Time, v model.Viewer, prefix netip.Prefix, during apitypes.TimeRange) (apitypes.ContactVerdict, error) {
	seen, j, err := seenBy(ctx, q, s, now, v, apitypes.Focus{Time: during}, []netip.Prefix{prefix}, nil)
	if err != nil {
		return notKnown, err
	}
	j.strict = true
	all := map[apitypes.ContactVerdict]bool{}
	for i := range seen.List {
		t := &seen.List[i]
		if t.Out.Flows > 0 {
			verdict, _ := j.out(t)
			all[verdict] = true
		}
		if t.In.Flows > 0 {
			verdict, _ := j.in(t)
			all[verdict] = true
		}
	}
	for _, verdict := range []apitypes.ContactVerdict{through, notKnown, tried, blocked} {
		if all[verdict] {
			return verdict, nil
		}
	}
	return notKnown, nil
}

// rank puts first what needs a person.
var rank = map[apitypes.ContactVerdict]int{apitypes.ContactVerdictThrough: 0, apitypes.ContactVerdictTried: 1, apitypes.ContactVerdictNotKnown: 2, apitypes.ContactVerdictBlocked: 3}

func contact(w *watched, t *query.Touch, way *query.Way, d apitypes.ContactDirection, verdict apitypes.ContactVerdict, why string) apitypes.Contact {
	return apitypes.Contact{Watch: w.WatchRange, Host: t.Host, Far: t.Far, Direction: d, First: way.First, Last: way.Last, Flows: way.Flows, Bytes: way.Bytes, Verdict: verdict, Why: why}
}

type watched struct {
	apitypes.WatchRange
	prefix netip.Prefix
}

// inForce reads the ranges that are watched now. One ends with its day in the zone of flo, as for alerts and in the published settings. However
// many pages the list has, it is one look at it.
func (p *Page) inForce(ctx context.Context, who audit.Actor) (out []watched, err error) {
	today := p.Now().In(p.Questions.Zone()).Format(time.DateOnly)
	f := settings.Filter{State: "on", Limit: 1000}
	for {
		page, err := p.Settings.Watched.List(ctx, who, f)
		if err != nil {
			return nil, err
		}
		for _, w := range page.Items {
			prefix, err := netip.ParsePrefix(w.Prefix)
			if err == nil && (w.Expires == nil || *w.Expires >= today) {
				out = append(out, watched{w, prefix})
			}
		}
		f.Logged = true
		if f.Cursor = page.Next; f.Cursor == "" {
			return out, nil
		}
	}
}

// holds gives the entry that an address belongs to: a threat before one that is only watched, and then the smallest.
func holds(list []watched, entries *index, a netip.Addr) (best *watched) {
	for _, i := range entries.of(a) { // the smallest first
		if w := &list[i]; best == nil || w.Class == apitypes.WatchRangeClassThreat && best.Class != apitypes.WatchRangeClassThreat {
			best = w
		}
	}
	return best
}

// index finds the prefixes that hold an address with one look for each length that they have. A list can have thousands of them, and
// the past days as many addresses.
type index struct {
	at      map[netip.Prefix]int
	lengths []int // the longest first
}

func indexOf(prefixes []netip.Prefix) *index {
	x := &index{at: make(map[netip.Prefix]int, len(prefixes))}
	for i, p := range prefixes {
		x.at[p.Masked()] = i
		x.lengths = append(x.lengths, p.Bits())
	}
	slices.Sort(x.lengths)
	x.lengths = slices.Compact(x.lengths)
	slices.Reverse(x.lengths)
	return x
}

func (x *index) of(a netip.Addr) (out []int) {
	for _, n := range x.lengths {
		if p, err := a.Prefix(n); err == nil { // an IPv4 address has no /48
			if i, ok := x.at[p]; ok {
				out = append(out, i)
			}
		}
	}
	return out
}

// Week is what one range had to do with in the past days.
type Week struct {
	Records int64
	Last    time.Time
}

// Weeks gives that for each of some prefixes. nil: not known.
func (p *Page) Weeks(ctx context.Context, v model.Viewer, prefixes []netip.Prefix) (map[netip.Prefix]Week, error) {
	seen, err := p.Questions.LastSeen(ctx, v, prefixes, p.Now().AddDate(0, 0, -7))
	if err != nil || seen == nil {
		return nil, err
	}
	out := make(map[netip.Prefix]Week, len(prefixes))
	for _, x := range prefixes {
		out[x] = Week{}
	}
	entries := indexOf(prefixes)
	for a, last := range seen {
		for _, i := range entries.of(a) {
			w := out[prefixes[i]]
			out[prefixes[i]] = Week{w.Records + last.Records, model.Later(w.Last, last.At)}
		}
	}
	return out, nil
}
