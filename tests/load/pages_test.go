//go:build load

package load

import "testing"

// TestPT06Pages is PT-06. 25 people at once, on 10 days and one billion records: 95 of 100 pages take under 2 seconds.
func TestPT06Pages(t *testing.T) { t.Skip("PT-06 is not built yet: the Reviewer for load builds it") }
