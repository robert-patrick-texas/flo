package chstore

import (
	"cmp"
	"context"
	"fmt"
	"slices"

	"github.com/ClickHouse/ch-go"
	"github.com/ClickHouse/ch-go/chpool"
	"github.com/ClickHouse/ch-go/proto"

	"github.com/robert-patrick-texas/flo/internal/spool"
)

// The options retention.* that limit the space, as they stand in collector_1m.
const (
	diskPercent = "disk_percent"
	diskFree    = "disk_free"
	maxSize     = "max_size"
)

// Limit is one of them: how much it allows, and how much counts against it.
type Limit struct {
	By             string
	Allows, Counts uint64
}

// Over says that data must go before its time.
func (l Limit) Over() bool { return l.Counts > l.Allows }

// space is the disk of the flow database, and what flo has on it.
type space struct {
	used, all          uint64
	records, summaries uint64 // with those of the database beside: the demo, or for the demo the real one
}

// limits gives those in force. A disk that is smaller than DiskFree can never have so much free: then all history would go for nothing, so
// this option does not count (Tidy says so).
func (k Keep) limits(x space) []Limit {
	out := []Limit{{diskPercent, x.all / 100 * uint64(max(0, k.DiskPercent-k.Apart)), x.used}}
	if k.DiskFree > 0 && k.DiskFree < x.all {
		free := k.DiskFree + x.all/100*uint64(k.Apart)
		out = append(out, Limit{diskFree, x.all - min(free, x.all), x.used})
	}
	if k.MaxSize > 0 {
		out = append(out, Limit{maxSize, k.MaxSize - k.MaxSize/100*uint64(k.Apart), x.records + x.summaries})
	}
	return out
}

// nearest gives the limit that is reached first, or exceeded the most.
func (k Keep) nearest(x space) Limit {
	left := func(l Limit) int64 { return int64(l.Allows) - int64(l.Counts) }
	return slices.MinFunc(k.limits(x), func(a, b Limit) int { return cmp.Compare(left(a), left(b)) })
}

// excess says that a limit is exceeded, or was. It gives the option and no measure: so the words stay the same from minute to minute.
func (k Keep) excess(is string, l Limit) string {
	switch l.By {
	case diskFree:
		return "The disk of the flow database " + is + " fuller than retention.disk_free (" + spool.Size(k.DiskFree) + ") allows"
	case maxSize:
		return "The flow data " + is + " larger than retention.max_size (" + spool.Size(k.MaxSize) + ") allows"
	}
	return fmt.Sprintf("The disk of the flow database %s fuller than retention.disk_percent (%d%%) allows", is, k.DiskPercent)
}

// Nearest measures the disk and the flow data, and gives the limit that is nearest to its end.
func Nearest(ctx context.Context, db *chpool.Pool, k Keep) (Limit, error) {
	own, beside, err := partitions(ctx, db, k.Beside)
	if err != nil {
		return Limit{}, err
	}
	x := spaceOf(own, beside)
	if x.used, x.all, err = disk(ctx, db); err != nil {
		return Limit{}, err
	}
	return k.nearest(x), nil
}

// parts are the partitions that have rows, by table, with the bytes that each one takes.
type parts map[string]map[uint32]uint64

func (p parts) bytes(table string) (sum uint64) {
	for _, n := range p[table] {
		sum += n
	}
	return sum
}

func spaceOf(databases ...parts) (x space) {
	for _, p := range databases {
		for _, t := range tables {
			if t.name == "flow" {
				x.records += p.bytes(t.name)
			} else {
				x.summaries += p.bytes(t.name)
			}
		}
	}
	return x
}

// partitions looks at this database, and at the one beside it when it has a name.
func partitions(ctx context.Context, db *chpool.Pool, name string) (own, beside parts, err error) {
	own, beside = parts{}, parts{}
	var here proto.ColUInt8
	var table proto.ColStr
	var partition proto.ColUInt32
	var bytes proto.ColUInt64
	err = db.Do(ctx, ch.Query{
		Body: "SELECT database = currentDatabase() AS here, table, toUInt32OrZero(partition) AS number, sum(bytes_on_disk) AS bytes FROM system.parts " +
			"WHERE database IN (currentDatabase(), {beside:String}) AND active AND partition != 'tuple()' GROUP BY here, table, number",
		Parameters: []proto.Parameter{{Key: "beside", Value: "'" + name + "'"}},
		Result:     proto.Results{{Name: "here", Data: &here}, {Name: "table", Data: &table}, {Name: "number", Data: &partition}, {Name: "bytes", Data: &bytes}},
		OnResult: func(context.Context, proto.Block) error {
			for i := range table.Rows() {
				to := beside
				if here.Row(i) == 1 {
					to = own
				}
				if to[table.Row(i)] == nil {
					to[table.Row(i)] = map[uint32]uint64{}
				}
				to[table.Row(i)][partition.Row(i)] = bytes.Row(i)
			}
			return nil
		}})
	if err != nil {
		return nil, nil, fmt.Errorf("the flow database does not list its partitions: %w", err)
	}
	return own, beside, nil
}

// disk gives the disk that holds the flows, in bytes.
func disk(ctx context.Context, db *chpool.Pool) (used, all uint64, err error) {
	var total, free proto.ColUInt64
	err = db.Do(ctx, ch.Query{Body: "SELECT total_space, free_space FROM system.disks WHERE name = 'default'",
		Result: proto.Results{{Name: "total_space", Data: &total}, {Name: "free_space", Data: &free}},
		OnResult: func(context.Context, proto.Block) error {
			for i := range total.Rows() {
				all, used = total.Row(i), total.Row(i)-min(free.Row(i), total.Row(i))
			}
			return nil
		}})
	return used, all, err
}
