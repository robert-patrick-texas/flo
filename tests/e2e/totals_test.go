//go:build e2e

package e2e

import "testing"

// TestPT01Totals is PT-01. flogen sends a day of the whole network to flod. Every total, asked through the query layer, equals the truth file.
func TestPT01Totals(t *testing.T) { t.Skip("PT-01 is not built yet: the Joiner of the core builds it") }
