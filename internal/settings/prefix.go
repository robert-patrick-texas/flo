package settings

import (
	"fmt"
	"math"
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/robert-patrick-texas/flo/internal/ranges"
)

// maxPieces is how many prefixes one range of addresses may become. The worst case of IPv4 is 60.
const maxPieces = 256

// ParseRange reads 192.0.2.0/24, one address, or a first and a last address with a dash, which becomes prefixes. The
// error says what would be right.
func ParseRange(text string) ([]netip.Prefix, error) {
	text = strings.TrimSpace(text)
	pieces, err := parseRange(text)
	share := 0.0
	for _, p := range pieces {
		share += math.Ldexp(1, -p.Bits())
	}
	if share >= 0.5 { // it would make much of the Internet a part of the enterprise
		return nil, fmt.Errorf("%s holds half of all addresses or more: give a smaller range", text)
	}
	return pieces, err
}

func parseRange(text string) ([]netip.Prefix, error) {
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
			if wider.Masked() != wider || to.Less(ranges.Last(wider)) {
				break
			}
			p = wider
		}
		if out = append(out, p); len(out) > maxPieces {
			return nil, fmt.Errorf("%s-%s becomes more than %d prefixes: give prefixes instead", from, to, maxPieces)
		}
		if ranges.Last(p) == to {
			return out, nil
		}
		from = ranges.Last(p).Next()
	}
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
	high := netip.PrefixFrom(ranges.Last(low).Next(), p.Bits()+1)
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

// firstYear is the earliest that an input may name. PostgreSQL has no year 0, and gives a time from before the time zones
// of today in a form that Go does not read.
const firstYear = 1970

// date checks a day such as 2027-06-30. "" is none.
func (m *mistakes) date(field, text string) {
	if text == "" {
		return
	}
	if day, err := time.Parse(time.DateOnly, text); err != nil || day.Year() < firstYear {
		m.add(field, "%q is not a day from %d on, such as 2027-06-30", text, firstYear)
	}
}

// moment checks a time. The zero time is none. The year 9999 is too late: in another time zone it is the year 10000.
func (m *mistakes) moment(field string, t time.Time) {
	if year := t.UTC().Year(); !t.IsZero() && (year < firstYear || year > 9998) {
		m.add(field, "is a time from %d to 9998", firstYear)
	}
}

// byAddress is the SQL that sorts a column of prefixes: IPv4 first, then by address, larger ranges first.
func byAddress(column string) string {
	return "family(" + column + ")::text || substr(encode(cidr_send(" + column + "), 'hex'), 9) || lpad(masklen(" + column + ")::text, 3, '0')"
}
