package tui

import (
	"cmp"
	"fmt"
	"net/url"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/format"
)

// host is the page of one address: what it is, how much it moves, whom it talks to, and what it serves.
type host struct {
	address string
	lists   lists
}

func (o *host) ready() *lists {
	if o.lists.all == nil {
		o.lists.all = []ranked{newRanked("talks", "far.host", "Talks to"), newRanked("apps", "app", ""), newRanked("ports", "service", "")}
	}
	return &o.lists
}

func (o host) clone() screen {
	o.lists = o.lists.clone()
	return &o
}

func (o *host) asks(s selection) []question {
	return append([]question{post("page", "/hosts/"+url.PathEscape(o.address), s.focus(), new(apitypes.HostPage), s.every()), s.chart("time", apitypes.Query{Kind: apitypes.QueryKindSeries})}, o.ready().asks(s, 20)...)
}

func (o *host) press(m *Model, key string) (tea.Cmd, bool) { return o.ready().press(m, key) }
func (*host) keys() string                                 { return "Tab next list  Enter narrow  o open host" }

func (o *host) draw(m *Model, w, h int) []string {
	out := []string{strong(cut("Host "+m.selection.choices[0].label, w))}
	if a, words := got[apitypes.HostPage](m, "page"); a != nil {
		out = append(out, m.what(a, w)...)
	} else {
		out = append(out, wrap(words, w)...)
	}
	if a, words := got[apitypes.Answer](m, "time"); a != nil {
		out = append(out, m.traffic(a, w, max(2, h/5))...)
	} else {
		out = append(out, wrap(words, w)...)
	}
	out = append(out, "")
	return append(out, o.ready().draw(m, w, h-len(out))...)
}

// what says what an address is.
func (m *Model) what(a *apitypes.HostPage, w int) []string {
	x := a.About
	parts := []string{x.Address, "site " + cmp.Or(x.Site.Name, "not known"), "range " + cmp.Or(x.Range.Name, "not known")}
	for _, more := range [][2]string{{"label ", x.Label.Name}, {"organization ", x.Organization.Name}, {"provider ", x.Provider.Name}, {"", x.AsName}} {
		if more[1] != "" {
			parts = append(parts, more[0]+more[1])
		}
	}
	first, last := cmp.Or(a.FirstSeen, x.FirstSeen), cmp.Or(a.LastSeen, x.LastSeen)
	second := []string{x.Scope, x.Class, "talks to " + format.Plural(a.Hosts, "host")}
	if !first.IsZero() {
		second = append(second, "seen since "+m.moment(first))
	}
	if !last.IsZero() {
		second = append(second, "last "+m.moment(last))
	}
	out := []string{cut(strings.Join(parts, ", "), w), cut(strings.Join(second, ", "), w)}
	var serves, fresh []string
	for _, s := range a.Serves {
		serves = append(serves, fmt.Sprintf("%s to %s", service(s.Protocol, s.Port), format.Plural(s.Clients, "client")))
	}
	for _, r := range a.New {
		fresh = append(fresh, r.Name)
	}
	if len(serves) > 0 {
		out = append(out, cut("Serves "+strings.Join(serves, ", "), w))
	}
	if len(fresh) > 0 {
		out = append(out, cut("New in this period: "+strings.Join(fresh, ", "), w))
	}
	if len(x.Notes) > 0 {
		out = append(out, cut("! "+strings.Join(x.Notes, " "), w))
	}
	return out
}

func service(protocol, port int64) string {
	name := map[int64]string{6: "tcp", 17: "udp", 1: "icmp", 58: "icmpv6"}[protocol]
	return fmt.Sprintf("%s/%d", cmp.Or(name, fmt.Sprintf("protocol %d", protocol)), port)
}
