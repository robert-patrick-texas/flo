package query

import (
	"testing"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
)

func TestUnavailable(t *testing.T) {
	busy := apitypes.Problem{Status: 503, Title: "The database is busy.", Next: "Try again."}
	if got := Unavailable(t.Context(), busy); got != "The database is busy. Try again." {
		t.Errorf("busy: %q", got)
	}
	if got := Unavailable(t.Context(), apitypes.Problem{Status: 400, Title: "Wrong."}); got != "" {
		t.Errorf("a wrong question: %q", got)
	}
}
