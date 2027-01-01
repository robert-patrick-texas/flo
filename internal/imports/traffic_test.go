package imports

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/ClickHouse/ch-go/chpool"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/chdb"
	"github.com/robert-patrick-texas/flo/internal/testdb"
)

// A plan says how much traffic it moves, and how many stored records a new role would count in another way.
func TestThePlanMeasuresTheTraffic(t *testing.T) {
	b := newBench(t)
	flows := testdb.ClickHouse(t)
	b.o.Flows = func(context.Context) (*chpool.Pool, error) { return flows, nil }
	b.network()
	b.load("ranges", "prefix,site\n198.18.1.0/24,S01\n198.18.2.0/24,S02\n")
	one, two := b.rangeOf("198.18.1.0/24").Number, b.rangeOf("198.18.2.0/24").Number
	router := b.published().Routers[0].ID
	must(t, second(b.db.Exec(b.ctx, "UPDATE interface_index SET valid = tstzrange(now() - interval '9 days', NULL)")))
	for _, sql := range []string{
		fmt.Sprintf(`INSERT INTO flow (time, received, exported, router, in_if, in_role, mark, bytes, src_range, dst_range, src_addr, dst_addr) SELECT now() - 3600 * n AS at, at, at, %d, f, r, m, b, s, 1, toIPv6(a), toIPv6('203.0.113.9') FROM VALUES('n UInt32, f UInt32, r UInt8, m UInt8, b UInt64, s UInt32, a String',
			(1, 2, 2, 1, 100, %d, '198.18.1.5'), (2, 2, 2, 1, 200, %d, '198.18.1.200'), (3, 1, 5, 1, 700, %d, '198.18.2.5'), (4, 2, 2, 2, 5000, %d, '198.18.2.5'), (99, 2, 2, 1, 9000, %d, '198.18.1.5'))`, router, one, one, two, two, one),
		// Two records that have the mark extra whatever the settings say: multicast that left, and an amount that cannot be.
		fmt.Sprintf(`INSERT INTO flow (time, received, exported, router, in_if, in_role, mark, leaving, bytes, packets, dst_addr) SELECT now() - 7200 AS at, at, at, %d, 2, 2, 4, l, b, 3, toIPv6(d)
			FROM VALUES('l UInt8, b UInt64, d String', (1, 50, '239.1.1.1'), (0, 2, '203.0.113.9'))`, router),
		fmt.Sprintf("INSERT INTO range_pair_5m (time, src_range, dst_range, bytes) VALUES (now() - 3600, %d, 1, 300), (now() - 7200, %d, 1, 700)", one, two),
	} {
		must(t, chdb.Exec(b.ctx, flows, sql))
	}
	for _, x := range []struct {
		name, kind, file string
		bytes, share     float64
		records          int64
	}{
		{"a range that moves", "ranges", "prefix,site\n198.18.1.0/24,S02\n", 300, 0.3, -1},
		{"a new range inside it", "ranges", "prefix,site\n198.18.1.128/25,S02\n", 200, 0.2, -1},
		{"another way of measuring", "interfaces", "router,name,measured\ns01-wan-r01,Te0/0/1,leaving\n", 5300, -1, 4},
		{"a new role", "interfaces", "router,name,role\ns01-wan-r01,Te0/0/1,wan\n", 5352, -1, 6},
		{"places only", "sites", "code\nS07\n", -1, -1, -1},
	} {
		i := b.planOf(b.admin, x.kind, x.file, false)
		e := i.Plan.Effect
		bytes, share, records := -1.0, -1.0, int64(-1)
		if e.BytesDay != nil {
			bytes = *e.BytesDay
		}
		if e.ShareDay != nil {
			share = *e.ShareDay
		}
		if e.RecordsChanged != nil {
			records = *e.RecordsChanged
		}
		if bytes != x.bytes || share != x.share || records != x.records {
			t.Errorf("%s: %g bytes, %g, %d records: %+v", x.name, bytes, share, records, e)
		}
		if says := strings.Contains(strings.Join(e.Warnings, " "), "from now on"); says != (x.records > 0) {
			t.Errorf("%s: %q", x.name, e.Warnings)
		}
		if x.records > 0 { // what the check measured stays in the plan
			if i, err := b.Apply(b.ctx, b.admin, i.Id, apitypes.ImportChoice{}); err != nil || i.Plan.Effect.BytesDay == nil || i.Plan.Effect.RecordsChanged == nil {
				t.Errorf("%s: after the yes %+v", x.name, i.Plan.Effect)
			}
		}
	}
	b.afterARemoval(flows)
	b.o.Flows = func(context.Context) (*chpool.Pool, error) { return nil, errors.New("no answer") }
	if i := b.planOf(b.admin, "ranges", "prefix,site\n198.18.1.0/24,S02\n", false); i.State != "planned" || i.Plan.Effect.BytesDay != nil || !strings.Contains(strings.Join(i.Plan.Effect.Warnings, " "), "not known now") {
		t.Errorf("without the flow database: %s %+v", i.State, i.Plan.Effect)
	}
}

// afterARemoval: a part of the past day went early. What is left of it does not pass for all. One that is still to come went while the clock was
// ahead, and hides nothing.
func (b *bench) afterARemoval(flows *chpool.Pool) {
	b.t.Helper()
	for _, ahead := range []int{700, 0} {
		must(b.t, chdb.Exec(b.ctx, flows, fmt.Sprintf("INSERT INTO removed_part SELECT arrayJoin(['flow', 'range_pair_5m']), toYYYYMMDD(today() + %d), toDateTime(today() + %[1]d, 'UTC'), now(), 'limit'", ahead)))
		for _, file := range []string{"prefix,site\n198.18.1.0/24,S02\n", "prefix,site\n198.18.1.128/25,S02\n"} {
			if e := b.planOf(b.admin, "ranges", file, false).Plan.Effect; (e.BytesDay != nil) != (ahead > 0) || strings.Contains(strings.Join(e.Warnings, " "), "not known now") != (ahead == 0) {
				b.t.Errorf("after a removal %d days ahead: %+v", ahead, e)
			}
		}
	}
}

// TestALongQuestionAboutTheTraffic: a file with a new role for hundreds of interfaces makes one of more than 256 KB, where ClickHouse stops as a rule.
func TestALongQuestionAboutTheTraffic(t *testing.T) {
	b := newBench(t)
	flows := testdb.ClickHouse(t)
	b.o.Flows = func(context.Context) (*chpool.Pool, error) { return flows, nil }
	where := "router = 0 OR in_if IN (" + strings.Repeat("4294967295, ", 30_000) + "4294967295)"
	if n, _, err := b.sums(b.ctx, "SELECT toUInt64(count()) AS a, toUInt64(0) AS b FROM flow WHERE "+where, "[]"); err != nil || n != 0 {
		t.Errorf("%d, %v", n, err)
	}
}
