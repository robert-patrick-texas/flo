package model

import (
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
	Account int64
	Name    string
	Role    AccountRole
}

// Resolve turns a TimeRange into two moments. zone is the time zone of flo: it says when a day begins.
func Resolve(t TimeRange, now time.Time, zone *time.Location) (from, to time.Time, err error) {
	invalid := func(text string) (time.Time, time.Time, error) {
		return time.Time{}, time.Time{}, apitypes.Problem{Code: "invalid", Status: 400, Title: "The period is not clear.", Next: text}
	}
	day := func(back int) time.Time {
		n := now.In(zone)
		return time.Date(n.Year(), n.Month(), n.Day()-back, 0, 0, 0, 0, zone)
	}
	switch {
	case t.Last != "":
		d, ok := parseLast(t.Last)
		if !ok {
			return invalid("Write a number and m, h or d, such as 90m, 24h or 7d.")
		}
		return now.Add(-d), now, nil
	case t.Preset == apitypes.TimeRangePresetToday:
		return day(0), now, nil
	case t.Preset == apitypes.TimeRangePresetYesterday:
		return day(1), day(0), nil
	case t.Preset == apitypes.TimeRangePresetTodayAndYesterday:
		return day(1), now, nil
	case t.From.IsZero():
		return invalid("Give last, preset, or from and to.")
	}
	to = t.To
	if to.IsZero() {
		to = now
	}
	if !t.From.Before(to) {
		return invalid("The start must be before the end.")
	}
	return t.From, to, nil
}

const maxLast = 3660 * 24 * time.Hour

func parseLast(s string) (time.Duration, bool) {
	unit := map[byte]time.Duration{'m': time.Minute, 'h': time.Hour, 'd': 24 * time.Hour}[s[len(s)-1]]
	n := time.Duration(0)
	for _, c := range []byte(s[:len(s)-1]) {
		if c < '0' || c > '9' || n > 1_000_000 {
			return 0, false
		}
		n = n*10 + time.Duration(c-'0')
	}
	d := n * unit
	return d, d > 0 && d <= maxLast
}
