package query

import (
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// choice is one selection, and the same in words of Go. The test works the answer out from the conversations.
type choice struct {
	name   string
	terms  []model.Term
	anchor func(host) bool // the end that the selection is about
	near   func(host) bool
	far    func(host) bool
	keep   func(t talk, out bool) bool
}

func is(field string, values ...string) model.Term { return model.Term{Field: field, Values: values} }
func isNot(field string, values ...string) model.Term {
	return model.Term{Field: field, Op: apitypes.TermOpNot, Values: values}
}

func atSite(ids ...uint32) func(host) bool {
	return func(h host) bool {
		for _, id := range ids {
			if h.Site == id {
				return true
			}
		}
		return false
	}
}

func inPrefix(list ...string) func(host) bool {
	return func(h host) bool {
		for _, p := range list {
			if prefix(p).Contains(h.addr) {
				return true
			}
		}
		return false
	}
}

func outsideEnd(h host) bool { return h.Site == model.SiteOutside }

var choices = []choice{
	{name: "nothing"},
	{name: "a site", terms: []model.Term{is("site", "101")}, anchor: atSite(s01)},
	{name: "a gateway", terms: []model.Term{is("site", "201")}, anchor: atSite(dc1)},
	{name: "two sites in one term", terms: []model.Term{is("site", "101", "102")}, anchor: atSite(s01, s02)},
	{name: "a site and an application", terms: []model.Term{is("site", "102"), is("app", "102")}, anchor: atSite(s02), keep: func(t talk, _ bool) bool { return t.app == backup }},
	{name: "a region", terms: []model.Term{is("region", "102")}, anchor: atSite(s05, dc1)},
	{name: "a parent organization", terms: []model.Term{is("organization", "101")}, anchor: func(h host) bool { return h.Range == rangeS01 || h.Range == rangeS02 || h.Range == rangeS05 }},
	{name: "a label", terms: []model.Term{is("label", "101")}, anchor: inPrefix("198.18.1.128/25")},
	{name: "a range holds the smaller ones", terms: []model.Term{is("range", "1001")}, anchor: inPrefix("198.18.1.0/24")},
	{name: "a group is about the far end", terms: []model.Term{is("group", "101")}, keep: func(t talk, out bool) bool { return inPrefix("203.0.113.0/28")(farOf(t, out)) }},
	{name: "a group in groups", terms: []model.Term{is("group", "102")}, keep: func(t talk, out bool) bool { h := farOf(t, out); return outsideEnd(h) && h.Range != microsoft }},
	{name: "a group that near ends are in too", terms: []model.Term{is("group", "100")}, keep: func(t talk, out bool) bool { return !outsideEnd(farOf(t, out)) }},
	{name: "not in a group", terms: []model.Term{isNot("group", "103")}, keep: func(t talk, out bool) bool { return !outsideEnd(farOf(t, out)) }},
	{name: "the far end is outside", terms: []model.Term{is("far.scope", "internet")}, far: outsideEnd},
	{name: "a provider beside a site", terms: []model.Term{is("site", "101"), is("provider", "1301")}, anchor: atSite(s01), keep: func(t talk, _ bool) bool { return t.src.Range == microsoft || t.dst.Range == microsoft }},
	{name: "an AS number", terms: []model.Term{is("as", "64500")}, keep: func(t talk, _ bool) bool { return t.src.AS == 64500 || t.dst.AS == 64500 }},
	{name: "from a site to a center", terms: []model.Term{is("near.site", "101"), is("far.site", "201")}, near: atSite(s01), far: atSite(dc1)},
	{name: "not a site", terms: []model.Term{isNot("site", "101")}, keep: func(t talk, _ bool) bool { return t.src.Site != s01 && t.dst.Site != s01 }},
	{name: "one host", terms: []model.Term{is("host", "198.18.1.10")}, anchor: inPrefix("198.18.1.10/32")},
	{name: "an outside host", terms: []model.Term{is("host", "203.0.113.5")}, anchor: inPrefix("203.0.113.5/32")},
	{name: "two hosts", terms: []model.Term{is("host", "198.18.1.10"), is("host", "198.18.200.5")}, anchor: inPrefix("198.18.1.10/32", "198.18.200.5/32"),
		keep: func(t talk, _ bool) bool {
			one := func(a string) bool { return t.src.addr == ip(a) || t.dst.addr == ip(a) }
			return one("198.18.1.10") && one("198.18.200.5")
		}},
	{name: "a site and a host of it", terms: []model.Term{is("site", "101"), is("host", "198.18.1.10")}, anchor: atSite(s01), keep: hasHost("198.18.1.10")},
	{name: "a site and a host of another one", terms: []model.Term{is("site", "101"), is("host", "198.18.2.10")}, anchor: atSite(s01), keep: hasHost("198.18.2.10")},
	{name: "a region and a host", terms: []model.Term{is("region", "101"), is("host", "198.18.1.10")}, anchor: atSite(s01, s02), keep: hasHost("198.18.1.10")},
	{name: "a kind of site and a host", terms: []model.Term{is("site_kind", "field"), is("host", "198.18.1.10")}, anchor: atSite(s01, s02, s05), keep: hasHost("198.18.1.10")},
	{name: "the site of a host", terms: []model.Term{is("near.site", "101"), is("host", "198.18.1.10")}, anchor: inPrefix("198.18.1.10/32"), near: atSite(s01)},
	{name: "a prefix that is no range", terms: []model.Term{is("address", "198.18.1.8/29")}, anchor: inPrefix("198.18.1.8/29")},
	{name: "a service", terms: []model.Term{is("site", "101"), is("service", "tcp/443")}, anchor: atSite(s01), keep: func(t talk, _ bool) bool {
		return t.proto == 6 && (t.started == model.BySource && t.dport == 443 || t.started == model.ByDestination && t.sport == 443)
	}},
	{name: "a tag", terms: []model.Term{is("tag", "101")}, keep: func(t talk, _ bool) bool { return len(t.tags) > 0 }},
	{name: "started far away", terms: []model.Term{is("site", "101"), is("initiator", "far")}, anchor: atSite(s01), keep: func(t talk, out bool) bool { return out == (t.started == model.ByDestination) }},
	{name: "a class", terms: []model.Term{is("class", "internet")}, keep: func(t talk, _ bool) bool { return outsideEnd(t.src) || outsideEnd(t.dst) }},
}

func hasHost(a string) func(talk, bool) bool {
	return func(t talk, _ bool) bool { return t.src.addr == ip(a) || t.dst.addr == ip(a) }
}

func farOf(t talk, out bool) host {
	if out {
		return t.dst
	}
	return t.src
}

func rankOf(h host) int {
	switch h.Site {
	case s01, s02, s05, s99:
		return 5
	case dc1:
		return 4
	case model.SiteUnknown:
		return 3
	case model.SiteOutside:
		return 2
	}
	return 1
}

// direction says how a transfer shows with a selection: contract/query.md, "Near, far, in and out".
func (c choice) direction(t talk) (out, shown bool) {
	fits := func(near, far host) bool {
		return (c.anchor == nil || c.anchor(near)) && (c.near == nil || c.near(near)) && (c.far == nil || c.far(far))
	}
	asOut, asIn := fits(t.src, t.dst), fits(t.dst, t.src)
	switch {
	case asOut && asIn && c.anchor == nil:
		out = rankOf(t.src) >= rankOf(t.dst)
	case asOut:
		out = true
	case !asIn:
		return false, false
	}
	return out, c.keep == nil || c.keep(t, out)
}

// truth adds up what the transfers hold in a period.
func (c choice) truth(list []talk, from, to int64) model.InOut {
	var sum model.InOut
	for _, t := range list {
		out, shown := c.direction(t)
		if !shown {
			continue
		}
		part := t.within(from, to)
		if out {
			sum.Out.Add(part)
		} else {
			sum.In.Add(part)
		}
	}
	return sum
}

func (t talk) within(from, to int64) model.Amount {
	a := model.Amount{}
	if t.from >= from && t.from < to {
		a.Flows = 1
	}
	if t.from == t.to {
		if a.Flows == 1 {
			a.Bytes, a.Packets = t.bytes, t.packets
		}
		return a
	}
	a.Bytes, a.Packets = share(t.bytes, t.from, t.to, from, to), share(t.packets, t.from, t.to, from, to)
	return a
}

func counted(list []talk) (out []model.Flow) {
	for _, t := range list {
		out = append(out, t.flows()...)
	}
	return out
}

func number(p *float64) uint64 {
	if p == nil {
		return 0
	}
	return uint64(*p)
}

var stretches = []struct {
	name     string
	from, to time.Time
	reads    apitypes.InfoResolution
}{
	{"six hours", now.Truncate(time.Hour).Add(-6 * time.Hour), now.Truncate(time.Hour), apitypes.InfoResolutionMinute},
	{"crooked ends", time.Date(2026, 12, 26, 9, 7, 13, 250e6, time.UTC), time.Date(2026, 12, 26, 14, 33, 41, 0, time.UTC), apitypes.InfoResolutionMinute},
	{"four days", time.Date(2026, 12, 22, 9, 7, 0, 0, time.UTC), time.Date(2026, 12, 26, 14, 33, 0, 0, time.UTC), apitypes.InfoResolutionHour},
}

// TestTotals asks for every selection over every stretch of time, and for bytes, packets and flows. The answer equals the
// conversations to the byte, whatever table it came from.
func TestTotals(t *testing.T) {
	p, s := database(t), settings()
	list := append(talks(s, 700, 7*time.Hour, 1), talks(s, 700, 4*24*time.Hour, 2)...)
	// A petabyte in an hour, over the start of two of the stretches: bytes times ms do not fit in 64 bits.
	list = append(list, talk{src: hostOf(s, ip("198.18.1.10")), dst: hostOf(s, ip("198.18.200.5")), sport: 40000, dport: 443, proto: 6, app: web, bytes: 1<<50 + 12345, packets: 1 << 40, from: at(8, 20).UnixMilli() + 7, to: at(9, 20).UnixMilli() + 3, started: model.BySource})
	store(t, p, counted(list))
	healthy(t, p, now.Add(-7*time.Hour).Truncate(time.Hour), now, nil)
	q := querier(p, s)
	for _, when := range stretches {
		for _, c := range choices {
			t.Run(when.name+"/"+c.name, func(t *testing.T) {
				want := c.truth(list, when.from.UnixMilli(), when.to.UnixMilli())
				for _, m := range []struct {
					measure apitypes.Measure
					of      func(model.Amount) uint64
				}{{apitypes.MeasureBytes, func(a model.Amount) uint64 { return a.Bytes }}, {apitypes.MeasurePackets, func(a model.Amount) uint64 { return a.Packets }}, {apitypes.MeasureFlows, func(a model.Amount) uint64 { return a.Flows }}} {
					a, err := q.Query(t.Context(), operator, model.Query{View: "counted", Kind: "total", Measure: m.measure, Selection: c.terms, Time: model.TimeRange{From: when.from, To: when.to}})
					if err != nil {
						t.Fatal(err)
					}
					if !a.Info.From.Equal(when.from) || !a.Info.To.Equal(when.to) {
						t.Errorf("the period became %v to %v", a.Info.From, a.Info.To)
					}
					if in, out := number(a.Total.In), number(a.Total.Out); in != m.of(want.In) || out != m.of(want.Out) {
						t.Errorf("%s from %s: in %d out %d, want in %d out %d", m.measure, a.Info.Resolution, in, out, m.of(want.In), m.of(want.Out))
					}
				}
			})
		}
	}
}

// TestRankings asks for the rows of each field. They and the rest add up to the total, and each row is right.
func TestRankings(t *testing.T) {
	p, s := database(t), settings()
	list := talks(s, 900, 7*time.Hour, 3)
	store(t, p, counted(list))
	healthy(t, p, now.Add(-7*time.Hour).Truncate(time.Hour), now, nil)
	q := querier(p, s)
	when := stretches[0]
	near := func(t talk, out bool) host {
		if out {
			return t.src
		}
		return t.dst
	}
	ids := func(n uint32) string { return itoa(n) }
	for field, key := range map[string]func(t talk, out bool) string{
		"site":       func(t talk, out bool) string { return ids(near(t, out).Site) },
		"far.site":   func(t talk, out bool) string { return ids(farOf(t, out).Site) },
		"app":        func(t talk, _ bool) string { return ids(uint32(t.app)) },
		"near.range": func(t talk, out bool) string { return ids(near(t, out).Range) },
		"far.provider": func(t talk, out bool) string {
			return map[bool]string{true: "1301", false: "0"}[farOf(t, out).Range == microsoft]
		},
		"near.host":         func(t talk, out bool) string { return near(t, out).addr.String() },
		"far.host":          func(t talk, out bool) string { return farOf(t, out).addr.String() },
		"protocol":          func(t talk, _ bool) string { return ids(uint32(t.proto)) },
		"near.organization": func(t talk, out bool) string { return organizationOf(near(t, out)) },
		"far.group":         func(t talk, out bool) string { return groupOf(farOf(t, out)) },
		"far.as":            func(t talk, out bool) string { return ids(farOf(t, out).AS) },
		"region": func(t talk, out bool) string {
			return map[uint32]string{s01: "101", s02: "101", s05: "102", dc1: "102"}[near(t, out).Site]
		},
	} {
		t.Run(field, func(t *testing.T) {
			want := map[string]uint64{}
			for _, x := range list {
				out, _ := choice{}.direction(x)
				if n := x.within(when.from.UnixMilli(), when.to.UnixMilli()).Bytes; n > 0 {
					want[key(x, out)] += n
				}
			}
			a, err := q.Query(t.Context(), operator, model.Query{View: "counted", Kind: "ranking", GroupBy: []string{field}, Limit: 3, Time: model.TimeRange{From: when.from, To: when.to}})
			if err != nil {
				t.Fatal(err)
			}
			sum, last := number(a.Rest.Row.In)+number(a.Rest.Row.Out), uint64(1<<63)
			for _, r := range a.Rows {
				got := number(r.In) + number(r.Out)
				if got != want[r.Key[0].Id] || got > last {
					t.Errorf("%s: %d, want %d. The row before has %d", r.Key[0].Id, got, want[r.Key[0].Id], last)
				}
				sum, last = sum+got, got
			}
			if total := number(a.Total.In) + number(a.Total.Out); sum != total || len(a.Rows)+int(a.Rest.Count) != len(want) || total == 0 {
				t.Errorf("rows and rest are %d of %d, in %d rows of %d", sum, total, len(a.Rows)+int(a.Rest.Count), len(want))
			}
		})
	}
}

func organizationOf(h host) string {
	switch h.Range {
	case rangeS01, rangeS02:
		return "102"
	case rangeS05:
		return "101"
	case rangeContract:
		return "103"
	}
	return "0"
}

func groupOf(h host) string {
	switch {
	case h.Site != model.SiteOutside:
		return "100"
	case h.Range == microsoft:
		return "101"
	}
	return "102"
}
