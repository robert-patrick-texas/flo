package demo

import (
	"fmt"
	"net/netip"
	"time"
)

// condition is how the flows of a router arrive at a time.
type condition uint8

const (
	good   condition = iota
	silent           // none comes, and the pages show a gap
	losing           // one record in losesOneIn is lost on the way
)

const losesOneIn = 30

// blockedAddress is the first one of package flogen on the threat list. The firewall of the demo stops what goes there.
var blockedAddress = netip.MustParseAddr("198.51.100.241")

// newPlace is the new server of the story in the words of package flogen. It is 203.0.113.248. Nobody else asks its network: the page Security
// lists a network that is new to a host, and not an address.
const (
	newPlace   = "internet 78"
	newNetwork = 65551 // the AS
)

// span is a time of trouble.
type span struct {
	what     condition
	from, to int64 // ms
}

// troubles gives the times of trouble that touch a day, by the name of the router: one of S07 on the seventh day, a half hour each
// night at another site, and one at S14 that loses records for 20 minutes each morning.
func (s *story) troubles(day time.Time) map[string]span {
	at := func(hour, minute int) int64 {
		d := day.In(s.zone)
		return time.Date(d.Year(), d.Month(), d.Day(), hour, minute, 0, 0, s.zone).UnixMilli()
	}
	name := func(site int) string { return fmt.Sprintf("s%02d-wan-r01", 1+site%s.plan.Sites) }
	out := map[string]span{name(day.In(s.zone).YearDay()): {silent, at(2, 10), at(2, 40)}, name(13): {losing, at(10, 0), at(10, 20)}}
	begin, d := s.begin.In(s.zone).AddDate(0, 0, 6), day.In(s.zone)
	if begin.YearDay() == d.YearDay() && begin.Year() == d.Year() {
		out[name(6)] = span{silent, at(13, 0), at(15, 0)}
	}
	return out
}

// trouble gives the condition of a router when a record arrives. names has the names of package flogen by number.
func (s *story) trouble(names map[uint32]string) func(router uint32, received int64) condition {
	day, now := int64(-1), map[string]span{}
	return func(router uint32, received int64) condition {
		if quarter := received / (15 * 60_000); quarter != day { // no zone begins its day at another time than a quarter of an hour
			day, now = quarter, s.troubles(time.UnixMilli(received))
		}
		if x, ok := now[names[router]]; ok && x.from <= received && received < x.to {
			return x.what
		}
		return good
	}
}
