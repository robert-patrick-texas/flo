package tunnels

import (
	"math"
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/flogen"
	"github.com/robert-patrick-texas/flo/internal/format"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/tally"
)

// TestEachConnectionFits: with everything typed as it is, the outside of each connection carries its inside, to the byte of a plain loop.
func TestEachConnectionFits(t *testing.T) {
	w := newWorld(t, nil)
	got, by := w.compare(t.Context())
	if got.Look != 0 || got.Total != 4 || got.Counting || got.CountedTo == nil || got.Info.Coverage.Status != apitypes.CoverageStatusComplete || !got.Info.From.Equal(w.truth.From) || !got.Info.To.Equal(w.truth.To) {
		t.Errorf("%d of %d need a look, counted to %v, %+v", got.Look, got.Total, got.CountedTo, got.Info)
	}
	ports := map[string]func(uint16, uint8) bool{"VPN East": func(own uint16, _ uint8) bool { return own == 4500 }, "VPN West": func(own uint16, _ uint8) bool { return own == 443 }}
	wraps := map[string][]string{"VPN East": {"esp-udp"}, "VPN West": {"udp", "tls"}, "Cloud access": {"udp"}, "Example supplier": {"esp"}}
	hosts := map[string]int64{"VPN East": 25, "VPN West": 30, "Cloud access": 30, "Example supplier": 1} // twice with IPv6
	for name, x := range by {
		c := w.connection(name)
		var in, out float64
		for i := range c.Tunnels {
			mine := ports[name]
			if mine == nil {
				mine = func(uint16, uint8) bool { return true }
			}
			a, b := w.plain(&c.Tunnels[i], mine)
			in, out = in+a, out+b
			if y := x.Tunnels[i]; *y.Outside.In != a || *y.Outside.Out != b || (y.Last == nil) != (a == 0) {
				t.Errorf("%s, tunnel %d: %v and %v, and not %v and %v; last %v", name, i, *y.Outside.In, *y.Outside.Out, a, b, y.Last)
			}
		}
		if x.Fit != "fits" || *x.Outside.In != in || *x.Outside.Out != out || len(x.Findings) != 0 {
			t.Errorf("%s: %s, %v in and %v out, and not %v and %v: %s %+v", name, x.Fit, *x.Outside.In, *x.Outside.Out, in, out, x.Text, x.Findings)
		}
		if *x.Added < 50 || *x.Added > 110 || !strings.HasPrefix(x.Text, "Outside "+format.Amount(in+out, apitypes.MeasureBytes)+". Good: ") || !strings.Contains(x.Text, " bytes to a packet on average: ") || *x.Addresses != 2*hosts[name] {
			t.Errorf("%s adds %v bytes to a packet, for %d addresses: %s", name, *x.Added, *x.Addresses, x.Text)
		}
		for i, wrap := range wraps[name] {
			if len(x.Wraps) != len(wraps[name]) || string(x.Wraps[i].Wrap) != wrap {
				t.Errorf("%s is wrapped as %+v", name, x.Wraps)
				break
			}
		}
		if site := c.Site; site != 0 { // what a person sends comes out of the tunnel
			for _, s := range w.settings.Sites {
				if want := w.truth.Sites[s.Code]; s.ID == site && (*x.Inside.In != float64(want.Out.Bytes) || *x.Inside.Out != float64(want.In.Bytes) || *x.Inside.PacketsIn != float64(want.Out.Packets)) {
					t.Errorf("%s has %v in and %v out inside, and not %+v", name, *x.Inside.In, *x.Inside.Out, want)
				}
			}
		}
	}
	w.overTime(by)
	w.limits()
	w.missing()
	w.notYet()
	w.byHour()
}

// overTime: the connection that the question names has points, and they are its amounts again.
func (w *world) overTime(all map[string]*apitypes.ConnectionCompared) {
	c := w.connection("Cloud access")
	got, err := w.Compare(w.t.Context(), reader, apitypes.ConnectionsCompare{Time: w.period, Connection: int64(c.ID)})
	must(w.t, err)
	if len(got.Items) != 1 || got.Total != 1 || got.Step != 300 || !got.Start.Equal(w.truth.From) {
		w.t.Fatalf("%d connections, points of %d seconds from %v", len(got.Items), got.Step, got.Start)
	}
	x, sum := got.Items[0], func(list []*float64) (bytes float64) {
		for _, v := range list {
			bytes += *v * 300 / 8
		}
		return math.Round(bytes)
	}
	if sum(x.Points.In) != *x.Inside.In || sum(x.Points.Out) != *x.Inside.Out || len(x.Points.In) != 2 {
		w.t.Errorf("the points inside have %v and %v bytes, and not %v and %v", sum(x.Points.In), sum(x.Points.Out), *x.Inside.In, *x.Inside.Out)
	}
	for i, y := range x.Tunnels {
		if sum(y.Points.In) != *y.Outside.In || sum(y.Points.Out) != *y.Outside.Out || *y.Outside.In != *all["Cloud access"].Tunnels[i].Outside.In {
			w.t.Errorf("the points of the tunnel %d have %v and %v bytes, and not %v and %v", i, sum(y.Points.In), sum(y.Points.Out), *y.Outside.In, *y.Outside.Out)
		}
	}
	_, err = w.Compare(w.t.Context(), reader, apitypes.ConnectionsCompare{Time: w.period, Connection: 9999})
	if p, _ := err.(apitypes.Problem); p.Code != "not_found" {
		w.t.Errorf("a connection that is not there: %v", err)
	}
}

// limits: an admin changes a number, and the page judges anew.
func (w *world) limits() {
	w.settings.CheckLimits = map[model.LimitKey]int64{model.LimitESPUDPHigh: 0, model.LimitESPUDPLow: 0, model.LimitTunnelOver: 0}
	got, by := w.compare(w.t.Context())
	if x := by["VPN East"]; x.Fit != "more" || got.Items[0].Connection.Name != "Cloud access" && got.Items[0].Connection.Name != "VPN East" {
		w.t.Errorf("with 0 bytes expected, VPN East %s: %s", x.Fit, x.Text)
	}
	w.settings.CheckLimits = nil
}

// missing: a gateway has a second address that nobody typed, and a connector has the wrong other end.
func (w *world) missing() {
	west, access := w.connection("VPN West"), w.connection("Cloud access")
	all, other := west.Tunnels[0].Outside, access.Tunnels[1].Other
	west.Tunnels[0].Outside = all[1:]
	access.Tunnels[1].Other = nil
	w.count()
	got, by := w.compare(w.t.Context())
	if x := by["VPN West"]; x.Fit != "less" || !strings.Contains(x.Text, "is missing outside") || !strings.Contains(x.Next, "second gateway address") || *x.Outside.In == 0 {
		w.t.Errorf("without its IPv4 gateway VPN West %s: %s %s", x.Fit, x.Text, x.Next)
	}
	// The connector at DC2 dials out from a port that says nothing, so its traffic is not to be told apart.
	if x := by["Cloud access"]; x.Fit != "not-apart" || x.Outside.In != nil || x.Expected != nil || len(x.Tunnels) != 2 || x.Tunnels[0].Outside.In != nil || x.Inside.In == nil {
		w.t.Errorf("without the other end Cloud access %s: %s", x.Fit, x.Text)
	}
	if got.Look != 2 {
		w.t.Errorf("%d need a look, want 2", got.Look)
	}
	west.Tunnels[0].Outside, access.Tunnels[1].Other = all, other
	w.count()
}

// notYet: the outside is not counted, or by other tunnels, or not up to the end of the period.
func (w *world) notYet() {
	table, err := w.settings.Tunnels()
	must(w.t, err)
	until := uint32(w.truth.To.Unix())
	w.said(tally.State{Until: until, Rule: table.Mark() + 1})
	got, by := w.compare(w.t.Context())
	if x := by["VPN East"]; !got.Counting || x.Fit != "not-counted" || x.Outside.In != nil || *x.Inside.In == 0 || got.Look != 0 {
		w.t.Errorf("while the stored days are counted again: %v, %s, %d", got.Counting, x.Fit, got.Look)
	}
	w.said(tally.State{Until: until, Rule: table.Mark()})
	if got, by = w.compare(w.t.Context()); got.Info.To != w.truth.To.Add(-5*time.Minute) || by["VPN East"].Fit != "fits" {
		w.t.Errorf("counted to %v, the period ends at %v, and VPN East %s", got.CountedTo, got.Info.To, by["VPN East"].Fit)
	}
	w.said(tally.State{Taken: w.batch + 1, Oldest: uint32(w.truth.From.Unix()), Until: until, Rule: table.Mark()})
	if _, by = w.compare(w.t.Context()); by["VPN East"].Fit != "not-counted" {
		w.t.Errorf("a batch that is being counted touches all of it, and VPN East %s", by["VPN East"].Fit)
	}
	w.count()
}

// byHour: the steps of 5 minutes are gone, and those of an hour answer, over whole hours. The routers were silent for most of it, so nothing is called too little.
func (w *world) byHour() {
	w.run("TRUNCATE TABLE tunnel_5m")
	table, err := w.settings.Tunnels()
	must(w.t, err)
	w.said(tally.State{Until: uint32(w.truth.To.Add(3 * time.Hour).Unix()), Rule: table.Mark()})
	got, err := w.asked(2*time.Hour).Compare(w.t.Context(), reader, apitypes.ConnectionsCompare{Time: model.TimeRange{From: w.truth.From.Add(-30 * time.Minute), To: w.truth.From.Add(80 * time.Minute)}})
	must(w.t, err)
	if i := got.Info; i.Resolution != apitypes.InfoResolutionHour || !i.From.Equal(w.truth.From.Add(-time.Hour)) || !i.To.Equal(w.truth.From.Add(time.Hour)) {
		w.t.Errorf("by the hour from %v to %v, by %s", i.From, i.To, i.Resolution)
	}
	for _, x := range got.Items {
		if x.Fit != "not-measured" || x.Tunnels[0].Last == nil || !x.Tunnels[0].Last.Equal(w.truth.From) {
			w.t.Errorf("%s: %s, last %v", x.Connection.Name, x.Fit, x.Tunnels[0].Last)
		}
	}
	w.count()
}

// TestAPoolThatComesInElsewhere: the site of the pool names DC1 alone. What comes in at DC2 does not count, and flo says where and how much.
func TestAPoolThatComesInElsewhere(t *testing.T) {
	w := newWorld(t, func(s *model.Settings) {
		for i := range s.Sites {
			if s.Sites[i].Code == "ACCESS" {
				s.Sites[i].Gateways = s.Sites[i].Gateways[:1]
			}
		}
	})
	_, by := w.compare(t.Context())
	x := by["Cloud access"]
	kept := 0.0
	for i := range w.flows {
		if f := &w.flows[i]; f.SrcFacts.Site == w.siteOf("ACCESS").ID && f.Mark == model.Kept && f.InRole == model.RoleFirewall {
			kept += float64(f.Bytes)
		}
	}
	if len(x.Findings) != 1 || kept == 0 {
		t.Fatalf("%s, %+v; %v bytes are kept", x.Fit, x.Findings, kept)
	}
	if f := x.Findings[0]; f.Kind != "other-gateway" || f.Site.Name != "DC2" || *f.Bytes != kept || !strings.HasPrefix(f.Text, "Also comes in at DC2: ") || f.Next != "Add DC2 to the gateways of the site ACCESS." {
		t.Errorf("%+v, and %v bytes are kept", f, kept)
	}
	if by["VPN East"].Fit != "fits" || len(by["VPN East"].Findings) != 0 {
		t.Errorf("VPN East: %+v", by["VPN East"])
	}
}

// TestASilentRouterIsNoFinding: the Internet router of DC2 did not send. So the outside of what ends there is not known, and it is never called too little.
func TestASilentRouterIsNoFinding(t *testing.T) {
	w := newWorld(t, nil, flogen.Fault{Kind: "silent", Router: "dc2-inet-r01"})
	_, by := w.compare(t.Context())
	for name, want := range map[string]string{"VPN East": "fits", "VPN West": "not-measured", "Cloud access": "not-measured", "Example supplier": "not-measured"} {
		x := by[name]
		if string(x.Fit) != want || want == "not-measured" && (x.Outside.In != nil || !strings.Contains(x.Text, "dc2-inet-r01") || x.Inside.In == nil) {
			t.Errorf("%s: %s, %s", name, x.Fit, x.Text)
		}
	}
}

// TestNoConnection: an empty page is no error, and a network without a router outside says so.
func TestNoConnection(t *testing.T) {
	w := newWorld(t, func(s *model.Settings) {
		for i := range s.Interfaces {
			if s.Interfaces[i].Role == model.RoleOutside {
				s.Interfaces[i].Role = model.RoleRouter
			}
		}
	})
	_, by := w.compare(t.Context())
	if x := by["VPN East"]; x.Fit != "not-measured" || !strings.Contains(x.Text, "No router outside the firewall at DC1") {
		t.Errorf("%s: %s", x.Fit, x.Text)
	}
	w.settings.Connections = nil
	if got, _ := w.compare(t.Context()); len(got.Items) != 0 || got.Counting || got.Look != 0 {
		t.Errorf("%+v", got)
	}
}
