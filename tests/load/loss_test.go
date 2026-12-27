//go:build load

package load

import (
	"context"
	"fmt"
	"testing"

	"github.com/ClickHouse/ch-go"
	"github.com/ClickHouse/ch-go/chpool"
	"github.com/ClickHouse/ch-go/proto"
)

// loss compares what the routers sent with what is stored, and with what flod says is missing.
type loss struct {
	packets, sent, stored uint64
	lost                  uint64 // records: sent and not stored
	said                  uint64 // records that flod calls lost, without a template, broken or not stored
	tables                uint64 // of said: rows of the tables that a router sends beside its flows
	kernel                uint64 // packets that the kernel dropped, by the word of flod
	silent                []string
}

// losses goes through the routers one by one: a loss at one of them and a mistake at another must not cancel out.
func losses(t *testing.T, r *traffic) *loss {
	t.Helper()
	l := new(loss)
	stored := numbers(t, r.flows, "SELECT [toUInt64(router), count()] AS n FROM flow GROUP BY router")
	said := numbers(t, r.flows, `SELECT [toUInt64(router), sum(packets), sum(lost_packets), sum(lost_records), sum(no_template) + sum(broken) + sum(not_stored), sum(copies)] AS n
		FROM router_1m FINAL GROUP BY router`)
	format := numbers(t, r.flows, "SELECT [toUInt64(router), max(JSONExtractString(state, 'format') = 'ipfix')] AS n FROM router_state GROUP BY router")
	packets, records := map[string]uint64{}, map[string]uint64{}
	for _, s := range r.truth.Sent {
		packets[s.Router] += s.Packets
		records[s.Router] += s.Amount.Flows
	}
	minutes := uint64(r.truth.To.Sub(r.truth.From).Minutes()) + 2
	for _, x := range r.settings.Routers {
		id, sent := uint64(x.ID), records[x.Name]
		have, word := one(stored, id, 2), one(said, id, 6)
		lost := sent - min(sent, have[1])
		// Each minute a router sends the names of its interfaces and its sampling, all in one packet. IPFIX counts these rows too, and
		// nobody can tell from the count alone what was in a packet that is lost.
		rows := uint64(1)
		for _, f := range r.settings.Interfaces {
			if f.Router == x.ID {
				rows++
			}
		}
		more := word[3] + word[4] - min(word[3]+word[4], lost)
		l.packets, l.sent, l.stored = l.packets+packets[x.Name], l.sent+sent, l.stored+have[1]
		l.lost, l.said = l.lost+lost, l.said+word[3]+word[4]
		switch {
		case have[1] > sent || word[5] > 0:
			l.silent = append(l.silent, fmt.Sprintf("%s sent %d records, and %d are stored: %d packets came twice, says flod", x.Name, sent, have[1], word[5]))
		case one(format, id, 2)[1] == 1 && more > 0 && more%rows == 0 && more/rows <= minutes:
			l.tables += more
		case one(format, id, 2)[1] == 1 && lost != word[3]+word[4]:
			l.silent = append(l.silent, fmt.Sprintf("%s lost %d records, and flod says %d", x.Name, lost, word[3]+word[4]))
		// NetFlow v9 counts packets, so flod can only estimate the records in those that it never saw.
		case one(format, id, 2)[1] == 0 && packets[x.Name] != word[1]+word[2]:
			l.silent = append(l.silent, fmt.Sprintf("%s sent %d packets, and flod says that it read %d and missed %d", x.Name, packets[x.Name], word[1], word[2]))
		case lost > 0 && word[3]+word[4] == 0:
			l.silent = append(l.silent, fmt.Sprintf("%s lost %d records, and flod says nothing", x.Name, lost))
		}
	}
	for _, n := range numbers(t, r.flows, "SELECT [sum(kernel_drops)] AS n FROM collector_1m FINAL") {
		l.kernel = n[0]
	}
	return l
}

// one finds the row that begins with an ID. Without it, all of its numbers are 0.
func one(rows [][]uint64, id uint64, columns int) []uint64 {
	for _, r := range rows {
		if r[0] == id {
			return r
		}
	}
	return make([]uint64, columns)
}

// numbers asks for rows of whole numbers. The question gives each row as one list with the name n.
func numbers(t *testing.T, p *chpool.Pool, sql string) (out [][]uint64) {
	t.Helper()
	n := proto.NewArrUInt64()
	err := p.Do(t.Context(), ch.Query{Body: sql, Result: proto.Results{{Name: "n", Data: n}}, OnResult: func(context.Context, proto.Block) error {
		for i := range n.Rows() {
			out = append(out, n.Row(i))
		}
		return nil
	}})
	if err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return out
}

// space is what each table takes on disk.
func space(t *testing.T, p *chpool.Pool) map[string][2]uint64 {
	t.Helper()
	out := map[string][2]uint64{}
	var name proto.ColStr
	var bytes, rows proto.ColUInt64
	err := p.Do(t.Context(), ch.Query{Body: "SELECT table AS name, sum(bytes_on_disk) AS bytes, sum(rows) AS rows FROM system.parts WHERE active AND database = currentDatabase() GROUP BY table",
		Result: proto.Results{{Name: "name", Data: &name}, {Name: "bytes", Data: &bytes}, {Name: "rows", Data: &rows}}, OnResult: func(context.Context, proto.Block) error {
			for i := range name.Rows() {
				out[name.Row(i)] = [2]uint64{bytes.Row(i), rows.Row(i)}
			}
			return nil
		}})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// columns gives the name and the type of each column that a table stores.
func columns(t *testing.T, p *chpool.Pool, table string) (out [][2]string) {
	t.Helper()
	var name, kind proto.ColStr
	err := p.Do(t.Context(), ch.Query{Body: "SELECT name, type AS kind FROM system.columns WHERE database = currentDatabase() AND table = '" + table + "' AND default_kind != 'ALIAS' ORDER BY position",
		Result: proto.Results{{Name: "name", Data: &name}, {Name: "kind", Data: &kind}}, OnResult: func(context.Context, proto.Block) error {
			for i := range name.Rows() {
				out = append(out, [2]string{name.Row(i), kind.Row(i)})
			}
			return nil
		}})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// disk says how much room the disk of ClickHouse has.
func disk(t *testing.T, p *chpool.Pool) uint64 {
	t.Helper()
	return numbers(t, p, "SELECT [sum(free_space)] AS n FROM system.disks")[0][0]
}
