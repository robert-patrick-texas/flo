// Package ranges says what an address is. It ranks what the sources say of each prefix (MergeRanges, for
// publishing), explains the result for one address (Explain), and finds the facts of an address when a flow
// arrives (Table). docs/design/addresses.md has the rules.
package ranges

import (
	"net/netip"
	"slices"
)

// Address space that is nobody's on the Internet. An enterprise uses it without telling anyone.
var privateSpace = Prefixes("10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "fc00::/7",
	"100.64.0.0/10", // shared by carriers
	"198.18.0.0/15") // for tests of network devices, and for the made-up networks of flogen

// Address space that no site can hold: multicast, broadcast, link-local, and an address that is not set.
var noSiteSpace = Prefixes("224.0.0.0/4", "255.255.255.255/32", "169.254.0.0/16", "0.0.0.0/8", "127.0.0.0/8",
	"ff00::/8", "fe80::/10", "::/128", "::1/128")

// Prefixes turns texts into prefixes. Something has checked them: the config, a table, or a person who wrote the code.
func Prefixes(texts ...string) []netip.Prefix {
	out := make([]netip.Prefix, len(texts))
	for i, t := range texts {
		out[i] = netip.MustParsePrefix(t)
	}
	return out
}

// Typed reads what a person looks for in a list of ranges: an address, or a range.
func Typed(text string) (netip.Prefix, bool) {
	if a, err := netip.ParseAddr(text); err == nil && a.Zone() == "" {
		a = a.Unmap()
		return netip.PrefixFrom(a, a.BitLen()), true
	}
	p, err := netip.ParsePrefix(text)
	return p.Masked(), err == nil
}

// Holds says that all of b is inside a.
func Holds(a, b netip.Prefix) bool { return a.Bits() <= b.Bits() && a.Contains(b.Addr()) }

func within(space []netip.Prefix, p netip.Prefix) bool {
	return slices.ContainsFunc(space, func(s netip.Prefix) bool { return Holds(s, p) })
}

// Private says that an address is nobody's on the Internet, whatever the settings say.
func Private(a netip.Addr) bool { return within(privateSpace, netip.PrefixFrom(a, a.BitLen())) }

// OverlapsPrivate says that a prefix, however large, holds such addresses.
func OverlapsPrivate(p netip.Prefix) bool { return slices.ContainsFunc(privateSpace, p.Overlaps) }

// Last gives the highest address of a prefix.
func Last(p netip.Prefix) netip.Addr {
	b := p.Addr().AsSlice()
	for i := p.Bits(); i < len(b)*8; i++ {
		b[i/8] |= 0x80 >> (i % 8)
	}
	a, _ := netip.AddrFromSlice(b) // 4 or 16 bytes
	return a
}
