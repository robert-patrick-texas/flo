package security

import (
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/query"
)

// DC1 has an inside router at the firewall and a router outside it. S05 has a line of its own to the Internet, and its one router is the
// firewall too.
const (
	dc1, s05            = 201, 105
	inside, edge, lineR = 312, 313, 305
)

var noon = time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)

func network() *model.Settings {
	return &model.Settings{
		Sites:   []model.Site{{ID: dc1, Code: "DC1"}, {ID: s05, Code: "S05"}},
		Routers: []model.Router{{ID: 398, Name: "dc1-old-r01", Site: dc1, Retired: true}, {ID: 399, Name: "dc1-old-r02", Site: dc1, Retired: true}, {ID: inside, Name: "dc1-inside-r01", Site: dc1}, {ID: edge, Name: "dc1-inet-r01", Site: dc1}, {ID: lineR, Name: "s05-wan-r01", Site: s05}},
		Interfaces: []model.Interface{{ID: 1, Router: inside, Role: model.RoleFirewall}, {ID: 2, Router: edge, Role: model.RoleOutside}, {ID: 3, Router: edge, Role: model.RoleOutside},
			{ID: 4, Router: lineR, Role: model.RoleFirewall}, {ID: 5, Router: 999, Role: model.RoleOutside}, {ID: 6, Router: 398, Role: model.RoleOutside}, {ID: 7, Router: 399, Role: model.RoleFirewall}},
	}
}

func way(routers ...uint32) query.Way {
	return query.Way{Flows: 1, Bytes: 40, First: noon, Last: noon.Add(time.Minute), Routers: routers}
}

func refused(routers ...uint32) query.Way {
	w := way(routers...)
	w.Refused = true
	return w
}

// again is a way that began hours before.
func again(w query.Way) query.Way {
	w.First = noon.Add(-6 * time.Hour)
	return w
}

func outsider(address string) apitypes.FlowEnd {
	return apitypes.FlowEnd{Address: address, Scope: "internet"}
}

// TestVerdicts goes through the table of docs/design/addresses.md, "Did the block work?", and through what makes it unsure.
func TestVerdicts(t *testing.T) {
	far := "203.0.113.70"
	all := query.Run{From: noon.Add(-time.Hour), To: noon.Add(time.Hour)}
	none := query.Way{}
	for name, c := range map[string]struct {
		touch   query.Touch
		passage query.Passage
		part    bool
		whole   map[uint32][]query.Run
		out     bool // which direction is judged
		want    apitypes.ContactVerdict
		says    string
	}{
		"only outside, inbound":                        {touch: query.Touch{In: way(edge), Hosts: 1}, whole: map[uint32][]query.Run{inside: {all}}, want: blocked, says: "so the firewall stopped it."},
		"a scan of many addresses":                     {touch: query.Touch{In: way(edge), Hosts: 9}, whole: map[uint32][]query.Run{inside: {all}}, want: blocked, says: "It went to 9 addresses."},
		"inbound, the inside router lost":              {touch: query.Touch{In: way(edge), Hosts: 1}, want: notKnown, says: "dc1-inside-r01 was silent or lost records"},
		"only inside, outbound":                        {touch: query.Touch{Inside: true, Out: way(inside)}, passage: query.Passage{Senders: 1}, whole: map[uint32][]query.Run{edge: {all}}, out: true, want: tried, says: "Look at the host."},
		"outbound, the edge silent":                    {touch: query.Touch{Inside: true, Out: way(inside)}, passage: query.Passage{Senders: 1}, whole: map[uint32][]query.Run{edge: {{From: noon.Add(time.Minute), To: all.To}}}, out: true, want: notKnown, says: "dc1-inet-r01 was silent"},
		"the edge ends too early":                      {touch: query.Touch{Inside: true, Out: way(inside)}, passage: query.Passage{Senders: 1}, whole: map[uint32][]query.Run{edge: {{From: all.From, To: noon.Add(2 * time.Minute)}}}, out: true, want: notKnown, says: "dc1-inet-r01 was silent"},
		"both sides, outbound":                         {touch: query.Touch{Inside: true, Out: way(inside)}, passage: query.Passage{OutOutside: true, Senders: 1}, out: true, want: through, says: "both sides"},
		"both sides, of which host":                    {touch: query.Touch{Inside: true, Out: way(inside)}, passage: query.Passage{OutOutside: true, Senders: 3}, out: true, want: notKnown, says: "3 hosts sent"},
		"it answered this host":                        {touch: query.Touch{Inside: true, Answered: true, Out: way(inside), In: way()}, passage: query.Passage{OutOutside: true, Senders: 3}, out: true, want: through, says: "answered"},
		"the answer itself":                            {touch: query.Touch{Inside: true, Answered: true, Out: way(inside), In: way()}, want: through, says: "came in"},
		"it left, and nobody saw the host":             {touch: query.Touch{Out: way()}, passage: query.Passage{OutOutside: true}, out: true, want: through, says: "saw it leave"},
		"the firewall refuses":                         {touch: query.Touch{Inside: true, Out: way(inside), In: refused()}, passage: query.Passage{Senders: 1}, whole: map[uint32][]query.Run{edge: {all}}, want: blocked, says: "The firewall itself refused"},
		"a refusal while the edge is away":             {touch: query.Touch{Inside: true, Out: way(inside), In: refused()}, passage: query.Passage{Senders: 1}, want: notKnown, says: "Only refusals came."},
		"a refusal, and what was sent is not selected": {touch: query.Touch{Inside: true, Out: query.Way{Routers: []uint32{inside}}, In: refused()}, passage: query.Passage{Senders: 1}, whole: map[uint32][]query.Run{edge: {all}}, want: blocked, says: "The firewall itself refused"},
		"a refusal of the far end":                     {touch: query.Touch{Inside: true, Out: way(inside), In: refused()}, passage: query.Passage{RefusedOutside: true, OutOutside: true, Senders: 1}, want: through, says: "both sides"},
		"a refusal of the firewall, and a scan":        {touch: query.Touch{Inside: true, Out: way(inside), In: refused()}, passage: query.Passage{Senders: 1}, whole: map[uint32][]query.Run{edge: {all}}, want: blocked, says: "The firewall itself refused"},
		"a refusal of the far end, to whom":            {touch: query.Touch{Inside: true, Out: way(inside), In: refused()}, passage: query.Passage{RefusedOutside: true, OutOutside: true, Senders: 2}, want: notKnown, says: "2 hosts sent"},
		"only refusals left":                           {touch: query.Touch{Out: refused(edge)}, whole: map[uint32][]query.Run{inside: {all}}, out: true, want: blocked, says: "Only refusals left"},
		"refusals left, inside is away":                {touch: query.Touch{Out: refused(edge)}, out: true, want: notKnown, says: "dc1-inside-r01 was silent"},
		"it left, and the selection hides who sent it": {touch: query.Touch{Out: way(edge)}, passage: query.Passage{OutOutside: true, Senders: 4}, out: true, want: through, says: "both sides"},
		"a part of it, and something left":             {touch: query.Touch{Inside: true, Out: way(inside)}, part: true, passage: query.Passage{OutOutside: true, Senders: 1}, out: true, want: notKnown, says: "leaves out a part"},
		"a part of it, and nothing left":               {touch: query.Touch{Inside: true, Out: way(inside)}, part: true, passage: query.Passage{Senders: 1}, whole: map[uint32][]query.Run{edge: {all}}, out: true, want: tried, says: "Look at the host."},

		"a refusal alone":               {touch: query.Touch{Inside: true, Out: none, In: refused()}, want: notKnown, says: "Only refusals came."},
		"a site with a line of its own": {touch: query.Touch{Inside: true, Out: way(lineR)}, passage: query.Passage{Senders: 1}, whole: map[uint32][]query.Run{edge: {all}}, out: true, want: notKnown, says: "no router outside the firewall at S05"},
		"it never came to a firewall":   {touch: query.Touch{Inside: true, Out: way()}, passage: query.Passage{Senders: 1}, whole: map[uint32][]query.Run{edge: {all}}, out: true, want: notKnown, says: "No router at a firewall"},
		"in, to a host not selected":    {touch: query.Touch{In: way(edge)}, passage: query.Passage{InInside: true}, want: through, says: "the selection leaves out"},
	} {
		t.Run(name, func(t *testing.T) {
			c.touch.Far = outsider(far)
			c.touch.Passage = c.passage
			j := newJudge(network(), c.part, noon.Add(time.Hour))
			j.whole = c.whole
			judged := j.in
			if c.out {
				judged = j.out
			}
			if verdict, why := judged(&c.touch); verdict != c.want || !strings.Contains(why, c.says) {
				t.Errorf("%s, %q: want %s, %q", verdict, why, c.want, c.says)
			}
		})
	}
}

// TestTheLastMinutes: the record of a packet, and the minute of a router, need some time to come. Until then nobody says that the router
// was silent. A host that tries again and again keeps the verdict of the hours before, but not for an alert, which keeps its words.
func TestTheLastMinutes(t *testing.T) {
	// The last packet was at 12:01. At 12:05:10 the minutes up to 12:03 are surely stored.
	const soon, tooNew, silent = "The last minutes are too new to tell.", "It is too new to tell.", "was silent or lost records"
	upTo := func(minutes int) []query.Run {
		return []query.Run{{From: noon.Add(-7 * time.Hour), To: noon.Add(time.Duration(minutes) * time.Minute)}}
	}
	broken := []query.Run{{From: noon.Add(-7 * time.Hour), To: noon.Add(-2 * time.Hour)}, {From: noon.Add(-time.Hour), To: noon.Add(2 * time.Minute)}}
	old := query.Way{Flows: 1, First: noon.Add(-6 * time.Hour), Last: noon.Add(-6 * time.Hour), Routers: []uint32{inside}}
	host := func(w query.Way) query.Touch {
		return query.Touch{Inside: true, Out: w, Passage: query.Passage{Senders: 1}}
	}
	for name, c := range map[string]struct {
		touch query.Touch
		in    bool
		runs  []query.Run // of the router on the other side
		late  time.Duration
		after time.Duration
		alert bool
		want  apitypes.ContactVerdict
		says  string
		not   string
	}{
		"once, and the minute is not there yet": {touch: host(way(inside)), runs: upTo(2), after: 3*time.Minute + 30*time.Second, want: notKnown, says: tooNew},
		"once, and the minute never came":       {touch: host(way(inside)), runs: upTo(2), after: 5*time.Minute + 10*time.Second, want: notKnown, says: silent},
		"once, and the minute came early":       {touch: host(way(inside)), runs: upTo(3), after: 3 * time.Minute, want: tried, not: soon},
		"again, a moment ago":                   {touch: host(again(way(inside))), runs: upTo(0), after: 2*time.Minute + 10*time.Second, want: tried, says: soon},
		"again, and the minute is not there":    {touch: host(again(way(inside))), runs: upTo(2), after: 3*time.Minute + 30*time.Second, want: tried, says: soon},
		"again, and all is there":               {touch: host(again(way(inside))), runs: upTo(3), after: 5 * time.Minute, want: tried, not: soon},
		"again, and silent in between":          {touch: host(again(way(inside))), runs: broken, after: 2*time.Minute + 10*time.Second, want: notKnown, says: silent},
		"again, for an alert":                   {touch: host(again(way(inside))), runs: upTo(0), after: 2*time.Minute + 10*time.Second, alert: true, want: notKnown, says: tooNew},
		"a slow router, and it is not due":      {touch: host(way(inside)), runs: upTo(20), late: 29 * time.Minute, after: 20 * time.Minute, want: notKnown, says: tooNew},
		"a slow router, and it was due":         {touch: host(way(inside)), runs: upTo(40), late: 29 * time.Minute, after: 40 * time.Minute, want: tried, not: soon},
		"a slow router, again":                  {touch: host(again(way(inside))), runs: upTo(20), late: 29 * time.Minute, after: 23 * time.Minute, want: tried, says: soon},
		"a slow router, for an alert":           {touch: host(again(way(inside))), runs: upTo(20), late: 29 * time.Minute, after: 23 * time.Minute, alert: true, want: notKnown, says: tooNew},
		"a refusal a moment ago":                {touch: query.Touch{Inside: true, Out: old, In: refused(), Passage: query.Passage{Senders: 1}}, in: true, runs: upTo(0), after: 2*time.Minute + 10*time.Second, want: blocked, says: soon},
		"a scan that goes on":                   {touch: query.Touch{In: again(way(edge)), Hosts: 9}, in: true, runs: upTo(0), after: 2*time.Minute + 10*time.Second, want: blocked, says: "9 addresses. " + soon},
		"refusals that go on":                   {touch: query.Touch{Out: again(refused(edge))}, runs: upTo(0), after: 2*time.Minute + 10*time.Second, want: blocked, says: soon},
		"refused by the firewall, and goes on":  {touch: query.Touch{Inside: true, Out: again(way(inside)), In: refused(), Passage: query.Passage{Senders: 1}}, in: true, runs: upTo(0), after: 2*time.Minute + 10*time.Second, want: blocked, says: soon},
	} {
		t.Run(name, func(t *testing.T) {
			c.touch.Far = outsider("203.0.113.70")
			j := newJudge(network(), false, noon.Add(c.after))
			j.whole, j.late, j.strict = map[uint32][]query.Run{inside: c.runs, edge: c.runs}, map[uint32]time.Duration{inside: c.late, edge: c.late}, c.alert
			judged := j.out
			if c.in {
				judged = j.in
			}
			verdict, why := judged(&c.touch)
			if verdict != c.want || !strings.Contains(why, c.says) || c.not != "" && strings.Contains(why, c.not) {
				t.Errorf("%s, %q: want %s, %q, and not %q", verdict, why, c.want, c.says, c.not)
			}
		})
	}
}

// TestWhatNeedsNoVerdict: a range inside the enterprise passes no firewall. A verdict waits for the routers in use on the other side only.
func TestWhatNeedsNoVerdict(t *testing.T) {
	j := newJudge(network(), false, noon)
	home := &query.Touch{Inside: true, Far: apitypes.FlowEnd{Address: "198.18.1.9", Scope: "private"}, Out: way(inside), In: way()}
	for _, judged := range []func(*query.Touch) (apitypes.ContactVerdict, string){j.in, j.out} {
		if verdict, why := judged(home); verdict != notKnown || why != noFirewall {
			t.Errorf("a watched range of the enterprise: %s, %s", verdict, why)
		}
	}
	if got := j.needs([]query.Touch{{Inside: true, Out: way(inside)}, {In: way(edge)}, {Inside: true, Out: way(lineR)}}); len(got) != 2 || got[0] != inside || got[1] != edge {
		t.Errorf("the routers that a verdict needs: %v", got)
	}
}

// TestHolds: an address in two entries belongs to the threat, and then to the smallest.
func TestHolds(t *testing.T) {
	entry := func(prefix, class string) watched {
		return watched{apitypes.WatchRange{Prefix: prefix, Class: apitypes.WatchRangeClass(class)}, netip.MustParsePrefix(prefix)}
	}
	list := []watched{entry("203.0.113.0/24", "watched"), entry("203.0.113.64/26", "threat"), entry("203.0.113.64/28", "threat"), entry("203.0.113.70/32", "watched")}
	prefixes := make([]netip.Prefix, len(list))
	for i := range list {
		prefixes[i] = list[i].prefix
	}
	entries := indexOf(prefixes)
	for a, want := range map[string]string{"203.0.113.70": "203.0.113.64/28", "203.0.113.90": "203.0.113.64/26", "203.0.113.1": "203.0.113.0/24"} {
		if got := holds(list, entries, netip.MustParseAddr(a)); got == nil || got.Prefix != want {
			t.Errorf("%s belongs to %v, not %s", a, got, want)
		}
	}
	if got := holds(list, entries, netip.MustParseAddr("198.51.100.1")); got != nil {
		t.Errorf("an address in none: %+v", got)
	}
}
