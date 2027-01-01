package api

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/audit"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/settings"
	"github.com/robert-patrick-texas/flo/internal/spool"
)

// faultsOf lists the faults of a period by router.
func (w *world) faultsOf(last string) map[string][]string {
	w.t.Helper()
	out := map[string][]string{}
	for _, f := range made[listOf[apitypes.RouterFault]](w.bench, w.reader, "GET", "/quality/routers?last="+last, nil).Items {
		out[f.Router.Name] = append(out[f.Router.Name], string(f.Fault))
	}
	return out
}

// measure stores two hours of minutes in which S01, S02 and DC1 differ by what change does.
func (w *world) measure(change func(code string, ago int, m *model.RouterMinute)) {
	w.t.Helper()
	w.carry(usual[0]) // a flow, so that there is something to ask about. The minutes below take the place of its own
	batch := &spool.Batch{Number: 2, Collector: 1}
	for i := range 120 {
		at := w.end.Add(-time.Duration(i+1) * time.Minute).Unix()
		h := model.Health{Collector: model.CollectorMinute{Time: at, Name: "flo01", Version: "0.0.0", Settings: w.store.Current().Version, Records: 600}}
		for code, id := range w.router {
			m := model.RouterMinute{Time: at, Router: uint32(id), Site: uint32(w.site[code]), Reporting: true, Packets: 10, Records: 200, Sampling: 1}
			change(code, i, &m)
			h.Routers = append(h.Routers, m)
		}
		if i < 20 {
			h.Senders = []model.Sender{{Time: at, Address: ip("192.0.2.77"), Format: "ipfix", Packets: 600}}
		}
		batch.Health = append(batch.Health, h)
	}
	w.put(batch)
}

func TestEachFaultOfARouter(t *testing.T) {
	w := newWorld(t)
	w.measure(func(code string, ago int, m *model.RouterMinute) {
		switch code {
		case "S01":
			m.Sampling, m.Unmetered, m.Extra, m.ClockMs, m.BadTime, m.Copies = 100, true, 5, 5001, 3, 2
		case "S02":
			if ago < 20 {
				m.Reporting, m.Packets, m.Records = false, 0, 0
			}
		default:
			m.ClockMs = 5000 // flo does not correct it, so it is no fault
		}
	})
	if model.ClockIsOff(clockOff.Milliseconds(), false) || !model.ClockIsOff(clockOff.Milliseconds()+1, false) {
		t.Error("a clock is wrong here from another moment on than for the collector")
	}
	got := w.faultsOf("1h")
	if want := []string{"arrival-not-metered", "sampled", "egress-metering", "copies", "missing-field", "clock", "bad-times"}; !slices.Equal(got["S01-r01"], want) {
		t.Errorf("the faults of S01 are %v, want %v", got["S01-r01"], want)
	}
	if !slices.Equal(got["S02-r01"], []string{"silent"}) || got["DC1-r01"] != nil {
		t.Errorf("the faults of S02 are %v, and those of DC1 %v", got["S02-r01"], got["DC1-r01"])
	}
	list := made[listOf[apitypes.RouterFault]](w.bench, w.reader, "GET", "/quality/routers?last=1h", nil).Items
	own := made[apitypes.Router](w.bench, w.reader, "GET", "/routers/"+text(w.router["S02"]), nil).Health.Faults
	if i := slices.IndexFunc(list, func(f apitypes.RouterFault) bool { return f.Fault == "silent" }); i < 0 || !slices.Equal(own, []string{list[i].Detail}) {
		t.Errorf("Data quality says %+v, and the page of the router %q", list, own)
	}
}

// secondRouter gives S01 another router with an interface for hosts, and says whether flo knows its address.
func (w *world) secondRouter(address string) {
	w.t.Helper()
	r := made[apitypes.Router](w.bench, w.admin, "POST", "/routers", apitypes.RouterInput{Name: "S01-r02", Address: "192.0.2.9", SiteId: w.site["S01"], InterfacesFrom: "router", Enabled: true})
	x := model.ImportedInterface{Router: "S01-r02", Index: 1, Name: "Gi1", Description: "users LAN", Since: time.Now().AddDate(0, -1, 0)}
	if address != "" {
		x.Addresses = append(x.Addresses, ip(address))
	}
	_, err := w.store.Change(w.t.Context(), audit.System, false, func(ctx context.Context, tx *settings.Tx) error {
		_, err := tx.Observe(ctx, r.Id, "router", []model.ImportedInterface{x})
		return err
	})
	must(w.t, err)
	i := made[listOf[apitypes.Interface]](w.bench, w.admin, "GET", "/interfaces?router="+text(r.Id), nil).Items[0]
	made[apitypes.Interface](w.bench, w.admin, "PUT", "/interfaces/"+text(i.Id)+"?revision="+text(i.Revision), apitypes.InterfaceInput{Role: "hosts"})
}

// TestTwoRoutersWithoutAddresses: flo cannot tell what one gives to the other, and says so.
func TestTwoRoutersWithoutAddresses(t *testing.T) {
	w := newWorld(t)
	w.carry(usual...)
	w.secondRouter("")
	if got := w.faultsOf("30m"); !slices.Contains(got["S01-r01"], "no-addresses") || !slices.Contains(got["S01-r02"], "no-addresses") || slices.Contains(got["DC1-r01"], "no-addresses") {
		t.Errorf("the faults are %v", got)
	}
}

// TestWhatDoesNotLeave: traffic to the other router of a site, and to a NAT address of the firewall, has not left the network.
func TestWhatDoesNotLeave(t *testing.T) {
	w := newWorld(t)
	w.secondRouter("198.18.3.2")
	w.carry(usual...)
	left := func(what string, want float64) {
		t.Helper()
		b := made[apitypes.Balance](w.bench, w.reader, "GET", "/quality/balance?last=2h", nil)
		is(t, what, b.Left, want)
	}
	left("what left", 1000)
	w.sql("ALTER TABLE flow UPDATE next_hop = toIPv6('::ffff:198.18.3.2') WHERE router = %d", w.router["DC1"])
	left("what left to a router of another site", 1000)
	w.sql("ALTER TABLE flow UPDATE router = %d WHERE router = %d", w.router["S01"], w.router["DC1"])
	left("what left to the other router of the site", 0)
	w.sql("ALTER TABLE flow UPDATE next_hop = toIPv6('::') WHERE 1")
	left("what left without a next hop", 1000)
	w.sql("ALTER TABLE flow UPDATE dst_scope = %d WHERE 1", model.ScopeFirewallNAT)
	left("what left to a NAT address", 0)
}

// TestTrafficAroundTheFirewall has the two kinds of unknown traffic that the firewall shows.
func TestTrafficAroundTheFirewall(t *testing.T) {
	w := newWorld(t)
	w.carry(flow{"198.18.1.10", "203.0.113.9", "S01 hosts", 443, 200}, flow{"198.18.1.200", "203.0.113.9", "S01 hosts", 443, 300})
	w.sql("INSERT INTO flow SELECT * REPLACE (toUInt8(%d) AS mark) FROM flow WHERE bytes = 200", model.Outside)
	w.sql("INSERT INTO flow SELECT * REPLACE (toUInt8(%d) AS mark, toUInt8(%d) AS in_role) FROM flow WHERE bytes = 300", model.Kept, model.RoleFirewall)
	got := map[string]float64{}
	for _, x := range made[apitypes.UnknownTrafficList](w.bench, w.reader, "GET", "/quality/unknown?last=2h", nil).Items {
		got[string(x.Kind)] += x.Bytes
	}
	if len(got) != 2 || got["nat-gap"] != 200 || got["from-firewall"] != 300 {
		t.Errorf("%v", got)
	}
}

// TestAnIndexThatMoves: a record belongs to the interface that its index meant when the router sent it, also when that began or
// changed within the hour.
func TestAnIndexThatMoves(t *testing.T) {
	w := newWorld(t)
	at := w.end.Add(-time.Hour + 30*time.Second) // half a minute before the routers send the flows of carry
	_, err := w.db.Exec(t.Context(), "UPDATE interface_index SET valid = tstzrange($1, NULL)", at)
	must(t, err)
	w.old()
	w.carry(usual...)
	b := made[apitypes.Balance](w.bench, w.reader, "GET", "/quality/balance?last=2h", nil)
	is(t, "what entered", b.Entered, 1700)
	is(t, "what left", b.Left, 1000)
	day := func() map[string]apitypes.Interface {
		out := map[string]apitypes.Interface{}
		for _, x := range made[listOf[apitypes.Interface]](w.bench, w.reader, "GET", "/interfaces", nil).Items {
			out[x.Site.Name+" "+x.Name] = x
		}
		return out
	}
	is(t, "the counted part of S01 Gi1", day()["S01 Gi1"].CountedDay, 1)
	// The two indexes of each router change places at that moment.
	_, err = w.db.Exec(t.Context(), `WITH was AS (DELETE FROM interface_index RETURNING *) SELECT count(*) FROM was`)
	must(t, err)
	_, err = w.db.Exec(t.Context(), `INSERT INTO interface_index (interface_id, router_id, index, valid) SELECT i.id, i.router_id, n.index, CASE WHEN (i.name = 'Gi1') = (n.index = 1) THEN tstzrange($1::timestamptz - interval '1 month', $1) ELSE tstzrange($1, NULL) END
		FROM interface i, (VALUES (1), (2)) n(index) WHERE i.deleted_at IS NULL`, at)
	must(t, err)
	w.old()
	w.s.figures.forget()
	after := day()
	is(t, "what arrived on S01 Te2", after["S01 Te2"].BytesDay, 1200)
	is(t, "the counted part of S01 Te2", after["S01 Te2"].CountedDay, 1) // flod counted them by the index of before
	is(t, "what arrived on S01 Gi1", after["S01 Gi1"].BytesDay, 0)
	if after["S01 Gi1"].CountedDay != nil {
		t.Errorf("the counted part of S01 Gi1 is %g, and nothing arrived there", *after["S01 Gi1"].CountedDay)
	}
}

// TestThePeriodWithAnEnd: minutes that have not come yet are not minutes that lack data.
func TestThePeriodWithAnEnd(t *testing.T) {
	w := newWorld(t)
	w.carry(usual...)
	now := w.clock.Now().UTC()
	for name, to := range map[string]time.Time{"now": now, "in six hours": now.Add(6 * time.Hour)} {
		g := made[apitypes.CoverageGrid](w.bench, w.reader, "GET", "/quality/coverage?from="+now.Add(-time.Hour).Format(time.RFC3339)+"&to="+to.Format(time.RFC3339), nil)
		for i, x := range g.Sites[1].Out {
			is(t, "the end is "+name+": a cell of S01", x, 1)
			_ = i
		}
	}
	w.wants(w.reader, "GET", "/quality/coverage?from="+now.Add(time.Hour).Format(time.RFC3339)+"&to="+now.Add(2*time.Hour).Format(time.RFC3339), nil, 400, "invalid")
}

// TestACollectorThatStopped: every router is silent then, and the last rate of the collector is no rate of now.
func TestACollectorThatStopped(t *testing.T) {
	w := newWorld(t)
	w.carry(usual...)
	w.later(3 * time.Hour)
	st := made[apitypes.Status](w.bench, w.reader, "GET", "/status", nil)
	if st.RecordsPerSecond != 0 || st.RoutersReporting != 0 || len(st.Faults) == 0 {
		t.Errorf("%+v", st)
	}
	if c := made[listOf[apitypes.Collector]](w.bench, w.admin, "GET", "/collectors", nil).Items[0]; c.RecordsPerSecond != 0 || len(c.Warnings) != 2 || !strings.Contains(c.Warnings[1], "Host pairs is not counted yet") {
		t.Errorf("%+v", c) // no flo-worker is at work here, so Host pairs are behind too
	}
	if r := w.send(w.admin, "GET", "/metrics", nil); !strings.Contains(string(r.body), "\nflo_records_per_second 0\n") || strings.Contains(string(r.body), "flo_collector_") {
		t.Errorf("%s", r.body)
	}
	got := w.faultsOf("6h")
	for _, code := range []string{"S01", "S02", "DC1"} {
		if !slices.Contains(got[code+"-r01"], "silent") {
			t.Errorf("the faults of %s are %v", code, got[code+"-r01"])
		}
	}
	if q := made[apitypes.Quality](w.bench, w.reader, "GET", "/quality?last=6h", nil); !strings.Contains(q.Headline, "3 routers need attention.") {
		t.Error(q.Headline)
	}
	r := made[apitypes.Router](w.bench, w.reader, "GET", "/routers/"+text(w.router["DC1"]), nil)
	if r.Health.State != "silent" || len(r.Health.Faults) != 1 {
		t.Errorf("%+v", r.Health)
	}
	w.wants(w.admin, "GET", "/collectors/77/series?last=1h", nil, http.StatusNotFound, "not_found")
	if line := made[apitypes.CollectorSeries](w.bench, w.admin, "GET", "/collectors/1/series?last=1h", nil); len(line.Records) != 60 || line.Records[0] != nil {
		t.Errorf("an hour without a word of a collector that is there: %+v", line)
	}
}

// TestTheRouterThatASenderReplaces is named only when no other one fits.
func TestTheRouterThatASenderReplaces(t *testing.T) {
	for name, x := range map[string]struct {
		silent []string
		want   string
	}{"one fell silent": {[]string{"S02"}, "S02-r01"}, "all fell silent": {[]string{"S01", "S02", "DC1"}, ""}} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			w.measure(func(code string, ago int, m *model.RouterMinute) {
				if ago < 20 && slices.Contains(x.silent, code) {
					m.Reporting, m.Packets, m.Records = false, 0, 0
				}
			})
			for range 10 { // a map has another order each time
				if got := made[listOf[apitypes.Sender]](w.bench, w.admin, "GET", "/senders", nil).Items; len(got) != 1 || got[0].Gone.Name != x.want {
					t.Fatalf("%+v, want %q", got, x.want)
				}
			}
		})
	}
}

// TestTheNextPageOfEvents begins after the last event of the page before, whatever came in between.
func TestTheNextPageOfEvents(t *testing.T) {
	w := newWorld(t)
	put := func(number uint64, minutes ...int) {
		h := model.Health{Collector: model.CollectorMinute{Time: w.end.Unix(), Name: "flo01", Version: "0.0.0"}}
		for _, m := range minutes {
			h.Events = append(h.Events, model.RouterEvent{Time: w.end.Add(time.Duration(m-60) * time.Minute).Unix(), Router: uint32(w.router["S01"]), Kind: model.EventRestart, Detail: text(int64(m))},
				model.RouterEvent{Time: w.end.Add(time.Duration(m-60) * time.Minute).Unix(), Router: uint32(w.router["S02"]), Kind: model.EventRestart, Detail: text(int64(m))})
		}
		w.put(&spool.Batch{Number: number, Collector: 1, Health: []model.Health{h}})
	}
	w.carry(usual[0]) // with an event of S01 in the minute 0
	put(2, 0, 1, 2)
	seen, next := []string{}, ""
	for page := range 4 {
		l := made[listOf[apitypes.RouterEvent]](w.bench, w.reader, "GET", "/router-events?limit=3&cursor="+next, nil)
		for _, x := range l.Items {
			seen = append(seen, x.Router.Name[:3]+" "+x.Detail)
		}
		if page == 0 {
			put(3, 3)
		}
		if next = l.Next; next == "" {
			break
		}
	}
	if got := strings.Join(seen, ", "); got != "S01 2, S02 2, S01 1, S02 1, S01 0, S02 0" {
		t.Errorf("the pages show %s", got)
	}
}
