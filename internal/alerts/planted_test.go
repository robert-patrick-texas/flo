package alerts

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/ClickHouse/ch-go"
	"github.com/ClickHouse/ch-go/chpool"
	"github.com/ClickHouse/ch-go/proto"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

func textOf(t *testing.T, p *chpool.Pool, sql string) (out string) {
	t.Helper()
	var n proto.ColStr
	must(t, p.Do(t.Context(), ch.Query{Body: sql, Result: proto.Results{{Name: "n", Data: &n}}, OnResult: func(context.Context, proto.Block) error {
		for i := range n.Rows() {
			out += n.Row(i)
		}
		return nil
	}}))
	return out
}

func minutes(n int) time.Time { return noon.Add(time.Duration(n) * time.Minute) }

// planted is a cause that lasts from minute 10 to minute 30 after noon, but for contact and scans: they last a minute or two.
type planted struct {
	name    string
	kind    string
	content func(*bench) apitypes.RuleContent
	plant   func(*bench) // what happens in the hour from noon
	step    time.Duration
	opens   [2]int // the minutes between which it opens
	closes  [2]int
	title   string
	why     []string // each stands in it
	about   string   // the field and value that the link to the chart selects
}

const (
	user   = "198.18.0.10"
	server = "198.18.100.5"
	threat = "203.0.113.200"
)

var last = minutes(100)

var causes = []planted{
	{name: "traffic over a limit", kind: "traffic", content: func(*bench) apitypes.RuleContent {
		return apitypes.RuleContent{Over: 100e6, ForMinutes: 5, Focus: apitypes.Focus{Selection: site("101")}}
	}, plant: func(b *bench) {
		b.put(b.healthy(noon, last), b.talk(user, server, 20e6, noon, last), b.talk(user, server, 300e6, minutes(10), minutes(30)))
	}, opens: [2]int{15, 15}, closes: [2]int{35, 35}, title: "Example traffic: 320 Mbps", why: []string{"over the limit of 100 Mbps for ", "Backup is the largest part, with 100%."}},
	{name: "traffic under a limit", kind: "traffic", content: func(*bench) apitypes.RuleContent {
		return apitypes.RuleContent{Under: 10e6, ForMinutes: 5, Focus: apitypes.Focus{Search: "site:S01", Direction: "out"}}
	}, plant: func(b *bench) {
		b.put(b.healthy(noon.Add(-time.Hour), last), b.talk(user, server, 20e6, noon.Add(-time.Hour), minutes(10)), b.talk(user, server, 1e6, minutes(10), minutes(30)), b.talk(user, server, 20e6, minutes(30), last))
	}, opens: [2]int{15, 15}, closes: [2]int{35, 35}, title: "Example traffic: 1.00 Mbps", why: []string{"under the limit of 10 Mbps"}, about: "site 101"},
	{name: "traffic that is not usual", kind: "unusual", content: func(*bench) apitypes.RuleContent {
		return apitypes.RuleContent{Times: 3, Minimum: 1e6, ForMinutes: 5, Focus: apitypes.Focus{Selection: site("101")}}
	}, plant: func(b *bench) {
		for w := 1; w <= 3; w++ {
			from := noon.AddDate(0, 0, -7*w).Add(-time.Hour)
			b.put(b.healthy(from, from.Add(4*time.Hour)), b.talk(user, server, 20e6, from, from.Add(4*time.Hour)))
		}
		b.put(b.healthy(noon.Add(-time.Hour), last), b.talk(user, server, 25e6, noon.Add(-time.Hour), last), b.talk(user, server, 75e6, minutes(10), minutes(30)))
	}, opens: [2]int{15, 15}, closes: [2]int{35, 35}, title: "Example unusual: 100 Mbps", why: []string{"At this hour and weekday 20.0 Mbps is usual."}},
	{name: "a full circuit", kind: "circuit", content: func(*bench) apitypes.RuleContent {
		return apitypes.RuleContent{Percent: 90, ForMinutes: 5, Circuits: []int64{circuit01}}
	}, plant: func(b *bench) {
		b.put(b.healthy(noon, last), b.talk(server, user, 200e6, noon, last), b.talk(server, user, 763e6, minutes(10), minutes(30)))
	}, opens: [2]int{15, 15}, closes: [2]int{35, 35}, about: "circuit 801", title: "S01 main is 96% full, inbound", why: []string{"963 Mbps of 1 Gbps for ", "Backup is the largest part"}},
	{name: "a silent router", kind: "router", content: func(*bench) apitypes.RuleContent {
		return apitypes.RuleContent{SilentMinutes: 10}
	}, plant: func(b *bench) {
		b.put(b.healthy(noon, last, func(m *model.RouterMinute) {
			if m.Router == r01 && m.Time >= minutes(10).Unix() && m.Time < minutes(30).Unix() {
				m.Reporting, m.Records = false, 0
			}
		}))
	}, opens: [2]int{20, 20}, closes: [2]int{31, 31}, title: "s01-wan-r01 is silent", why: []string{"It has sent nothing since 12:10, for 20 minutes."}},
	{name: "a router that loses records", kind: "router", content: func(*bench) apitypes.RuleContent {
		return apitypes.RuleContent{Percent: 5, ForMinutes: 5}
	}, plant: func(b *bench) {
		b.put(b.healthy(noon, last, func(m *model.RouterMinute) {
			if m.Router == r02 && m.Time >= minutes(10).Unix() && m.Time < minutes(30).Unix() {
				m.LostRecords = 25
			}
		}))
	}, opens: [2]int{11, 13}, closes: [2]int{31, 35}, title: "s02-wan-r01 loses records", why: []string{"of its records did not arrive"}},
	{name: "contact with a threat range", kind: "contact", content: func(b *bench) apitypes.RuleContent { return apitypes.RuleContent{Ranges: []int64{b.threat()}} }, plant: func(b *bench) {
		b.put(b.healthy(noon, last), b.talk(user, server, 20e6, noon, last), b.talk(user, threat, 1e6, minutes(10), minutes(12)))
	}, opens: [2]int{11, 11}, closes: [2]int{72, 73}, title: "Contact with the threat range 203.0.113.200/32", why: []string{"15.0 MB went to it", "because: ticket-1234.", "s01-ws-010.example.com (198.18.0.10)", "it was not blocked"}},
	{name: "a host with many contacts", kind: "fan-out", content: func(*bench) apitypes.RuleContent { return apitypes.RuleContent{Contacts: 100} }, plant: func(b *bench) {
		b.put(b.healthy(noon.Add(-time.Hour), last), b.scan(user, "198.18.1.", 150, minutes(10)), b.scan("198.18.0.11", "198.18.1.", 50, minutes(10)))
	}, step: 5 * time.Minute, opens: [2]int{15, 15}, closes: [2]int{75, 75}, title: "s01-ws-010.example.com (198.18.0.10) contacts 150 hosts in an hour", why: []string{"The limit is 100."}},
	{name: "a server that looks at every site", kind: "fan-out", content: func(*bench) apitypes.RuleContent { return apitypes.RuleContent{Contacts: 100} }, plant: func(b *bench) {
		b.put(b.healthy(noon.Add(-time.Hour), last), b.scan(server, "198.18.1.", 60, minutes(10)), b.scan(server, "198.18.0.", 60, minutes(10)))
	}, step: 5 * time.Minute, opens: [2]int{15, 15}, closes: [2]int{75, 75}, title: server + " contacts 120 hosts in an hour"},
}

func site(id string) []apitypes.Term { return []apitypes.Term{{Field: "site", Values: []string{id}}} }

// scan makes a host begin one conversation with each of n others, in one minute.
func (b *bench) scan(from, net string, n int, at time.Time) (out []model.Flow) {
	for i := range n {
		out = append(out, b.talk(from, fmt.Sprint(net, i+20), 1000, at, at.Add(time.Minute))...)
	}
	return out
}

// TestEachKindOfRule is PT-13: one alert for each cause, none without one, and it closes when the cause ends.
func TestEachKindOfRule(t *testing.T) {
	for _, c := range causes {
		t.Run(c.name, func(t *testing.T) {
			b := newBench(t)
			id := b.rule(c.kind, c.content(b))
			c.plant(b)
			step := max(c.step, time.Minute)
			opened, closed := b.watch(minutes(5), minutes(90), step)
			if len(opened) != 1 || len(closed) != 1 {
				t.Fatalf("it opened at %v and closed at %v. The rule says: %q", opened, closed, b.problem(id))
			}
			if at := opened[0]; at.Before(minutes(c.opens[0])) || at.After(minutes(c.opens[1])) {
				t.Errorf("it opened at %s, and the cause began at 12:10", at.Format("15:04"))
			}
			if at := closed[0]; at.Before(minutes(c.closes[0])) || at.After(minutes(c.closes[1])) {
				t.Errorf("it closed at %s, and the cause ended at 12:30, or 12:12", at.Format("15:04"))
			}
			a := b.list(operator, "all")
			if len(a) != 1 {
				t.Fatalf("there are %d alerts", len(a))
			}
			if a[0].Title != c.title {
				t.Errorf("title %q, want %q", a[0].Title, c.title)
			}
			for _, part := range c.why {
				if !strings.Contains(a[0].Why, part) {
					t.Errorf("why does not say %q: %q", part, a[0].Why)
				}
			}
			if a[0].State != "closed" || a[0].Page == "" || a[0].Focus.Time.From.IsZero() || a[0].Focus.Time.To.IsZero() || !a[0].Focus.Time.From.Before(minutes(10)) {
				t.Errorf("the link to the chart: %q %+v", a[0].Page, a[0].Focus)
			}
			if sel := a[0].Focus.Selection; c.about != "" && (len(sel) != 1 || sel[0].Field+" "+sel[0].Values[0] != c.about || a[0].Focus.Search != "") {
				t.Errorf("the link selects %+v, want %s", a[0].Focus, c.about)
			}
			if p := b.problem(id); p != "" {
				t.Errorf("the rule has a problem: %s", p)
			}
		})
	}
}

// TestAQuietDay: every kind of rule looks at a day of usual traffic, with nights and a small loss, and says nothing.
func TestAQuietDay(t *testing.T) {
	b := newBench(t)
	from := noon.Add(-12 * time.Hour)
	day := func(from time.Time) {
		var flows [][]model.Flow
		for h := range 25 {
			at := from.Add(time.Duration(h) * time.Hour)
			rate := 20e6 + 15e6*float64(min(h, 24-h))
			flows = append(flows, b.talk(user, server, rate, at, at.Add(time.Hour)), b.talk(server, user, 2*rate, at, at.Add(time.Hour)), b.scan(user, "198.18.1.", 20, at))
		}
		b.put(b.healthy(from, from.Add(25*time.Hour), func(m *model.RouterMinute) {
			if m.Router == r02 && m.Time%3600 == 0 {
				m.LostRecords = 3
			}
		}), flows...)
	}
	for w := range 3 {
		day(from.AddDate(0, 0, -7*w))
	}
	b.threat()
	for kind, c := range map[string]apitypes.RuleContent{
		"traffic": {Over: 800e6, Under: 5e6, ForMinutes: 5}, "unusual": {Times: 2, ForMinutes: 5}, "circuit": {Percent: 80, ForMinutes: 5},
		"router": {SilentMinutes: 10, Percent: 5}, "contact": {}, "fan-out": {Contacts: 100},
	} {
		b.rule(kind, c)
	}
	for at := from.Add(time.Hour); !at.After(from.Add(24 * time.Hour)); at = at.Add(20 * time.Minute) {
		if r := b.check(at); r.Opened != 0 || r.Problems != 0 || r.Rules != 6 {
			t.Fatalf("%s: %+v: %+v", at.Format("15:04"), r, b.list(operator, "all"))
		}
	}
}
