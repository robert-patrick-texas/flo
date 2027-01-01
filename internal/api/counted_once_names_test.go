package api

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/robert-patrick-texas/flo/contract"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// withS01 adds a router at S01. Its interface 1 has hosts, and 2 is the WAN.
func withS01(s *model.Settings) *model.Settings {
	s.Routers = append(s.Routers, model.Router{ID: 14, Site: oS01})
	for i, role := range []model.Role{model.RoleHosts, model.RoleWAN} {
		s.Interfaces = append(s.Interfaces, model.Interface{ID: 141 + uint32(i), Router: 14, Role: role, Indexes: []model.IndexPeriod{{Index: 1 + uint32(i)}}})
	}
	return s
}

// Number 35 of contract/flows.md, and the port of the hub of DC2 to the server network has no monitor. The hub of DC1 hands the packet on and keeps it. So the finding
// stands there, whatever the coverage of DC1 is: its router did say where the packet entered.
func TestTheNextHubWithoutAMonitor(t *testing.T) {
	for _, only := range [][]uint32{nil, {oDC1, oDC2, oDC3}} {
		for _, whole := range [][]uint32{nil, {oDC1}} {
			s := withS01(onceNetwork())
			s.Interfaces[0].Only = only
			found := judgedWith(s, nil, whole, onceGroup{Site: oDC1, Far: oS01, Kept: []seat{onceAt(11, 1), onceAt(14, 2)}, Bytes: 100})
			if len(found) != 1 || found[0].Interface.Id != "111" || !strings.HasPrefix(found[0].Next, "This router hands it on to another one") {
				t.Errorf("the hub names %v, full coverage of %v: %+v", only, whole, found)
			}
		}
	}
}

// Several sites count nowhere at one interface. The advice is for each of them.
func TestTheAdviceIsForEachSite(t *testing.T) {
	s := onceNetwork()
	const other, s02 = 107, 108
	s.Sites = append(s.Sites, model.Site{ID: other, Kind: model.FieldSite, Gateways: []uint32{oDC2}}, model.Site{ID: s02, Kind: model.FieldSite})
	hub := onceAt(12, 1) // and what comes by it says nothing of the firewall there
	found := judged(s, onceGroup{Site: oPool, Kept: []seat{hub}, Bytes: 100}, onceGroup{Site: other, Kept: []seat{hub}, Bytes: 200}, onceGroup{Site: oPool, Kept: []seat{onceAt(23, 3)}, Bytes: 50})
	var said []string
	for _, x := range found {
		said = append(said, x.Next)
		if (x.Mend.Field != "") != (x.Interface.Id == "233") {
			t.Errorf("only the firewall can be mended: %+v", x)
		}
	}
	if len(found) != 3 || !strings.HasPrefix(said[0], "site-107 lies behind the firewall of site-102,") || !strings.HasPrefix(said[1], "site-105 lies behind the firewall of site-101,") || !strings.HasSuffix(said[2], "of site-101, site-103.") {
		t.Errorf("two pools around their firewalls: %q", said)
	}

	s.Routers = append(s.Routers, model.Router{ID: 15, Site: s02})
	s.Interfaces = append(s.Interfaces, model.Interface{ID: 151, Router: 15, Role: model.RoleHosts, Indexes: []model.IndexPeriod{{Index: 1}}})
	wan := onceAt(11, 2)
	found = judgedWith(withS01(s), nil, []uint32{oS01, s02}, onceGroup{Site: oS01, Kept: []seat{wan}, Bytes: 100}, onceGroup{Site: s02, Kept: []seat{wan}, Bytes: 200})
	if len(found) != 1 || !strings.HasPrefix(found[0].Next, "The routers of site-108, site-104 did not say where it entered.") {
		t.Errorf("two sites whose routers said nothing: %+v", found)
	}
}

// What flo proposes has room for as many gateways and sites as the contract takes.
func TestTheListsOfAMendAreThoseOfTheContract(t *testing.T) {
	var doc struct {
		Components struct {
			Schemas map[string]struct {
				Properties map[string]struct{ MaxItems int }
			}
		}
	}
	must(t, json.Unmarshal(contract.OpenAPI, &doc))
	for field, x := range map[string]struct {
		in   string
		most int
	}{"behind_ids": {"SiteInput", mostBehind}, "only_sites": {"RoleChange", mostOnly}} {
		if got := doc.Components.Schemas[x.in].Properties[field].MaxItems; got != x.most {
			t.Errorf("%s takes %d in the contract, and flo proposes %d", field, got, x.most)
		}
	}
}
