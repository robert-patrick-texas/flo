package apitypes

import (
	"strings"
	"testing"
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
