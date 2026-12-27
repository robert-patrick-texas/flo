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
	prefixes := make([]netip.Prefix, len(list))
	for i := range list {
		prefixes[i] = list[i].prefix
	}
	seen, err := p.Questions.Touches(ctx, who.Viewer, in, prefixes)
	if err != nil {
		return nil, err
	}
	j := newJudge(p.Settings.Current(), seen.By, p.Now())
	if j.whole, err = p.Questions.Whole(ctx, who.Viewer, j.needs(seen.List), seen.Info.From, seen.Info.To.Add(settle)); err != nil {
		return nil, err
	}
	out := &apitypes.Contacts{Items: []apitypes.Contact{}, Info: seen.Info}
	for i := range seen.List {
		t := &seen.List[i]
		w := holds(list, netip.MustParseAddr(t.Far.Address))
		if w == nil { // it was taken from the list a moment ago
			continue
		}
		if t.Out.Flows > 0 {
			verdict, why := j.out(t)
			out.Items = append(out.Items, contact(w, t, &t.Out, apitypes.ContactDirectionOut, verdict, why))
		}
		if t.In.Flows > 0 {
			verdict, why := j.in(t)
			out.Items = append(out.Items, contact(w, t, &t.In, apitypes.ContactDirectionIn, verdict, why))
		}
	}
	slices.SortStableFunc(out.Items, func(a, b apitypes.Contact) int {
		return cmp.Or(cmp.Compare(rank[a.Verdict], rank[b.Verdict]), cmp.Compare(a.Watch.Class, b.Watch.Class), b.Last.Compare(a.Last)) // threat comes before watched
	})
	if len(out.Items) > mostContacts {
		out.Items = out.Items[:mostContacts]
		out.Info.Coverage.Notes = append(slices.Clone(out.Info.Coverage.Notes), "There are more contacts than these. Choose a shorter period, or select less.")
	}
	return out, nil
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

// inForce reads the ranges that are watched now. One ends with its day in UTC, as for alerts and in the published settings.
func (p *Page) inForce(ctx context.Context, who audit.Actor) (out []watched, err error) {
	today := p.Now().UTC().Format(time.DateOnly)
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
		if f.Cursor = page.Next; f.Cursor == "" {
			return out, nil
		}
	}
}

// holds gives the entry that an address belongs to: a threat before one that is only watched, and then the smallest.
func holds(list []watched, a netip.Addr) (best *watched) {
	threat := func(w *watched) bool { return w.Class == apitypes.WatchRangeClassThreat }
	for i := range list {
		w := &list[i]
		if w.prefix.Contains(a) && (best == nil || threat(w) && !threat(best) || threat(w) == threat(best) && w.prefix.Bits() > best.prefix.Bits()) {
			best = w
		}
	}
	return best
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
	out := map[netip.Prefix]Week{}
	for _, x := range prefixes {
		w := Week{}
		for a, last := range seen {
			if x.Contains(a) {
				w.Records, w.Last = w.Records+last.Records, model.Later(w.Last, last.At)
			}
		}
		out[x] = w
	}
	return out, nil
}
