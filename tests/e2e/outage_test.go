//go:build e2e

package e2e

import "testing"

// TestPT05Outage is PT-05. ClickHouse stops for ten minutes under load. Nothing is lost, and nothing counts twice.
func TestPT05Outage(t *testing.T) { t.Skip("PT-05 is not built yet: the lane store builds it") }
