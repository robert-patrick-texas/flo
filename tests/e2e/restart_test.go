//go:build e2e

package e2e

import "testing"

// TestPT04Restart is PT-04. flod restarts under load, and the number of lost records is known.
func TestPT04Restart(t *testing.T) {
	t.Skip("PT-04 for the receiver is TestRestartUnderLoad in cmd/flod, which make check runs. The Joiner of the core adds the count of what is stored")
}
