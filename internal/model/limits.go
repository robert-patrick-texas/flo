package model

import (
	"fmt"
	"maps"
	"slices"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
)

// LimitKey names one of the numbers by which flo judges a new router and a tunnel (D-84). An admin can change each one.
type LimitKey string

const (
	LimitRouterDays  LimitKey = "router-days"
	LimitBytesLow    LimitKey = "bytes-low"
	LimitBytesHigh   LimitKey = "bytes-high"
	LimitESPLow      LimitKey = "esp-low"
	LimitESPHigh     LimitKey = "esp-high"
	LimitESPUDPLow   LimitKey = "esp-udp-low"
	LimitESPUDPHigh  LimitKey = "esp-udp-high"
	LimitUDPLow      LimitKey = "udp-low"
	LimitUDPHigh     LimitKey = "udp-high"
	LimitTLSLow      LimitKey = "tls-low"
	LimitTLSHigh     LimitKey = "tls-high"
	LimitTunnelUnder LimitKey = "tunnel-under"
	LimitTunnelOver  LimitKey = "tunnel-over"
)

// limit is one of these numbers. No other place in flo has them.
type limit struct {
	key           LimitKey
	name          string
	shipped       int64
	lowest, most  int64
	unit          apitypes.CheckLimitUnit
	lowestOfRange LimitKey // the lower end of the range whose upper end this is. "": it is no upper end
}

var limits = []limit{
	{LimitRouterDays, "New routers: days", 7, 1, 90, "days", ""},
	{LimitBytesLow, "Bytes against the counter: lowest", 90, 50, 100, "percent", ""},
	{LimitBytesHigh, "Bytes against the counter: highest", 102, 100, 150, "percent", LimitBytesLow},
	{LimitESPLow, "VPN: bytes that ESP adds to a packet, lowest", 54, 0, 300, "bytes", ""},
	{LimitESPHigh, "VPN: bytes that ESP adds to a packet, highest", 77, 0, 300, "bytes", LimitESPLow},
	{LimitESPUDPLow, "VPN: ESP in UDP, lowest", 62, 0, 300, "bytes", ""},
	{LimitESPUDPHigh, "VPN: ESP in UDP, highest", 85, 0, 300, "bytes", LimitESPUDPLow},
	{LimitUDPLow, "VPN: another tunnel in UDP, lowest", 50, 0, 300, "bytes", ""},
	{LimitUDPHigh, "VPN: another tunnel in UDP, highest", 94, 0, 300, "bytes", LimitUDPLow},
	{LimitTLSLow, "VPN: TLS, lowest", 60, 0, 300, "bytes", ""},
	{LimitTLSHigh, "VPN: TLS, highest", 110, 0, 300, "bytes", LimitTLSLow},
	{LimitTunnelUnder, "VPN: less than expected, still fits", 10, 0, 50, "percent", ""},
	{LimitTunnelOver, "VPN: more than expected, still fits", 25, 0, 200, "percent", ""},
}

// Limits are these numbers as they are in force. The zero value has those that flo came with.
type Limits struct{ changed map[LimitKey]int64 }

// Of gives one of them. For a key that does not exist it gives 0.
func (l Limits) Of(key LimitKey) int64 {
	if v, ok := l.changed[key]; ok {
		return v
	}
	if i := indexOfLimit(key); i >= 0 {
		return limits[i].shipped
	}
	return 0
}

func indexOfLimit(key LimitKey) int {
	return slices.IndexFunc(limits, func(x limit) bool { return x.key == key })
}

// List gives them in the form of the API, for an answer that names what it judged by. Without a key it gives all of them.
func (l Limits) List(keys ...LimitKey) []apitypes.CheckLimit {
	out := []apitypes.CheckLimit{}
	for _, x := range limits {
		if len(keys) == 0 || slices.Contains(keys, x.key) {
			out = append(out, apitypes.CheckLimit{Key: string(x.key), Name: x.name, Value: l.Of(x.key), Shipped: x.shipped, Low: x.lowest, High: x.most, Unit: x.unit})
		}
	}
	return out
}

// Change gives the limits with some of them changed. nil brings the number back that flo came with. The error names each one that cannot be. l stays.
func (l Limits) Change(to map[LimitKey]*int64) (Limits, error) {
	out := Limits{maps.Clone(l.changed)}
	if out.changed == nil {
		out.changed = map[LimitKey]int64{}
	}
	var wrong []apitypes.FieldProblem
	for _, key := range slices.Sorted(maps.Keys(to)) {
		v, i := to[key], indexOfLimit(key)
		switch {
		case i < 0:
			wrong = append(wrong, apitypes.FieldProblem{Field: string(key), Message: "is not the name of a limit"})
		case v == nil:
			delete(out.changed, key)
		case *v < limits[i].lowest || *v > limits[i].most:
			wrong = append(wrong, apitypes.FieldProblem{Field: string(key), Message: fmt.Sprintf("is %d. Give a number from %d to %d", *v, limits[i].lowest, limits[i].most)})
		default:
			out.changed[key] = *v
		}
	}
	if err := apitypes.Mistakes(wrong); err != nil {
		return l, err
	}
	for _, x := range limits {
		if low := x.lowestOfRange; low != "" && out.Of(low) > out.Of(x.key) {
			return l, apitypes.NotPossible(fmt.Sprintf("%s would be %d, and %s %d.", low, out.Of(low), x.key, out.Of(x.key)), "The lowest number cannot be above the highest one. Change both together.")
		}
	}
	for key, v := range out.changed {
		if v == limits[indexOfLimit(key)].shipped {
			delete(out.changed, key) // a later version can bring a better one
		}
	}
	return out, nil
}

// Changed gives those that differ from the ones that flo came with: what is stored.
func (l Limits) Changed() map[LimitKey]int64 { return maps.Clone(l.changed) }

// LimitsOf takes the stored ones. One that this version does not know, or that is out of its range now, is left out. So are both ends of a range
// that would end before it begins.
func LimitsOf(stored map[LimitKey]int64) Limits {
	out := Limits{map[LimitKey]int64{}}
	for _, x := range limits {
		if v, ok := stored[x.key]; ok && v >= x.lowest && v <= x.most && v != x.shipped {
			out.changed[x.key] = v
		}
	}
	for _, x := range limits {
		if low := x.lowestOfRange; low != "" && out.Of(low) > out.Of(x.key) {
			delete(out.changed, low)
			delete(out.changed, x.key)
		}
	}
	return out
}
