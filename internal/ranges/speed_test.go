package ranges

import (
	"fmt"
	"net/netip"
	"strings"
	"testing"

	"github.com/robert-patrick-texas/flo/internal/model"
)

// 100,000 ranges from two sources, as many as the plan's sizes ask for.
func BenchmarkMergeRanges(b *testing.B) {
	var all []model.SourceRange
	for i := range 50_000 {
		p := netip.PrefixFrom(netip.AddrFrom16([16]byte{0x20, 1, 0x0d, 0xb8, byte(i >> 8), byte(i)}), 48+16*(i%2)).String()
		all = append(all, ofCSV(p, "site=S01", "org=ops", "tag.owner=it"), ofInfoblox(p, "site=S02", "function=voice", "tag.owner=ops", "tag.floor=2"))
	}
	for b.Loop() {
		if _, _, err := MergeRanges(all, names); err != nil {
			b.Fatal(err)
		}
	}
}

// 1,000,000 prefixes: about a full table of the Internet.
func BenchmarkReadAS(b *testing.B) {
	var text strings.Builder
	text.WriteString("prefix,as,name\n")
	for i := range 1_000_000 {
		fmt.Fprintf(&text, "%s,%d,Example\n", netip.PrefixFrom(netip.AddrFrom16([16]byte{0x20, 1, 0x0d, 0xb8, byte(i >> 16), byte(i >> 8), byte(i)}), 56), 64496+i%16)
	}
	b.ReportAllocs()
	for b.Loop() {
		if _, err := readAS(strings.NewReader(text.String()), maxAS); err != nil {
			b.Fatal(err)
		}
	}
}
