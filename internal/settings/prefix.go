package settings

import (
	"fmt"
	"net/netip"
	"slices"
	"strings"
	"time"
)

// maxPieces is how many prefixes one range of addresses may become. The worst case of IPv4 is 62.
const maxPieces = 256

// ParseRange reads 192.0.2.0/24, one address, or a first and a last address with a dash, which becomes prefixes. The
// error says what would be right.
func ParseRange(text string) ([]netip.Prefix, error) {
	text = strings.TrimSpace(text)
	if from, to, dash := strings.Cut(text, "-"); dash {
		a, err1 := netip.ParseAddr(strings.TrimSpace(from))
		b, err2 := netip.ParseAddr(strings.TrimSpace(to))
		if err1 != nil || err2 != nil || a.Zone()+b.Zone() != "" {
			return nil, fmt.Errorf("%q is not a range of addresses, such as 192.0.2.10-192.0.2.20", text)
		}
		return span(a.Unmap(), b.Unmap())
	}
	p, err := netip.ParsePrefix(text)
	if err != nil {
		a, err := netip.ParseAddr(text)
		if err != nil || a.Zone() != "" {
			return nil, fmt.Errorf("%q is not a prefix, such as 192.0.2.0/24", text)
		}
		a = a.Unmap()
		return []netip.Prefix{netip.PrefixFrom(a, a.BitLen())}, nil
	}
	if p.Addr().Is4In6() {
		return nil, fmt.Errorf("%s is an IPv4 address in the form of IPv6: write it as IPv4", text)
	}
	if p.Masked() != p {
		return nil, fmt.Errorf("%s does not start a range. Did you mean %s?", text, p.Masked())
	}
	if p.Bits() == 0 {
		return nil, fmt.Errorf("%s holds every address: give a smaller range", text)
	}
	return []netip.Prefix{p}, nil
}

// span cuts a first and a last address into prefixes.
func span(from, to netip.Addr) ([]netip.Prefix, error) {
	if from.BitLen() != to.BitLen() {
		return nil, fmt.Errorf("%s and %s are not of one kind: both IPv4, or both IPv6", from, to)
	}
	if to.Less(from) {
		return nil, fmt.Errorf("%s comes before %s: write the smaller one first", to, from)
	}
	var out []netip.Prefix
	for {
		p := netip.PrefixFrom(from, from.BitLen())
		for p.Bits() > 1 {
			wider := netip.PrefixFrom(from, p.Bits()-1)
			if wider.Masked() != wider || to.Less(last(wider)) {
				break
			}
			p = wider
		}
		if out = append(out, p); len(out) > maxPieces {
			return nil, fmt.Errorf("%s-%s becomes more than %d prefixes: give prefixes instead", from, to, maxPieces)
		}
		if last(p) == to {
			return out, nil
		}
		from = last(p).Next()
	}
}

// last gives the highest address of a prefix.
func last(p netip.Prefix) netip.Addr {
	b := p.Addr().AsSlice()
	for i := p.Bits(); i < len(b)*8; i++ {
		b[i/8] |= 0x80 >> (i % 8)
	}
	a, _ := netip.AddrFromSlice(b) // 4 or 16 bytes
	return a
}

// without takes out of a prefix what lies in cut.
func without(p, cut netip.Prefix) []netip.Prefix {
	switch {
	case !p.Overlaps(cut):
		return []netip.Prefix{p}
	case cut.Bits() <= p.Bits():
		return nil
	}
	low := netip.PrefixFrom(p.Addr(), p.Bits()+1)
	high := netip.PrefixFrom(last(low).Next(), p.Bits()+1)
	return append(without(low, cut), without(high, cut)...)
}

// ranges reads a list of ranges into its normal form: single prefixes, sorted, each once.
func (m *mistakes) ranges(field string, texts []string, most int) []string {
	var all []netip.Prefix
	for i, text := range texts {
		p, err := ParseRange(text)
		if err != nil {
			m.add(fmt.Sprintf("%s.%d", field, i), "%s", err)
			continue
		}
		all = append(all, p...)
	}
	slices.SortFunc(all, netip.Prefix.Compare)
	all = slices.Compact(all)
	if len(all) > most {
		m.add(field, "has %d ranges: %d at most", len(all), most)
	}
	out := make([]string, len(all))
	for i, p := range all {
		out[i] = p.String()
	}
	return out
}

// prefixes turns checked texts into prefixes.
func prefixes(texts []string) []netip.Prefix {
	out := make([]netip.Prefix, len(texts))
	for i, t := range texts {
		out[i] = netip.MustParsePrefix(t)
	}
	return out
}

// date checks a day such as 2027-06-30. "" is none.
func (m *mistakes) date(field, text string) {
	if text == "" {
		return
	}
	if _, err := time.Parse(time.DateOnly, text); err != nil {
		m.add(field, "%q is not a day, such as 2027-06-30", text)
	}
}

// byAddress is the SQL that sorts a column of prefixes: IPv4 first, then by address, larger ranges first.
func byAddress(column string) string {
	return "family(" + column + ")::text || substr(encode(cidr_send(" + column + "), 'hex'), 9) || lpad(masklen(" + column + ")::text, 3, '0')"
}
