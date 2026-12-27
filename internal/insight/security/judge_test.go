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
		now     time.Time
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
		"a moment ago":                                 {touch: query.Touch{Inside: true, Out: way(inside)}, passage: query.Passage{Senders: 1}, whole: map[uint32][]query.Run{edge: {{From: all.From, To: noon.Add(time.Minute)}}}, now: noon.Add(2 * time.Minute), out: true, want: notKnown, says: "too new"},
		"both sides, outbound":                         {touch: query.Touch{Inside: true, Out: way(inside)}, passage: query.Passage{OutOutside: true, Senders: 1}, out: true, want: through, says: "both sides"},
		"both sides, of which host":                    {touch: query.Touch{Inside: true, Out: way(inside)}, passage: query.Passage{OutOutside: true, Senders: 3}, out: true, want: notKnown, says: "3 hosts sent"},
		"it answered this host":                        {touch: query.Touch{Inside: true, Answered: true, Out: way(inside), In: way()}, passage: query.Passage{OutOutside: true, Senders: 3}, out: true, want: through, says: "answered"},
		"the answer itself":                            {touch: query.Touch{Inside: true, Answered: true, Out: way(inside), In: way()}, want: through, says: "came in"},
		"it left, and nobody saw the host":             {touch: query.Touch{Out: way()}, passage: query.Passage{OutOutside: true}, out: true, want: through, says: "saw it leave"},
		"the firewall refuses":                         {touch: query.Touch{Inside: true, Out: way(inside), In: refused()}, passage: query.Passage{Senders: 1}, whole: map[uint32][]query.Run{edge: {all}}, want: blocked, says: "The firewall itself refused"},
		"a refusal while the edge is away":             {touch: query.Touch{Inside: true, Out: way(inside), In: refused()}, passage: query.Passage{Senders: 1}, want: notKnown, says: "Only refusals came."},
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
			if c.now.IsZero() {
				c.now = noon.Add(time.Hour)
			}
			c.touch.Far = outsider(far)
			c.touch.Passage = c.passage
			j := newJudge(network(), c.part, c.now)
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
