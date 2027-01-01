package counting

import (
	"slices"

	"github.com/robert-patrick-texas/flo/internal/model"
)

// AnswerTime is how many minutes without an answer say that nothing measures them. enoughSent is how many records must have gone out in them.
const (
	AnswerTime = 10
	enoughSent = 20
)

// NoAnswers says whether a router leaves out all that the Internet answers, in the ten minutes from one on. The settings ask for its records of
// leaving traffic: 20 records or more of an arrival went out by an interface that is measured where its traffic leaves, and the router made no record
// of leaving traffic at all. of gives the number of both in a minute.
//
// The first of them comes in the first two minutes: a router reports a transfer after a minute. Else ten minutes that end just before the first
// answer would do, such as when the router is new or was silent.
//
// flod asks this while the minutes go by, and a rebuild from the stored records. Both give the same: it looks at these ten minutes alone.
func NoAnswers(from int64, of func(minute int64) (sent, left uint64)) bool {
	first, _ := of(from)
	if second, _ := of(from + 1); first+second == 0 {
		return false
	}
	all := uint64(0)
	for m := from; m < from+AnswerTime; m++ {
		sent, left := of(m)
		if all += sent; left > 0 {
			return false
		}
	}
	return all >= enoughSent
}

// Unanswered gives the minutes in which that holds, of those from one to another.
func Unanswered(from, to int64, of func(minute int64) (sent, left uint64)) map[int64]bool {
	out := map[int64]bool{}
	for a := from; a <= to-AnswerTime+1; a++ {
		if NoAnswers(a, of) {
			for m := a; m < a+AnswerTime; m++ {
				out[m] = true
			}
		}
	}
	return out
}

// GoesOut says whether a record of an arrival is one that an answer can follow: it goes out by an interface with an entry role that is measured where its
// traffic leaves. Without an output interface it never leaves.
func (c *Rules) GoesOut(r *model.Record) bool {
	if r.Leaving || r.OutIf == 0 || r.Dst.IsMulticast() {
		return false
	}
	out := c.Interface(r.Router, r.OutIf, r.Sent())
	return out.Leaving() && out.Role.Entry()
}

// Enters says whether what a source sends counts where it arrives from the firewall at a router: it is outside, or at a site that lies behind the
// firewall of the site of that router (D-64).
func (c *Rules) Enters(router uint32, src, dst model.Facts) bool {
	if from := c.sites[src.Site]; from.walled() {
		return slices.Contains(from.gateways, c.siteOf(router)) && !TurnsBack(from.gateways, c.siteOf(router), dst)
	}
	return src.Scope.Outside()
}

// TurnsBack says that what came in at a site goes to a public address that another firewall translates, one of the gateways of its source. That one
// turns it back to the inside, and there it counts (D-85, number 29 of contract/flows.md).
func TurnsBack(gateways []uint32, at uint32, dst model.Facts) bool {
	return dst.Scope == model.ScopeFirewallNAT && dst.Site != at && slices.Contains(gateways, dst.Site)
}
