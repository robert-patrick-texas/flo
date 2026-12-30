package alerts

import (
	"fmt"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

func (b *bench) change(rule int64, name string, c apitypes.RuleContent) {
	b.t.Helper()
	_, err := b.pg.Exec(b.t.Context(), "UPDATE alert_rule SET name = $2, content = $3, revision = revision + 1 WHERE id = $1", rule, name, c)
	must(b.t, err)
}

func one(t *testing.T, list []apitypes.Alert) apitypes.Alert {
	t.Helper()
	if len(list) != 1 {
		t.Fatalf("there are %d alerts: %+v", len(list), list)
	}
	return list[0]
}

// inside keeps the traffic from the routers that are not outside the firewall.
func inside(list []model.Flow) []model.Flow {
	return slices.DeleteFunc(list, func(f model.Flow) bool { return f.Router == edge })
}

// toFirewall is the same traffic at the hub, which sends it on to the firewall.
func toFirewall(list []model.Flow) (out []model.Flow) {
	for _, f := range list {
		if f.Router == r01 {
			f.Router, f.InIf, f.OutIf, f.InRole, f.Mark = hub, 1, 3, model.RoleWAN, model.Kept
			out = append(out, f)
		}
	}
	return out
}

// TestNobodySawTheFirewall: a site can have a line of its own to the Internet. Where no router saw the traffic at a firewall, nobody says
// that one stopped it, and the page Security says the same.
func TestNobodySawTheFirewall(t *testing.T) {
	b := newBench(t)
	b.threat()
	b.rule("contact", apitypes.RuleContent{})
	b.put(b.healthy(noon.Add(-time.Hour), last), inside(b.talk(user, threat, 1e6, minutes(10), minutes(12))))
	b.check(minutes(15))
	if a := one(t, b.list(operator, "open")); strings.Contains(a.Why, "stopped it") || strings.Contains(a.Why, "blocked") {
		t.Errorf("nobody knows where it went: %q", a.Why)
	}
}

// TestAContactThatGoesOn: the router outside can still report what got through. The alert keeps its words, so it does not speak of a block.
func TestAContactThatGoesOn(t *testing.T) {
	b := newBench(t)
	b.threat()
	b.rule("contact", apitypes.RuleContent{})
	sent := inside(b.talk(user, threat, 1e6, minutes(5), minutes(15)))
	b.put(b.healthy(noon.Add(-time.Hour), minutes(15)), sent, toFirewall(sent))
	b.check(minutes(15))
	if a := one(t, b.list(operator, "open")); strings.Contains(a.Why, "stopped it") {
		t.Errorf("the last minutes are not known: %q", a.Why)
	}
}

// TestDidTheBlockWork: only silence from a threat looks like a block (docs/design/addresses.md).
func TestDidTheBlockWork(t *testing.T) {
	const stopped = "seems to have stopped it"
	b := newBench(t)
	b.threat()
	b.rule("contact", apitypes.RuleContent{})
	sent := inside(b.talk(user, threat, 1e6, minutes(10), minutes(12)))
	b.put(b.healthy(noon.Add(-time.Hour), last), sent, toFirewall(sent), inside(b.talk(threat, user, 9e6, minutes(20), minutes(22))))
	b.check(minutes(15))
	if a := one(t, b.list(operator, "open")); !strings.Contains(a.Why, stopped) {
		t.Errorf("nothing came back, and no router outside saw it: %q", a.Why)
	}
	b.check(minutes(25))
	if a := one(t, b.list(operator, "open")); strings.Contains(a.Why, stopped) || !strings.Contains(a.Why, "did not stop it") {
		t.Errorf("the threat answered since: %q", a.Why)
	}
}

// TestAThreatThatAnswered was not blocked, although no router outside the firewall saw it.
func TestAThreatThatAnswered(t *testing.T) {
	b := newBench(t)
	b.threat()
	b.rule("contact", apitypes.RuleContent{})
	b.put(b.healthy(noon.Add(-time.Hour), last), inside(b.talk(user, threat, 1e6, minutes(10), minutes(12))), inside(b.talk(threat, user, 9e6, minutes(10), minutes(12))))
	b.check(minutes(15))
	if a := one(t, b.list(operator, "open")); strings.Contains(a.Why, "stopped it") || !strings.Contains(a.Why, "did not stop it") {
		t.Errorf("135 MB came from it: %q", a.Why)
	}
}

// TestARuleAboutOtherTraffic: the rule now looks at another site. That is another cause, with its own chart and message.
func TestARuleAboutOtherTraffic(t *testing.T) {
	b, h := newBench(t), newHook(t)
	b.ways(apitypes.AlertChannels{WebhookEnabled: true, WebhookUrl: h.URL})
	id := b.rule("traffic", apitypes.RuleContent{Over: 10e6, ForMinutes: 5, Focus: apitypes.Focus{Selection: site("101")}})
	other := func(f *model.Flow) { f.Category = 105 }
	b.put(b.healthy(noon.Add(-time.Hour), last), b.talk(user, server, 50e6, noon.Add(-time.Hour), last), b.talk("198.18.1.10", server, 70e6, noon.Add(-time.Hour), last, other))
	b.check(minutes(30))
	first := one(t, b.list(operator, "open"))
	b.change(id, "Site two", apitypes.RuleContent{Over: 20e6, ForMinutes: 5, Focus: apitypes.Focus{Selection: site("101")}})
	b.check(minutes(31))
	if a := one(t, b.list(operator, "open")); a.Id != first.Id || !strings.Contains(a.Why, "the limit of 20 Mbps") {
		t.Errorf("another limit is no other cause: %+v", a)
	}
	b.change(id, "Site two", apitypes.RuleContent{Over: 10e6, ForMinutes: 5, Focus: apitypes.Focus{Selection: site("102")}})
	b.check(minutes(33))
	a := one(t, b.list(operator, "open"))
	if a.Id == first.Id || a.Focus.Selection[0].Values[0] != "102" || strings.Contains(a.Why, "Backup") || a.Title != "Site two: 70.0 Mbps" {
		t.Errorf("the alert is that of the old selection: %+v", a)
	}
	if a = one(t, b.list(operator, "closed")); !strings.Contains(a.Why, "its rule was changed") {
		t.Errorf("the old alert says %q", a.Why)
	}
	if got := strings.Join(h.got(), "\n"); strings.Count(got, `"opened"`) != 2 || !strings.Contains(got, "Closed: Site two: 50.0 Mbps. It closed because its rule was changed, so its cause may still be there.") {
		t.Errorf("the messages: %s", got)
	}
}

// TestOverAndThenUnder: too much and too little are two causes.
func TestOverAndThenUnder(t *testing.T) {
	b := newBench(t)
	b.rule("traffic", apitypes.RuleContent{Over: 100e6, Under: 10e6, ForMinutes: 5, Focus: apitypes.Focus{Selection: site("101")}})
	b.put(b.healthy(noon.Add(-time.Hour), last), b.talk(user, server, 50e6, noon.Add(-time.Hour), minutes(10)), b.talk(user, server, 300e6, minutes(10), minutes(40)), b.talk(user, server, 1e6, minutes(40), last))
	opened, closed := b.watch(minutes(5), minutes(50), time.Minute)
	if want := []time.Time{minutes(15), minutes(45)}; !slices.Equal(opened, want) || !slices.Equal(closed, want[1:]) {
		t.Errorf("opened at %v, closed at %v", opened, closed)
	}
	if a := one(t, b.list(operator, "open")); !strings.Contains(a.Why, "1.00 Mbps, under the limit of 10 Mbps for 10 minutes.") {
		t.Errorf("%q", a.Why)
	}
}

// TestTheMinimumOfAScan counts the traffic that the rule is about, and the chart shows that traffic.
func TestTheMinimumOfAScan(t *testing.T) {
	b := newBench(t)
	other := func(f *model.Flow) { f.Category = 105 }
	about := apitypes.Focus{Selection: []apitypes.Term{{Field: "app", Values: []string{"105"}}}}
	big, small := b.rule("fan-out", apitypes.RuleContent{Contacts: 100, Minimum: 100e6, Focus: about}), b.rule("fan-out", apitypes.RuleContent{Contacts: 100, Minimum: 2e6, Focus: about})
	flows := b.talk(user, server, 1e9, minutes(5), minutes(6))
	for i := range 150 {
		flows = append(flows, b.talk(user, fmt.Sprint("198.18.1.", i+20), 1e6/60*8/100, minutes(10), minutes(11), other)...)
	}
	b.put(b.healthy(noon.Add(-time.Hour), last), flows)
	b.check(minutes(15))
	if a := b.list(operator, "open"); len(a) != 0 {
		t.Errorf("it sent 1.5 MB in the chosen traffic: %+v", a)
	}
	b.change(small, "Example", apitypes.RuleContent{Contacts: 100, Minimum: 1.4e6, Focus: about})
	b.change(big, "Example", apitypes.RuleContent{Contacts: 100, Minimum: 1.6e6, Focus: about})
	b.check(minutes(20))
	a := one(t, b.list(operator, "open"))
	if a.Rule.Id != fmt.Sprint(small) || len(a.Focus.Selection) != 2 || a.Focus.Selection[0].Field != "app" || a.Focus.Selection[1].Field != "host" {
		t.Errorf("%+v", a)
	}
}

// TestMoreRangesThanOneQuestion: a range that is not in the answer can still have contact.
func TestMoreRangesThanOneQuestion(t *testing.T) {
	b := newBench(t)
	threatID := b.threat()
	var other int64
	must(t, b.pg.QueryRow(t.Context(), "INSERT INTO watch_range (prefix, class, owner, reason, source) VALUES ('192.0.2.0/24', 'watched', 'example', '', 'flo') RETURNING id").Scan(&other))
	all, chosen := b.rule("contact", apitypes.RuleContent{}), b.rule("contact", apitypes.RuleContent{Ranges: []int64{threatID, other}})
	var flows []model.Flow
	for i := range uint32(perQuestion + 20) {
		p := netip.PrefixFrom(netip.AddrFrom4([4]byte{198, 51, byte(100 + i/256), byte(i)}), 32)
		b.settings.Ranges = append(b.settings.Ranges, model.Range{Number: threatRange + 1 + i, Prefix: p, Parent: model.RangeInternet, Since: noon.AddDate(-1, 0, 0), Site: model.SiteOutside, Scope: model.ScopeInternet, Class: model.ClassThreat | model.ClassInternet})
		flow := b.talk(user, threat, 1e6, minutes(10), minutes(11))
		for k := range flow {
			flow[k].Dst = p.Addr()
			flow[k].DstFacts.Range = threatRange + 1 + i
		}
		flows = append(flows, flow...)
	}
	b.put(b.healthy(noon.Add(-time.Hour), last), b.talk(user, threat, 1e4, noon, minutes(30)), flows)
	if r := b.check(minutes(5)); r.Opened != 2 {
		t.Fatalf("%+v", r)
	}
	if r := b.check(minutes(14)); r.Closed != 0 || r.Problems != 1 {
		t.Errorf("the contact goes on: %+v", r)
	}
	if p := b.problem(all); !strings.Contains(p, "500") {
		t.Errorf("the rule about all ranges says %q", p)
	}
	if p := b.problem(chosen); p != "" {
		t.Errorf("the rule about two ranges says %q", p)
	}
	b.check(minutes(94)) // it looks back to the last run, where there was contact
	if r := b.check(minutes(95)); r.Closed != 2 || r.Problems != 0 {
		t.Errorf("there was no contact for an hour: %+v", r)
	}
}

// TestTheChartOfASilence begins an hour before the last packet.
func TestTheChartOfASilence(t *testing.T) {
	b := newBench(t)
	b.rule("router", apitypes.RuleContent{SilentMinutes: 60})
	b.put(b.healthy(noon.Add(-time.Hour), last, silentFrom(10, 100, r01)))
	b.check(minutes(70))
	if a := one(t, b.list(operator, "open")); !a.Focus.Time.From.Equal(minutes(-50)) {
		t.Errorf("silent since 12:10, and the chart begins at %s", a.Focus.Time.From.Format("15:04"))
	}
}

// TestWhatIsUsualIsAskedOnce: a rule over a short time leaves the hours that a rule over a long time needs.
func TestWhatIsUsualIsAskedOnce(t *testing.T) {
	b := newBench(t)
	b.put(b.healthy(noon, last), b.talk(user, server, 1e6, noon, last))
	b.rule("unusual", apitypes.RuleContent{Times: 2, ForMinutes: 90})
	b.rule("unusual", apitypes.RuleContent{Times: 2, ForMinutes: 5})
	b.check(minutes(95))
	if n := len(b.usual); n != 3 {
		t.Errorf("flo keeps %d hours, want 2 of one rule and 1 of the other", n)
	}
	b.check(minutes(26 * 60))
	for k := range b.usual {
		if k.hour < noon.Unix() {
			t.Error("an hour that no rule can need is still there")
		}
	}
}
