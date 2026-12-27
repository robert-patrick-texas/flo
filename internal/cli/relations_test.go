package cli

import (
	"strings"
	"testing"
)

// TestWhoSendsToWhom: the commands that give what the page Relationships shows, from site to site and around one host.
func TestWhoSendsToWhom(t *testing.T) {
	for typed, want := range map[string]string{
		"top src.site,dst.site --limit 3 -o csv":                 "S01",
		"top src.organization,dst.organization --limit 3 -o csv": "Operations",
		"top destinations --host 192.0.2.25 --limit 3 -o csv":    "s01-ws-",
	} {
		if out, errOut, code := runWith(t, "", "", strings.Fields(typed)...); code != 0 || !strings.Contains(out, want) {
			t.Errorf("flo %s ends with %d: %s%s", typed, code, out, errOut)
		}
	}
}
