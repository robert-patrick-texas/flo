package flogen

import (
	"math"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/model"
)

// TestWhatMustBeReported holds the promise of each fault against what the packets show.
func TestWhatMustBeReported(t *testing.T) {
	for name, want := range map[string]struct {
		kind    model.EventKind
		share   float64 // -1: it stays 1
		missing bool
	}{
		"case-lost":            {"router", 0.8, true},
		"case-silent":          {model.EventSilent, 0, true},
		"case-sampled":         {model.EventSampled, 0.01, true},
		"case-egress-only":     {model.EventEgress, 0, true},
		"case-not-set":         {"", 0, true},
		"case-unregistered":    {"", 0, true},
		"case-restart":         {model.EventRestart, -1, false},
		"case-template-change": {model.EventTemplate, -1, false},
		"case-egress":          {model.EventEgress, -1, false},
		"case-clock-behind":    {model.EventClock, -1, false},
	} {
		_, x, _, _ := play(t, load(t, name))
		i := slices.IndexFunc(x.Expect, func(e model.Expect) bool { return e.Router == "s03-wan-r01" })
		if i < 0 {
			t.Errorf("%s promises nothing for the router: %+v", name, x.Expect)
			continue
		}
		e := x.Expect[i]
		if e.Kind != want.kind || (e.Share == nil) != (want.share < 0) || (e.Share != nil && math.Abs(*e.Share-want.share) > 0.12) {
			t.Errorf("%s promises %q with the share %v", name, e.Kind, e.Share)
		}
		if e.Site != "S03" || !e.From.Before(e.To) || e.From.Before(x.From) || e.To.After(x.To) {
			t.Errorf("%s: site %s from %s to %s", name, e.Site, e.From, e.To)
		}
		var missing model.Amount
		for _, s := range x.Sent {
			missing.Add(s.Missing)
		}
		if (missing.Flows > 0) != want.missing {
			t.Errorf("%s lacks %+v", name, missing)
		}
	}
}

// TestSequence looks at the gaps as a collector does: they are the packets that were left out, and nothing else.
func TestSequence(t *testing.T) {
	_, x, _, rd := play(t, load(t, "case-lost"))
	for _, s := range x.Sent {
		format := uint16(9)
		if s.Router == "dc1-inside-r01" {
			format = 10
		}
		switch lost := rd.lost[s.Router]; {
		case s.Dropped == 0 && lost != 0, format == 9 && lost != s.Dropped, s.Dropped > 0 && lost < s.Dropped:
			t.Errorf("%s: the sequence lacks %d, and %d packets were left out", s.Router, lost, s.Dropped)
		}
	}
	for _, name := range []string{"case-late", "case-copies", "case-restart", "case-domains"} {
		_, x, _, rd := play(t, load(t, name))
		for _, s := range x.Sent {
			if rd.lost[s.Router] != 0 {
				t.Errorf("%s: the sequence of %s has a gap of %d", name, s.Router, rd.lost[s.Router])
			}
			if name == "case-copies" && s.Router == "s01-wan-r01" && s.Copied == 0 || name == "case-domains" && s.Packets == 0 {
				t.Errorf("%s: %+v", name, s)
			}
		}
	}
}

// TestTheClockOfTheTraffic: packets come in the order of time, every router speaks each minute until after the end, and one
// packet with only a template comes 4 minutes after the last flow.
func TestTheClockOfTheTraffic(t *testing.T) {
	s := load(t, "flow-01")
	r := &Run{Scenario: s}
	last := map[string]int64{}
	var packets []Packet
	r.OnPacket = func(p Packet) error {
		if n := len(packets); n > 0 && p.Seconds < packets[n-1].Seconds {
			t.Errorf("%s goes back in time", p.Router.Name)
		}
		if p.Seconds-max(last[p.Router.Name], s.From.Unix()) > 60 && p.Seconds < s.to().Unix() {
			t.Errorf("%s was silent for more than a minute", p.Router.Name)
		}
		last[p.Router.Name] = p.Seconds
		packets = append(packets, p)
		return nil
	}
	played(t, r)
	end := packets[len(packets)-1]
	if gap := end.Seconds - packets[len(packets)-2].Seconds; gap < 240 || end.Records != 0 || be.Uint16(end.Data[headerSize(end.Router.format):]) > 2 {
		t.Errorf("the last packet comes after %d s with %d records", gap, end.Records)
	}
	for _, x := range r.Network.Routers {
		if x != end.Router && last[x.Name] < s.to().Unix() {
			t.Errorf("%s stops before the end", x.Name)
		}
	}
}

// TestTimeouts: the active timeout sends a record at once, and the inactive one 15 seconds after the last packet.
func TestTimeouts(t *testing.T) {
	r := &Run{Scenario: load(t, "case-multicast")}
	at := map[int64]int{}
	r.OnFlow = func(f *model.Flow) error {
		at[(f.Exported-f.End)/1000]++
		return nil
	}
	played(t, r)
	// Three groups in two families at two routers: three records of 60 seconds for each, and one of 20.
	if at[0] != 36 || at[15] != 12 || len(at) != 2 {
		t.Errorf("records by the seconds that they waited: %v", at)
	}
}

// TestRestart: the uptime of a router with NetFlow v9 begins again.
func TestRestart(t *testing.T) {
	s := load(t, "case-restart")
	r := &Run{Scenario: s}
	since := s.From.Unix() + 300
	before, after := 0, 0
	r.OnPacket = func(p Packet) error {
		if p.Router.Name != "s03-wan-r01" || p.Router.format != 9 {
			return nil
		}
		switch uptime := int64(be.Uint32(p.Data[4:])) / 1000; {
		case p.Seconds <= since && uptime > 3600:
			before++
		case p.Seconds > since && uptime == p.Seconds-since:
			after++
		default:
			t.Errorf("%d s after the restart the uptime is %d s", p.Seconds-since, uptime)
		}
		return nil
	}
	played(t, r)
	if before == 0 || after == 0 {
		t.Errorf("%d packets before the restart and %d after it", before, after)
	}
}

func TestMistakesInAScenario(t *testing.T) {
	good := func() *Scenario { s := load(t, "case-lost"); return s }
	for want, spoil := range map[string]func(*Scenario){
		"no router":          func(s *Scenario) { s.Faults[0].Router = "s77-wan-r01" },
		"no fault":           func(s *Scenario) { s.Faults[0].Kind = "gremlin" },
		"needs every":        func(s *Scenario) { s.Faults[0].Every = 0 },
		"inside the":         func(s *Scenario) { s.Faults[0].To = 6000 },
		"clock = \"system\"": func(s *Scenario) { s.Faults[0] = Fault{Kind: "clock", Router: "s03-wan-r01", Value: -5000} },
		"whole scenario":     func(s *Scenario) { s.Faults[0] = Fault{Kind: "sampled", Router: "s03-wan-r01", Value: 9, From: 240} },
		"leave to out":       func(s *Scenario) { s.Faults[0] = Fault{Kind: "restart", Router: "s03-wan-r01", From: 60, To: 90} },
		"twice at one time":  func(s *Scenario) { s.Faults = append(s.Faults, Fault{Kind: "drop", Router: "s03-wan-r01", Every: 2}) },
		"seconds inside":     func(s *Scenario) { s.Faults[0] = Fault{Kind: "silent", Router: "s03-wan-r01", From: 4000} },
		"domains 1 to 16":    func(s *Scenario) { s.Routers = []RouterSet{{Name: "s03-wan-r01", Domains: 40}} },
		"a site in lans":     func(s *Scenario) { s.Faults[0] = Fault{Kind: "line-too", Router: "s03-wan-r01"} },
		"1 to 3600 seconds":  func(s *Scenario) { s.Routers = []RouterSet{{Name: "s03-wan-r01", Active: -5}} },
	} {
		s := good()
		spoil(s)
		if err := (&Run{Scenario: s}).Prepare(); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v", want, err)
		}
	}
	for want, spoil := range map[string]func(*Scenario){
		"whole minute": func(s *Scenario) { s.From = s.From.Add(1) },
		"minutes must": func(s *Scenario) { s.Minutes = maxMinutes + 1 },
		"at most":      func(s *Scenario) { s.Network.Sites = maxSites + 1 },
		"1 to 6":       func(s *Scenario) { s.Network.Centers = 7 },
		"site_list":    func(s *Scenario) { s.Network.SiteList = []int{0} },
		"records_per":  func(s *Scenario) { s.Traffic.RecordsPerSecond = maxRate + 1 },
		"burst":        func(s *Scenario) { s.Traffic.Bursts = []Burst{{From: 5, To: 5}} },
		"one before":   func(s *Scenario) { s.Traffic.Bursts = []Burst{{0, 60, 900}, {30, 90, 900}} },
		"lans: site_":  func(s *Scenario) { s.Network.LANs = []int{77} },
		"there twice":  func(s *Scenario) { s.Network.SiteList = []int{1, 1} },
		"hosts":        func(s *Scenario) { s.Hosts = -1 },
		"or later":     func(s *Scenario) { s.From = published.Add(-time.Hour) },
		"0 to 1":       func(s *Scenario) { s.Traffic.IPv6 = 25 },
	} {
		s := good()
		spoil(s)
		if err := s.check(); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v", want, err)
		}
	}
}

func TestMistakesInAFlow(t *testing.T) {
	for want, f := range map[string]Spec{
		"no end":        {From: "S01 users", To: "internet 1", Bytes: 100, Packets: 1},
		"no site":       {From: "S77 users 1", To: "internet 1", Bytes: 100, Packets: 1},
		"no app":        {From: "S01 users 1", To: "internet 1", App: "chess", Bytes: 100, Packets: 1},
		"no way":        {From: "S01 users 1", To: "internet 1", Via: []string{"boat"}, Bytes: 100, Packets: 1},
		"ways = true":   {From: "S01 users 1", To: "internet 1", Via: []string{"DC1"}, Bytes: 100, Packets: 1},
		"a packet for":  {From: "S01 users 1", To: "internet 1", Length: 9, Bytes: 100, Packets: 1},
		"past the end":  {From: "S01 users 1", To: "internet 1", Start: 599, Length: 9, Bytes: 1000, Packets: 10},
		"family must":   {From: "S01 users 1", To: "internet 1", Family: 5, Bytes: 100, Packets: 1},
		"20 to 9000 by": {From: "S01 users 1", To: "internet 1", Bytes: 10, Packets: 1},
		"below 0":       {From: "S01 users 1", To: "internet 1", Start: -60, Length: 5, Bytes: 1000, Packets: 10},
		"the end of":    {From: "S01 users 1", To: "internet 1", Count: 3_000_000_000, Bytes: 100, Packets: 1}, // before it makes any
		"inside the ne": {From: "internet 1", To: "partner 1", Bytes: 100, Packets: 1},
		"line of its o": {From: "internet 1", To: "S01 users 1", Via: []string{"line"}, Bytes: 100, Packets: 1},
		"second router": {From: "S03 users 1", To: "internet 1", Via: []string{"second"}, Bytes: 100, Packets: 1},
		"with a tunnel": {From: "S01 users 1", To: "DC1 servers 1", Via: []string{"backup"}, Bytes: 100, Packets: 1},
		"data center":   {From: "S01 users 1", To: "internet 1", Via: []string{"published"}, Bytes: 100, Packets: 1},
		"2 packets":     {From: "S01 users 1", To: "DC1 servers 1", Split: true, Bytes: 100, Packets: 1},
		"not answer":    {From: "S01 users 1", To: "multicast 1", Bytes: 100, Packets: 1, ReplyBytes: 100, ReplyPackets: 1},
	} {
		s := load(t, "case-lost")
		s.Flows = []Spec{f}
		r := &Run{Scenario: s}
		err := r.Prepare()
		if err == nil {
			_, err = r.Play(t.Context())
		}
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v", want, err)
		}
	}
}

// TestAWayOverDataCenters: a way that nobody can take is refused in words.
func TestAWayOverDataCenters(t *testing.T) {
	n := NewNetwork(load(t, "flow-28").Network)
	for name, s := range map[string]Spec{
		"two networks":         {From: "S01 users 1", To: "internet 1", Via: []string{"DC1", "wan", "servers"}},
		"no such center":       {From: "S01 users 1", To: "internet 1", Via: []string{"DC1", "wan", "DC9"}},
		"it ends on the way":   {From: "S01 users 1", To: "internet 1", Via: []string{"DC1", "wan"}},
		"no cloud there":       {From: "S01 users 1", To: "internet 1", Via: []string{"DC1", "cloud", "DC3"}},
		"no such firewall":     {From: "POOL1 users 1", To: "DC1 servers 1", Via: []string{"DC3", "wan", "DC1"}},
		"the cloud is not it":  {From: "S01 users 1", To: "CLOUD2 servers 1", Via: []string{"DC1"}},
		"a site with a core":   {From: "S10 users 1", To: "internet 1", Via: []string{"DC1"}},
		"no router at all":     {From: "S99 users 1", To: "internet 1", Via: []string{"DC1"}},
		"the answer goes back": {From: "POOL1 users 1", To: "DC1 servers 1", ReplyVia: []string{"DC1", "wan", "DC3"}, ReplyBytes: 100, ReplyPackets: 1},
	} {
		s.Bytes, s.Packets = 100, 1
		if _, err := n.talks(&s, 0, 60_000); err == nil {
			t.Errorf("%s: it is not refused", name)
		}
	}
}
