package apitypes

import (
	"strings"
	"testing"
	"time"
)

// The contract promises lists, and that no data is null.
func TestAnEmptyListIsNotNull(t *testing.T) {
	var b strings.Builder
	if err := Write(&b, Answer{Rows: []Row{{}}}); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"columns":[]`, `"key":[]`, `"in":null`} {
		if !strings.Contains(b.String(), want) {
			t.Errorf("%s is not in %s", want, b.String())
		}
	}
	if strings.Contains(b.String(), "points_in") {
		t.Errorf("a total has points: %s", b.String())
	}
}

func TestReadRefusesAFieldThatIsNotThere(t *testing.T) {
	var q Query
	if err := Read(strings.NewReader(`{"groupby":["app"]}`), &q, true); err == nil {
		t.Error("groupby is a field")
	}
	if err := Read(strings.NewReader(`{"groupby":["app"]}`), &q, false); err != nil {
		t.Errorf("a newer server may send more: %v", err)
	}
}

func TestAllows(t *testing.T) {
	if !AccountRoleAdmin.Allows(AccountRoleOperator) || AccountRoleReadOnly.Allows(AccountRoleOperator) || AccountRole("king").Allows(AccountRoleReadOnly) || AccountRoleAdmin.Allows("") {
		t.Error("the order of the roles is wrong")
	}
}

func TestTheTimeOfAPoint(t *testing.T) {
	start := time.Date(2026, 11, 1, 4, 0, 0, 0, time.UTC)
	a := Answer{Start: start, Info: Info{Step: 3600}}
	if got := a.PointAt(3); !got.Equal(start.Add(3 * time.Hour)) {
		t.Errorf("point 3 is at %v", got)
	}
	a.Starts = []time.Time{start, start.Add(25 * time.Hour)}
	if got := a.PointAt(1); !got.Equal(start.Add(25 * time.Hour)) {
		t.Errorf("on the day of 25 hours point 1 is at %v", got)
	}
}
