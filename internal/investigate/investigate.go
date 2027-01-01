// Package investigate prepares the charts that people pin to an investigation: it turns a moving time into fixed ones, holds the
// size of an answer, and says what a pin shows later. internal/settings stores them, and internal/api asks their questions.
package investigate

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/netip"
	"net/url"
	"reflect"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// The limits of the contract, in bytes of JSON.
const (
	MostAnswer   = 500_000
	MostQuestion = 50_000    // with what the page had selected
	MostPinned   = 5_000_000 // of all pins of one investigation
	mostPins     = 100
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
	} else if len(raw)-len(in.Note) > MostQuestion {
		bad("ask", fmt.Sprintf("has more than %d KB with the selection of the page. Select a site or a label in place of many addresses", MostQuestion/1000))
	}
	return apitypes.Mistakes(wrong)
}

// Fix turns the times of a question into the two moments that they mean now, so that the question asks for the same traffic
// for ever. A period that is not over yet ends now. What is no time at all stays: the route refuses it.
func Fix(source apitypes.PinInputSource, ask map[string]any, now time.Time, zone *time.Location) error {
	end := model.Settled(now)
	switch source {
	case "listConversations", "listFlows": // a list goes up to the newest record (contract/query.md)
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

// First cuts the end off a list that takes no limit, so that it has room: the answer has the most important ones first, and such a
// list has no total that the others would be missing from. Any other answer stays as it is.
func First(answer []byte) (kept []byte, cut bool) {
	var all map[string]json.RawMessage
	var items []json.RawMessage
	if len(answer) <= MostAnswer || json.Unmarshal(answer, &all) != nil || json.Unmarshal(all["items"], &items) != nil {
		return answer, false
	}
	room := MostAnswer - (len(answer) - len(all["items"]))
	n := 0
	for ; n < len(items) && room > len(items[n])+1; n++ {
		room -= len(items[n]) + 1
	}
	if n == 0 {
		return answer, false
	}
	all["items"], _ = json.Marshal(items[:n])
	kept, err := json.Marshal(all)
	return kept, err == nil
}

// TooLarge is for a chart for which Fewer and First find no way.
func TooLarge(size int) error {
	return apitypes.NotPossible(fmt.Sprintf("This chart has %d KB of numbers, and a pin holds %d KB.", size/1000, MostAnswer/1000), "Choose a shorter period, or fewer rows.")
}

// Full refuses one more pin when the investigation has no room for it.
func Full(x *apitypes.Investigation, more *apitypes.Pin) error {
	if len(x.Pins) >= mostPins {
		return apitypes.NotPossible(fmt.Sprintf("The investigation has %d pins, and no more are allowed.", mostPins), "Take one away, or begin another investigation.")
	}
	all := 0
	for _, p := range append(slices.Clip(x.Pins), *more) {
		raw, err := json.Marshal(p)
		if err != nil {
			return err
		}
		all += len(raw)
	}
	if all > MostPinned {
		return apitypes.NotPossible(fmt.Sprintf("The pins of this investigation have %d MB with this one, and no more than %d MB are kept.", (all+999_999)/1_000_000, MostPinned/1_000_000), "Take a pin away, or begin another investigation.")
	}
	return nil
}

// Period is a stretch of time that an answer is about.
type Period struct {
	model.Info
	Outside bool // seen outside the firewall, in an answer that shows both sides
}

// Periods gives each period that a kept answer was read for: its own, the one that it was compared with, and those of the
// answers inside it. None: the answer does not say it.
func Periods(p *apitypes.Pin) (out []Period) {
	add := func(part map[string]any, outside bool) {
		for _, name := range []string{"info", "before"} {
			var i model.Info
			if raw, err := json.Marshal(part[name]); err == nil && json.Unmarshal(raw, &i) == nil && !i.From.IsZero() {
				out = append(out, Period{i, outside})
			}
		}
	}
	add(p.Answer, false)
	for name, v := range p.Answer {
		if part, ok := v.(map[string]any); ok {
			add(part, name == "outside")
		}
	}
	return out
}

// Asked reads the question of a pin as one about flows. Fields that it does not have stay out.
func Asked(p *apitypes.Pin) (q model.Query) {
	if raw, err := json.Marshal(p.Ask); err == nil {
		_ = json.Unmarshal(raw, &q) // the question of another route has at least a selection
	}
	return q
}

// ForReaders is the place in a kept answer for the one that a read-only account gets to the same question, where that is
// another one: an operator's counts the ranges that only the list of watched and threat ranges names (D-26). nil: such an
// account may not ask it. It stands inside the answer, so the settings store looks through it too.
const ForReaders = "for_readers"

// Keep puts an answer into a pin, and beside it the one of a read-only account. reader is nil when that may not ask.
func Keep(p *apitypes.Pin, answer, reader []byte) error {
	if err := json.Unmarshal(answer, &p.Answer); err != nil {
		return err
	}
	if p.Answer["next"] != nil { // a list with more pages. Its cursor means nothing later on
		p.Cut = true
	}
	delete(p.Answer, "next")
	if reader == nil {
		p.Answer[ForReaders] = nil
		return nil
	}
	var own map[string]any
	if err := json.Unmarshal(reader, &own); err != nil {
		return err
	}
	delete(own, "next")
	if !same(p.Answer, own) {
		p.Answer[ForReaders] = own
	}
	return nil
}

// same compares two answers, but for what says how the question went.
func same(a, b map[string]any) bool {
	return maps.EqualFunc(a, b, func(x, y any) bool {
		one, both := x.(map[string]any)
		two, ok := y.(map[string]any)
		if both && ok {
			return same(timeless(one), timeless(two))
		}
		return reflect.DeepEqual(x, y)
	})
}

func timeless(part map[string]any) map[string]any {
	if part["took_ms"] == nil {
		return part
	}
	part = maps.Clone(part)
	for _, name := range []string{"took_ms", "age_seconds", "newest"} {
		delete(part, name)
	}
	return part
}

// Show leaves in a pin the answer that a viewer may see. False: a read-only account does not get this pin.
func Show(p *apitypes.Pin, reader bool) bool {
	own, another := p.Answer[ForReaders]
	delete(p.Answer, ForReaders)
	if reader && another {
		p.Answer, another = own.(map[string]any)
		return another
	}
	return true
}

// Names says that the page of a pin, or what the page had selected, names one of these ranges, or the one address that it has.
func Names(p *apitypes.Pin, ranges []netip.Prefix) bool {
	page, err := url.QueryUnescape(p.Page)
	raw, wrong := json.Marshal(p.Focus)
	if err != nil || wrong != nil {
		return len(ranges) > 0
	}
	apart := func(r rune) bool {
		return !strings.ContainsRune(".:/_", r) && !unicode.IsLetter(r) && !unicode.IsDigit(r)
	}
	named := map[netip.Prefix]bool{}
	for _, word := range strings.FieldsFunc(page+" "+string(raw), apart) {
		parts := strings.Split(word, "/")
		for i, part := range parts {
			a, err := netip.ParseAddr(part)
			if _, value, ok := strings.Cut(part, ":"); err != nil && ok { // of host:192.0.2.1
				a, err = netip.ParseAddr(value)
			}
			if err != nil {
				continue
			}
			a = a.Unmap()
			named[netip.PrefixFrom(a, a.BitLen())] = true
			if i+1 < len(parts) {
				if r, err := netip.ParsePrefix(a.String() + "/" + parts[i+1]); err == nil {
					named[r.Masked()] = true
				}
			}
		}
	}
	return slices.ContainsFunc(ranges, func(r netip.Prefix) bool { return named[r.Masked()] })
}
