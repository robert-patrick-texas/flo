//go:build load

package load

import "testing"

// TestPT03Rate is PT-03. 100,000 records a second for an hour, and 250,000 for 15 minutes. No record is lost without a report.
func TestPT03Rate(t *testing.T) { t.Skip("PT-03 is not built yet: the Reviewer for load builds it") }
