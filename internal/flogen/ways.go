package flogen

import (
	"errors"
	"fmt"

	"github.com/robert-patrick-texas/flo/internal/model"
)

// way is a word of via. A way that the two ends do not have is refused: without a word, the flow would take the usual one.
type way struct {
	set   func(*Via)
	needs string
	fits  func(src, dst *End) bool
}

const publishedWord = "published" // the server is asked for by its public address

var ways = map[string]way{
	"second": {func(v *Via) { v.Second = true }, "a site with a second router at either end",
		func(src, dst *End) bool { return src.second() || dst.second() }},
	"over-lan": {func(v *Via) { v.OverIt = true }, "a sender at a site with a second router",
		func(src, _ *End) bool { return src.second() }},
	"backup": {func(v *Via) { v.Backup = true }, "a site with a tunnel at one end, and what a gateway leads to at the other",
		func(src, dst *End) bool { return src.tunnel() && dst.byGateway() || dst.tunnel() && src.byGateway() }},
	"inet2": {func(v *Via) { v.Inet2 = true }, "one end on the Internet",
		func(src, dst *End) bool { return src.internet() || dst.internet() }},
	"across": {func(v *Via) { v.Across = true }, "a sender on the Internet",
		func(src, _ *End) bool { return src.internet() }},
	"line": {func(v *Via) { v.Direct = true }, "the Internet at one end, and a site with a line of its own at the other",
		func(src, dst *End) bool { return src.internet() && dst.line() || dst.internet() && src.line() }},
	publishedWord: {func(*Via) {}, "a server in a data center, and only in via",
		func(_, dst *End) bool { return dst.at != nil && dst.at.hub != nil }},
}

func (e *End) second() bool { return e.at != nil && e.at.second != nil }
func (e *End) tunnel() bool { return e.at != nil && e.at.tunnel }
func (e *End) dmz() bool    { return e.at.walled() && e.at.Kind != model.FieldSite }
func (e *End) line() bool   { return e.at != nil && e.at.edge != nil && e.at.zones["public"] != nil }
func (e *End) internet() bool {
	return e.at == nil && e.Scope == model.ScopeInternet && e.name != "partner"
}

// byGateway says that a gateway has the end itself, or leads to it.
func (e *End) byGateway() bool {
	return e.at == nil || e.at.inside != nil || e.at.cloudEdge != nil
}

func (v *Via) take(word string, src, dst *End) error {
	if isCenter(word) || word == overServers || word == overWAN || word == overCloud {
		v.Route = append(v.Route, word) // routes has checked them
		return nil
	}
	w, ok := ways[word]
	switch {
	case !ok:
		return fmt.Errorf("there is no way %q", word)
	case !w.fits(src, dst):
		return fmt.Errorf("the way %q needs %s", word, w.needs)
	}
	w.set(v)
	return nil
}

// translated says that the addresses of a zone are those of a router or a firewall, and that no host has one.
func (s *Site) translated(zone string) bool {
	return zone == "nat" || zone == "published" || zone == "tunnel" || zone == "public" && s.hub == nil
}

// possible refuses two ends between which no router of the network sees such a flow.
func (n *Network) possible(client, server *End, s *Spec) error {
	for _, x := range []struct {
		from, to *End
		via      []string
	}{{client, server, s.Via}, {server, client, s.ReplyVia}} {
		if err := n.routes(x.from, x.to, x.via); err != nil {
			return err
		}
	}
	bare := func(e *End) bool {
		return e.at != nil && e.at.Kind == model.FieldSite && e.at.edge == nil && !e.at.walled()
	}
	switch {
	case client == server:
		return errors.New("a flow needs two ends")
	case client.at == nil && server.at == nil:
		return errors.New("one end must be inside the network")
	case client.Scope == model.ScopeNone:
		return errors.New("nothing comes from a multicast group")
	case server.Scope == model.ScopeNone && s.ReplyPackets > 0:
		return errors.New("a multicast group does not answer: leave the reply out")
	case bare(client) && bare(server):
		return errors.New("no router of flo sees it")
	case client.at.walled() && server.Scope == model.ScopeNone:
		return errors.New("a firewall passes no multicast on")
	case client.at.walled() && server.at.walled() && client.at.home == server.at.home:
		return errors.New("the firewall passes it on itself, and no router sees it")
	case client.dmz() && server.at == nil || server.dmz() && client.at == nil:
		return errors.New("the firewall passes it on itself, and no router inside sees it")
	case s.Split && !client.second():
		return errors.New("split needs a client at a site with a second router")
	}
	return nil
}
