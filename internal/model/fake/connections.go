package fake

import (
	"math"
	"slices"
	"strings"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/format"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// Connections are two VPNs of which one lacks a part outside, one whose address carries other traffic too, a service with three tunnels at three
// sites, and a partner with a main and a backup tunnel.
func Connections() []apitypes.Connection {
	made, changed := Start.Add(14*time.Hour), Start.AddDate(0, 0, 19).Add(14*time.Hour)
	add := func(id int64, name string, kind apitypes.ConnectionKind, site int64, inside string, hides bool, tunnels ...apitypes.Tunnel) apitypes.Connection {
		c := apitypes.Connection{Id: id, Revision: 3, Name: name, Kind: kind, Ranges: []string{}, Inside: []string{inside}, Hides: hides, Tunnels: tunnels, Source: "flo", CreatedAt: made, UpdatedAt: changed, UpdatedBy: "Example Admin"}
		if site == 0 {
			c.Ranges = c.Inside
			return c
		}
		c.SiteId, c.Site = &site, ref("site", site, name)
		return c
	}
	tunnel := func(id, center int64, use apitypes.TunnelUse, outside string, other ...string) apitypes.Tunnel {
		at := firstCenter + center - 1
		return apitypes.Tunnel{Id: id, Outside: []string{outside}, OtherEnd: other, EndsAtId: &at, EndsAt: ref("site", at, "DC"+string(rune('0'+center))), Use: use}
	}
	cloud := func(id, center int64, outside string) apitypes.Tunnel {
		t := tunnel(id, center, "any", outside)
		t.ProviderId, t.Provider = new(int64(1304)), ref("provider", 1304, "Cloudflare")
		return t
	}
	return []apitypes.Connection{
		add(101, "VPN East", "vpn", firstSite+60, "198.18.200.0/21", false, tunnel(101, 1, "any", "203.0.113.90")),
		add(102, "VPN West", "vpn", firstSite+61, "198.18.208.0/21", false, tunnel(102, 2, "any", "203.0.113.106")),
		add(103, "VPN South", "vpn", firstSite+62, "198.18.216.0/22", false, tunnel(103, 3, "any", "203.0.113.122")),
		add(104, "Cloud access", "zero-trust", firstSite+63, "100.64.16.0/20", false, cloud(104, 1, "203.0.113.91"), cloud(105, 2, "203.0.113.107"), cloud(106, 4, "203.0.113.139")),
		add(105, "Example partner", "partner", 0, "192.0.2.40/32", true, tunnel(107, 1, "main", "203.0.113.92", "198.51.100.44"), tunnel(108, 2, "backup", "203.0.113.108", "198.51.100.44")),
	}
}

// judged is what flo says of one of them. The rates are bits a second, over the whole period.
type judged struct {
	fit             apitypes.ConnectionComparedFit
	outside, inside float64
	added           float64
	wrap            apitypes.TunnelWrapWrap
	addresses       int64
	shares          []float64 // of each tunnel
	text, next      string
	findings        []apitypes.TunnelFinding
}

// Compare says of each connection whether its outside carries its inside, or of the one that is named, with its points.
func (q Querier) Compare(in apitypes.ConnectionsCompare) (*apitypes.ConnectionsCompared, error) {
	info, err := q.info(in.Time, model.Settled(q.Clock.Now()))
	if err != nil {
		return nil, err
	}
	night := q.Clock.Now().UTC().Truncate(24 * time.Hour).Add(2*time.Hour + 14*time.Minute)
	all := map[int64]judged{
		101: {"fits", 412e6, 381e6, 71, "esp-udp", 1204, []float64{1}, "Outside %s. %g The tunnel adds 71 bytes to a packet on average: ESP in UDP.", "", nil},
		102: {"less", 174e6, 341e6, 0, "esp-udp", 987, []float64{1}, "47% is missing outside: flo saw %s. %g", "Is there a second gateway address, or another port? Or a router outside that does not send?", nil},
		103: {"not-apart", 0, 52e6, 0, "", 140, []float64{1}, "That address carries other traffic too, so the outside is not known.", "Type the other end of the tunnel, or its port.", nil},
		104: {"more", 64e6, 39e6, 0, "udp", 214, []float64{0.61, 0.27, 0.12}, "More goes through the gateway than comes out inside: flo saw %s. %g", "What the firewall handles alone crosses no router inside. A provider that ends connections itself sends other packets inside, so the two can differ more.",
			[]apitypes.TunnelFinding{{Kind: "other-gateway", Site: ref("site", firstCenter+3, "DC4"), Bytes: new(20e6 / 8 * float64(info.SecondsIn)), Text: "Also comes in at DC4: 20 Mbps that flo does not count there.", Next: "Add DC4 to the gateways of the site Cloud access."}}},
		105: {"fits", 22e6, 20e6, 55, "esp", 1, []float64{0, 1}, "Outside %s. %g The tunnels add 55 bytes to a packet on average: ESP.", "",
			[]apitypes.TunnelFinding{{Kind: "backup-carries", Tunnel: 108, Since: &night, Bytes: new(22e6 / 8 * float64(info.SecondsIn)), Text: "The backup carries the traffic, since " + night.Format("Jan 2, 15:04") + ".", Next: "Look at the main tunnel."}}},
	}
	out := &apitypes.ConnectionsCompared{Items: []apitypes.ConnectionCompared{}, Info: info, CountedTo: new(info.To), Limits: slices.DeleteFunc(model.Limits{}.List(), func(x apitypes.CheckLimit) bool {
		return slices.Contains([]string{"router-days", "bytes-low", "bytes-high"}, x.Key)
	})}
	points := 0
	if in.Connection != 0 {
		points = 24
		out.Start, out.Step = info.From, int64(info.To.Sub(info.From).Seconds())/int64(points)
	}
	for _, c := range Connections() {
		if in.Connection != 0 && in.Connection != c.Id {
			continue
		}
		x := all[c.Id].compared(c, float64(info.SecondsIn), points)
		if x.Fit != "fits" || len(x.Findings) > 0 {
			out.Look++
		}
		out.Items = append(out.Items, x)
	}
	if len(out.Items) == 0 {
		return nil, apitypes.NotFound("connection")
	}
	// Those to look at first.
	slices.SortStableFunc(out.Items, func(a, b apitypes.ConnectionCompared) int { return calm(a) - calm(b) })
	out.Total = int64(len(out.Items))
	return out, nil
}

func calm(x apitypes.ConnectionCompared) int {
	if x.Fit == "fits" && len(x.Findings) == 0 {
		return 1
	}
	return 0
}

const packet = 700 // bytes of a packet inside

func (j judged) compared(c apitypes.Connection, seconds float64, points int) apitypes.ConnectionCompared {
	x := apitypes.ConnectionCompared{Connection: ref("connection", c.Id, c.Name), Kind: c.Kind, Fit: j.fit, Text: j.text, Next: j.next, Inside: ways(j.inside*seconds/8, packet), Wraps: []apitypes.TunnelWrap{},
		Addresses: &j.addresses, Findings: j.findings, Tunnels: []apitypes.TunnelCompared{}, Points: overTime(j.inside, points)}
	if x.Findings == nil {
		x.Findings = []apitypes.TunnelFinding{}
	}
	known := j.fit != "not-apart"
	if known {
		bytes := j.outside * seconds / 8
		x.Outside = ways(bytes, packet+70)
		x.Wraps = append(x.Wraps, apitypes.TunnelWrap{Wrap: j.wrap, Bytes: math.Round(bytes), Packets: math.Round(bytes / (packet + 70)), Share: 1})
		x.Expected = &struct {
			High float64 `json:"high"`
			Low  float64 `json:"low"`
		}{math.Round(j.inside * seconds / 8 * 1.38), math.Round(j.inside * seconds / 8 * 0.97)}
		amount := func(b float64) string { return format.Amount(b, apitypes.MeasureBytes) }
		x.Text = strings.NewReplacer("%s", amount(bytes), "%g", "Good: "+amount(x.Expected.Low)+" to "+amount(x.Expected.High)+".").Replace(x.Text)
	}
	if j.added > 0 {
		x.Added = &j.added
	}
	for i, t := range c.Tunnels {
		way := apitypes.TunnelCompared{Tunnel: t.Id}
		if known {
			part := j.outside * j.shares[i]
			way.Outside, way.ShareIn, way.ShareOut, way.Points = ways(part*seconds/8, packet+70), &j.shares[i], &j.shares[i], overTime(part, points)
			way.Last = new(Start.AddDate(0, 0, 25).Add(14*time.Hour + 55*time.Minute))
			if part == 0 {
				way.Last = new(Start.AddDate(0, 0, 25).Add(2*time.Hour + 14*time.Minute))
			}
		}
		x.Tunnels = append(x.Tunnels, way)
	}
	return x
}

// ways parts an amount in the usual shares of the two directions.
func ways(bytes, size float64) apitypes.BothWays {
	in, out := math.Round(bytes*inShare), math.Round(bytes*(1-inShare))
	return apitypes.BothWays{In: &in, Out: &out, PacketsIn: new(math.Round(in / size)), PacketsOut: new(math.Round(out / size))}
}

func overTime(rate float64, points int) (out apitypes.WaysOverTime) {
	for i := range points {
		h := rate * (0.6 + 0.4*math.Sin(2*math.Pi*float64(i)/float64(points)))
		out.In, out.Out = append(out.In, new(math.Round(h*inShare))), append(out.Out, new(math.Round(h*(1-inShare))))
	}
	return out
}
