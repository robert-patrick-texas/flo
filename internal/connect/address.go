package connect

import (
	"errors"
	"net/netip"
)

var (
	errTooWide = errors.New("holds half of all addresses or more")
	errAddress = errors.New("is not a range of addresses")
)

// prefixOf reads a prefix or one address from an outside system, which may write 192.0.2.5/24 for 192.0.2.0/24. The error
// never has the text: a wrong path can name a file that holds a secret.
func prefixOf(text string) (netip.Prefix, error) {
	p, err := netip.ParsePrefix(text)
	if err != nil {
		a, err := netip.ParseAddr(text)
		if err != nil || a.Zone() != "" {
			return p, errAddress
		}
		a = a.Unmap()
		return netip.PrefixFrom(a, a.BitLen()), nil
	}
	if p.Addr().Is4In6() {
		return p, errAddress
	}
	if p.Bits() < 2 {
		return p, errTooWide
	}
	return p.Masked(), nil
}

// What package ranges takes as private beside RFC 1918: space that carriers share, and that of made-up networks.
var carriers, madeUp = netip.MustParsePrefix("100.64.0.0/10"), netip.MustParsePrefix("198.18.0.0/15")

// public says that an address can be one that the Internet sees.
func public(a netip.Addr) bool {
	return a.IsGlobalUnicast() && !a.IsPrivate() && !carriers.Contains(a) && !madeUp.Contains(a)
}
