package servercount

import (
	"context"
	"fmt"
	"runtime"
	"slices"
	"strings"
	"sync"

	"github.com/ClickHouse/ch-go"
	"github.com/ClickHouse/ch-go/chpool"
	"github.com/ClickHouse/ch-go/proto"

	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/spread"
)

// readers is how many goroutines add up.
const readers = 8

// records is a block of flow records, as columns.
type records struct {
	mark, protocol, initiator proto.ColUInt8
	category                  proto.ColUInt16
	batch, bytes, packets     proto.ColUInt64
	from, to                  proto.ColInt64
	src, dst                  ends
}

// ends is one end of each record. The last five are only there for a rule that needs facts.
type ends struct {
	addr          proto.ColIPv6
	port          proto.ColUInt16
	site, rng, as proto.ColUInt32
	scope, class  proto.ColUInt8
}

func (r *records) results(facts bool) proto.Results {
	out := proto.Results{{Name: "mark", Data: &r.mark}, {Name: "protocol", Data: &r.protocol}, {Name: "initiator", Data: &r.initiator}, {Name: "category", Data: &r.category}, {Name: "batch", Data: &r.batch},
		{Name: "bytes", Data: &r.bytes}, {Name: "packets", Data: &r.packets}, {Name: "from_ms", Data: &r.from}, {Name: "to_ms", Data: &r.to}}
	for _, x := range []struct {
		name string
		*ends
	}{{"src_", &r.src}, {"dst_", &r.dst}} {
		out = append(out, proto.ResultColumn{Name: x.name + "addr", Data: &x.addr}, proto.ResultColumn{Name: x.name + "port", Data: &x.port}, proto.ResultColumn{Name: x.name + "site", Data: &x.site})
		if facts {
			out = append(out, proto.ResultColumn{Name: x.name + "range", Data: &x.rng}, proto.ResultColumn{Name: x.name + "as", Data: &x.as}, proto.ResultColumn{Name: x.name + "scope", Data: &x.scope}, proto.ResultColumn{Name: x.name + "class", Data: &x.class})
		}
	}
	return out
}

func (r *records) amount(i int) model.Amount {
	return model.Amount{Bytes: r.bytes[i], Packets: r.packets[i], Flows: 1}
}

func (e *ends) pairEnd(i int) spread.PairEnd {
	return spread.PairEnd{Host: e.addr[i], Site: e.site[i], Range: e.rng[i], AS: e.as[i], Scope: model.Scope(e.scope[i]), Class: model.Class(e.class[i])}
}

// reader is a rule that wants records, but for those of the batches up to above: it has them.
type reader struct {
	by    *rule
	above uint64
}

func (x *reader) take(r *records, sum sum) {
	mark := uint8(x.by.mark)
	for i, m := range r.mark {
		if m == mark && r.batch[i] > x.above {
			sum.add(r, i)
		}
	}
}

// question asks once for all records that some rules need. where has numbers only. "": they need none.
func question(all []reader, where string) (sql string, facts bool) {
	var each []string
	for _, x := range all {
		if x.by.none {
			continue
		}
		one := fmt.Sprintf("mark = %d", x.by.mark)
		if x.by.where != "" {
			one = "(" + one + " AND " + x.by.where + ")"
		}
		if !slices.Contains(each, one) {
			each = append(each, one)
		}
		facts = facts || x.by.facts
	}
	if len(each) == 0 {
		return "", false
	}
	var names []string
	for _, c := range new(records).results(facts) {
		names = append(names, c.Name)
	}
	return fmt.Sprintf("SELECT %s FROM flow WHERE (%s) AND %s", strings.Join(names, ", "), strings.Join(each, " OR "), where), facts
}

// read adds up the records that a condition holds for, once for all rules. Each goroutine has sums of its own, and gives one to full when it has many
// rows and at the end. So a day never has to fit into the memory. full nil: they all come back, by rule.
func read(ctx context.Context, db *chpool.Pool, all []reader, where string, begin, end int64, full func(sum) error) ([][]sum, error) {
	out := make([][]sum, len(all))
	sql, facts := question(all, where)
	if sql == "" {
		return out, nil
	}
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	blocks := make(chan records)
	workers := min(readers, runtime.GOMAXPROCS(0))
	var work sync.WaitGroup
	for i := range all {
		out[i] = make([]sum, workers)
		for n := range workers {
			out[i][n] = all[i].by.empty(begin, end)
		}
	}
	for n := range workers {
		work.Go(func() {
			addUp(ctx, cancel, blocks, all, func(i int) *sum { return &out[i][n] }, begin, end, full)
		})
	}
	var next records
	results := next.results(facts)
	err := db.Do(ctx, ch.Query{Body: sql, Settings: quiet, Result: results, OnResult: func(ctx context.Context, _ proto.Block) error {
		if len(next.bytes) == 0 {
			return nil
		}
		select {
		case blocks <- next:
		case <-ctx.Done():
			return ctx.Err()
		}
		next = records{} // the goroutine has these columns now, and the next block gets new ones
		return nil
	}})
	if err != nil {
		cancel(err)
	}
	close(blocks)
	work.Wait()
	if err = context.Cause(ctx); err != nil {
		return nil, fmt.Errorf("flo cannot count the flow records: %w", err)
	}
	return out, nil
}

// addUp is the work of one goroutine. mine gives its sum for a rule. After a stop it goes on to take the blocks, and does nothing with them.
func addUp(ctx context.Context, stop context.CancelCauseFunc, blocks <-chan records, all []reader, mine func(int) *sum, begin, end int64, full func(sum) error) {
	give := func(i int) {
		if full != nil && ctx.Err() == nil {
			if err := full(*mine(i)); err != nil {
				stop(err)
			}
			*mine(i) = all[i].by.empty(begin, end)
		}
	}
	for r := range blocks {
		for i := range all {
			if ctx.Err() != nil || all[i].by.none {
				continue
			}
			if all[i].take(&r, *mine(i)); (*mine(i)).Len() >= fullRows {
				give(i)
			}
		}
	}
	for i := range all {
		give(i)
	}
}

// fullRows is how many rows one goroutine keeps before it gives them away.
const fullRows = 250_000
