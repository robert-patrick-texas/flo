//go:build e2e

package e2e

import "testing"

// TestPT04Restart is PT-04. flod restarts under load, and the number of lost records is known.
func TestPT04Restart(t *testing.T) { t.Skip("PT-04 is not built yet: the lane receive builds it") }
