package query

import (
	"fmt"
	"net/netip"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/model"
)

func parsedHosts(list ...string) []netip.Addr {
	var out []netip.Addr
	for _, a := range list {
		out = append(out, ip(a))
	}
	return out
}

// TestFacts: the page of an address says what the collector would store, by the rules of internal/ranges.
func TestFacts(t *testing.T) {
	type want struct {
		number, site uint32
		scope        model.Scope
	}
	private, nowhere := want{model.RangeUnassigned, model.SiteUnknown, model.ScopePrivate}, want{model.RangeNone, model.SiteNone, model.ScopeNone}
	common := map[string]want{
		"198.18.1.10": {rangeS01, s01, model.ScopePrivate}, "198.18.1.200": {rangeContract, s01, model.ScopePrivate}, "203.0.113.5": {microsoft, model.SiteOutside, model.ScopeInternet},
		"10.9.9.9": private, "100.64.1.1": private, "198.18.77.1": private, "fc00::7": private, "239.1.1.1": nowhere, "127.0.0.1": nowhere, "0.1.2.3": nowhere, "::1": nowhere, "fe80::1": nowhere, "255.255.255.255": nowhere,
	}
	s := settings()
	for _, number := range []uint32{model.RangeInternet, 1900} {
		if number == 1900 {
			s.Ranges = append(s.Ranges, model.Range{Number: number, Prefix: prefix("0.0.0.0/0"), Since: begin, Site: model.SiteOutside, Scope: model.ScopeInternet, Class: model.ClassInternet})
			common["203.0.113.5"] = want{number, model.SiteOutside, model.ScopeInternet}
		}
		common["192.0.2.1"] = want{number, model.SiteOutside, model.ScopeInternet}
		ix := newIndex(s)
		for a, w := range common {
			if f, _ := ix.factsOf(ip(a)); (want{f.Range, f.Site, f.Scope}) != w {
				t.Errorf("%s: %+v, want %+v", a, f, w)
			}
		}
	}
	if _, list := newIndex(s).factsOf(ip("203.0.113.5")); list == nil || list.Number != microsoft {
		t.Errorf("the list is %+v", list)
	}
}

// TestGroupsAgree asks the tables and the page of an address which groups hold it.
func TestGroupsAgree(t *testing.T) {
	p, s := database(t), settings()
	s.Ranges[2].Class = model.ClassExtranet
	s.Groups = append(s.Groups, model.Group{ID: 110, Name: "Mixed", Slug: "mixed", Order: 5, Includes: model.Members{Labels: []uint32{contractors}, Sites: []uint32{s05}, Classes: model.ClassExtranet, Prefixes: []netip.Prefix{prefix("198.18.200.0/22")}}, Excludes: model.Members{Sites: []uint32{dc1}}},
		model.Group{ID: 112, Name: "Listed", Slug: "listed", Order: 7, Includes: model.Members{Providers: []uint32{microsoft}}},
		model.Group{ID: 111, Name: "Nested", Slug: "nested", Order: 6, Rest: true, Excludes: model.Members{Groups: []uint32{110}, Providers: []uint32{microsoft}}})
	// A partner inside the address space of a published list: its flows carry the number of the range, and are in the list too.
	const partner = 1099
	s.Ranges = append(s.Ranges, model.Range{Number: partner, Prefix: prefix("203.0.113.0/29"), Parent: model.RangeInternet, Site: model.SiteOutside, Scope: model.ScopeInternet, Class: model.ClassExtranet})
	ix := newIndex(s)
	if f, list := ix.factsOf(ip("203.0.113.1")); f.Range != partner || list == nil || list.Number != microsoft || !ix.memberOf(ix.groups[112], f, 0) {
		t.Errorf("a range in a list: %+v, %+v", f, list)
	}
	var flows []model.Flow
	for _, net := range []string{"198.18.1.", "198.18.2.", "198.18.5.", "198.18.77.", "198.18.200.", "198.51.100.", "203.0.113.", "239.1.1."} {
		for i := range 40 {
			x := between(s, "198.18.99.9", net+itoa(uint32(i*6+1)), at(13, 0), 1000)
			x.dst.Facts, _ = ix.factsOf(x.dst.addr)
			f := talkFlow(x)
			flows = append(flows, f)
		}
	}
	store(t, p, flows)
	healthy(t, p, at(8, 0), at(15, 0), nil)
	for i := range s.Groups {
		g := &s.Groups[i]
		a := ask(t, querier(p, s), model.Query{View: "counted", Kind: "ranking", GroupBy: []string{"dst.host"}, Selection: []model.Term{is("dst.group", itoa(g.ID))}, Limit: 500, Time: lastHours(6)})
		held := map[string]bool{}
		for _, r := range a.Rows {
			held[r.Key[0].Id] = true
		}
		n := 0
		for _, f := range flows {
			mine := ix.memberOf(g, f.DstFacts, 0)
			if n++; mine != held[f.Dst.String()] {
				t.Errorf("%s holds %s: %v by its page, %v by the tables", g.Name, f.Dst, mine, !mine)
			}
		}
		if len(held) == 0 || len(held) == n {
			t.Errorf("%s holds %d of %d", g.Name, len(held), n)
		}
	}
}

// talkFlow is the one record that counts.
func talkFlow(x talk) model.Flow {
	return model.Flow{Record: model.Record{Router: r01, Start: x.from, End: x.to, Exported: x.to, Received: x.to, Src: x.src.addr, Dst: x.dst.addr, SrcPort: x.sport, DstPort: x.dport, Protocol: x.proto, Bytes: x.bytes, Packets: x.packets, InIf: 2, OutIf: 1},
		SrcFacts: x.src.Facts, DstFacts: x.dst.Facts, InRole: model.RoleHosts, Mark: model.Counted, Category: x.app, Rule: 500, Initiator: x.started}
}

// TestManyRangesAreQuick: a first import after the first flow makes every range new. No limit of a question stops this
// part, so it must cost next to nothing.
func TestManyRangesAreQuick(t *testing.T) {
	s := settings()
	for i := range 20_000 {
		s.Ranges = append(s.Ranges, model.Range{Number: uint32(10_000 + i), Prefix: netip.PrefixFrom(netip.AddrFrom4([4]byte{10, byte(i >> 8), byte(i), 0}), 24), Parent: model.RangeUnassigned, Since: now, Site: s01, Scope: model.ScopePrivate, Class: model.ClassInternal, Label: contractors})
	}
	for i := range 10_000 {
		s.Providers[0].Prefixes = append(s.Providers[0].Prefixes, netip.PrefixFrom(netip.AddrFrom4([4]byte{100, byte(i >> 8), byte(i), 0}), 24))
	}
	ix := newIndex(s)
	for _, by := range []string{"near.label", "far.provider", "far.group"} {
		q := &question{ix: ix, view: "counted", by: columnsOf([]string{by}), zone: time.UTC}
		if err := q.prepare(); err != nil {
			t.Fatal(err)
		}
		start := time.Now()
		q.renumber(begin.UnixMilli())
		if took := time.Since(start); took > time.Second {
			t.Errorf("%s took %v", by, took)
		} else {
			t.Log(fmt.Sprint(by, " took ", took))
		}
	}
}
