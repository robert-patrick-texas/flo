package imports

import (
	"slices"
	"testing"
)

func TestTooManyWarningsSaySo(t *testing.T) {
	list := slices.Repeat([]string{"x"}, 100)
	if got := fewer(list); len(got) != 100 || got[99] != "x" {
		t.Errorf("a full list ends with %q", got[len(got)-1])
	}
	if got := fewer(append(list, "x", "x")); len(got) != 100 || got[99] != "3 more remarks have no room here." {
		t.Errorf("%d warnings, and the last is %q", len(got), got[len(got)-1])
	}
}
