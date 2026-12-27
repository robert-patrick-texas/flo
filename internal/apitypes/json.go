package apitypes

import (
	"encoding/json/v2"
	"fmt"
	"io"
	"time"
)

// Write writes one answer. It uses the second version of Go's JSON package, which writes an empty list
// as [] and never as null: the contract promises a list.
func Write(w io.Writer, v any) error { return json.MarshalWrite(w, v) }

// Read reads one request or answer. strict refuses a field that the contract does not have, so that a
// mistyped field is an error and not a silent default. The caller limits r.
func Read(r io.Reader, v any, strict bool) error {
	return json.UnmarshalRead(r, v, json.RejectUnknownMembers(strict))
}

// Allows says that a person with the role r may do what needs the role need. A word that is not a role
// allows nothing, and nothing allows it.
func (r AccountRole) Allows(need AccountRole) bool {
	rank := map[AccountRole]int{AccountRoleReadOnly: 1, AccountRoleOperator: 2, AccountRoleAdmin: 3}
	return rank[need] > 0 && rank[r] >= rank[need]
}

// Text is the message of a problem as a command prints it: what happened, then what to do.
func (p Problem) Text() string {
	s := p.Title
	if p.Next != "" {
		s += " " + p.Next
	}
	for _, f := range p.Fields {
		if f.Line > 0 {
			s += fmt.Sprintf("\n  line %d, %s: %s", f.Line, f.Field, f.Message)
			continue
		}
		s += fmt.Sprintf("\n  %s: %s", f.Field, f.Message)
	}
	return s
}

func (p Problem) Error() string { return p.Text() }

// PointAt gives the time of a point of a series. Starts is there when the clocks change in the period: its points are not all as far apart.
func (a *Answer) PointAt(i int) time.Time {
	if i < len(a.Starts) {
		return a.Starts[i]
	}
	return a.Start.Add(time.Duration(int64(i)*a.Info.Step) * time.Second)
}
