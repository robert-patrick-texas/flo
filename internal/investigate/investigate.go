// Package investigate prepares the charts that people pin to an investigation: it turns a moving time into fixed ones, holds the
// size of an answer, and says what a pin shows later. internal/settings stores them, and internal/api asks their questions.
package investigate

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// The limits of the contract, in bytes of JSON.
const (
	MostAnswer  = 500_000
	MostAnswers = 5_000_000 // of all pins of one investigation
)

// Check refuses what the contract cannot say in a schema.
func Check(in *apitypes.PinInput) error {
	var wrong []apitypes.FieldProblem
	bad := func(field, message string) {
		wrong = append(wrong, apitypes.FieldProblem{Field: field, Message: message})
	}
	if in.Title = strings.TrimSpace(in.Title); in.Title == "" {
		bad("title", "is missing")
	}
	// The page is a link later on. It must never lead out of flo.
	if !strings.HasPrefix(in.Page, "/") || strings.HasPrefix(in.Page, "//") || strings.ContainsAny(in.Page, "\\\t\r\n") {
		bad("page", "is no page of flo, such as /explore")
	}
	if raw, err := json.Marshal(in); err != nil || strings.Contains(string(raw), `\u0000`) { // PostgreSQL takes none
		bad("ask", "holds a control character")
	}
	return apitypes.Mistakes(wrong)
}

// Fix turns the times of a question into the two moments that they mean now, so that the question asks for the same traffic
// for ever. A period that is not over yet ends now. What is no time at all stays: the route refuses it.
func Fix(source apitypes.PinInputSource, ask map[string]any, now time.Time, zone *time.Location) error {
	end := model.Settled(now)
	switch source {
	case "listConversations": // a list goes up to the newest record (contract/query.md)
		end = now
	case "getCoverage", "getLoss": // these take the parts of a time beside each other
		if ask["last"] == nil && ask["from"] == nil {
			ask["last"] = "24h" // as the route does
		}
		t, err := fixed(map[string]any{"last": ask["last"], "from": ask["from"], "to": ask["to"]}, end, zone)
		if err != nil {
			return err
		}
		delete(ask, "last")
		ask["from"], ask["to"] = t["from"], t["to"]
		return nil
	}
	parts := []map[string]any{ask}
	if compare, ok := ask["compare"].(map[string]any); ok {
		parts = append(parts, compare)
	}
	for i, part := range parts {
		name := []string{"time", "period"}[i]
		t, ok := part[name].(map[string]any)
		if !ok {
			continue
		}
		t, err := fixed(t, end, zone)
		if err != nil {
			return err
		}
		part[name] = t
	}
	return nil
}

func fixed(t map[string]any, now time.Time, zone *time.Location) (map[string]any, error) {
	var in model.TimeRange
	raw, err := json.Marshal(t)
	if err == nil {
		err = json.Unmarshal(raw, &in)
	}
	if err != nil {
		return nil, apitypes.Invalid("The period is not clear.", "Give last, preset, or from and to.")
	}
	from, to, err := model.Resolve(in, now, zone)
	if err != nil {
		return nil, err
	}
	if to.After(now) {
		to = now
	}
	if !from.Before(to) {
		return nil, apitypes.Invalid("The period has no full minute yet.", "Choose an earlier start.")
	}
	return map[string]any{"from": from.UTC().Format(time.RFC3339Nano), "to": to.UTC().Format(time.RFC3339Nano)}, nil
}

// Fewer makes a question ask for so few rows that its answer, of size bytes now, has room. The question layer then says what
// the rest is: rows that somebody cut off later would be missing from the total. False: fewer rows are not possible.
func Fewer(ask map[string]any, size int) bool {
	limit, ok := ask["limit"].(float64)
	if !ok {
		return false
	}
	fits := int(limit * 0.9 * MostAnswer / float64(size))
	if fits < 1 || fits >= int(limit) {
		return false
	}
	ask["limit"] = float64(fits)
	return true
}

// TooLarge is for a chart for which Fewer finds no way.
func TooLarge(size int) error {
	return apitypes.NotPossible(fmt.Sprintf("This chart has %d KB of numbers, and a pin holds %d KB.", size/1000, MostAnswer/1000), "Choose a shorter period, or fewer rows.")
}

// Full refuses one more answer when the investigation has no room for it.
func Full(x *apitypes.Investigation, more int) error {
	all := more
	for _, p := range x.Pins {
		raw, err := json.Marshal(p.Answer)
		if err != nil {
			return err
		}
		all += len(raw)
	}
	if all > MostAnswers {
		return apitypes.NotPossible(fmt.Sprintf("The pins of this investigation have %d MB of numbers with this one, and no more than %d MB are kept.", (all+999_999)/1_000_000, MostAnswers/1_000_000), "Take a pin away, or begin another investigation.")
	}
	return nil
}

// Answered reads the info of a kept answer: of its period, and of the one that it was compared with.
func Answered(p *apitypes.Pin) (now, before model.Info) {
	var a struct{ Info, Before model.Info }
	raw, err := json.Marshal(map[string]any{"info": p.Answer["info"], "before": p.Answer["before"]})
	if err == nil {
		_ = json.Unmarshal(raw, &a) // an answer of another form has none
	}
	return a.Info, a.Before
}

// Asked reads the question of a pin as one about flows. Fields that it does not have stay out.
func Asked(p *apitypes.Pin) (q model.Query) {
	if raw, err := json.Marshal(p.Ask); err == nil {
		_ = json.Unmarshal(raw, &q) // the question of another route has at least a selection
	}
	return q
}

// aboutNew are in the notes of the question layer about a range that is new. The answer of an operator counts the ranges that
// only the watch list names too.
var aboutNew = []string{"newer than the start of this period", "around each new range"}

// CountsRanges says that a pin ranks ranges, and that its rest says how many more there are. The answer of an operator counts those
// that only the watch list names, and a read-only account could compare it with its own.
func CountsRanges(p *apitypes.Pin) bool {
	columns, _ := p.Answer["columns"].([]any)
	rest, _ := p.Answer["rest"].(map[string]any)
	count, _ := rest["count"].(float64)
	return count > 0 && slices.ContainsFunc(columns, func(c any) bool {
		name, _ := c.(string)
		_, f, _ := model.FindField(name)
		return f.Name == "range"
	})
}

// ForReader takes out of a pin what would tell a read-only account that a range is watched (P-17). The settings store has
// already taken away each pin whose question or answer names one.
func ForReader(p *apitypes.Pin) {
	p.Focus = apitypes.Focus{}
	for _, name := range []string{"info", "before"} {
		info, _ := p.Answer[name].(map[string]any)
		coverage, _ := info["coverage"].(map[string]any)
		if notes, ok := coverage["notes"].([]any); ok {
			coverage["notes"] = slices.DeleteFunc(notes, func(n any) bool {
				text, _ := n.(string)
				return slices.ContainsFunc(aboutNew, func(words string) bool { return strings.Contains(text, words) })
			})
		}
	}
}
