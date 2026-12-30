package query

import (
	"bytes"
	"errors"
	"fmt"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/ClickHouse/ch-go"
	"github.com/ClickHouse/ch-go/proto"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/chdb"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// TestTheFirstHourOfTheRecords: S01 sends 1000 bytes a second in records of 30 minutes. The day before is gone, by its age or
// because the disk was full, and with it the records that began before midnight. So flo never reads the first hour from the records.
func TestTheFirstHourOfTheRecords(t *testing.T) {
	for _, full := range []bool{false, true} {
		t.Run(fmt.Sprint("a full disk ", full), func(t *testing.T) {
			p, s := database(t), settings()
			midnight := at(0, 0).AddDate(0, 0, -2)
			var list []talk
			for m := midnight.Add(-30*time.Hour - 15*time.Minute); m.Before(midnight.Add(6 * time.Hour)); m = m.Add(30 * time.Minute) {
				x := between(s, "198.18.1.10", "198.18.200.5", m, 1_800_000)
				x.to = m.Add(30 * time.Minute).UnixMilli()
				list = append(list, x)
			}
			store(t, p, counted(list))
			healthy(t, p, midnight.Add(-30*time.Hour), midnight.Add(6*time.Hour), nil)
			for _, days := range []int{1, 2} {
				if err := chdb.Exec(t.Context(), p, "ALTER TABLE flow DROP PARTITION "+midnight.AddDate(0, 0, -days).Format("20060102")); err != nil {
					t.Fatal(err)
				}
			}
			if full { // a late record fills a part of the day again
				if err := chdb.Exec(t.Context(), p, "INSERT INTO removed_part VALUES ('flow', "+midnight.AddDate(0, 0, -1).Format("20060102")+", '"+midnight.Format(time.DateTime)+"', now(), 'limit')"); err != nil {
					t.Fatal(err)
				}
				late := between(s, "198.18.1.10", "198.18.200.5", midnight.Add(-20*time.Hour), 5)
				load(t, p, "flow", flowColumns, []string{flowRow(&late.flows()[0])})
			}
			q := querier(p, s)
			for _, c := range []struct {
				from, to time.Time
				want     uint64
			}{{midnight, midnight.Add(5 * time.Minute), 0}, {midnight, midnight.Add(2 * time.Hour), 3_600_000}, {midnight.Add(-2 * time.Hour), midnight.Add(3 * time.Hour), 7_200_000}} {
				a := ask(t, q, model.Query{View: "counted", Kind: "total", Selection: []model.Term{is("site", "101"), is("port", "443")}, Time: model.TimeRange{From: c.from, To: c.to}})
				if number(a.Total.Out) != c.want || !hasNote(a, "is kept only since December 24, 01:00. It begins there.") {
					t.Errorf("%v to %v: %d bytes, want %d. %+v", c.from, c.to, number(a.Total.Out), c.want, a.Info.Coverage)
				}
			}
		})
	}
}

// TestComparedToTheMicrosecond: a period with a part of a millisecond has the length of the one before it.
func TestComparedToTheMicrosecond(t *testing.T) {
	p, s := database(t), settings()
	steady(t, p, s, at(8, 0), at(15, 0), time.Minute)
	from := at(9, 10).Add(30 * time.Second)
	for _, more := range []time.Duration{0, 500 * time.Microsecond} {
		a := ask(t, querier(p, s), model.Query{View: "counted", Kind: "total", Time: model.TimeRange{From: from, To: from.Add(50*time.Minute + more)}, Compare: apitypes.Compare{With: "previous"}})
		if number(a.Total.Out) != 50_000 || number(a.Total.BeforeOut) != 50_000 || len(a.Info.Coverage.Notes) != 0 {
			t.Errorf("%v more: %d and %d bytes, %q", more, number(a.Total.Out), number(a.Total.BeforeOut), a.Info.Coverage.Notes)
		}
	}
}

// TestSteps: a step that the contract does not allow is refused in words.
func TestSteps(t *testing.T) {
	for _, step := range []int64{-60, -1, 86401, 1 << 60} {
		if _, err := offline().Query(t.Context(), operator, model.Query{View: "counted", Kind: "series", Step: step, Time: lastHours(3)}); problem(err).Code != "invalid" {
			t.Errorf("a step of %d gives %v", step, err)
		}
	}
}

// TestWhatTheDatabaseSays: an error that passes by itself says so, and none that a person can cause shows as SQL.
func TestWhatTheDatabaseSays(t *testing.T) {
	for code, want := range map[proto.Error]string{proto.ErrQueryWasCancelled: "database_away", proto.ErrTooManySimultaneousQueries: "database_away", proto.ErrAborted: "database_away", proto.ErrTooBigAst: "not_possible", proto.ErrTooDeepAst: "not_possible"} {
		if err := problemOf(t.Context(), fmt.Errorf("handle packet: %w", &ch.Exception{Code: code})); problem(err).Code != want {
			t.Errorf("%v gives %v", code, err)
		}
	}
	fault := &ch.Exception{Code: proto.ErrUnknownIdentifier}
	if err := problemOf(t.Context(), fault); !errors.Is(err, fault) {
		t.Errorf("a fault in the SQL gives %v", err)
	}
}

// TestIPv6Alone: a prefix of IPv6 holds no IPv4 traffic, although the table has that as ::ffff:a.b.c.d.
func TestIPv6Alone(t *testing.T) {
	p, s := database(t), settings()
	store(t, p, counted([]talk{between(s, "198.18.1.10", "203.0.113.200", at(12, 30), 1000), between(s, "198.18.1.10", "2001:db8:42::1", at(12, 40), 7)}))
	healthy(t, p, at(8, 0), at(15, 0), nil)
	q := querier(p, s)
	for text, want := range map[string]uint64{"::/0": 7, "::/64": 0, "2000::/3": 7, "2001:db8:42::/48": 7, "-::/0": 1000, "0.0.0.0/0": 1007, "203.0.113.0/24": 1000, "198.18.1.10/32": 1007} {
		a := ask(t, q, model.Query{View: "counted", Kind: "total", Search: text, Time: lastHours(6)})
		if got := number(a.Total.In) + number(a.Total.Out); got != want {
			t.Errorf("%s: %d bytes, want %d", text, got, want)
		}
	}
}

// TestManyPrefixes asks with as many prefixes as a term may have, of every length.
func TestManyPrefixes(t *testing.T) {
	p, s := database(t), settings()
	store(t, p, counted(talks(s, 100, 2*time.Hour, 61)))
	healthy(t, p, at(8, 0), at(15, 0), nil)
	list := []string{"198.18.1.0/25"}
	for i := range 499 {
		a := netip.AddrFrom4([4]byte{100, 64, byte(i / 250), byte(i)})
		if i%2 == 0 {
			a = netip.AddrFrom16([16]byte{0x20, 1, 0xd, 0xb8, byte(i)})
		}
		list = append(list, netip.PrefixFrom(a, 8+i%(a.BitLen()-7)).Masked().String())
	}
	q := querier(p, s)
	for _, end := range []string{"", "near.", "src."} {
		total := func(values ...string) [2]uint64 {
			return both(ask(t, q, model.Query{View: "counted", Kind: "total", Selection: []model.Term{is(end+"address", values...)}, Time: lastHours(6)}).Total)
		}
		if many, one := total(list...), total(list[0]); many != one || one == [2]uint64{} {
			t.Errorf("%saddress: %v with 500 prefixes, %v with one", end, many, one)
		}
	}
	if _, err := q.Flows(t.Context(), operator, model.FlowQuery{View: "counted", Selection: []model.Term{is("address", list...)}, Time: lastHours(6)}); err != nil {
		t.Error(err)
	}
	if _, err := q.Conversations(t.Context(), operator, model.ConversationQuery{Selection: []model.Term{isNot("address", list...)}, Time: lastHours(6)}); err != nil {
		t.Error(err)
	}
}

// TestWhatNoRowHas: a ranking of enterprise hosts has no row for traffic whose near end is outside. The file says how much.
func TestWhatNoRowHas(t *testing.T) {
	p, s := database(t), settings()
	store(t, p, counted([]talk{between(s, "203.0.113.200", "198.18.1.10", at(12, 30), 700), between(s, "198.18.1.10", "203.0.113.200", at(12, 30), 50)}))
	healthy(t, p, at(8, 0), at(15, 0), nil)
	in := model.Query{View: "counted", Kind: "ranking", GroupBy: []string{"near.host"}, Time: lastHours(6)}
	for site, note := range map[string]string{"1": "In no row of this file: 50 in and 700 out (bytes).", "101": ""} {
		in.Selection = []model.Term{is("near.site", site)}
		var file bytes.Buffer
		if _, _, err := querier(p, s).Export(t.Context(), operator, apitypes.ExportRequest{Format: "csv", Query: in}, &file); err != nil {
			t.Fatal(err)
		}
		if got := file.String(); !strings.Contains(got, note) || note == "" && strings.Contains(got, "In no row") {
			t.Errorf("near.site %s: %s", site, got)
		}
	}
}
