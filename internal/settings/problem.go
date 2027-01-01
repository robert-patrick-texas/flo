package settings

import (
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"golang.org/x/text/unicode/norm"

	"github.com/robert-patrick-texas/flo/contract"
	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// needs has the least role of each operation. The contract is the one place that names them.
var needs = sync.OnceValues(func() (map[string]contract.Route, error) {
	routes, err := contract.Routes()
	if err != nil {
		return nil, err
	}
	m := make(map[string]contract.Route, len(routes))
	for _, r := range routes {
		m[r.Operation] = r
	}
	return m, nil
})

// Check refuses what the contract does not allow a role. operation is an operationId, such as createLabel. The API
// checks each route too: here it holds for every other way to the same change.
func Check(v model.Viewer, operation string) error {
	m, err := needs()
	if err != nil {
		return err
	}
	route, ok := m[operation]
	if !ok {
		return fmt.Errorf("the contract has no operation %s", operation)
	}
	if route.Allows(v.Role) {
		return nil
	}
	return refused(route.Role)
}

func refused(need apitypes.AccountRole) error {
	return apitypes.Problem{Code: "refused", Status: http.StatusForbidden, Role: need,
		Title: "Your role cannot do this.", Next: fmt.Sprintf("It needs the role %s. Ask an admin.", need)}
}

func wrongRevision(word string) error {
	return apitypes.Problem{Code: "wrong_revision", Status: http.StatusConflict,
		Title: "Someone changed this " + word + " while you worked on it.", Next: "Open it again and repeat your change."}
}

func inUse(word, name string, by []apitypes.Ref) error {
	more := ""
	if len(by) > maxUsers {
		by, more = by[:maxUsers], " and more"
	}
	var names []string
	for _, r := range by[:min(len(by), 3)] {
		names = append(names, spaced.Replace(r.Kind)+" "+r.Name)
	}
	if len(by) > 3 {
		more = " and more"
	}
	return apitypes.Problem{Code: "in_use", Status: http.StatusConflict, UsedBy: by,
		Title: fmt.Sprintf("The %s %s is still used by %s%s.", word, name, strings.Join(names, ", "), more), Next: "Take it out there first."}
}

// spaced turns the word of a kind, such as alert_rule, into words for people.
var spaced = strings.NewReplacer("_", " ", "-", " ")

// many counts things in words: 1 range, 2 ranges.
func many(n int, one, more string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, more)
}

// maxUsers is how many users of a thing an answer names.
const maxUsers = 100

func conflict(code, title, next string) error {
	return apitypes.Problem{Code: code, Status: http.StatusConflict, Title: title, Next: next}
}

// mistakes collects what is wrong with an input, so that a person sees all of it at once.
type mistakes []apitypes.FieldProblem

// maxMistakes is how many of them an answer has.
const maxMistakes = 100

func (m *mistakes) add(field, format string, args ...any) {
	if len(*m) < maxMistakes {
		*m = append(*m, apitypes.FieldProblem{Field: field, Message: fmt.Sprintf(format, args...)})
	}
}

func (m *mistakes) problem() error { return apitypes.Mistakes(*m) }

// once takes the doubles out of a list. Each text stays where it is first. A cell of a file can have a million of them before anything counts them.
func once(list []string) []string {
	seen := make(map[string]bool, len(list))
	return slices.DeleteFunc(list, func(text string) bool {
		double := seen[text]
		seen[text] = true
		return double
	})
}

// text brings a name or a note into its normal form: é is one character, and not an e with an accent. How long it may be is in the contract: see within.
func (m *mistakes) text(field string, s *string, least int) {
	*s = norm.NFC.String(strings.TrimSpace(*s))
	if len(*s) < least {
		m.add(field, "is missing")
	}
}

// line is text for what stands in one line of a table or a list, such as a name.
func (m *mistakes) line(field string, s *string, least int) {
	if m.text(field, s, least); strings.ContainsAny(*s, "\n\t") {
		m.add(field, "has a line break or a tab: give it in one line")
	}
}

// isTaken says that another thing of the kind has the same value.
func isTaken(word, field string) error {
	return apitypes.Problem{Code: "taken", Status: http.StatusConflict,
		Title: fmt.Sprintf("Another %s has this %s.", word, strings.ReplaceAll(field, "_", " ")), Next: "Choose another one, or change the other " + word + ".",
		Fields: []apitypes.FieldProblem{{Field: field, Message: "is taken"}}}
}

// explain turns what PostgreSQL refuses into words. taken leads from a unique index to the field that it protects.
func explain(err error, word string, taken map[string]string) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return apitypes.NotFound(word)
	}
	pg, ok := errors.AsType[*pgconn.PgError](err)
	if !ok {
		return err
	}
	switch pg.Code {
	case "23505": // unique_violation
		if field, known := taken[pg.ConstraintName]; known {
			return isTaken(word, field)
		}
	case "23514": // check_violation
		return apitypes.Problem{Code: "invalid", Status: http.StatusBadRequest, Title: "The request has a mistake.",
			Next: "A value is outside what flo accepts: " + strings.ReplaceAll(strings.TrimSuffix(pg.ConstraintName, "_check"), "_", " ") + "."}
	case "23503": // foreign_key_violation
		return apitypes.NotPossible("The change names a thing that does not exist.", "Choose one from the list.")
	case "22021", "22P05": // character_not_in_repertoire, untranslatable_character
		return apitypes.Invalid("The request holds a character that cannot be stored.", "Take out the control characters.")
	case "55P03": // lock_not_available
		return apitypes.Problem{Code: "busy", Status: http.StatusServiceUnavailable, Title: "Another change of the settings is still running.", Next: "Try again in a minute."}
	}
	return err
}
