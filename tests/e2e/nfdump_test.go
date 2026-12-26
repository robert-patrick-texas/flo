//go:build e2e

package e2e

import "testing"

// TestPT11Nfdump is PT-11. The payloads of one capture file go to flod and to nfcapd. Both report the same flows, packets and bytes.
func TestPT11Nfdump(t *testing.T) { t.Skip("PT-11 is not built yet: the lane receive builds it") }
