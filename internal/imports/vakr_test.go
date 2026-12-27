package imports

import (
	"encoding/json/v2"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/getkin/kin-openapi/openapi3"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/model/fake"
)

type obj = map[string]any

func says(text string) obj { return obj{"text": text} }

// fakeVakr answers the routes that flo reads, with every field that vakr's API document calls required.
type fakeVakr struct {
	*httptest.Server
	devices []obj
	ports   map[string][]obj // by device
	speed   int
	slow    map[string]bool // interfaces without a speed
	refuses string          // an interface about whose volume it says nothing
	ends    time.Time       // of the token
	asked   []string
	bad     map[string]error // answers that do not fit the document of vakr, when a test has it
}

func uuid(n int) string { return fmt.Sprintf("00000000-0000-4000-8000-%012d", n) }

func vakrRow(n int, name, address string, hid any) obj {
	return obj{"device_id": uuid(n), "name": name, "address": address, "hid": hid, "site": says("EXA"), "region": says("East"), "tags": []any{}, "admin_state": "enabled",
		"status":    obj{"bucket": "active", "color": "green", "icon": "check", "label": "Up", "row": nil, "severity": 0},
		"freshness": says("fresh"), "age": says("10 s"), "observed_at": "2026-12-26T10:00:00Z", "last_poll": says("10 s"), "icmp": says("ok"), "loss": says("0%"), "latency": says("3 ms"), "snmp": says("ok"),
		"uptime": obj{"text": "1 h", "value": 3600.5}, "collector": says("east"), "interfaces": says("2"), "interval": says("60 s"), "status_since": nil}
}

func vakrPortRow(n int, name, alias string, index any, addresses ...string) obj {
	list := []any{}
	for _, a := range addresses {
		list = append(list, a)
	}
	current := obj{"interface_id": uuid(n), "name": name, "alias": alias, "markers": []any{}, "lifecycle": "active", "link": obj{"last_traffic_at": nil, "level": "good", "reason": nil, "since": nil, "word": "Up"}}
	for _, f := range []string{"state", "in_rate", "out_rate", "in_util", "out_util", "in_pps", "out_pps", "errors", "discards", "in_capacity", "out_capacity", "age"} {
		current[f] = says("-")
	}
	return obj{"if_index": index, "addresses": list, "current": current, "ref": obj{"interface_id": uuid(n), "device_id": uuid(1), "device": "exa-rtr-01", "name": name, "alias": alias, "description": alias, "site": nil, "region": nil,
		"carrier": nil, "carrier_circuit_id": nil, "enterprise_circuit_id": nil, "markers": []any{}, "lifecycle": "active"}}
}

// page gives one row at a time, so that flo must follow the cursor.
func vakrList(r *http.Request, rows []obj, more obj) obj {
	at := 0
	_, _ = fmt.Sscan(r.URL.Query().Get("cursor"), &at)
	next, some := any(nil), []obj{}
	if at < len(rows) {
		some = rows[at : at+1]
	}
	if at+1 < len(rows) {
		next = fmt.Sprint(at + 1)
	}
	out := obj{"rows": some, "total": len(rows), "offset": at, "limit": 1, "truncated": false, "generated_at": "2026-12-26T10:00:00Z", "page": obj{"limit": 1, "next_cursor": next, "total": len(rows)}}
	for k, v := range more {
		out[k] = v
	}
	return out
}

func (f *fakeVakr) answer(r *http.Request) (schema string, out obj) {
	const at = "2026-12-26T10:00:00Z"
	path := strings.TrimPrefix(r.URL.Path, "/api/v1/")
	parts := strings.Split(path, "/")
	switch {
	case path == "auth/session":
		return "SessionInfo", obj{"csrf_token": nil, "expires_at": f.ends.Format(time.RFC3339), "idle_timeout_s": nil, "inventory_source": nil, "kind": "kiosk", "name": "flo", "role": "viewer", "timezone": "UTC", "user_id": nil}
	case path == "devices":
		return "DeviceListPage", vakrList(r, f.devices, obj{"counts": obj{}, "operators": []any{}, "health": obj{"metadata": says("ok"), "telemetry": says("ok")}})
	case parts[0] == "devices" && len(parts) == 3 && parts[2] == "interfaces" && f.ports[parts[1]] == nil:
		return "", nil // vakr has no such device
	case parts[0] == "devices" && len(parts) == 3 && parts[2] == "interfaces":
		return "InterfaceListPage", vakrList(r, f.ports[parts[1]], obj{"collector_id": nil, "position": "east", "telemetry": says("ok"), "next_offset": nil, "unknown": nil})
	case path == "interfaces/history/volume":
		var list []obj
		for _, id := range r.URL.Query()["interface"] {
			if id == f.refuses {
				return "", nil
			}
			side := func(octets any, minutes float64) obj {
				return obj{"octets": octets, "measured_minutes": minutes, "unmeasured_minutes": 5 - minutes}
			}
			position := func(name string, in, out obj) obj {
				return obj{"collector_id": uuid(90), "position": name, "exact_from": nil, "inbound": in, "outbound": out}
			}
			list = append(list, obj{"interface_id": id, "subject": "x", "positions": []obj{position("east", side(1000, 4.5), side(2000, 4.5)), position("west", side(10, 1), side(20, 1)), position("north", side(nil, 0), side(nil, 0))}})
		}
		return "VolumeBatchView", obj{"window": obj{"start": r.URL.Query().Get("start"), "end": r.URL.Query().Get("end"), "preset": nil, "timezone": "America/New_York"}, "interfaces": list, "missing": []any{}, "available": true, "reason": nil, "generated_at": at}
	case parts[0] == "interfaces" && len(parts) == 2:
		one := obj{"id": parts[1], "device_id": uuid(1), "if_index": 1, "if_name": "Te0", "if_descr": "Te0", "if_alias": "", "if_type": 6, "if_speed": 4294967295, "if_high_speed": f.speed, "addresses": []any{}, "lifecycle": "active", "managed_by": "vakr", "interest": "high",
			"sticky": false, "is_wan_circuit": false, "comment": "", "created_at": at, "updated_at": at}
		if f.slow[parts[1]] {
			one["if_speed"], one["if_high_speed"] = 0, 0
		}
		for _, k := range []string{"mac", "circuit_hid", "carrier", "carrier_hid", "carrier_circuit_id", "enterprise_circuit_id", "circuit_type", "port_mbps", "down_mbps", "up_mbps", "capacity_override_bps", "display_rank"} {
			one[k] = nil
		}
		return "InterfaceDetail", obj{"interface": one, "current": nil, "position": "east", "telemetry": says("ok"), "generated_at": at}
	}
	return "", nil
}

func newVakr(t *testing.T) *fakeVakr {
	f := &fakeVakr{speed: 10_000, ports: map[string][]obj{}, slow: map[string]bool{}, ends: time.Now().Add(300 * 24 * time.Hour), bad: map[string]error{}}
	var doc *openapi3.T
	if path := os.Getenv("FLO_TEST_VAKR_API"); path != "" { // docs/api/openapi.json of vakr: is this stand-in like the real one?
		var err error
		doc, err = openapi3.NewLoader().LoadFromFile(path)
		must(t, err)
	}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.asked = append(f.asked, r.URL.Path)
		if r.Header.Get("Authorization") != "Bearer vkk_made-up" {
			http.Error(w, `{"code":"unauthenticated"}`, http.StatusUnauthorized)
			return
		}
		schema, out := f.answer(r)
		if out == nil {
			http.NotFound(w, r)
			return
		}
		raw, _ := json.Marshal(out)
		if doc != nil {
			var plain any
			_ = json.Unmarshal(raw, &plain)
			if err := doc.Components.Schemas[schema].Value.VisitJSON(plain); err != nil {
				f.bad[schema] = err
			}
		}
		_, _ = w.Write(raw)
	}))
	t.Cleanup(func() {
		f.Close()
		for schema, err := range f.bad {
			t.Errorf("the stand-in is not like vakr: %s: %v", schema, err)
		}
	})
	return f
}

func TestInterfacesFromVakr(t *testing.T) {
	b := newBench(t)
	b.load("sites", "code\nEXA\n")
	b.load("routers", "name,address,site,interfaces_from\nexa-rtr-01,192.0.2.10,EXA,vakr\nexa-rtr-02,192.0.2.11,EXA,vakr\nexa-rtr-03,192.0.2.12,EXA,vakr\nexa-rtr-04,192.0.2.13,EXA,router\n")
	key := "0193a8e2-6c1f-7a10-8b2c-3d4e5f001001"
	must(t, second(b.db.Exec(b.ctx, "UPDATE router SET hirdir_id = $1 WHERE name = 'exa-rtr-01'", key)))
	v := newVakr(t)
	v.devices = []obj{vakrRow(1, "renamed", "192.0.2.99", key), vakrRow(2, "EXA-RTR-02", "192.0.2.98", nil), vakrRow(4, "exa-rtr-04", "192.0.2.13", nil)}
	v.ports[uuid(1)] = []obj{vakrPortRow(11, "Te0/0/0", "To the WAN", 1, "192.0.2.10/30", "2001:db8::1/64"), vakrPortRow(12, "Te0/0/1", "", nil)}
	v.ports[uuid(2)] = []obj{vakrPortRow(21, "Gi1", "Users", 7)}
	id := b.source("vakr", v.URL, "vkk_made-up")
	must(t, b.reads(id))
	// The pair with hirdir's key needs nobody. The pair by name waits, and holds nothing else up.
	if got := b.text("SELECT string_agg(concat_ws(' ', r.name, i.name, i.description, i.speed, p.index, i.source), ', ' ORDER BY i.name) FROM interface i JOIN router r ON r.id = i.router_id LEFT JOIN interface_index p ON p.interface_id = i.id"); got !=
		"exa-rtr-01 Te0/0/0 To the WAN 10000000000 1 vakr, exa-rtr-01 Te0/0/1  10000000000 vakr" {
		t.Error(got)
	}
	i := b.newest()
	if i.State != "planned" || !strings.Contains(i.NeedsApproval, "exa-rtr-02") || !strings.Contains(strings.Join(i.Plan.Effect.Warnings, " "), "exa-rtr-03") {
		t.Fatalf("%s %q %v", i.State, i.NeedsApproval, i.Plan.Effect.Warnings)
	}
	_, err := b.Apply(b.ctx, b.admin, i.Id, apitypes.ImportChoice{})
	must(t, err)
	must(t, b.reads(id))
	if b.count("SELECT count(*) FROM interface i JOIN router r ON r.id = i.router_id WHERE r.name = 'exa-rtr-02' AND i.name = 'Gi1'") != 1 {
		t.Error("a pair that a person confirmed gives no interfaces")
	}
	must(t, second(b.db.Exec(b.ctx, "UPDATE interface SET role = 'wan' WHERE name = 'Te0/0/0'")))
	// The speed is asked once for each interface, and a new index holds from the restart of the router on.
	v.asked, v.ports[uuid(1)][0]["if_index"] = nil, 41
	must(t, b.reads(id))
	if strings.Contains(strings.Join(v.asked, " "), "/interfaces/00000000") {
		t.Errorf("asked again: %v", v.asked)
	}
	if got := b.text("SELECT string_agg(index || ' ' || coalesce(to_char(lower(valid) AT TIME ZONE 'UTC', 'HH24:MI:SS'), ''), ', ' ORDER BY index) FROM interface_index p JOIN interface i ON i.id = p.interface_id WHERE i.name = 'Te0/0/0' AND upper_inf(valid)"); got != "41 08:59:59" {
		t.Error(got)
	}
	if b.count("SELECT count(*) FROM job WHERE kind = 'rebuild' AND input->>'kind' = 'role'") != 1 {
		t.Error("nobody counts again since the restart")
	}
}

func TestCountersFromVakr(t *testing.T) {
	b := newBench(t)
	b.load("sites", "code\nEXA\n")
	b.load("routers", "name,address,site,interfaces_from\nexa-rtr-01,192.0.2.10,EXA,vakr\n")
	b.load("interfaces", "router,name,index\nexa-rtr-01,Te0/0/0,1\nexa-rtr-01,Te0/0/1,2\n")
	b.load("circuits", "name,router,interface,rate_in,rate_out\nmain,exa-rtr-01,Te0/0/0,1G,1G\n")
	v := newVakr(t)
	v.ports[uuid(1)] = []obj{vakrPortRow(11, "TenGigabitEthernet0/0/0", "", 1), vakrPortRow(12, "Te0/0/1", "", 2)}
	b.source("vakr", v.URL, "vkk_made-up")
	must(t, second(b.db.Exec(b.ctx, "UPDATE router SET vakr_id = $1", uuid(1))))
	sink := new(fake.Sink)
	now := time.Date(2026, 12, 26, 10, 13, 0, 0, time.UTC)
	must(t, b.counters(b.ctx, sink, now))
	got := sink.Counters()
	if len(got) != 2 || got[0].Time != now.Add(-8*time.Minute).Unix() || got[1].Time != now.Add(-13*time.Minute).Unix() {
		t.Fatalf("%+v", got)
	}
	if c := got[0]; *c.InBytes != 1000 || *c.OutBytes != 2000 || c.Seconds != 270 || c.Index != 1 || c.Source != "vakr" || c.InErrors != nil {
		t.Errorf("%+v", c)
	}
}

// A source of another package gives a model.Import. What waits for an admin is stored, and comes back as it was.
func TestWhatASourceSaysKeepsItsMeaning(t *testing.T) {
	b := newBench(t)
	b.load("sites", "code\nS01\nS02\n")
	none, site, scope := "", "S01", model.ScopePrivate
	said := &model.Import{Ranges: []model.SourceRange{}}
	for n := range 40 {
		said.Ranges = append(said.Ranges, model.SourceRange{Prefix: v4(n), Site: &site, Organization: &none, Scope: &scope})
	}
	b.o.Sources["infoblox"] = func(Source) (model.Importer, error) { return fake.Importer{Import: said}, nil }
	id := b.source("infoblox", "https://infoblox.example.com", "x")
	must(t, b.reads(id))
	if b.newest().State != "applied" || b.count("SELECT count(*) FROM range_entry WHERE organization = 'none' AND site = 'S01' AND origin = 'Example infoblox'") != 40 {
		t.Fatalf("%+v", b.newest())
	}
	said.Ranges = said.Ranges[:39] // one of 40 is routine, and three are not
	must(t, b.reads(id))
	if i := b.newest(); i.State != "applied" || i.Plan.Removed != 1 {
		t.Errorf("%s %+v", i.State, i.Plan)
	}
	said.Ranges = said.Ranges[:36]
	must(t, b.reads(id))
	i := b.newest()
	if i.State != "planned" || !strings.Contains(i.NeedsApproval, "3 of 39 ranges") || b.count("SELECT count(*) FROM range_entry") != 39 {
		t.Fatalf("%s %q", i.State, i.NeedsApproval)
	}
	_, err := b.Apply(b.ctx, b.admin, i.Id, apitypes.ImportChoice{})
	must(t, err)
	if b.count("SELECT count(*) FROM range_entry WHERE organization = 'none' AND scope = 'private'") != 36 {
		t.Error("the word none is gone")
	}
}
