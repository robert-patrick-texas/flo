package model

import (
	"slices"
	"strconv"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
)

// The query and its answer are types of the API (contract/openapi/query.yaml), so the web, the command
// line and the query layer can never differ. contract/query.md explains them.
type (
	Query              = apitypes.Query
	Answer             = apitypes.Answer
	Row                = apitypes.Row
	Focus              = apitypes.Focus
	Term               = apitypes.Term
	TimeRange          = apitypes.TimeRange
	Info               = apitypes.Info
	Coverage           = apitypes.Coverage
	FlowQuery          = apitypes.FlowQuery
	FlowPage           = apitypes.FlowPage
	ConversationQuery  = apitypes.ConversationQuery
	ConversationPage   = apitypes.ConversationPage
	Parsed             = apitypes.Parsed
	Suggestions        = apitypes.Suggestions
	AddressExplained   = apitypes.AddressExplained
	InterfaceExplained = apitypes.InterfaceExplained
)

// AccountRole is what a person or a token may do; its method Allows compares two.
type AccountRole = apitypes.AccountRole

const (
	ReadOnly = apitypes.AccountRoleReadOnly
	Operator = apitypes.AccountRoleOperator
	Admin    = apitypes.AccountRoleAdmin
)

// Viewer is who asks. The query layer hides from a read-only viewer that a range is watched or a threat:
// such a range shows as the range around it, the classes are left out, and a Term that names either is
// refused with Problem code "refused" (D-26).
type Viewer struct {
	Key     string // whom the limits count: "account:100", "token:103", or "root" on the server's socket
	Account int64  // 0: a token or root. Then nothing can be owned: a dashboard and an investigation need a person
	Name    string
	Role    AccountRole
}

// Settle is the active timeout of 60 seconds, and as much again for the way through the router and the spool.
const Settle = 2 * time.Minute

// Settled is the end of the newest minute whose traffic has arrived: routers report a long transfer once a minute, so
// the last two minutes are never full. Every answer with an amount takes it as now, or "last 5m" would read too low
// and each chart would end in a dip. The lists of records and conversations take the real time.
func Settled(now time.Time) time.Time { return now.Add(-Settle).Truncate(time.Minute) }

// Known is Settled for what is said once and stays, such as an alert. A silent minute looks like one without traffic until flod marks it
// after the third one, and that takes some seconds to come.
func Known(now time.Time) time.Time { return Settled(now.Add(-10 * time.Second)) }

// ViewFor gives the view for a selection. A page or a command that asks for counted traffic asks for the view
// interface as soon as the selection names a router: the router that counted inbound traffic of a site stands in a
// data center. web/src/lib/api/view.ts does the same.
func ViewFor(view apitypes.QueryView, terms []Term) apitypes.QueryView {
	if view == apitypes.QueryViewCounted && slices.ContainsFunc(terms, namesRouters) {
		return apitypes.QueryViewInterface
	}
	return view
}

func namesRouters(t Term) bool {
	return t.Op != apitypes.TermOpNot && slices.Contains([]string{"router", "interface", "circuit", "carrier", "role"}, t.Field)
}

// Resolve turns a TimeRange into two moments. zone is the time zone of flo: it says when a day begins. For amounts, now
// is Settled: then "today" begins three minutes late, with its first full minute, and is never empty.
func Resolve(t TimeRange, now time.Time, zone *time.Location) (from, to time.Time, err error) {
	day := func(back int) time.Time {
		n := now.Add(-1).In(zone) // at midnight the newest moment is of the day before
		return onWall(time.Date(n.Year(), n.Month(), n.Day()-back, 0, 0, 0, 0, time.UTC), zone)
	}
	switch {
	case t.Last != "":
		d, ok := parseLast(t.Last)
		if !ok {
			return time.Time{}, time.Time{}, apitypes.Invalid("The period is not clear.", "Write a number and m, h or d, such as 90m, 24h or 7d.")
		}
		if d > maxLast {
			return time.Time{}, time.Time{}, apitypes.Invalid("The period is too long.", "Choose "+strconv.Itoa(int(maxLast/(24*time.Hour)))+" days at most.")
		}
		return now.Add(-d), now, nil
	case t.Preset == apitypes.TimeRangePresetToday:
		return day(0), now, nil
	case t.Preset == apitypes.TimeRangePresetYesterday:
		return day(1), day(0), nil
	case t.Preset == apitypes.TimeRangePresetTodayAndYesterday:
		return day(1), now, nil
	case t.From.IsZero():
		return time.Time{}, time.Time{}, apitypes.Invalid("The period is not clear.", "Give last, preset, or from and to.")
	}
	to = t.To
	if to.IsZero() {
		to = now
	}
	if !t.From.Before(to) {
		return time.Time{}, time.Time{}, apitypes.Invalid("The period is not clear.", "The start must be before the end.")
	}
	return t.From, to, nil
}

const maxLast = 3660 * 24 * time.Hour

// parseLast reads 90m, 24h or 7d. What is over maxLast gives a little more than that: the true length can run over.
func parseLast(s string) (time.Duration, bool) {
	unit := map[byte]time.Duration{'m': time.Minute, 'h': time.Hour, 'd': 24 * time.Hour}[s[len(s)-1]]
	n := time.Duration(0)
	for _, c := range []byte(s[:len(s)-1]) {
		if c < '0' || c > '9' {
			return 0, false
		}
		n = min(n*10+time.Duration(c-'0'), maxLast)
	}
	if unit == 0 {
		return 0, false
	}
	return min(n, maxLast/unit+1) * unit, n > 0
}
