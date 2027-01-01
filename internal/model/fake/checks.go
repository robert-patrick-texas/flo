package fake

import (
	"fmt"

	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// Proposals are three lines of s05-wan-r01, which the router measures only as their traffic leaves.
func Proposals() []apitypes.MeasuredProposal {
	var out []apitypes.MeasuredProposal
	for i, x := range []struct {
		id   int64
		name string
		role apitypes.InterfaceRole
	}{{509, "Te0/0/0", "wan"}, {1510, "Te0/0/2", "firewall"}, {1511, "Tu100", "tunnel"}} {
		out = append(out, apitypes.MeasuredProposal{Interface: ref("interface", x.id, x.name), Router: ref("router", 305, "s05-wan-r01"), Site: ref("site", firstSite+4, "S05"), Role: x.role,
			Measured: "arriving", Propose: "leaving", Leaving: int64(48_210 / (i + 1)), Why: "The router reports this traffic only as it leaves. So nothing of it counts yet."})
	}
	return out
}

// checked is one router of the page First week. fix and unknown say which of its eight checks are not good.
type checked struct {
	router int64
	name   string
	site   apitypes.Ref
	day    int64
	fix    map[string]apitypes.RouterCheck
	bytes  string // in percent of what its interfaces counted. "": it has no counters yet
}

// RouterChecks are five new routers, of which two need a fix, and with all one more that is not new.
func (q Querier) RouterChecks(all bool, router int64) *apitypes.RouterChecksList {
	dc1 := ref("site", firstCenter, "DC1")
	list := []checked{
		{305, "s05-wan-r01", ref("site", firstSite+4, "S05"), 1, map[string]apitypes.RouterCheck{
			"timeouts": {Text: "30 minutes, not 60 seconds", Next: "Long flows arrive late. Set the active timeout to 60 seconds.", Lines: apitypes.RouterLines{
				IosXe: "flow monitor FLO-V4\n cache timeout active 60\nflow monitor FLO-V6\n cache timeout active 60",
				Junos: "set services flow-monitoring version-ipfix template FLO-V4 flow-active-timeout 60\nset services flow-monitoring version-ipfix template FLO-V6 flow-active-timeout 60"}},
			"roles": {Text: "3 proposals", Next: "The router reports the traffic of 3 interfaces only as it leaves. Confirm where they are measured."}}, ""},
		{306, "s06-wan-r01", ref("site", firstSite+5, "S06"), 1, map[string]apitypes.RouterCheck{"fields": {Text: "No input interface", Next: "Without it nothing counts. Add the input interface to the flow record.", Lines: apitypes.RouterLines{
			IosXe: "flow record FLO-V4\n match interface input", Junos: "set services flow-monitoring version-ipfix template FLO-V4 ipv4-template"}}}, ""},
		{401, "dc1-wan-r01", dc1, 3, nil, "98"}, {402, "dc2-wan-r01", ref("site", firstCenter+1, "DC2"), 3, nil, "97"}, {301, "s01-wan-r01", ref("site", firstSite, "S01"), 6, nil, "99"},
		{302, "s02-wan-r01", ref("site", firstSite+1, "S02"), 26, nil, "98"},
	}
	limits := model.Limits{}
	out := &apitypes.RouterChecksList{Items: []apitypes.RouterChecks{}, Limits: limits.List(model.LimitRouterDays, model.LimitBytesLow, model.LimitBytesHigh)}
	for _, x := range list {
		shown := x.day <= limits.Of(model.LimitRouterDays) || len(x.fix) > 0
		if router != 0 && router != x.router || router == 0 && !shown && !all {
			continue
		}
		if len(x.fix) > 0 {
			out.Fix++
		}
		out.Items = append(out.Items, apitypes.RouterChecks{Router: ref("router", x.router, x.name), Site: x.site, AcceptedAt: q.Clock.Now().Add(-time.Duration(x.day) * 24 * time.Hour).UTC(), Day: x.day, Shown: shown, Checks: x.checks(limits)})
	}
	out.Total = int64(len(out.Items))
	return out
}

func (x checked) checks(limits model.Limits) (out []apitypes.RouterCheck) {
	for _, c := range []apitypes.RouterCheck{{Id: "sends", Text: "Sends now"}, {Id: "fields", Text: "No field is missing"}, {Id: "timeouts", Text: "60 and 15 seconds"}, {Id: "clock", Text: "Right"}, {Id: "loss", Text: "Nothing is lost"},
		{Id: "roles", Text: "Each interface has a role"}, {Id: "counted-once", Text: "No mistake among the conversations that began and ended in this hour"}, {Id: "bytes"}} {
		c.State = "good"
		if wrong, ok := x.fix[string(c.Id)]; ok {
			wrong.Id, wrong.State = c.Id, "fix"
			c = wrong
		}
		if c.Id == "bytes" {
			c.Text = fmt.Sprintf("%s%% of what its interfaces counted. Good: %d to %d%%", x.bytes, limits.Of(model.LimitBytesLow), limits.Of(model.LimitBytesHigh))
			if x.bytes == "" {
				c.State, c.Text, c.Next = "unknown", "No counters yet", "Give the router an SNMP credential. Or let vakr supply its counters."
			}
		}
		out = append(out, c)
	}
	return out
}

// CountedOnce has one finding of each kind, with what would mend it.
func (q Querier) CountedOnce() *apitypes.CountedOnce {
	hour := q.Clock.Now().UTC().Truncate(time.Hour)
	dc1, dc2, dc3, dc4 := ref("site", firstCenter, "DC1"), ref("site", firstCenter+1, "DC2"), ref("site", firstCenter+2, "DC3"), ref("site", firstCenter+3, "DC4")
	pool := ref("site", firstSite+59, "S60")
	return &apitypes.CountedOnce{From: new(hour.Add(-time.Hour)), To: &hour, OneIn: 64, Conversations: 18_250, Total: 2, Items: []apitypes.CountedOnceFinding{
		{Kind: "twice", Interface: ref("interface", 704, "Te0/0/1"), Router: ref("router", 402, "dc2-wan-r01"), Site: dc2, Role: "hosts", Share: 0.38, Bytes: 91_234_567_890,
			Sources: []apitypes.Ref{ref("site", firstSite, "S01"), ref("site", firstSite+13, "S14"), ref("site", firstSite+21, "S22")}, Text: "38% of what counts here has counted already, most of it at S01, S14 and S22.",
			Next: "It crosses the server network from DC1. Let it count only sources at DC1, DC2 and DC3.", Mend: apitypes.CountedOnceMend{Field: "only_sites", Sites: []apitypes.Ref{dc1, dc2, dc3}}},
		{Kind: "nowhere", Interface: ref("interface", 707, "Te0/0/0"), Router: ref("router", 404, "dc4-wan-r01"), Site: dc4, Role: "firewall", Share: 1, Bytes: 9_012_345_678,
			Sources: []apitypes.Ref{pool}, Text: "About 20 Mbps from S60 count nowhere.",
			Next: "This pool comes in at DC4 too. Let S60 lie behind DC1, DC2 and DC4.", Mend: apitypes.CountedOnceMend{Field: "behind_ids", Site: pool, Sites: []apitypes.Ref{dc1, dc2, dc4}}},
	}}
}

// Limits gives the numbers by which flo judges, with some of them changed.
func Limits(in []apitypes.CheckLimitInput) (*apitypes.CheckLimits, error) {
	change := map[model.LimitKey]*int64{}
	for _, x := range in {
		change[model.LimitKey(x.Key)] = x.Value
	}
	l, err := model.Limits{}.Change(change)
	if err != nil {
		return nil, err
	}
	all := l.List()
	return &apitypes.CheckLimits{Items: all, Total: int64(len(all)), Revision: int64(min(1, len(in)))}, nil
}
