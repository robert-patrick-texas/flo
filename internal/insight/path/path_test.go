package path

import (
	"cmp"
	"fmt"
	"math/rand/v2"
	"net/netip"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/robert-patrick-texas/flo/internal/counting"
	"github.com/robert-patrick-texas/flo/internal/flogen"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// ends are the sites of one direction. An end outside has the number of model.SiteOutside.
type ends struct{ from, to uint32 }

// play gives what the routers of a scenario saw, by direction, and its settings.
func play(t *testing.T, name string) (map[ends][]Sight, *model.Settings) {
	t.Helper()
	s, err := flogen.Load(filepath.Join("../../../testdata/scenarios", name+".toml"))
	if err != nil {
		t.Fatal(err)
	}
	r := &flogen.Run{Scenario: s}
	if err := r.Prepare(); err != nil {
		t.Fatal(err)
	}
	set := r.Network.Settings
	rules := counting.New(set)
	port := func(f *model.Flow, index uint32) Port {
		if x := rules.Interface(f.Router, index, f.Exported+f.ClockShift); x != nil {
			return Port{ID: x.ID}
		}
		return Port{Index: index}
	}
	out := map[ends][]Sight{}
	r.OnFlow = func(f *model.Flow) error {
		if nat, net := model.ScopeFirewallNAT, model.ScopeInternet; f.SrcFacts.Scope == nat && f.DstFacts.Scope == net || f.SrcFacts.Scope == net && f.DstFacts.Scope == nat {
			return nil // nobody can tell whose traffic it is. The query layer leaves out more
		}
		k := ends{f.SrcFacts.Site, f.DstFacts.Site}
		out[k] = append(out[k], Sight{Router: f.Router, In: port(f, f.InIf), Out: port(f, f.OutIf), Next: f.NextHop, Bytes: f.Bytes, Counted: f.Mark == model.Counted})
		return nil
	}
	if _, err := r.Play(t.Context()); err != nil {
		t.Fatal(err)
	}
	return out, set
}

func sitesOf(id uint32) []uint32 {
	if id < model.FirstNumber {
		return nil
	}
	return []uint32{id}
}

// shown writes a way as names, with "?" at each guess.
func shown(n *Network, w Way) string {
	var out []string
	for _, h := range w.Hops {
		name := n.name(h.Router)
		if !h.Sure {
			name += "?"
		}
		out = append(out, name)
	}
	return strings.Join(out, " ")
}

// TestWorkedFlows holds the order against contract/flows.md, in IPv4 and in IPv6 together. The records come in any order. Then it
// takes evidence away: the next hops of a carrier in place of those of the hub, and then every next hop. The order must stay the
// same, and what became a guess must say so.
func TestWorkedFlows(t *testing.T) {
	const s01, s01b, s02, hub, inside, inet = "s01-wan-r01", "s01-wan-r02", "s02-wan-r01", "dc1-hub-r01", "dc1-inside-r01", "dc1-inet-r01"
	way := func(names ...string) string { return strings.Join(names, " ") }
	for _, c := range []struct{ name, ends, want, carrier, bare string }{
		{"flow-01", "S01 > DC1", way(s01, hub), "", ""},
		{"flow-02", "DC1 > S01", way(hub, s01), "", ""},
		{"flow-03", "S01 > outside", way(s01, hub, inside), "", ""},
		{"flow-04", "outside > S01", way(inside, hub, s01), "", ""},
		{"flow-05", "S01 > S02", way(s01, s02), "", ""},
		{"flow-06", "S01 > S01", s01, "", ""},
		{"flow-07", "S01 > DC1", way(s01b, s01, hub), "", way(s01, s01b, hub)}, // without the next hop, nothing tells that r02 was first
		{"flow-08", "S10 > DC1", way("s10-core-r01", "s10-wan-r01", hub), "", ""},
		{"flow-09", "CLOUD1 > S01", way("dc1-cloud-r01", hub, s01), "", ""},
		{"flow-10", "outside > DC1", way(inside, hub), "", ""},
		{"flow-11", "S01 > DC1", way(s01, hub, inside, inside, hub), way(s01, hub+"?", inside+"?", inside, hub), way(s01, hub+"?", inside+"?", inside+"?", hub)},
		{"flow-12", "S02 > DC1", way(s02, hub), "", ""},
		{"flow-16", "DC1 > outside", way(hub, inside), "", ""},
		{"flow-17", "outside > S05", "s05-wan-r01", "", ""},
		{"flow-18", "S02 > DC1", way(s02, inet+"?", inside+"?", hub+"?", hub), "", ""},
		{"flow-20", "S99 > DC1", hub, "", ""},
		{"case-two-ways", "S01 > DC1", way(s01b, hub), "", ""},
		{"case-two-ways", "DC1 > S01", way(hub, s01), "", ""},
	} {
		t.Run(c.name+" "+c.ends, func(t *testing.T) {
			all, set := play(t, c.name)
			codes := map[uint32]string{model.SiteOutside: "outside"}
			for _, x := range set.Sites {
				codes[x.ID] = x.Code
			}
			for k, sights := range all {
				if codes[k.from]+" > "+codes[k.to] != c.ends {
					continue
				}
				n := New(set)
				check := func(what, want string) {
					rand.Shuffle(len(sights), func(i, j int) { sights[i], sights[j] = sights[j], sights[i] })
					w := n.Way(sights, sitesOf(k.from), sitesOf(k.to))
					if got := shown(n, w); got != want {
						t.Errorf("%s: %s, want %s\n%s", what, got, want, w.Inferred)
					}
				}
				check("as sent", c.want)
				for i := range sights {
					if n.role(sights[i].Out) == model.RoleWAN {
						sights[i].Next = netip.MustParseAddr("192.0.2.254")
					}
				}
				check("with a carrier", cmp.Or(c.carrier, c.want))
				for i := range sights {
					sights[i].Next = netip.Addr{}
				}
				check("without next hops", cmp.Or(c.bare, c.want))
				return
			}
			t.Fatal("no such traffic")
		})
	}
}

// small is a network of two sites with two hubs between them. Interface 10*router+1 faces the hosts, or the next hub; +2 the WAN.
func small() *model.Settings {
	s := &model.Settings{Sites: []model.Site{{ID: 101}, {ID: 102}, {ID: 201, Kind: model.DataCenter}, {ID: 202, Kind: model.DataCenter}}}
	for _, r := range []struct {
		id, site uint32
		name     string
		role     model.Role
	}{{1, 101, "a", model.RoleHosts}, {2, 102, "b", model.RoleHosts}, {3, 201, "hub1", model.RoleRouter}, {4, 202, "hub2", model.RoleRouter}} {
		s.Routers = append(s.Routers, model.Router{ID: r.id, Name: r.name, Site: r.site})
		address := func(n byte) []netip.Addr {
			return []netip.Addr{netip.AddrFrom4([4]byte{198, 18, byte(r.id), n}), netip.MustParseAddr("fe80::1")}
		}
		s.Interfaces = append(s.Interfaces, model.Interface{ID: 10*r.id + 1, Router: r.id, Role: r.role, Addresses: address(1)}, model.Interface{ID: 10*r.id + 2, Router: r.id, Role: model.RoleWAN, Addresses: address(2)},
			model.Interface{ID: 10*r.id + 3, Router: r.id, Role: model.RoleUnused, Addresses: address(3)[:1]})
	}
	return s
}

func saw(router, in, out uint32, bytes uint64, next string) Sight {
	s := Sight{Router: router, In: Port{ID: 10*router + in}, Out: Port{ID: 10*router + out}, Bytes: bytes, Counted: router == 1 && in == 1}
	if next != "" {
		s.Next = netip.MustParseAddr(next)
	}
	return s
}

func TestOrder(t *testing.T) {
	const toHub1, toHub2, toB, loopback1 = "198.18.3.2", "198.18.4.2", "198.18.2.2", "198.18.3.3"
	many := []Sight{saw(1, 1, 2, 1000, "")}
	for i := range uint32(30) {
		many = append(many, Sight{Router: 3, In: Port{Index: 100 + i}, Out: Port{ID: 32}, Bytes: uint64(100 + i)})
	}
	for _, c := range []struct {
		name   string
		sights []Sight
		want   string
		words  []string
	}{
		{"two hubs in a row by next hops", []Sight{saw(2, 2, 1, 90, ""), saw(4, 2, 2, 100, toB), saw(3, 2, 2, 100, toHub2), saw(1, 1, 2, 100, toHub1)}, "a hub1 hub2 b", []string{"From next hops"}},
		{"two hubs without next hops", []Sight{saw(2, 2, 1, 90, ""), saw(4, 2, 2, 100, ""), saw(3, 2, 2, 101, ""), saw(1, 1, 2, 100, "")}, "a hub1? hub2? b",
			[]string{"No next hop leads from one of these routers to another.", "a, hub1 and hub2 sent no next hop.", "The place of hub1 and hub2 is a guess."}},
		{"the next hop is a loopback", []Sight{saw(2, 2, 1, 90, ""), saw(4, 2, 2, 50, ""), saw(3, 2, 2, 100, toB), saw(1, 1, 2, 100, loopback1)}, "a hub1 hub2? b", []string{"The place of hub2 is a guess."}},
		{"a hub that does not report", []Sight{saw(2, 2, 1, 90, ""), saw(1, 1, 2, 100, toHub1)}, "a b", []string{"A next hop is hub1, and no record of this traffic came from there."}},
		{"a carrier between them", []Sight{saw(2, 2, 1, 90, ""), saw(1, 1, 2, 100, "192.0.2.254")}, "a b", []string{"a named a next hop that is no address of a router in flo"}},
		{"one link-local address everywhere", []Sight{saw(2, 2, 1, 90, ""), saw(1, 1, 2, 100, "fe80::1")}, "a b", []string{"From next hops"}},
		{"a link-local address at the wrong kind of link", []Sight{saw(3, 1, 2, 90, ""), saw(1, 1, 2, 100, "fe80::1")}, "a hub1", []string{"No next hop leads"}},
		{"in a circle", []Sight{saw(3, 2, 2, 100, toHub2), saw(4, 2, 2, 90, toHub1)}, "hub1? hub2", []string{"No router counted it where it entered"}},
		{"more than fits", many, "a" + strings.Repeat(" hub1?", 19), []string{"11 more places with less traffic are left out."}},
		{"nothing", nil, "", []string{"No router saw this direction."}},
	} {
		t.Run(c.name, func(t *testing.T) {
			n := New(small())
			w := n.Way(c.sights, []uint32{101}, []uint32{102})
			if got := shown(n, w); got != c.want {
				t.Errorf("%s, want %s", got, c.want)
			}
			for _, x := range c.words {
				if !strings.Contains(w.Inferred, x) {
					t.Errorf("%q lacks %q", w.Inferred, x)
				}
			}
		})
	}
}

// TestShares: two sights of one hop add up, and a few packets elsewhere do not make another route.
func TestShares(t *testing.T) {
	n := New(small())
	w := n.Way([]Sight{saw(1, 1, 2, 600, "198.18.3.2"), saw(1, 1, 2, 400, "198.18.4.2"), saw(3, 2, 2, 600, ""), saw(4, 2, 2, 40, "")}, []uint32{101}, []uint32{102})
	if len(w.Hops) != 3 || w.Hops[0].Bytes != 1000 || w.Hops[0].Share != 1 || w.Hops[1].Share != 0.6 || !slices.Equal(w.Routers, []uint32{1, 3}) {
		t.Errorf("%+v", w)
	}
}

func TestDiffer(t *testing.T) {
	way := func(routers ...uint32) Way { return Way{Routers: routers} }
	for _, c := range []struct {
		name  string
		a, b  Way
		blind []uint32
		want  string
	}{
		{"the same", way(1, 3), way(1, 3), nil, "no"},
		{"another hub", way(1, 3), way(1, 4), nil, "yes"},
		{"one more", way(1, 3), way(1), nil, "yes"},
		{"a blind one is missing", way(1, 3), way(3), []uint32{1}, "not known"},
		{"and another hub", way(1, 3), way(4), []uint32{1}, "yes"},
		{"no traffic back", way(1, 3), way(), nil, "not known"},
	} {
		got := "not known"
		if d := Differ(c.a, c.b, c.blind); d != nil {
			got = map[bool]string{true: "yes", false: "no"}[*d]
		}
		if got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}
}

// TestChanges writes each step as the routers that saw the traffic. "-" is a step without traffic, "!" a silent router, and "'" one that saw
// a tenth of the others. A step lasts 100 ms, and each router sees its first byte at 10 and its last at 90.
func TestChanges(t *testing.T) {
	for _, c := range []struct{ name, steps, want string }{
		{"no change", "13 13 13 13", ""},
		{"another hub", "13 13 13 134 14 14 14", "310: 13 > 14"},
		{"at the edge of a step", "13 13 13 14 14 14", "310: 13 > 14"},
		{"one more hub", "13 13 13 134 134 134", "310: 13 > 134"},
		{"one less", "134 134 134 134 13 13 13", "390: 134 > 13"},
		{"there and back", "13 13 13 14 14 14 13 13 13", "310: 13 > 14, 610: 14 > 13"},
		{"by turns", "13 14 13 14 13 14 13 14", ""},
		{"too short", "13 13 13 14 14 13 13 13", ""},
		{"with a pause", "13 13 13 - - - 14 14 14", "610: 13 > 14"},
		{"a silent hub", "13 13 13 1!3 1!3 1!3 1!3 13 13", ""},
		{"silent from the start", "1!3 1!3 1!3 13 13 13", ""},
		{"a hub that failed", "13 13 13 14!3 14!3 14!3", "310: 13 > 14"},
		{"it came back, and is not used", "13 13 13 1!3 1!3 1!3 1 1 1", "290: 13 > 1"},
		{"a little by another hub", "13 13 13 134' 134' 134' 13 13 13", ""},
		{"a hub with a little gets more", "134' 134' 134' 134 134 134", ""},
		{"a hub that is left with a little", "134 134 134 134' 134' 134'", ""},
		{"nothing", "- - -", ""},
	} {
		var steps []Step
		for i, text := range strings.Fields(c.steps) {
			s := Step{Seen: map[uint32]Seen{}}
			seen, silent, _ := strings.Cut(text, "!")
			for j, r := range strings.Trim(seen, "-'") {
				bytes := uint64(100)
				if strings.HasPrefix(seen[j+1:], "'") {
					bytes = 10
				}
				s.Seen[uint32(r-'0')] = Seen{Bytes: bytes, First: int64(100*i + 10), Last: int64(100*i + 90)}
			}
			for _, r := range silent {
				s.Silent = append(s.Silent, uint32(r-'0'))
			}
			steps = append(steps, s)
		}
		var got []string
		for _, x := range Changes(steps) {
			name := func(list []uint32) (out string) {
				for _, id := range list {
					out += string(rune('0' + id))
				}
				return out
			}
			got = append(got, fmt.Sprintf("%d: %s > %s", x.At, name(x.From), name(x.To)))
		}
		if text := strings.Join(got, ", "); text != c.want {
			t.Errorf("%s: %q, want %q", c.name, text, c.want)
		}
	}
}
