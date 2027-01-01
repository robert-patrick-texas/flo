package query

import (
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/ClickHouse/ch-go/proto"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/counting"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// stored is one record as the table flow holds it, with what a list needs to go on after it.
type stored struct {
	model.Flow
	at    int64 // when it was stored, in seconds
	value int64 // what the list is sorted by
	hash  uint64
}

// recordColumns are the columns of a list of records, in the order of the SELECT.
const recordColumns = "router, domain, toUnixTimestamp64Milli(start) AS start_ms, toUnixTimestamp64Milli(end) AS end_ms, toUnixTimestamp64Milli(exported) AS exported_ms, toUnixTimestamp64Milli(received) AS received_ms, " +
	"toInt64(toUnixTimestamp(stored)) AS stored_s, clock_shift, clock, src_addr, dst_addr, src_port, dst_port, src_range, dst_range, src_site, dst_site, src_scope, dst_scope, src_class, dst_class, src_as, dst_as, " +
	"protocol, tcp_flags, dscp, vrf, next_hop, bytes, packets, in_if, out_if, in_role, category, rule, CAST(router_app, 'String') AS app_name, initiator, tags, mark, leaving, settings"

// columns reads blocks of records.
type columns struct {
	u8   [10]proto.ColUInt8
	u16  [4]proto.ColUInt16
	u32  [15]proto.ColUInt32
	u64  [3]proto.ColUInt64
	i64  [8]proto.ColInt64
	ip   [3]proto.ColIPv6
	app  proto.ColStr
	tags *proto.ColArr[uint32]
}

func (c *columns) result() proto.Results {
	c.tags = new(proto.ColUInt32).Array()
	var r proto.Results
	add := func(name string, d proto.ColResult) { r = append(r, proto.ResultColumn{Name: name, Data: d}) }
	add("router", &c.u32[0])
	add("domain", &c.u32[1])
	for i, n := range []string{"start_ms", "end_ms", "exported_ms", "received_ms", "stored_s", "clock_shift", "clock"} {
		add(n, &c.i64[i])
	}
	add("src_addr", &c.ip[0])
	add("dst_addr", &c.ip[1])
	add("src_port", &c.u16[0])
	add("dst_port", &c.u16[1])
	for i, n := range []string{"src_range", "dst_range", "src_site", "dst_site"} {
		add(n, &c.u32[2+i])
	}
	for i, n := range []string{"src_scope", "dst_scope", "src_class", "dst_class"} {
		add(n, &c.u8[i])
	}
	add("src_as", &c.u32[6])
	add("dst_as", &c.u32[7])
	add("protocol", &c.u8[4])
	add("tcp_flags", &c.u16[2])
	add("dscp", &c.u8[5])
	add("vrf", &c.u32[8])
	add("next_hop", &c.ip[2])
	add("bytes", &c.u64[0])
	add("packets", &c.u64[1])
	add("in_if", &c.u32[9])
	add("out_if", &c.u32[10])
	add("in_role", &c.u8[6])
	add("category", &c.u16[3])
	add("rule", &c.u32[11])
	add("app_name", &c.app)
	add("initiator", &c.u8[7])
	add("tags", c.tags)
	add("mark", &c.u8[8])
	add("leaving", &c.u8[9])
	add("settings", &c.u32[12])
	add("c_v", &c.i64[7])
	add("c_h", &c.u64[2])
	return r
}

func (c *columns) row(i int) stored {
	addr := func(n int) netip.Addr { return netip.AddrFrom16(c.ip[n].Row(i)).Unmap() }
	facts := func(side int) model.Facts {
		return model.Facts{Range: c.u32[2+side].Row(i), Site: c.u32[4+side].Row(i), Scope: model.Scope(c.u8[side].Row(i)), Class: model.Class(c.u8[2+side].Row(i)), AS: c.u32[6+side].Row(i)}
	}
	return stored{at: c.i64[4].Row(i), value: c.i64[7].Row(i), hash: c.u64[2].Row(i), Flow: model.Flow{
		Record: model.Record{Router: c.u32[0].Row(i), Domain: c.u32[1].Row(i), Start: c.i64[0].Row(i), End: c.i64[1].Row(i), Exported: c.i64[2].Row(i), Received: c.i64[3].Row(i), ClockShift: c.i64[5].Row(i), Clock: c.i64[6].Row(i),
			Src: addr(0), Dst: addr(1), SrcPort: c.u16[0].Row(i), DstPort: c.u16[1].Row(i), Protocol: c.u8[4].Row(i), TCPFlags: c.u16[2].Row(i), DSCP: c.u8[5].Row(i), VRF: c.u32[8].Row(i), NextHop: addr(2),
			Bytes: c.u64[0].Row(i), Packets: c.u64[1].Row(i), InIf: c.u32[9].Row(i), OutIf: c.u32[10].Row(i), Leaving: c.u8[9].Row(i) == 1, App: strings.Clone(c.app.Row(i))},
		SrcFacts: facts(0), DstFacts: facts(1), InRole: model.Role(c.u8[6].Row(i)), Category: c.u16[3].Row(i), Rule: c.u32[11].Row(i), Initiator: model.Initiator(c.u8[7].Row(i)),
		Tags: append([]uint32(nil), c.tags.Row(i)...), Mark: model.Mark(c.u8[8].Row(i)), Settings: c.u32[12].Row(i)}}
}

// end describes one end of a record or a conversation, with what the viewer may see.
func (qu *question) end(a netip.Addr, port uint16, f model.Facts, hosts map[netip.Addr]string, as map[uint32]string) apitypes.FlowEnd {
	n, class := f.Range, f.Class
	if qu.reader {
		n, class = qu.ix.shown(n), class.ForReader()
	}
	scope := ""
	if t, err := f.Scope.MarshalText(); err == nil {
		scope = string(t)
	}
	return apitypes.FlowEnd{Address: a.String(), Port: int64(port), Name: hosts[a], Site: qu.ix.ref("site", f.Site), Range: qu.ix.ref("range", n), Scope: scope, Class: class.First().String(), AsNumber: int64(f.AS), AsName: as[f.AS]}
}

// port names the interface that an index meant when the record was sent.
func (ix *index) port(router, index uint32, at int64) apitypes.Ref {
	if x := ix.interfaceAt(router, index, at); x != nil {
		return apitypes.Ref{Kind: "interface", Id: itoa(x.ID), Name: x.Name, Detail: x.Description}
	}
	name := "ifIndex" + itoa(index) // as in the settings: a router can have a real if3 with another index
	if index == 0 {
		name = "The router itself"
	}
	return apitypes.Ref{Kind: "interface", Id: "0", Name: name}
}

func (qu *question) record(s *stored, hosts map[netip.Addr]string, as map[uint32]string) apitypes.FlowRecord {
	ix := qu.ix
	at := func(ms int64) time.Time { return time.UnixMilli(ms).UTC() }
	sent := s.Sent()
	r := apitypes.FlowRecord{Start: at(s.Start), End: at(s.End), Exported: at(s.Exported), Received: at(s.Received), Stored: at(s.at * 1000), ClockShiftMs: s.ClockShift,
		Router: ix.ref("router", s.Router), Domain: int64(s.Domain), Src: qu.end(s.Src, s.SrcPort, s.SrcFacts, hosts, as), Dst: qu.end(s.Dst, s.DstPort, s.DstFacts, hosts, as),
		Protocol: int64(s.Protocol), ProtocolName: protocolName(s.Protocol), TcpFlags: flags(s.TCPFlags), Dscp: int64(s.DSCP), Vrf: int64(s.VRF), Bytes: int64(s.Bytes), Packets: int64(s.Packets),
		InInterface: ix.port(s.Router, s.InIf, sent), OutInterface: ix.port(s.Router, s.OutIf, sent), InRole: s.InRole.String(), Mark: apitypes.FlowRecordMark(s.Mark.String()), WhyMark: ix.whyMark(&s.Flow),
		Category: ix.ref("category", uint32(s.Category)), WhyCategory: ix.whyCategory(&s.Flow), Initiator: apitypes.FlowRecordInitiator(s.Initiator.String()), RouterApp: s.App, SettingsVersion: int64(s.Settings), Tags: []apitypes.Ref{}}
	if !s.NextHop.IsUnspecified() {
		r.NextHop = s.NextHop.String()
	}
	for _, t := range s.Tags {
		if x := ix.tags[t]; x == nil || !x.Disabled {
			r.Tags = append(r.Tags, ix.ref("tag", t))
		}
	}
	return r
}

func flags(f uint16) string {
	out := ""
	for _, x := range []struct {
		bit    uint16
		letter string
	}{{2, "S"}, {16, "A"}, {1, "F"}, {4, "R"}, {8, "P"}, {32, "U"}, {64, "E"}, {128, "C"}} {
		if f&x.bit != 0 {
			out += x.letter
		}
	}
	return out
}

func (ix *index) whyMark(f *model.Flow) string {
	m, r := f.Mark, f.InRole
	source, gateways := ix.gatewaysOf(f.SrcFacts.Site)
	switch {
	case m == model.Extra && f.Impossible():
		return "Its bytes do not fit its packets: no router can have seen that. So it is in no total."
	case m == model.Extra:
		return ix.whyExtra(f)
	case f.Leaving:
		counted := *f
		counted.Leaving = false
		return ix.whyMark(&counted) + " The router measured it as it left, as the settings ask for this interface."
	case m == model.Outside:
		return "It was seen outside the firewall. It adds to the outside totals only."
	case m == model.Counted && r == model.RoleFirewall && f.SrcFacts.Scope.Outside():
		return "It arrived from the firewall, and its source is outside the enterprise."
	case m == model.Counted && r == model.RoleFirewall:
		return "It arrived from the firewall that the site of its source lies behind. So it enters the network here."
	case m == model.Counted && r == model.RoleCloud:
		return "It arrived on an interface that faces a cloud network."
	case m == model.Counted:
		return "It arrived on an interface that faces hosts."
	case counting.Meets(r) && len(gateways) > 0:
		return counting.OnlyFrom(source.Code, gateways...)
	case counting.Meets(r) && !counting.Takes(ix.interfaceAt(f.Router, f.InIf, f.Sent()), f.SrcFacts.Site):
		return "Only what comes from some sites enters at this interface, and this source is at none of them. It has counted where it entered, or no router saw it enter."
	case counting.Meets(r) || r == model.RoleFirewall && f.SrcFacts.Scope.Outside():
		return "Its next hop is another router that counts it."
	case r == model.RoleFirewall && source != nil && counting.TurnsBack(source.Gateways, ix.siteOfRouter(f.Router), f.DstFacts):
		return "It goes to a public address that the firewall of another gateway translates. That firewall turns it back, and there it counts."
	case r == model.RoleFirewall && source != nil && slices.Contains(source.Gateways, ix.siteOfRouter(f.Router)):
		return "It arrived from the firewall that " + source.Code + " lies behind, and nobody had said so yet. To count it, count the stored flows of " + source.Code + " again."
	case r == model.RoleFirewall:
		return "It arrived from the firewall, but its source is inside the enterprise and does not lie behind this firewall. What a firewall turns back has counted where it entered."
	case r == model.RoleWAN:
		return "It arrived from the WAN. The router where it entered counts it."
	case r == model.RoleRouter:
		return "It arrived from another router of the enterprise. The router where it entered counts it."
	case r == model.RoleTunnel:
		return "It arrived through a tunnel. The router where it entered counts it."
	case r == model.RoleNotSet:
		return "Nobody has set the role of the interface that it arrived on. So it is not in any total."
	}
	return "It arrived on an interface that should carry no traffic, or it came from the router itself."
}

// whyExtra says why another record counts, and not this one: the settings ask for one of the two that a router can make of a packet.
func (ix *index) whyExtra(f *model.Flow) string {
	leaves := ix.interfaceAt(f.Router, f.InIf, f.Sent()).Leaving()
	switch {
	case f.Leaving && !leaves:
		return "The router measured it as it left. The record of its arrival decides what counts."
	case f.Leaving && f.Dst.IsMulticast():
		return "It is multicast, and the router measured it as it left. It can leave by several interfaces, so none of these records counts."
	case !f.Leaving && leaves:
		return "What arrives on this interface is measured where it leaves the router. The record of that decides what counts."
	}
	return "This interface was measured at the other end of the router when it came. To count it, count the stored flows of the interface again."
}

// gatewaysOf gives a site and the codes of those whose firewalls it lies behind.
func (ix *index) gatewaysOf(id uint32) (site *model.Site, codes []string) {
	if site = ix.sites[id]; site == nil {
		return nil, nil
	}
	for _, at := range site.Gateways {
		if gateway := ix.sites[at]; gateway != nil {
			codes = append(codes, gateway.Code)
		}
	}
	return site, codes
}

// whyCategory says which evidence the rule used: of a list of values, the one that this record has.
func (ix *index) whyCategory(f *model.Flow) string {
	if f.Rule == model.RuleNone {
		return "No rule matches it."
	}
	x, ok := ix.rules[f.Rule]
	if !ok {
		return "By a rule that has changed since."
	}
	var parts []string
	r := x.rule
	if slices.Contains(r.DSCP, f.DSCP) {
		parts = append(parts, "DSCP "+itoa(f.DSCP))
	}
	if slices.Contains(r.Protocols, f.Protocol) {
		parts = append(parts, protocolName(f.Protocol))
	}
	for _, p := range r.Ports {
		if holds := func(n uint16) bool { return n >= p.From && n <= p.To }; !holds(f.SrcPort) && !holds(f.DstPort) {
			continue
		}
		text := "port " + itoa(p.From)
		if p.To > p.From {
			text = "ports " + itoa(p.From) + " to " + itoa(p.To)
		}
		parts = append(parts, text)
	}
	for _, evidence := range []struct {
		there bool
		what  string
	}{{len(r.RouterApps) > 0, "the application that the router named"}, {len(r.Providers) > 0, "a provider's list"}, {len(r.Labels) > 0, "a label"}, {len(r.Prefixes) > 0, "an address range"}, {len(r.Sites) > 0, "a site"}, {r.Classes != 0, "a class"}, {len(r.Groups) > 0, "a group"}} {
		if evidence.there {
			parts = append(parts, evidence.what)
		}
	}
	text := strings.Join(parts[:min(len(parts), 4)], ", ")
	if text == "" {
		text = "a rule without a test"
	}
	return strings.ToUpper(text[:1]) + text[1:] + " in the category " + x.name
}
