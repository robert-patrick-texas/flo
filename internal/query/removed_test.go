package query

import (
	"fmt"
	"testing"
	"time"

	"github.com/ClickHouse/ch-go/chpool"

	"github.com/robert-patrick-texas/flo/internal/chdb"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/testdb"
)

// removal takes the parts of some tables that end by a moment. They stand in removed_part, but for those that were too old anyway.
func removal(t *testing.T, p *chpool.Pool, until time.Time, written bool, tables ...*table) {
	t.Helper()
	for _, x := range tables {
		partition, format, step := "toYYYYMMDD(time)", "20060102", func(at time.Time) time.Time { return at.AddDate(0, 0, 1) }
		if x.month {
			partition, format, step = "toYYYYMM(time)", "200601", func(at time.Time) time.Time { return at.AddDate(0, 1, 0) }
		}
		for at := time.UnixMilli(x.partition(utc(11, 1, 0).UnixMilli())).UTC(); at.Before(until); at = step(at) {
			testdb.Must(t, chdb.Exec(t.Context(), p, "ALTER TABLE "+x.name+" DROP PARTITION "+at.Format(format)))
		}
		if written {
			testdb.Must(t, chdb.Exec(t.Context(), p, fmt.Sprintf("INSERT INTO removed_part SELECT '%s', toUInt32(%s), '%s', now(), 'limit' FROM (SELECT toDateTime('%s', 'UTC') AS time)",
				x.name, partition, until.Format(time.DateTime), until.Add(-time.Second).Format(time.DateTime))))
		}
	}
}

func utc(month time.Month, day, hour int) time.Time {
	return time.Date(2026, month, day, hour, 0, 0, 0, time.UTC)
}

// theFamilies have a question each, and the bytes that S01 sends in an hour of it.
var theFamilies = map[string]struct {
	family family
	in     model.Query
	each   uint64
}{
	"site_pair":  {sitePairs, model.Query{View: "counted", Selection: []model.Term{is("site", "101")}}, 2000},
	"range_pair": {rangePairs, model.Query{View: "counted", Selection: []model.Term{is("site", "101"), is("near.organization", itoa(field))}}, 2000},
	"outside":    {outside, model.Query{View: "counted", Selection: []model.Term{is("site", "101"), is("scope", "internet")}}, 1000},
	"interface":  {lines, model.Query{View: "interface", Selection: []model.Term{is("interface", "3012")}}, 2000},
	"host_5m":    {hosts5m, model.Query{View: "counted", Selection: []model.Term{is("near.host", "198.18.1.10")}}, 2000},
}

// shortened is a flow database from which a limit took all records but those of today, and the summaries up to two moments. Then some flows of
// November 26 came late, and the next clean-up has not come yet.
type shortened struct {
	*Querier
	hours, minutes   time.Time
	begin, end, late time.Time
}

func shorten(t *testing.T, hours, minutes time.Time) *shortened {
	x := &shortened{hours: hours, minutes: minutes, begin: utc(11, 24, 0), end: utc(12, 8, 15), late: utc(11, 26, 20)}
	p, s := database(t), settings()
	send := func(at time.Time, bytes uint64) (list []talk) {
		for _, to := range []string{"198.18.2.10", "203.0.113.200"} {
			one := between(s, "198.18.1.10", to, at, bytes)
			one.to = one.from + 1000
			list = append(list, one)
		}
		return list
	}
	var list []talk
	for at := x.begin; at.Before(x.end); at = at.Add(time.Hour) {
		list = append(list, send(at, 1000)...)
	}
	store(t, p, counted(list))
	healthy(t, p, x.begin.Add(-24*time.Hour), x.end.Add(2*time.Minute), nil)
	removal(t, p, utc(12, 8, 0), true, flow)
	for _, f := range theFamilies {
		for _, table := range f.family[:len(f.family)-1] {
			removal(t, p, map[bool]time.Time{true: hours, false: minutes}[table.month], true, table)
		}
	}
	store(t, p, counted(send(x.late, 7)))
	x.Querier = querier(p, s, func(o *Options) { o.Clock.(*model.TestClock).Set(x.end.Add(2*time.Minute + 20*time.Second)) })
	return x
}

// TestShortenedSummaries: S01 sends 1000 bytes at the start of each hour, to S02 and to a host outside. The summaries by the hour are shorter, those by
// minutes are, or both. Whatever a page asks, its amount is that of the time which it says it has: so a time that is gone is never 0, and no month is
// there by half.
func TestShortenedSummaries(t *testing.T) {
	for name, c := range map[string]struct{ hours, minutes time.Time }{
		"the hours are shorter":   {utc(12, 1, 0), utc(11, 27, 0)},
		"the minutes are shorter": {utc(11, 1, 0), utc(12, 4, 0)},
		"both":                    {utc(12, 1, 0), utc(12, 4, 0)},
	} {
		t.Run(name, func(t *testing.T) {
			x := shorten(t, c.hours, c.minutes)
			for family := range theFamilies {
				for _, when := range [][2]time.Time{
					{utc(11, 25, 0), utc(11, 26, 0)}, {utc(11, 25, 0), utc(11, 30, 0)}, {utc(11, 26, 0), utc(11, 28, 0)}, {utc(11, 28, 0), utc(11, 29, 0)}, {utc(11, 26, 0), utc(12, 5, 0)},
					{utc(11, 30, 12), utc(12, 1, 12)}, {utc(12, 2, 0), utc(12, 3, 0)}, {utc(12, 3, 0), utc(12, 5, 0)}, {x.begin, x.end}, {utc(12, 7, 0), x.end},
				} {
					x.check(t, family, when[0], when[1])
				}
			}
		})
	}
}

// check asks for one total.
func (x *shortened) check(t *testing.T, family string, from, to time.Time) {
	t.Helper()
	f := theFamilies[family]
	first := x.hours // that the page can go back to
	if len(f.family) == 2 || x.minutes.Before(first) {
		first = x.minutes
	}
	in := f.in
	in.Kind, in.Direction, in.Time = "total", "out", model.TimeRange{From: from, To: to}
	if family == "interface" {
		in.Direction = "in"
	}
	a := ask(t, x.Querier, in)
	got := a.Total.Out
	if family == "interface" {
		got = a.Total.In
	}
	what := fmt.Sprintf("%s, %s to %s", family, from.Format("01-02 15h"), to.Format("01-02 15h"))
	switch {
	case got == nil:
		if a.Info.Coverage.Status != "none" || !hasNote(a, "is kept only since") || from.After(x.hours) && !from.Before(first) {
			t.Errorf("%s: nothing, and it says %+v", what, a.Info.Coverage)
		}
	case !to.After(first):
		t.Errorf("%s is gone, and it says %g bytes", what, *got)
	default:
		want := uint64(a.Info.To.Sub(a.Info.From).Hours()) * f.each
		if !x.late.Before(first) && !x.late.Before(a.Info.From) && x.late.Before(a.Info.To) { // the hours have it
			want += f.each * 7 / 1000
		}
		if *got != float64(want) || from.Before(first) && a.Info.From.Before(first) {
			t.Errorf("%s: %g bytes from %v to %v, want %d", what, *got, a.Info.From, a.Info.To, want)
		}
		if from.Before(a.Info.From) && !hasNote(a, "is kept only since") {
			t.Errorf("%s begins at %v and does not say why: %+v", what, a.Info.From, a.Info.Coverage)
		}
	}
}

// TestTrafficThatEndedBeforeARemoval: S01 sent to the Internet until November, and the hours of that went early. The minutes are too old. Nothing is left
// of it in any table: November is not known, and December had none.
func TestTrafficThatEndedBeforeARemoval(t *testing.T) {
	p, s := database(t), settings()
	from, december := utc(11, 1, 0), utc(12, 1, 0)
	var list []talk
	for at := from; at.Before(december); at = at.Add(6 * time.Hour) {
		list = append(list, between(s, "198.18.1.10", "203.0.113.200", at, 1000))
	}
	store(t, p, counted(list))
	steady(t, p, s, from, now.Add(-2*time.Minute).Truncate(time.Minute), time.Hour)
	removal(t, p, december, true, outside[0])
	removal(t, p, december, false, outside[1], flow)
	q := querier(p, s)
	for days, known := range map[int]bool{2: false, 10: false, 32: true} {
		at := from.AddDate(0, 0, days)
		a := ask(t, q, model.Query{View: "counted", Kind: "total", Direction: "out", Selection: []model.Term{is("site", "101"), is("scope", "internet")}, Time: model.TimeRange{From: at, To: at.AddDate(0, 0, 2)}})
		if (a.Total.Out != nil) != known || known && *a.Total.Out != 0 || (a.Info.Coverage.Status == "none") == known {
			t.Errorf("%v: %v, %+v", at, a.Total.Out, a.Info.Coverage)
		}
	}
}

// TestARemovalByAClockThatWasAhead: a part of next year stands in the list. It hides nothing of this year.
func TestARemovalByAClockThatWasAhead(t *testing.T) {
	p, s := database(t), settings()
	steady(t, p, s, at(8, 0), at(15, 0), time.Hour)
	removal(t, p, at(0, 0), true, flow)
	testdb.Must(t, chdb.Exec(t.Context(), p, "INSERT INTO removed_part VALUES ('flow', 20271226, '2027-12-27', now(), 'limit'), ('site_pair_1m', 20271226, '2027-12-27', now(), 'limit')"))
	k, err := querier(p, s).horizon(t.Context())
	if err != nil || k.since["flow"] != at(1, 0).UnixMilli() || k.since["site_pair_1m"] > at(8, 0).UnixMilli() {
		t.Errorf("%v (%v)", k, err)
	}
}
