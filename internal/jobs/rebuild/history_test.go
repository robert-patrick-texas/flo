package rebuild

import (
	"cmp"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"os"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/counting"
	"github.com/robert-patrick-texas/flo/internal/counting/madeup"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/ranges"
	"github.com/robert-patrick-texas/flo/internal/settings"
	"github.com/robert-patrick-texas/flo/internal/spool"
	"github.com/robert-patrick-texas/flo/internal/testdb"
)

// seeds is how many random networks a test tries. FLO_TEST_SEEDS asks for more.
func seeds(usual uint64) uint64 {
	if n, err := strconv.ParseUint(os.Getenv("FLO_TEST_SEEDS"), 10, 32); err == nil {
		return n
	}
	return usual
}

// history is a random network whose packets arrived while people changed its settings.
type history struct {
	*world
	jobs    *pgxpool.Pool
	at      time.Time
	packets []madeup.Packet
	records []model.Flow // as they are stored: the bytes less 1000 are the number of the packet
}

func newHistory(t *testing.T, w *madeup.World, change func()) *history {
	return newHistoryOf(t, w, w.Packet, change)
}

func newHistoryOf(t *testing.T, w *madeup.World, packet func() madeup.Packet, change func()) *history {
	h := &history{world: empty(t, model.SystemClock{}), jobs: testdb.Postgres(t), at: time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)}
	for range 6 {
		arrives := storedBy(&w.Settings)
		for range 40 {
			x, when := packet(), h.at.Add(time.Duration(len(h.packets)*7919%3600)*time.Second)
			for _, r := range x.Records(len(h.packets), when.UnixMilli()) {
				h.records = append(h.records, arrives(r))
			}
			h.packets = append(h.packets, x)
		}
		change()
	}
	h.store()
	return h
}

func (h *history) store() {
	h.waiting, h.number = []*spool.Batch{{Number: 1, Collector: 1, Flows: h.records}}, 1
	h.deliver(0)
}

// storedBy says how a record is stored that comes with these settings.
func storedBy(s *model.Settings) func(model.Record) model.Flow {
	rules, table := counting.New(s), ranges.TableOf(s)
	return func(r model.Record) model.Flow {
		src, dst := table.Find(r.Src), table.Find(r.Dst)
		in, role := rules.Input(&r)
		return model.Flow{Record: r, SrcFacts: src.Facts, DstFacts: dst.Facts, InRole: role, Mark: rules.Mark(&r, in, role, src.Facts, dst.Facts), Category: 1, Rule: 1, Initiator: model.BySource, Settings: 1}
	}
}

// row is what a rebuild may change of a record.
type row struct {
	Router, Site uint32
	Bytes        uint64
	Role, Mark   uint8
}

func (h *history) rows() (out []row) {
	h.t.Helper()
	raw := h.text("SELECT toJSONString(groupArray(map('Router', toUInt64(router), 'Site', toUInt64(src_site), 'Bytes', bytes, 'Role', toUInt64(in_role), 'Mark', toUInt64(mark)))) AS n FROM (SELECT * FROM flow ORDER BY bytes, router, in_if, leaving, out_if)")
	must(h.t, json.Unmarshal([]byte(raw), &out))
	return out
}

func (h *history) rebuilt(s *model.Settings, kind apitypes.RebuildKind, id int64, ports ...int64) Result {
	h.t.Helper()
	r := h.rebuilder(h.jobs, s, &flod{world: h.world, version: s.Version})
	return h.rebuild(r, settings.RoleRebuild{Interfaces: ports, Rebuild: apitypes.Rebuild{Kind: kind, Id: id, From: h.at.Add(-time.Hour), To: h.at.Add(2 * time.Hour)}})
}

// TestARandomPastIsCountedOnce: people changed gateways, roles, routers, ranges and what the routers measure while the records came. A rebuild by site, by range or by
// role gives each record that it touches what a new record would get, and leaves the others. After one of all routers each packet counts once
// at most, and one of a site behind a firewall as often as it arrived from there.
func TestARandomPastIsCountedOnce(t *testing.T) {
	t.Parallel()
	for seed := range seeds(12) {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			t.Parallel()
			w := madeup.New(rand.New(rand.NewPCG(seed, 66)))
			if seed%2 == 1 { // the routers give their indexes to others in the middle of it
				w.Renumber(time.Date(2026, 12, 14, 10, 30, 0, 0, time.UTC))
			}
			h := newHistory(t, w, func() { w.Change(); w.Remeasure() })
			now := &w.Settings
			one := now.Sites[len(now.Sites)-1].ID // of one behind a firewall, where there is one
			for _, job := range []struct {
				kind  apitypes.RebuildKind
				id    int64
				ports []int64
				here  func(row) bool // it must be touched
			}{
				{"site", int64(one), nil, func(r row) bool { return r.Site == one }},
				{"range", int64(1000 + one), nil, func(r row) bool { return h.packets[r.Bytes-1000].Src.Site == one }},
				{"role", 0, []int64{int64(now.Interfaces[0].ID)}, func(r row) bool {
					site := func(id uint32) uint32 { return now.Routers[id-1].Site }
					return site(r.Router) == site(now.Interfaces[0].Router)
				}},
			} {
				before := h.rows()
				h.rebuilt(now, job.kind, job.id, job.ports...)
				h.follows(now, string(job.kind), before, job.here)
				h.agrees()
			}
			h.rebuilt(now, "role", 0)
			h.countsOnce(now)
		})
	}
}

// follows holds the records after a rebuild against those before it, and against what a new record would get.
func (h *history) follows(now *model.Settings, what string, before []row, here func(row) bool) {
	h.t.Helper()
	rules := counting.New(now)
	behind := map[uint32]bool{} // all that such a site sent is looked at each time
	for _, x := range now.Sites {
		behind[x.ID] = x.Walled()
	}
	sent := slices.Clone(h.records)
	left := map[bool]int{true: 1}
	slices.SortFunc(sent, func(a, b model.Flow) int {
		return cmp.Or(cmp.Compare(a.Bytes, b.Bytes), cmp.Compare(a.Router, b.Router), cmp.Compare(a.InIf, b.InIf), left[a.Leaving]-left[b.Leaving], cmp.Compare(a.OutIf, b.OutIf))
	})
	for i, r := range h.rows() {
		if behind[r.Site] || here(before[i]) || here(r) || r != before[i] {
			h.packet(rules, what, sent[i], r)
		}
		if place := h.packets[r.Bytes-1000].Src.Site; what == "range" && here(r) && r.Site != now.Ranges[place-now.Sites[0].ID].Site {
			h.t.Errorf("after a rebuild by range, a record of %s has the site %d", h.packets[r.Bytes-1000].About, r.Site)
		}
	}
}

// packet says whether a stored record has the role and the mark that it would get now, with the site that it has.
func (h *history) packet(rules *counting.Rules, what string, sent model.Flow, r row) {
	h.t.Helper()
	in, role := rules.Input(&sent.Record)
	scope := model.ScopePrivate
	if r.Site == model.SiteOutside {
		scope = model.ScopeInternet
	}
	if mark := rules.Mark(&sent.Record, in, role, model.Facts{Site: r.Site, Scope: scope}, model.Facts{}); uint8(mark) != r.Mark || uint8(role) != r.Role {
		h.t.Errorf("after a rebuild by %s, a record of %s at router %d has the role %s and is %s. A new one gets %s, and is %s", what, h.packets[r.Bytes-1000].About, r.Router, model.Role(r.Role), model.Mark(r.Mark), role, mark)
	}
}

func (h *history) countsOnce(now *model.Settings) {
	h.t.Helper()
	counts, site := map[uint64]int{}, map[uint64]uint32{}
	for _, r := range h.rows() {
		site[r.Bytes] = r.Site
		if r.Mark == uint8(model.Counted) {
			counts[r.Bytes]++
		}
	}
	for number := range h.packets {
		bytes := uint64(1000 + number)
		if arrived, lies := h.packets[number].Arrived(now, site[bytes]); counts[bytes] > 1 || lies && counts[bytes] != arrived {
			h.t.Errorf("after a rebuild of all, a packet of %s counts %d times, and arrived %d times from its firewall", h.packets[number].About, counts[bytes], arrived)
		}
	}
	h.agrees()
}
