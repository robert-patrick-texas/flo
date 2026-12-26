//go:build e2e

package e2e

import "testing"

// TestPT12Questions is PT-12. Each question of docs/design/requirements.md has an answer in the API, and flo prints the same numbers.
func TestPT12Questions(t *testing.T) {
	t.Skip("PT-12 is not built yet: the Joiner of the reach builds it")
}
