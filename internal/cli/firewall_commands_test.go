package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/connect"
)

const madeUpFirewall = "../connect/testdata/firewall.xml"

func TestFirewallExtract(t *testing.T) {
	out, errOut, code := runMock(t, "", "firewall", "extract", madeUpFirewall)
	for _, want := range []string{"FROM", "users, servers", "both-ways", "It holds these columns with every list in full", "Partner portal", "198.51.100.80/32", "192.0.2.215", "8443", "198.18.0.0/16, 198.19.0.0/16", `Rule "Cloud portal"`, "flo would suggest 4 published ports and 7 ranges from these 8 rules.", "output with -o json"} {
		if !strings.Contains(out, want) {
			t.Errorf("%q is not in\n%s%s", want, out, errOut)
		}
	}
	if code != ExitOK {
		t.Errorf("it ended with %d", code)
	}

	file, _, code := runMock(t, "", "firewall", "extract", madeUpFirewall, "-o", "json")
	if code != ExitOK || strings.Contains(out+file, "SECRET") {
		t.Errorf("it ended with %d, or shows a secret", code)
	}
	got, err := connect.ReadFirewall(t.Context(), strings.NewReader(file), time.Now())
	if err != nil || len(got.Servers) != 4 || len(got.Ranges) != 7 {
		t.Errorf("flo reads %+v from the file, and %v", got, err)
	}

	if strings.Contains(file, `"port_to": 0`) || !strings.Contains(file, `"port_to": 8443`) {
		t.Error("a rule that changes no port has one in the file")
	}

	out, _, _ = runMock(t, "", "firewall", "extract", madeUpFirewall, "-o", "csv")
	if want := "vsys1,Web farm,internet,internet,any,198.51.100.90,tcp/443;tcp/80;tcp/8000-8002,,,spread,192.0.2.224-192.0.2.231,\n"; !strings.Contains(out, want) {
		t.Errorf("the rule is not whole in\n%s", out)
	}
}

func TestFirewallExtractFails(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.txt")
	if err := os.WriteFile(path, []byte("set deviceconfig system hostname SECRET"), 0o600); err != nil {
		t.Fatal(err)
	}
	for want, args := range map[string][]string{"not as set commands": {path}, "no such file": {"/no/such/file"}} {
		out, errOut, code := runMock(t, "", append([]string{"firewall", "extract"}, args...)...)
		if code != ExitFailed || out != "" || !strings.Contains(errOut, want) || strings.Contains(errOut, "SECRET") {
			t.Errorf("%v ended with %d: %s%s", args, code, out, errOut)
		}
	}
	if _, _, code := runMock(t, "", "firewall", "extract"); code != ExitUsage {
		t.Errorf("without a file it ended with %d", code)
	}
}
