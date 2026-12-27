package demo

import (
	"net/netip"
	"time"

	"github.com/robert-patrick-texas/flo/internal/enrich"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// The made-up collector, for the page of its health.
const (
	collectorName = "demo"
	gigabyte      = 1 << 30
	settling      = 2 * 60_000 // ms: a record comes up to so long after its traffic. A silence hides that traffic too
)

// crew is what the story needs of the settings in force: the routers that are there, and what each of them counts.
type crew struct {
	settings  *model.Settings
	enricher  *enrich.Enricher
	routers   map[uint32]uint32 // from the number of package flogen to that of the database
	names     map[uint32]string // of package flogen, by the number of the database. Only of routers that are there
	parts     map[uint32]model.RouterPart
	reporting []model.Router
}

// newCrew makes it. planned are the names of package flogen, by the numbers of the database.
func newCrew(s *model.Settings, e *enrich.Enricher, routers map[uint32]uint32, planned map[uint32]string) *crew {
	c := &crew{settings: s, enricher: e, routers: routers, names: map[uint32]string{}, parts: map[uint32]model.RouterPart{}}
	kinds, counts, line := map[uint32]model.SiteKind{}, map[uint32]bool{}, map[uint32]bool{}
	for _, x := range s.Sites {
		kinds[x.ID] = x.Kind
	}
	for _, f := range s.Interfaces {
		counts[f.Router] = counts[f.Router] || f.Role.Entry()
		line[f.Router] = line[f.Router] || f.Role == model.RoleFirewall
	}
	for _, r := range s.Routers {
		if name := planned[r.ID]; name != "" && !r.Retired {
			c.names[r.ID] = name
			c.parts[r.ID] = model.PartOf(r.Site, kinds[r.Site], counts[r.ID], line[r.ID])
			c.reporting = append(c.reporting, r)
		}
	}
	return c
}

// health makes the measures of the minutes in a time, in ms, from the flows that arrive in it.
func (s *story) health(c *crew, flows []model.Flow, missed []model.Flow, from, to int64) []model.Health {
	first, minutes := from/60_000, (to-from)/60_000
	records, missing, sent := make([]map[uint32]uint64, minutes), make([]map[uint32]uint64, minutes), make([]map[uint32]bool, minutes)
	for i := range records {
		records[i], missing[i], sent[i] = map[uint32]uint64{}, map[uint32]uint64{}, map[uint32]bool{}
	}
	for i := range flows {
		m := flows[i].Received/60_000 - first
		records[m][flows[i].Router]++
		sent[m][flows[i].SrcFacts.Site] = true
	}
	trouble := s.trouble(c.names)
	for i := range missed { // nobody knows of those of a silent router
		if f := &missed[i]; from <= f.Received && f.Received < to && trouble(f.Router, f.Received) == losing {
			missing[f.Received/60_000-first][f.Router]++
		}
	}
	out := make([]model.Health, 0, minutes)
	for i := range minutes {
		at := (first + i) * 60_000
		h, all := model.Health{}, uint64(0)
		rows := make([]model.RouterRows, 0, len(c.reporting))
		for _, r := range c.reporting {
			n := records[i][r.ID]
			m := model.RouterMinute{Time: at / 1000, Router: r.ID, Site: r.Site, Reporting: true, Records: n, Packets: 1 + n/20, LostRecords: missing[i][r.ID], LostPackets: (missing[i][r.ID] + 19) / 20,
				Peak10s: uint32(n/4 + 1), Sampling: 1}
			if trouble(r.ID, at) == silent || trouble(r.ID, at+settling) == silent {
				m.Reporting = false
				if n == 0 { // else they came before the silence
					m.Packets = 0
				}
			}
			all += n
			h.Routers = append(h.Routers, m)
			rows = append(rows, model.RouterRows{RouterPart: c.parts[r.ID], Rows: []model.RouterMinute{m}})
		}
		h.Coverage = model.SiteCoverage(at/1000, c.settings.Sites, rows, sent[i])
		h.Collector = s.collector(at, all, c.settings.Version)
		h.Senders = waiting(at / 1000)
		for _, x := range h.Senders {
			h.Collector.Unknown += x.Packets
		}
		out = append(out, h)
	}
	return out
}

// collector is a server that is well, and busier by day.
func (s *story) collector(at int64, records uint64, version uint32) model.CollectorMinute {
	load := s.load(time.UnixMilli(at))
	return model.CollectorMinute{Time: at / 1000, Name: collectorName, Version: "demo", Settings: version, Packets: records/20 + 60, Records: records, Peak10s: uint32(records/5 + 1),
		SpoolBytes: 40 << 20, SpoolLimit: 100 * gigabyte, OldestMs: 900, WriteMs: 40, SearchableMs: 1400, CPUPercent: float32(3 + 14*load), MemoryUsed: uint64((18 + 6*load) * gigabyte), MemoryAll: 64 * gigabyte,
		DiskUsed: 412 * gigabyte, DiskAll: 1800 * gigabyte, BufferAsked: 128 << 20, BufferGot: 256 << 20} // the kernel tells twice what it gives
}

// waiting are two senders that nobody has registered: an admin accepts or ignores them on the page Routers.
func waiting(at int64) []model.Sender {
	return []model.Sender{
		{Time: at, Address: netip.MustParseAddr("198.19.99.21"), Format: "netflow-v9", Packets: 34},
		{Time: at, Address: netip.MustParseAddr("198.19.99.22"), Domain: 256, Format: "ipfix", Packets: 12},
	}
}

// states is what the collector learned of each router. The demo learns it once an hour.
func (c *crew) states(begin time.Time, now time.Time) (out []model.RouterState) {
	fields := []model.FieldSeen{{Number: 8, Name: "sourceIPv4Address", Length: 4}, {Number: 12, Name: "destinationIPv4Address", Length: 4}, {Number: 7, Name: "sourceTransportPort", Length: 2},
		{Number: 11, Name: "destinationTransportPort", Length: 2}, {Number: 4, Name: "protocolIdentifier", Length: 1}, {Number: 5, Name: "ipClassOfService", Length: 1}, {Number: 6, Name: "tcpControlBits", Length: 1},
		{Number: 10, Name: "ingressInterface", Length: 4}, {Number: 14, Name: "egressInterface", Length: 4}, {Number: 1, Name: "octetDeltaCount", Length: 8}, {Number: 2, Name: "packetDeltaCount", Length: 8},
		{Number: 152, Name: "flowStartMilliseconds", Length: 8}, {Number: 153, Name: "flowEndMilliseconds", Length: 8}}
	for i, r := range c.reporting {
		format := "netflow-v9"
		if i%3 == 0 {
			format = "ipfix"
		}
		out = append(out, model.RouterState{Router: r.ID, Format: format, First: begin, Last: now, Templates: []model.TemplateSeen{{ID: 256, Since: begin, Fields: fields}}, Unknown: []model.FieldSeen{}, Missing: []string{},
			Sampling: 1, ActiveMs: 60_000, IdleMs: 15_000, TemplateS: 60, Options: []string{"interfaces", "sampling"}})
	}
	return out
}
