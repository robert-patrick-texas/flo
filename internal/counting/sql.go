package counting

import (
	"fmt"
	"math"
	"strings"

	"github.com/robert-patrick-texas/flo/internal/model"
)

// Here stands in SQL what Mark goes by, for questions to the table flow. A test compares the two.

// Multicast says of a record what its destination does: netip.Addr.IsMulticast. The table holds IPv4 as ::ffff:a.b.c.d.
const Multicast = "(dst_addr BETWEEN toIPv6('::ffff:224.0.0.0') AND toIPv6('::ffff:239.255.255.255') OR dst_addr >= toIPv6('ff00::'))"

// OtherWay is the condition of a record whose mark goes by the other way of measuring than that of now (D-66). leaves is a condition too: what
// arrives on the interface that the record came in by is measured where it leaves. Multicast that leaves, and an amount that cannot be, have the
// mark extra either way.
func OtherWay(leaves string) string {
	return fmt.Sprintf("(((leaving = 1) != (mark = %[1]d)) != (%[2]s) AND NOT (leaving = 1 AND mark = %[1]d AND %[3]s) AND NOT %[4]s)", model.Extra, leaves, Multicast, model.ImpossibleSQL)
}

// Otherwise is the condition of a record that came in by an interface and counts in another way than one of now: with another role, or by the other
// way of measuring.
func Otherwise(x *model.Interface) string {
	leaves := map[bool]string{false: "false", true: "true"}[x.Leaving()]
	return fmt.Sprintf("(%s AND (in_role != %d OR %s))", At("in_if", x), x.Role, OtherWay(leaves))
}

// At is the condition of a record that had one of some interfaces in a column, in_if or out_if. A router can give the index of an interface to
// another one later, so it goes by the time when the router sent the record, as Interface does.
func At(column string, list ...*model.Interface) string {
	var by []struct{ keys, from, to []string } // the first period of each index, then the second one, and so on
	periods := map[uint64]int{}
	for _, x := range list {
		for _, i := range x.Indexes {
			key, p := uint64(x.Router)<<32|uint64(i.Index), periodOf(i, x)
			n := periods[key]
			if periods[key]++; n == len(by) {
				by = append(by, struct{ keys, from, to []string }{})
			}
			by[n].keys, by[n].from, by[n].to = append(by[n].keys, fmt.Sprint(key)), append(by[n].from, fmt.Sprint(p.from)), append(by[n].to, fmt.Sprint(p.to))
		}
	}
	parts := []string{"false"}
	for _, x := range by {
		of := func(values []string, otherwise int64) string {
			return fmt.Sprintf("transform(bitOr(bitShiftLeft(toUInt64(router), 32), toUInt64(%s)), CAST([%s], 'Array(UInt64)'), CAST([%s], 'Array(Int64)'), toInt64(%d))", column, strings.Join(x.keys, ", "), strings.Join(values, ", "), otherwise)
		}
		parts = append(parts, "sent_ms >= "+of(x.from, math.MaxInt64)+" AND sent_ms < "+of(x.to, 0))
	}
	return "(" + strings.Join(parts, " OR ") + ")"
}
