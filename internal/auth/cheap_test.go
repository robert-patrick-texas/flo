package auth

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestNoProgramHasTheCheapHash: a password in a real flo is always hashed at the usual cost, and the constructor for tests stays in tests.
func TestNoProgramHasTheCheapHash(t *testing.T) {
	if got := New(nil, nil).passwords.cost; got != usual || usual.memory < 64<<10 || usual.passes < 3 {
		t.Errorf("a program hashes at the cost %+v", got)
	}
	read := 0
	for _, top := range []string{"../../cmd", "../../internal", "../../tools"} {
		err := filepath.WalkDir(top, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") || path == "../../internal/auth/auth.go" {
				return err
			}
			text, err := os.ReadFile(path)
			if read++; bytes.Contains(text, []byte("NewForTests(")) {
				t.Errorf("%s has the hash for tests", path)
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if read < 300 {
		t.Errorf("only %d files were read", read)
	}
}
