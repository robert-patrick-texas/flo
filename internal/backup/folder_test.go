package backup

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// A share that is not mounted is a folder that is not there. A backup on the disk of the server would look well each night.
func TestAFolderThatIsNotThere(t *testing.T) {
	into := filepath.Join(t.TempDir(), "share", "flo")
	if _, err := Create(t.Context(), nil, "", nil, into, Asked); err == nil || !strings.Contains(err.Error(), "Mount its share") {
		t.Errorf("%v", err)
	}
	if _, err := os.Stat(filepath.Dir(into)); err == nil {
		t.Error("it made the folder")
	}
}

func TestPruneKeepsTheNewest(t *testing.T) {
	dir := t.TempDir()
	mine := Asked + "-" + server() + "-"
	for _, name := range []string{mine + "20260101T000000Z", mine + "20260103T000000Z", mine + "20260102T000000Z", BeforeRestore + "-" + server() + "-20250101T000000Z",
		"flo-another.example.com-20250101T000000Z", mine + "2-20250101T000000Z", "flo-notes"} {
		if err := os.WriteFile(filepath.Join(dir, name+ending), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	removed, err := Prune(filepath.Join(dir, mine+"20260103T000000Z"+ending), Asked, 2)
	if err != nil || len(removed) != 1 || filepath.Base(removed[0]) != mine+"20260101T000000Z"+ending {
		t.Errorf("removed %q, %v", removed, err)
	}
	if left, _ := os.ReadDir(dir); len(left) != 6 {
		t.Errorf("%d files stay, want 6", len(left))
	}
	// The clock was ahead when the other two were made: the one of now stays all the same.
	now := filepath.Join(dir, mine+"20251227T030000Z"+ending)
	if err := os.WriteFile(now, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if removed, err = Prune(now, Asked, 1); err != nil || len(removed) != 2 || slices.Contains(removed, now) {
		t.Errorf("removed %q, %v, and %s was made now", removed, err, now)
	}
}
