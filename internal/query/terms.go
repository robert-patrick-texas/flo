package query

import (
	"context"
	"encoding"
	"fmt"
	"net/http"
	"net/netip"
	"slices"
	"strconv"
	"strings"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/category"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// term is one part of the selection after its values are checked against the settings.
type term struct {
	field    string
	end      string // "", near, far, src or dst
	narrows  bool   // group without an end: it is about the far end, and never decides which end that is
	not      bool
	ids      []uint32       // for a field with numbers, and for words as their number
	words    []string       // router_app
	addrs    []netip.Addr   // host
	prefixes []netip.Prefix // address
	rank     int            // which row of the table of near ends it belongs to: 1 a place, 2 a host, 3 a label, 4 an organization, 5 a range. 0: none
	over     bool           // bytes, packets and seconds: over the number, else under it
	number   uint64
}

var nearRank = map[string]int{"site": 1, "region": 1, "site_kind": 1, "host": 2, "address": 2, "label": 3, "organization": 4, "range": 5}

// maxHostNames is how many addresses one host name may stand for.
const maxHostNames = 100

// resolve checks each term. A thing that is not there, or is disabled, is an error: the page never shows a zero for it.
func (q *Querier) resolve(ctx context.Context, ix *index, v model.Viewer, in []model.Term) ([]term, error) {
	out := make([]term, 0, len(in))
	for _, t := range in {
		end, f, _ := model.FindField(t.Field)
		r := term{field: f.Name, end: end, not: t.Op == apitypes.TermOpNot, rank: nearRank[f.Name]}
		if f.Name == "group" && end == "" {
			r.end, r.narrows = "far", true
		}
		if err := q.values(ctx, ix, v, &r, t); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, nil
}

func (q *Querier) values(ctx context.Context, ix *index, v model.Viewer, r *term, t model.Term) error {
	switch r.field {
	case "bytes", "packets", "seconds":
		n, err := strconv.ParseUint(t.Values[0], 10, 63) // the database compares it as an Int64
		if err != nil || len(t.Values) != 1 {
			return badValue(t.Field, t.Values[0], "Write one whole number, below 9,223,372,036,854,775,808.")
		}
		r.over, r.number = t.Op == apitypes.TermOpOver, n
		return nil
	case "host", "address":
		return q.addresses(ctx, ix, !v.Role.Allows(model.Operator), r, t.Values)
	case "router_app":
		r.words = t.Values
		return nil
	case "carrier":
		for _, w := range t.Values {
			r.ids = append(r.ids, ix.carrier(w)) // 0 for a carrier that is not there: no circuit
			if ix.carrier(w) == 0 {
				return unknown("carrier", w)
			}
		}
		return nil
	}
	for _, w := range t.Values {
		n, err := valueOf(r.field, w)
		if err != nil {
			return err
		}
		if err := ix.exists(v, r.field, n, w); err != nil {
			return err
		}
		r.ids = append(r.ids, n)
	}
	return nil
}

// addresses reads the values of host and address. A prefix that is a known range becomes that range, so that a summary
// can answer. For a reader, a range that he does not see stays a prefix: nothing may tell that there is such a range. A host
// name stands for all of its addresses.
func (q *Querier) addresses(ctx context.Context, ix *index, reader bool, r *term, values []string) error {
	var ranges []uint32
	for _, w := range values {
		if a, err := netip.ParseAddr(w); err == nil && a.Zone() == "" {
			r.addrs = append(r.addrs, a.Unmap())
			continue
		}
		if p, err := netip.ParsePrefix(w); err == nil && r.field == "address" {
			p = p.Masked()
			r.prefixes = append(r.prefixes, p)
			for i := range ix.s.Ranges {
				if x := &ix.s.Ranges[i]; x.Prefix == p && x.Ended == nil && !(reader && x.WatchOnly) {
					ranges = append(ranges, x.Number)
				}
			}
			continue
		}
		if r.field == "host" || strings.ContainsAny(w, "/ :") || q.o.Directory == nil {
			return badValue(r.field, w, "Write an address such as 192.0.2.77.")
		}
		found, err := q.hostsNamed(ctx, w)
		if err != nil {
			return err
		}
		if len(found) == 0 {
			return unknown("host", w)
		}
		r.addrs = append(r.addrs, found...)
	}
	switch {
	case len(r.prefixes) == 0:
		r.field = "host"
	case len(r.addrs) == 0 && len(ranges) == len(r.prefixes):
		r.field, r.ids, r.prefixes = "range", ranges, nil
	default:
		for _, a := range r.addrs {
			r.prefixes = append(r.prefixes, netip.PrefixFrom(a, a.BitLen()))
		}
		r.addrs = nil
	}
	return nil
}

func (q *Querier) hostsNamed(ctx context.Context, name string) ([]netip.Addr, error) {
	found, err := q.o.Directory.FindHosts(ctx, strings.ToLower(name))
	if err != nil {
		return nil, err
	}
	return found[:min(len(found), maxHostNames)], nil
}

// starters are the words of initiator, seen from the near end: 1 to 3.
var starters = []string{"near", "far", "unknown"}

// The kinds of what is no site, beside those of model.SiteKind: the Internet is known, and no gap in the data.
const kindOutside, kindNone = 254, 255

var otherKinds = map[string]uint32{"outside": kindOutside, "none": kindNone}

// wordOf gives the word of a number, or "".
func wordOf(field string, n uint8) string {
	switch {
	case field == "site_kind" && n == kindOutside:
		return "outside"
	case field == "site_kind" && n == kindNone:
		return "none"
	}
	var t encoding.TextMarshaler
	switch field {
	case "site_kind":
		t = model.SiteKind(n)
	case "scope":
		t = model.Scope(n)
	case "role":
		t = model.Role(n)
	default:
		if n < 1 || int(n) > len(starters) {
			return ""
		}
		return starters[n-1]
	}
	w, _ := t.MarshalText() // nothing for a number without a word
	return string(w)
}

// oneOf takes the list of words from the error of a value of internal/model.
func oneOf(err error) string {
	_, words, _ := strings.Cut(err.Error(), "use one of ")
	return "Use one of " + words + "."
}

// valueOf turns the text of a value into a number.
func valueOf(field, w string) (uint32, error) {
	switch field {
	case "initiator":
		i := slices.Index(starters, w)
		if i < 0 {
			return 0, badValue(field, w, "Use one of "+strings.Join(starters, ", ")+".")
		}
		return uint32(i + 1), nil
	case "site_kind":
		if n, ok := otherKinds[w]; ok {
			return n, nil
		}
		var k model.SiteKind
		if err := k.UnmarshalText([]byte(w)); err != nil {
			return 0, badValue(field, w, oneOf(err))
		}
		return uint32(k), nil
	case "scope":
		var s model.Scope
		if err := s.UnmarshalText([]byte(w)); err != nil {
			return 0, badValue(field, w, oneOf(err))
		}
		return uint32(s), nil
	case "role":
		var r model.Role
		if err := r.UnmarshalText([]byte(w)); err != nil {
			return 0, badValue(field, w, oneOf(err))
		}
		return uint32(r), nil
	case "class":
		var c model.Class
		if err := c.UnmarshalText([]byte(w)); err != nil || c == 0 {
			return 0, badValue(field, w, "Use threat, watched, extranet, internal or internet.")
		}
		return uint32(c), nil
	case "dscp":
		if n, ok := markings[strings.ToUpper(w)]; ok {
			return n, nil
		}
	case "service":
		n, ok := parseService(w)
		if !ok {
			return 0, badValue(field, w, "Write a protocol and a port, such as tcp/443.")
		}
		return n, nil
	}
	n, err := strconv.ParseUint(w, 10, 32)
	low, high := uint64(0), maxValue(field)
	if field == "weekday" {
		low = 1
	}
	if err != nil || n < low || n > high {
		next := "Write a number from " + itoa(low) + " to " + itoa(high)
		if field == "dscp" {
			next += ", or a name such as EF or AF41"
		}
		return 0, badValue(field, w, next+".")
	}
	return uint32(n), nil
}

// maxValue is the highest number that a field can have.
func maxValue(field string) uint64 {
	switch field {
	case "port", "app":
		return 65535
	case "protocol":
		return 255
	case "dscp":
		return 63
	case "hour":
		return 23
	case "weekday":
		return 7
	}
	return 1<<32 - 1
}

// exists refuses an ID that names nothing, or a disabled thing.
func (ix *index) exists(v model.Viewer, field string, n uint32, text string) error {
	found, disabled := true, false
	switch field {
	case "site":
		found = ix.sites[n] != nil || (n >= model.SiteOutside && n <= model.SiteNone)
	case "region":
		found = ix.regions[n] != nil || n == 0
	case "label":
		l := ix.labels[n]
		found, disabled = l != nil || n == 0, l != nil && l.Disabled
	case "organization":
		found = ix.orgs[n] != nil || n == 0
	case "range":
		r := ix.ranges[n]
		found = r != nil || ix.providers[n] != nil || (n >= model.RangeInternet && n <= model.RangeNone)
		if r != nil && r.WatchOnly && !v.Role.Allows(model.Operator) {
			found = false // a refusal would say that there is such a range
		}
	case "provider":
		found = ix.providers[n] != nil || n == 0
	case "group":
		g := ix.groups[n]
		found, disabled = g != nil || n == 0, g != nil && g.Disabled
		if g != nil && ix.restricted(g, 0) && !v.Role.Allows(model.Operator) {
			return apitypes.HiddenRanges()
		}
	case "app":
		c := ix.categories[n]
		found, disabled = c != nil || n == uint32(model.Unclassified), c != nil && c.Disabled
	case "tag":
		t := ix.tags[n]
		found, disabled = t != nil, t != nil && t.Disabled
	case "router":
		found = ix.routers[n] != nil
	case "interface":
		found = ix.interfaces[n] != nil
	case "circuit":
		found = ix.circuits[n] != nil || n == 0
	}
	if disabled {
		return apitypes.Problem{Code: "disabled", Status: http.StatusUnprocessableEntity, Title: fmt.Sprintf("The %s in this question is disabled.", strings.ReplaceAll(field, "_", " ")), Next: "Enable it, or choose another one."}
	}
	if !found {
		return unknown(field, text)
	}
	return nil
}

func unknown(field, value string) error {
	return apitypes.Problem{Code: "unknown_name", Status: http.StatusUnprocessableEntity, Title: fmt.Sprintf("There is no %s %q.", strings.ReplaceAll(field, "_", " "), value), Next: "It may have been deleted. Choose another one."}
}

func badValue(field, value, next string) error {
	return apitypes.Invalid(fmt.Sprintf("%q is not a value of %s.", value, spoken(field)), next)
}

// spoken gives the name of a field for the middle of a sentence.
func spoken(field string) string {
	_, f, _ := model.FindField(field)
	title := titles[f.Name]
	switch {
	case title == "":
		return strings.ReplaceAll(field, "_", " ")
	case title == strings.ToUpper(title):
		return title
	}
	return strings.ToLower(title)
}

// A service is one number: the protocol and the port. Protocols without ports have port 0.
func parseService(w string) (uint32, bool) {
	name, port, both := strings.Cut(strings.ToLower(w), "/")
	p, ok := protocolNumber(name)
	if !ok || both != category.HasPorts(p) {
		return 0, false
	}
	if !both {
		return uint32(p) << 16, true
	}
	n, err := strconv.ParseUint(port, 10, 16)
	return uint32(p)<<16 | uint32(n), err == nil
}

func serviceName(n uint32) string {
	p := uint8(n >> 16)
	if !category.HasPorts(p) {
		return strings.ToLower(protocolName(p))
	}
	return strings.ToLower(protocolName(p)) + "/" + strconv.Itoa(int(n&0xffff))
}

// markings are the names of DSCP: RFC 2474, 2597, 3246, 5865 and 8622.
var markings = func() map[string]uint32 {
	m := map[string]uint32{"BE": 0, "DF": 0, "CS0": 0, "LE": 1, "VA": 44, "EF": 46}
	for c := range uint32(7) {
		m["CS"+itoa(c+1)] = 8 * (c + 1)
	}
	for c := range uint32(12) {
		m["AF"+itoa(c/3+1)+itoa(c%3+1)] = 8*(c/3+1) + 2*(c%3+1)
	}
	return m
}()

// dscpName gives "46, EF". A value without a name is its number.
func dscpName(n uint32) string {
	if n == 0 {
		return "0, best effort" // it has three names
	}
	for name, v := range markings {
		if v == n {
			return itoa(n) + ", " + name
		}
	}
	return itoa(n)
}

var protocols = map[uint8]string{1: "ICMP", 2: "IGMP", 4: "IPIP", 6: "TCP", 17: "UDP", 33: "DCCP", 41: "IPv6", 46: "RSVP", 47: "GRE", 50: "ESP", 51: "AH", 58: "ICMPv6", 88: "EIGRP", 89: "OSPF", 103: "PIM", 112: "VRRP", 115: "L2TP", 132: "SCTP", 136: "UDP-Lite"}

func protocolName(p uint8) string {
	if n, ok := protocols[p]; ok {
		return n
	}
	return "protocol-" + strconv.Itoa(int(p))
}

func protocolNumber(name string) (uint8, bool) {
	for p, n := range protocols {
		if strings.EqualFold(n, name) {
			return p, true
		}
	}
	n, err := strconv.ParseUint(strings.TrimPrefix(name, "protocol-"), 10, 8)
	return uint8(n), err == nil
}

// portProtocols are those whose packets have ports.
func portProtocols() (out []uint32) {
	for p := range uint32(256) {
		if category.HasPorts(uint8(p)) {
			out = append(out, p)
		}
	}
	return out
}
