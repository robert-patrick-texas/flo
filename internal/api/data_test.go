package api

import (
	"context"
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/ClickHouse/ch-go"
	"github.com/ClickHouse/ch-go/proto"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/audit"
	"github.com/robert-patrick-texas/flo/internal/chdb"
	"github.com/robert-patrick-texas/flo/internal/chstore"
	"github.com/robert-patrick-texas/flo/internal/enrich"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/settings"
	"github.com/robert-patrick-texas/flo/internal/spool"
)

// world is a small network that was made through the API: two field sites and a data center, each with a router that counts.
type world struct {
	*bench
	site, router map[string]int64
	ports        map[string]int64 // "S01 hosts" to the ID of the interface
	label        int64
	end          time.Time // of the traffic
}

func newWorld(t *testing.T, options ...string) *world {
	w := &world{bench: newBench(t, options...), site: map[string]int64{}, router: map[string]int64{}, ports: map[string]int64{}}
	w.end = model.Settled(w.clock.Now())
	region := made[apitypes.Region](w.bench, w.admin, "POST", "/regions", apitypes.RegionInput{Name: "West", Enabled: true})
	org := made[apitypes.Organization](w.bench, w.admin, "POST", "/organizations", apitypes.OrganizationInput{Code: "ops", Name: "Operations", Enabled: true})
	made[apitypes.Organization](w.bench, w.admin, "POST", "/organizations", apitypes.OrganizationInput{Code: "ops-field", Name: "Field operations", ParentId: &org.Id, Enabled: true})
	for i, code := range []string{"S01", "S02", "DC1"} {
		kind := apitypes.SiteInputKind("field")
		if code == "DC1" {
			kind = "gateway"
		}
		n := strconv.Itoa(i + 1)
		w.site[code] = made[apitypes.Site](w.bench, w.admin, "POST", "/sites", apitypes.SiteInput{Code: code, Name: "Example " + code, Kind: kind, RegionId: &region.Id, Enabled: true}).Id
		w.router[code] = made[apitypes.Router](w.bench, w.admin, "POST", "/routers", apitypes.RouterInput{Name: code + "-r01", Address: "192.0.2." + n, SiteId: w.site[code], InterfacesFrom: "router", Enabled: true}).Id
		made[apitypes.RangeEntry](w.bench, w.admin, "POST", "/range-entries", apitypes.RangeEntryInput{Prefix: "198.18." + n + ".0/24", Site: code, Organization: "ops-field"})
	}
	w.interfaces()
	w.label = made[apitypes.Label](w.bench, w.operator, "POST", "/labels", apitypes.LabelInput{Name: "Contractors", Ranges: []string{"198.18.1.128/25"}, Enabled: true}).Id
	made[apitypes.Circuit](w.bench, w.admin, "POST", "/circuits", apitypes.CircuitInput{Name: "S01 main", Carrier: "Example carrier", InterfaceId: new(w.ports["S01 wan"]), RateIn: 1_000_000, RateOut: 1_000_000, Enabled: true})
	return w
}

// interfaces gives each router one interface for hosts (index 1) and one for the WAN (index 2), known for a month.
func (w *world) interfaces() {
	w.t.Helper()
	ctx, long := w.t.Context(), time.Now().AddDate(0, -1, 0)
	_, err := w.store.Change(ctx, audit.System, false, func(ctx context.Context, tx *settings.Tx) error {
		for code, id := range w.router {
			if _, err := tx.Observe(ctx, id, "router", []model.ImportedInterface{{Router: code + "-r01", Index: 1, Name: "Gi1", Description: "users LAN", Since: long}, {Router: code + "-r01", Index: 2, Name: "Te2", Description: "to the WAN", Since: long}}); err != nil {
				return err
			}
		}
		return nil
	})
	must(w.t, err)
	for _, x := range made[listOf[apitypes.Interface]](w.bench, w.admin, "GET", "/interfaces", nil).Items {
		role := "wan"
		if x.Name == "Gi1" {
			role = "hosts"
		}
		w.ports[x.Site.Name+" "+role] = x.Id
		made[apitypes.Interface](w.bench, w.admin, "PUT", "/interfaces/"+strconv.FormatInt(x.Id, 10)+"?revision="+strconv.FormatInt(x.Revision, 10), apitypes.InterfaceInput{Role: apitypes.InterfaceRole(role)})
	}
	_, err = w.db.Exec(ctx, "UPDATE interface_index SET valid = tstzrange($1, NULL)", long)
	must(w.t, err)
	w.old()
}

// old makes the network a month old: a range that is new shows no amounts yet.
func (w *world) old() {
	w.t.Helper()
	_, err := w.db.Exec(w.t.Context(), "UPDATE range_number SET since = now() - interval '30 days' WHERE ended_at IS NULL")
	must(w.t, err)
	_, err = w.store.Republish(w.t.Context())
	must(w.t, err)
}

// flow is one transfer of a minute.
type flow struct {
	src, dst string
	at       string // the site whose router sends the record, and hosts or wan: where it arrived
	port     uint16
	bytes    uint64
}

// carry stores flows as the collector does, each one an hour before the end, with the measures of six hours.
func (w *world) carry(flows ...flow) {
	w.t.Helper()
	now := w.store.Current()
	e, err := enrich.New(now, w.s.Log)
	must(w.t, err)
	start, batch := w.end.Add(-time.Hour), &spool.Batch{Number: 1, Collector: 1}
	for _, x := range flows {
		code, side := x.at[:3], x.at[4:]
		r := model.Record{Router: uint32(w.router[code]), InIf: 1, OutIf: 2, Start: start.UnixMilli(), End: start.Add(59 * time.Second).UnixMilli(), Exported: start.Add(time.Minute).UnixMilli(), Received: start.Add(time.Minute).UnixMilli(),
			Src: ip(x.src), Dst: ip(x.dst), SrcPort: 50000, DstPort: x.port, Protocol: 6, Bytes: x.bytes, Packets: 1 + x.bytes/1000}
		if side == "wan" {
			r.InIf, r.OutIf = 2, 1
		}
		var f model.Flow
		e.Enrich(&r, &f)
		batch.Flows = append(batch.Flows, f)
	}
	for i := range 6 * 60 {
		at := w.end.Add(-time.Duration(i+1) * time.Minute).Unix()
		h := model.Health{Collector: model.CollectorMinute{Time: at, Name: "flo01", Version: "0.0.0", Settings: now.Version, Records: 600, Peak10s: 200, SpoolLimit: 1 << 30, DiskUsed: 1 << 30, DiskAll: 1 << 40, BufferAsked: 128 << 20, BufferGot: 256 << 20}}
		for code, id := range w.router {
			m := model.RouterMinute{Time: at, Router: uint32(id), Site: uint32(w.site[code]), Reporting: true, Packets: 10, Records: 200, Peak10s: 50, Sampling: 1}
			if code == "S02" && i < 30 { // S02 lost one record in five in the last half hour
				m.LostRecords = 50
			}
			h.Routers = append(h.Routers, m)
			share := float32(model.RouterCoverage([]model.RouterMinute{m}))
			for _, d := range []model.Direction{model.In, model.Out} {
				h.Coverage = append(h.Coverage, model.CoverageMinute{Time: at, Site: uint32(w.site[code]), Direction: d, Expected: 1, Reporting: 1, Share: share})
			}
		}
		batch.Health = append(batch.Health, h)
	}
	h := &batch.Health[0]
	h.Senders = []model.Sender{{Time: w.end.Add(-time.Minute).Unix(), Address: ip("192.0.2.77"), Format: "ipfix", Packets: 600}}
	h.States = []model.RouterState{{Router: uint32(w.router["S01"]), Format: "netflow-v9", First: start, Last: w.end, Sampling: 1, ActiveMs: 60000, Missing: []string{"dscp"},
		Templates: []model.TemplateSeen{{ID: 256, Since: start, Fields: []model.FieldSeen{{Number: 8, Name: "sourceIPv4Address", Length: 4}}}}, Unknown: []model.FieldSeen{{Vendor: 9, Number: 999, Length: 2}}}}
	h.Events = []model.RouterEvent{{Time: start.Unix(), Router: uint32(w.router["S01"]), Kind: model.EventRestart, Detail: "It restarted."}}
	w.put(batch)
}

func (w *world) put(batch *spool.Batch) {
	w.t.Helper()
	var name proto.ColStr
	must(w.t, w.flows.Do(w.t.Context(), ch.Query{Body: "SELECT currentDatabase() AS n", Result: proto.Results{{Name: "n", Data: &name}}}))
	st := chstore.New(chstore.Options{Name: "main", Clock: model.SystemClock{}, Options: chdb.Options{Address: os.Getenv("FLO_TEST_CLICKHOUSE"), Database: name.Row(0), User: "default"},
		Keep: func() chstore.Keep {
			return chstore.Keep{Flows: 10, Minutes: 30, Hours: 400, RangeHours: 90, Health: 400, DiskPercent: 95}
		}})
	defer st.Close()
	must(w.t, st.Prepare(batch)(w.t.Context(), false))
	w.s.figures.forget() // as five minutes later
	eventually(w.t, "the question layer sees the flows", func() bool {
		at, err := w.s.Questions.Newest(w.t.Context())
		return err == nil && !at.IsZero()
	})
}

func (k *kept[T]) forget() {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.last = nil
}

// forget makes the next list read its figures again.
func (f *figures) forget() {
	f.there.forget()
	f.counted.forget()
	f.tagged.forget()
	f.mu.Lock()
	defer f.mu.Unlock()
	f.daily = nil
}

func text(id int64) string { return strconv.FormatInt(id, 10) }
