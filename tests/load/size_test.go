//go:build load

package load

import (
	"os"
	"strconv"
	"testing"
)

// size is what a run takes from the environment. Without a word there, it has the full size of docs/PILOT.md.
func size(t *testing.T, name string, full int) int {
	t.Helper()
	word := os.Getenv("FLO_LOAD_" + name)
	if word == "" {
		return full
	}
	n, err := strconv.Atoi(word)
	if err != nil || n < 0 {
		t.Fatalf("FLO_LOAD_%s must be a whole number, and not %q", name, word)
	}
	return n
}

func rate(t *testing.T) int { return size(t, "RATE", 100_000) } // records a second of the steady load

func seconds(t *testing.T) int { return size(t, "SECONDS", 3600) } // of the steady load

func records(t *testing.T) int { return size(t, "HISTORY", 1_000_000_000) } // stored before the pages are opened

func days(t *testing.T) int { return max(1, size(t, "DAYS", 10)) } // of the history
