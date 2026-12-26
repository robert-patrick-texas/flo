package flogen

import (
	"path/filepath"
	"testing"
)

func load(t testing.TB, name string) *Scenario {
	t.Helper()
	s, err := Load(filepath.Join("../../testdata/scenarios", name+".toml"))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// TestTheWholeNetwork works out every total of a part of the hour twice: from the conversations, and from the packets by the roles.
func TestTheWholeNetwork(t *testing.T) {
	s := load(t, "hour")
	s.Minutes = 6
	_, want, c, _ := play(t, s)
	agree(t, want, c)
	t.Logf("total %+v, outside %+v, marks of %d kinds", want.Total, want.Outside, len(c.marks))
}
