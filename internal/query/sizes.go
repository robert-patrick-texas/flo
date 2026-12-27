package query

import (
	"strconv"
	"strings"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// goesOn says that the next word belongs to this one, and what to write between the two: port 443, > 1 GB.
func goesOn(text, next string) (join string, goes bool) {
	if lower := strings.ToLower(text); lower == "port" || lower == "-port" {
		return ":", true
	}
	sign := text == ">" || text == "<"
	if sign || text == "" || text[0] != '>' && text[0] != '<' {
		return "", sign
	}
	_, unit := units[strings.ToLower(next)]
	return "", unit && strings.Trim(text[1:], "0123456789.") == ""
}

// unit is what a size or a duration is counted in: its field, and how many bytes or seconds it has.
type unit struct {
	field string
	times float64
}

var units = map[string]unit{"b": {"bytes", 1}, "kb": {"bytes", 1e3}, "mb": {"bytes", 1e6}, "gb": {"bytes", 1e9}, "tb": {"bytes", 1e12}, "pb": {"bytes", 1e15},
	"s": {"seconds", 1}, "m": {"seconds", 60}, "h": {"seconds", 3600}, "d": {"seconds", 86400}}

// size reads >1GB, <10KB, >1h and <5s.
func size(w string) (model.Term, string, error) {
	digits := strings.TrimLeft(w[1:], "0123456789.")
	n, err := strconv.ParseFloat(w[1:len(w)-len(digits)], 64)
	u, ok := units[strings.ToLower(digits)]
	if err != nil || !ok || n*u.times >= 1<<63 {
		return model.Term{}, "", mistake("Write a size or a time with its unit, such as >1GB or >5m.")
	}
	op, says := apitypes.TermOpOver, "Over "
	if w[0] == '<' {
		op, says = apitypes.TermOpUnder, "Under "
	}
	return model.Term{Field: u.field, Op: op, Values: []string{strconv.FormatUint(uint64(n*u.times), 10)}}, says + w[1:], nil
}
