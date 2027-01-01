package rebuild

import (
	"fmt"
	"net/netip"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/testdb"
)

// places gives some sites, 101 and on, with some routers each: r1, r2 and on. Each router has an interface to its hosts, and one to the WAN. lan gives the
// address of the first one.
func places(sites, routers uint32, lan func(router uint32) netip.Addr) *model.Settings {
	s := &model.Settings{Format: model.SettingsFormat, Version: 1}
	for n := range sites {
		site := 101 + n
		s.Sites = append(s.Sites, model.Site{ID: site, Code: fmt.Sprintf("S%d", site), Kind: model.DataCenter})
		s.Ranges = append(s.Ranges, model.Range{Number: 1000 + site, Prefix: netip.PrefixFrom(netip.AddrFrom4([4]byte{198, 18, byte(site), 0}), 24), Parent: model.RangeUnassigned, Site: site, Scope: model.ScopePrivate, Class: model.ClassInternal})
		for id := n*routers + 1; id <= (n+1)*routers; id++ {
			s.Routers = append(s.Routers, model.Router{ID: id, Name: fmt.Sprintf("r%d", id), Site: site})
			port(s, id, model.RoleHosts, lan(id))
			port(s, id, model.RoleWAN, netip.AddrFrom4([4]byte{198, 19, byte(id), 200}))
		}
	}
	return s
}

// port adds an interface whose index is the number of its role.
func port(s *model.Settings, router uint32, role model.Role, a netip.Addr) {
	s.Interfaces = append(s.Interfaces, model.Interface{ID: router*10 + uint32(role), Router: router, Role: role, Addresses: []netip.Addr{a}, Indexes: []model.IndexPeriod{{Index: uint32(role), From: time.UnixMilli(0)}}})
}

func ownLAN(router uint32) netip.Addr { return netip.AddrFrom4([4]byte{198, 19, byte(router), 1}) }

// step is a router that a packet passed.
type step struct {
	router  uint32
	in, out model.Role
	next    netip.Addr // not there: the router did not say it
}

func overWAN(router uint32) step {
	return step{router: router, in: model.RoleHosts, out: model.RoleWAN}
}

func someday(t *testing.T) *history {
	return &history{world: empty(t, model.SystemClock{}), jobs: testdb.Postgres(t), at: time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)}
}

// passed adds the records of a packet from a host at one site to one at another, as they are stored by these settings.
func (h *history) passed(s *model.Settings, bytes uint64, from, to byte, steps ...step) {
	arrives, when := storedBy(s), h.at.UnixMilli()
	for _, x := range steps {
		h.records = append(h.records, arrives(model.Record{Router: x.router, InIf: uint32(x.in), OutIf: uint32(x.out), NextHop: x.next, Start: when, End: when + 1000, Exported: when + 2000, Received: when + 2000,
			Src: netip.AddrFrom4([4]byte{198, 18, from, 9}), Dst: netip.AddrFrom4([4]byte{198, 18, to, 9}), SrcPort: 50000, DstPort: 443, Protocol: 6, Bytes: bytes, Packets: 1}))
	}
}

// Somebody changed the settings of one data center or branch and counted nothing again. A packet passed two sites, over the WAN, so no next hop ties them together. A
// rebuild at another router then takes both along, or none. With one of them the packet counts nowhere, or twice.
func TestACorrectionThatNobodyCounted(t *testing.T) {
	t.Parallel()
	for name, x := range map[string]struct {
		from, to byte
		steps    []step
		before   func(s *model.Settings) // what the settings said when the packet came
		after    func(s *model.Settings) // and what they say now
		at       string                  // the rebuild is by the role of this router's hosts
	}{
		"the list of one data center went to another one": {101, 103, []step{overWAN(1), overWAN(2)},
			func(s *model.Settings) { named(s, "r1", model.RoleHosts).Only = []uint32{102} },
			func(s *model.Settings) { named(s, "r2", model.RoleHosts).Only = []uint32{102} }, "r3"},
		"a branch got its role late": {103, 101, []step{overWAN(3), overWAN(1)},
			func(s *model.Settings) { named(s, "r3", model.RoleHosts).Role = model.RoleNotSet },
			func(s *model.Settings) { named(s, "r1", model.RoleHosts).Only = []uint32{101, 102} }, "r1"},
		"a hub had the role hosts by mistake": {101, 103, []step{overWAN(1), overWAN(2)},
			func(s *model.Settings) { named(s, "r2", model.RoleHosts).Only = []uint32{102} },
			func(s *model.Settings) {
				named(s, "r1", model.RoleHosts).Role = model.RoleRouter
				named(s, "r2", model.RoleHosts).Only = []uint32{101, 102}
			}, "r2"},
		"the next hop is a router that is retired": {101, 103, []step{{1, model.RoleHosts, model.RoleWAN, ownLAN(4)}, overWAN(2)},
			func(s *model.Settings) { named(s, "r1", model.RoleHosts).Only = []uint32{102} },
			func(s *model.Settings) { named(s, "r2", model.RoleHosts).Only = []uint32{102} }, "r3"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			settings := func(change func(*model.Settings)) *model.Settings {
				s := places(3, 1, ownLAN)
				s.Routers = append(s.Routers, model.Router{ID: 4, Name: "r4", Site: 101, Retired: true})
				port(s, 4, model.RoleHosts, ownLAN(4))
				change(s)
				return s
			}
			h, now := someday(t), settings(x.after)
			h.passed(settings(x.before), 1000, x.from, x.to, x.steps...)
			h.store()
			if n := tally(h.rows())[1000]; n != 1 {
				t.Fatalf("it counts %d times at first", n)
			}
			h.rebuilt(now, "role", 0, int64(now.Interfaces[2*(x.at[1]-'1')].ID))
			if n := tally(h.rows())[1000]; n != 1 {
				t.Errorf("it counts %d times after the rebuild: %+v", n, h.rows())
			}
			h.rebuilt(now, "role", 0)
			if n := tally(h.rows())[1000]; n != 1 {
				t.Errorf("it counts %d times by the settings of now", n)
			}
			h.agrees()
		})
	}
}

// The router of a branch went from the settings long ago, and what it counted stays. A rebuild at a hub that names sites takes only those along that have another role now.
func TestARebuildLeavesARouterThatIsGone(t *testing.T) {
	t.Parallel()
	s := places(3, 1, ownLAN)
	h := someday(t)
	h.passed(s, 1000, 103, 101, overWAN(3))
	h.store()
	s.Routers, s.Interfaces = s.Routers[:2], s.Interfaces[:4]
	s.Interfaces[0].Only = []uint32{101, 102}
	h.rebuilt(s, "role", 0, int64(s.Interfaces[0].ID))
	if n := tally(h.rows())[1000]; n != 1 {
		t.Errorf("it counts %d times after the rebuild: %+v", n, h.rows())
	}
}

// Nobody names sites. Each branch has two routers on a LAN, and the LAN has the same addresses at each branch. One router hands packets on to the other one there. A rebuild at one
// branch reads the records of that branch, and leaves the others as they are.
func TestARebuildLeavesTheSameLANOfAnotherBranch(t *testing.T) {
	t.Parallel()
	s := places(3, 2, func(router uint32) netip.Addr { return netip.AddrFrom4([4]byte{192, 0, 2, byte(2 - router%2)}) })
	h := someday(t)
	for n := range uint32(3) {
		h.passed(s, 1000+uint64(n), byte(101+n), 9, step{n*2 + 1, model.RoleHosts, model.RoleHosts, netip.MustParseAddr("192.0.2.2")}, overWAN(n*2+2))
	}
	h.store()
	if out := h.rebuilt(s, "role", 0, int64(s.Interfaces[0].ID)); out.Read != 2 || out.Changed != 0 {
		t.Errorf("it read %d records and changed %d. The branch has 2, and they are right", out.Read, out.Changed)
	}
}

// Nobody names sites. A pool lay behind the firewall of a data center when its packets came, and lies behind none now. They crossed the server network to the hub of another data
// center. They come along by their source, so they don't bring all else of that hub.
func TestARebuildLeavesTheHubThatAPoolPassed(t *testing.T) {
	t.Parallel()
	s := places(3, 1, ownLAN)
	port(s, 1, model.RoleFirewall, netip.MustParseAddr("198.19.1.100"))
	s.Sites[2].Gateways = []uint32{101}
	h := someday(t)
	h.passed(s, 1000, 103, 102, step{1, model.RoleFirewall, model.RoleHosts, ownLAN(2)}, overWAN(2))
	h.passed(s, 1001, 103, 102, step{1, model.RoleHosts, model.RoleHosts, ownLAN(2)})
	h.passed(s, 1002, 102, 101, overWAN(2)) // it has nothing to do with the pool
	h.store()
	s.Sites[2].Gateways = nil
	if out := h.rebuilt(s, "role", 0, int64(s.Interfaces[0].ID)); out.Read != 3 {
		t.Errorf("it read %d records, want the 3 that the pool sent: %+v", out.Read, h.rows())
	}
}
