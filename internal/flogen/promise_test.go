package flogen

import (
	"math"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/truth"
)

// shares plays a scenario and gives the coverage that it promises, by router. -1: it stays 1.
func shares(t *testing.T, s *Scenario) map[string]float64 {
	t.Helper()
	r := &Run{Scenario: s}
	x := played(t, r)
	out, sums, times := map[string]float64{}, map[string]float64{}, map[string]float64{}
	for _, e := range x.Expect {
		if e.Router != "" {
			k := e.Router + " " + string(e.Kind)
			if out[k] = -1; e.Share != nil {
				sums[k], times[k] = sums[k]+*e.Share*e.To.Sub(e.From).Seconds(), times[k]+e.To.Sub(e.From).Seconds()
			}
			if times[k] > 0 {
				out[k] = sums[k] / times[k]
			}
		}
		if e.To.After(x.To) || !e.From.Before(e.To) {
			t.Errorf("%s: the promise goes from %s to %s, and the scenario ends at %s", e.Kind, e.From, e.To, x.To)
		}
	}
	return out
}

// TestTheShareOfASite takes in every fault of every router of the site, and minutes in which nobody sent anything.
func TestTheShareOfASite(t *testing.T) {
	const r01, r02 = "s01-wan-r01", "s01-wan-r02"
	silent := string(model.EventSilent)
	for name, c := range map[string]struct {
		faults []Fault
		want   map[string]float64
	}{
		"one of two":       {[]Fault{{Kind: "silent", Router: r01}}, map[string]float64{r01 + " " + silent: 0.5}},
		"both":             {[]Fault{{Kind: "silent", Router: r01}, {Kind: "silent", Router: r02}}, map[string]float64{r01 + " " + silent: 0, r02 + " " + silent: 0}},
		"some of the time": {[]Fault{{Kind: "silent", Router: r01}, {Kind: "silent", Router: r02, To: 180}}, map[string]float64{r01 + " " + silent: 0.2, r02 + " " + silent: 0}},
		"beside a restart": {[]Fault{{Kind: "restart", Router: r01, From: 280}, {Kind: "silent", Router: r02}}, map[string]float64{r01 + " " + string(model.EventRestart): 0.5, r02 + " " + silent: 0.5}},
		"sampled, silent":  {[]Fault{{Kind: "sampled", Router: r01, Value: 4}, {Kind: "silent", Router: r02}}, map[string]float64{r01 + " " + string(model.EventSampled): 0.125, r02 + " " + silent: 0.125}},
		"does not count":   {[]Fault{{Kind: "silent", Router: "dc1-inet-r01"}}, map[string]float64{"dc1-inet-r01 " + silent: -1}},
	} {
		s := load(t, "flow-in-time") // 5 minutes with 2 records
		s.Faults = c.faults
		got := shares(t, s)
		for k, v := range c.want {
			if x, ok := got[k]; !ok || math.Abs(x-v) > 1e-9 {
				t.Errorf("%s: the shares are %v, and must be %v", name, got, c.want)
				break
			}
		}
	}
	s := load(t, "case-restart")
	s.Faults[0].From = 700 // of 720
	shares(t, s)
}

// TestAFaultWithATime: what the packets give is what the truth promises, also when a router meters differently for a while.
func TestAFaultWithATime(t *testing.T) {
	for _, f := range []struct{ scenario, router, kind string }{{"case-lost", "s03-wan-r01", "egress-only"}, {"case-lost", "s03-wan-r01", "silent"}, {"case-lost", "s03-wan-r01", "drop"},
		{"case-lans", "s06-wan-r01", "silent"}, {"case-lans", "s06-wan-r01", "drop"}, {"case-lans", "s06-wan-r01", "line-too"}} {
		s := load(t, f.scenario)
		s.Faults = []Fault{{Kind: f.kind, Router: f.router, From: 90, To: 210, Every: 3}}
		_, x, c, _ := play(t, s)
		if got, want := c.got.Total, truth.MustShow(x); got != want || (want == x.Total) != (f.kind == "line-too") {
			t.Errorf("%s, %s: the packets give %+v, and the truth promises %+v of %+v", f.scenario, f.kind, got, want, x.Total)
		}
	}
}

// TestTheRateHolds counts the records in the packets by minute: the rate is there from the first full minute to the last, and
// so are the bytes. Conversations that the start or the end cuts bring only their part.
func TestTheRateHolds(t *testing.T) {
	s := load(t, "load-burst")
	s.Traffic.RecordsPerSecond, s.Traffic.Bursts[0].RecordsPerSecond = 1000, 2500
	r := &Run{Scenario: s}
	sent := map[int64]float64{}
	r.OnPacket = func(p Packet) error {
		sent[(p.Seconds-s.From.Unix())/60] += float64(p.Records) / 60
		return nil
	}
	x := played(t, r)
	for m := range int64(20) {
		want, least := 1000.0, 0.95
		if m >= 4 {
			want = 2500
		}
		if m == 0 || m == 4 { // what ended before, and waits for the inactive timeout, is not there
			least = 0.85
		}
		if sent[m] < least*want || sent[m] > 1.06*want {
			t.Errorf("minute %d has %.0f records a second, and must have %.0f", m, sent[m], want)
		}
	}
	bytes := func(m int) float64 { return float64(x.Minutes[m].Amount.Bytes) }
	usual := (bytes(1) + bytes(2) + bytes(3)) / 3
	if first, last := bytes(0), bytes(29); len(x.Minutes) != 30 || first < 0.7*usual || first > 1.4*usual || last < 0.5*usual || last > 1.6*usual {
		t.Errorf("%d minutes. The first has %.0f bytes, the last %.0f, and a usual one %.0f", len(x.Minutes), first, last, usual)
	}
}

// TestTheCut: the parts of a conversation have all its bytes, and no part has more than its time allows.
func TestTheCut(t *testing.T) {
	c := &Talk{Start: 1000, Length: 100_000, Up: volume{1_000_000, 1000}, Down: volume{5_000_000, 4000}}
	a, b := c.cut(0, 31_000), c.cut(31_000, 200_000)
	if a.Start != 1000 || a.Length != 30_000 || b.Start != 31_000 || b.Length != 70_000 || a.Up != (volume{300_000, 300}) || b.Down != (volume{3_500_000, 2800}) {
		t.Errorf("%+v and %+v", a, b)
	}
	if c.cut(0, 200_000) != c || c.cut(0, 1000) != nil || c.cut(101_000, 200_000) != nil {
		t.Error("a whole conversation stays, and one that is over is nothing")
	}
}

// TestEveryPairOfEnds takes each kind of end and each way together. What is not possible is refused in words, and the rest gives
// the same totals twice.
func TestEveryPairOfEnds(t *testing.T) {
	s := load(t, "flow-01")
	s.Network.Centers, s.Network.Gateways, s.Minutes = 3, 2, 3
	n := NewNetwork(s.Network)
	places := []string{"S01 users 1", "S02 users 1", "S05 servers 1", "S10 users 1", "S99 users 1", "S99 servers 1", "DC1 servers 1", "DC2 storage 1", "DC3 servers 1", "DC3 public 1", "CLOUD1 servers 1",
		"CLOUD2 servers 1", "internet 3", "provider 2", "partner 1", "threat 1", "watched 1", "unknown 1", "multicast 1", "S05 public 1", "DC1 nat 1"}
	words := [][]string{nil, {"line"}, {"published"}, {"second"}, {"over-lan"}, {"backup"}, {"inet2"}, {"across"}, {"published", "across"}, {"line", "second"}}
	refused := 0
	for _, from := range places {
		for _, to := range places {
			for _, via := range words {
				for _, reply := range [][]string{nil, via} {
					f := Spec{From: from, To: to, Via: via, ReplyVia: reply, Start: 5, Length: 3, Bytes: 6000, Packets: 10, ReplyBytes: 7000, ReplyPackets: 10}
					if to == "multicast 1" {
						f.ReplyBytes, f.ReplyPackets = 0, 0
					}
					if _, err := n.talks(&f, 0, 170_000); err != nil {
						refused++
						continue
					}
					s.Flows = append(s.Flows, f)
				}
			}
		}
	}
	_, want, c, _ := play(t, s)
	agree(t, want, c)
	t.Logf("%d flows are possible, and %d are refused", len(s.Flows), refused)
	if len(s.Flows) < 300 || refused < 300 {
		t.Error("that is not what the network has")
	}
}

// TestANetworkWithoutFieldSites has traffic too.
func TestANetworkWithoutFieldSites(t *testing.T) {
	s := load(t, "case-lost")
	s.Faults, s.Minutes = nil, 3
	s.Network.Sites, s.Network.SiteList = 0, nil
	_, want, c, _ := play(t, s)
	agree(t, want, c)
	if want.Total.Flows == 0 {
		t.Error("there is no traffic")
	}
}

// TestTheHourOfAHistory refuses what would put a summary at a time that no summary has, and asks no database for it.
func TestTheHourOfAHistory(t *testing.T) {
	end := time.Date(2026, 12, 14, 15, 0, 0, 0, time.UTC)
	for name, c := range map[string]struct {
		spoil func(*History)
		good  bool
	}{
		"as it is":         {func(*History) {}, true},
		"at half past ten": {func(h *History) { h.Run.Scenario.From = h.Run.Scenario.From.Add(30 * time.Minute) }, false},
		"half an hour":     {func(h *History) { h.Run.Scenario.Minutes = 30 }, false},
		"no day":           {func(h *History) { h.Days = 0 }, false},
		"no whole hour":    {func(h *History) { h.To = h.To.Add(time.Minute) }, false},
		"before all":       {func(h *History) { h.To = published.Add(24 * time.Hour) }, false},
	} {
		h := &History{Run: &Run{Scenario: load(t, "history")}, Days: 2, Records: 1000, To: end}
		c.spoil(h)
		if err := h.Check(); (err == nil) != c.good {
			t.Errorf("%s: %v", name, err)
		}
		if !c.good {
			if _, err := h.Fill(t.Context(), func(string) {}); err == nil {
				t.Errorf("%s: it was written", name)
			}
		}
	}
}
