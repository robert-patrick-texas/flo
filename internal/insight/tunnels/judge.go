package tunnels

import (
	"math"

	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/tunnels"
)

// amount is what went one way or both.
type amount struct{ bytes, packets float64 }

func (a amount) plus(b amount) amount { return amount{a.bytes + b.bytes, a.packets + b.packets} }

// ways are the amounts by model.Direction. in is what the enterprise receives from the connection.
type ways [3]amount

func (w ways) both() amount { return w[model.In].plus(w[model.Out]) }

// adds are the limits of what each way of wrapping adds to a packet (docs/DECISIONS.md, D-84). Control has none: IKE carries nothing of people.
var adds = map[tunnels.Wrap][2]model.LimitKey{
	tunnels.ESP:      {model.LimitESPLow, model.LimitESPHigh},
	tunnels.ESPInUDP: {model.LimitESPUDPLow, model.LimitESPUDPHigh},
	tunnels.UDP:      {model.LimitUDPLow, model.LimitUDPHigh},
	tunnels.TLS:      {model.LimitTLSLow, model.LimitTLSHigh},
}

// limitKeys are all limits by which this page judges, for the answer.
var limitKeys = []model.LimitKey{model.LimitESPLow, model.LimitESPHigh, model.LimitESPUDPLow, model.LimitESPUDPHigh, model.LimitUDPLow, model.LimitUDPHigh, model.LimitTLSLow, model.LimitTLSHigh,
	model.LimitTunnelUnder, model.LimitTunnelOver}

// signOfLife is what a tunnel at rest may send, in bytes a second: people who are connected and do nothing, and gateways that ask each other whether
// they are there. Without it a tunnel with nothing inside would carry too much.
const signOfLife = 1000

// verdict says whether the outside of a connection can carry its inside.
type verdict struct {
	fit       string // "fits", "less" or "more"
	outside   float64
	low, high float64
}

// judge holds the outside of a connection against its inside (docs/DECISIONS.md, D-81). Each packet inside becomes one outside, larger by what its way of
// wrapping adds: a range, and never one number. Two ways of wrapping count by their shares of the packets. Where flo saw none, all of them are
// possible. Between low and high the outside fits, with the margins that an admin can change. lines is the number of its tunnels: at rest each one still says that it is there.
func judge(l model.Limits, inside amount, wraps map[tunnels.Wrap]amount, lines int, seconds float64) verdict {
	outside, packets := 0.0, 0.0
	for wrap, a := range wraps {
		outside += a.bytes
		if _, ok := adds[wrap]; ok {
			packets += a.packets
		}
	}
	low, high := 0.0, 0.0 // for one packet
	if packets == 0 {
		low = math.Inf(1)
	}
	for wrap, keys := range adds {
		from, to := float64(l.Of(keys[0])), float64(l.Of(keys[1]))
		if packets == 0 {
			low, high = min(low, from), max(high, to)
			continue
		}
		share := wraps[wrap].packets / packets
		low, high = low+share*from, high+share*to
	}
	v := verdict{fit: "fits", outside: outside, low: (inside.bytes + low*inside.packets) * (1 - float64(l.Of(model.LimitTunnelUnder))/100),
		high: (inside.bytes+high*inside.packets)*(1+float64(l.Of(model.LimitTunnelOver))/100) + signOfLife*seconds*float64(lines)}
	switch {
	case outside < v.low:
		v.fit = "less"
	case outside > v.high:
		v.fit = "more"
	}
	return v
}
