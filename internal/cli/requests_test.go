package cli

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// asks holds each option of each command that asks flo-api. The mock takes any value for an answer, so only testdata/requests.txt
// shows that an option arrives, and as what. Read the difference before you keep it: a wrong value there stays wrong.
var asks = []string{
	"status --socket none",
	"top apps --site S01 --region west --app backup --org ops-field --label contractors --group internet-business --provider microsoft-365 --tag teams-unmarked --host 192.0.2.25 --search bytes:>1GB",
	"top apps --port 443 --router s01-wan-r01 --interface s01-wan-r01:Te0/0/0 --circuit 801 --view interface --direction in --limit 7 --order name --measure flows --last 15m",
	"top apps --with previous --order grew --minimum 1e6 --period yesterday", "top apps --with yesterday --order change_percent", "top apps --with last-week --order change --period today", "top apps --from 2026-12-14 --to 2026-12-15 --with-from 2026-12-07 --with-to 2026-12-08",
	"top apps --from 2026-12-14 --to 2026-12-15T10:05 --order in", "top apps --export NEW --order out", "top hours --period today-and-yesterday",
	"top talkers --site S01 --region west --app backup --org ops-field --label contractors --group internet-business --provider microsoft-365 --tag teams-unmarked --host 192.0.2.25 --search port:445 --by sites --limit 7",
	"top talkers --port 443 --router s01-wan-r01 --interface s01-wan-r01:Te0/0/0 --circuit 801 --by apps --direction in --last 15m", "top talkers --period yesterday", "top talkers --from 08:00 --to 09:00",
	"compare sites --with previous", "compare sites --with last-week --direction out --measure hosts", "compare sites", "compare sites --with yesterday --order name --limit 5 --minimum 5",
	"compare sites --from 2026-12-14 --to 2026-12-15 --with-from 2026-12-07 --with-to 2026-12-08",
	"compare sites --site S01 --region west --app backup --org ops-field --label contractors --group internet-business --provider microsoft-365 --tag teams-unmarked --host 192.0.2.25 --search bytes:>1GB --export NEW -o json",
	"compare sites --port 443 --router s01-wan-r01 --interface s01-wan-r01:Te0/0/0 --circuit 801 --view outside --last 30m", "compare sites --period today", "compare sites --last 7d", "compare sites --last 30d",
	"flows --site S01 --region west --app backup --org ops-field --label contractors --group internet-business --provider microsoft-365 --tag teams-unmarked --host 192.0.2.25 --search bytes:>1GB --limit 3",
	"flows --port 443 --router s01-wan-r01 --interface s01-wan-r01:Te0/0/0 --circuit 801 --view all --order longest --direction out --limit 2 --last 5m",
	"flows --order largest --period yesterday --export NEW", "flows --order oldest --from 08:00 --to 09:00 --limit 1",
	"capacity --site S01 --region west --router s01-wan-r01 --interface s01-wan-r01:Te0/0/0 --circuit 801 --search role:wan --order grows --limit 5", "capacity --period yesterday", "capacity --last 30d", "capacity --from 2026-12-14 --to 2026-12-15",
	"usual --site S01 --region west --app backup --org ops-field --label contractors --group internet-business --provider microsoft-365 --tag teams-unmarked --host 192.0.2.25 --search port:443 --direction in --measure flows",
	"usual --port 443 --router s01-wan-r01 --interface s01-wan-r01:Te0/0/0 --circuit 801 --last 6h", "usual --period today", "usual --from 08:00 --to 09:00",
	"conversations --site S01 --region west --app backup --org ops-field --label contractors --group internet-business --provider microsoft-365 --tag teams-unmarked --host 192.0.2.25 --search bytes:>1GB --limit 3",
	"conversations --port 443 --router s01-wan-r01 --interface s01-wan-r01:Te0/0/0 --circuit 801 --view interface --order longest --direction in --limit 2 --last 5m",
	"conversations --one-way --order newest --period yesterday --export NEW", "conversations --from 08:00 --to 09:00 --limit 1",
	"explain 198.18.0.10", "explain --interface s01-wan-r01:Te0/0/0 --at 09:05",
	"routers list --site S01 --find wan", "routers list --disabled", "routers list --waiting", "routers list --ignored", "routers health --site S01 --find wan --trouble", "routers faults --last 7d", "routers faults --period yesterday",
	"routers faults --from 2026-12-14 --to 2026-12-15", "routers report s01-wan-r01", "routers events --router s01-wan-r01 --period yesterday --limit 5", "routers events --last 2h", "routers events --from 08:00 --to 09:00",
	"routers interfaces s01-wan-r01 --find uplink --role not-set", "routers balance --last 2h", "routers balance --period today", "routers balance --from 08:00 --to 09:00",
	"routers check", "routers check --all", "routers check s01-wan-r01", "limits list", "limits set bytes-low 85% bytes-high shipped",
	"routers accept 192.0.2.77 --name s02-wan-r01 --site S02 --position site-edge", "routers ignore 192.0.2.77", "routers ignore 192.0.2.77 --undo", "routers discover s01-wan-r01",
	"import sites testdata/ranges.csv --plan --replace", "import routers testdata/ranges.csv --plan --replace", "import interfaces testdata/ranges.csv --plan --replace", "import circuits testdata/ranges.csv --plan --replace",
	"import ranges testdata/ranges.csv --plan --replace", "import ranges testdata/ranges.csv --yes --replace-edits", "import organizations testdata/ranges.csv --plan --replace", "import labels testdata/ranges.csv --plan --replace",
	"import servers testdata/ranges.csv --plan --replace", "import published-servers testdata/ranges.csv --plan --replace", "import hosts testdata/ranges.csv --plan --replace", "import hirdir testdata/ranges.csv --plan --replace", "import palo-alto testdata/ranges.csv --plan --replace",
	"import infoblox --source Infoblox --plan", "import infoblox", "import history --kind ranges --limit 5", "import show 42", "import apply 42 --replace-edits", "import apply 42", "import rollback 42 --yes", "import sources", "import download labels",
	"tag list", "tag rebuild teams-unmarked --from 2026-12-14 --to 2026-12-15 --reason Why --yes --no-wait", "tag rebuild teams-unmarked --from 2026-12-14 --to 2026-12-15 --dry-run",
	"tag add teams-unmarked --match site:S01 --from 2026-12-14 --to 2026-12-15 --reason Why --yes --no-wait", "tag add teams-unmarked --match site:S01 --from 2026-12-14 --to 2026-12-15 --dry-run",
	"tag remove teams-unmarked --from 2026-12-14 --to 2026-12-15 --reason Why --yes --no-wait", "tag remove teams-unmarked --from 08:00 --to 09:00 --dry-run",
	"site list", "site rebuild S01 --from 2026-12-14 --to 2026-12-15 --reason Why --yes --no-wait", "site rebuild S01 --from 2026-12-14 --to 2026-12-15 --dry-run",
	"category list", "category rebuild --from 2026-12-14 --to 2026-12-15 --reason Why --yes --no-wait", "category rebuild --from 2026-12-14 --to 2026-12-15 --dry-run",
	"alerts list", "alerts list --state closed --kind circuit --limit 5 --last 7d", "alerts list --state all --period yesterday", "alerts list --from 08:00 --to 09:00", "alerts seen 81", "alerts rules",
	"security contacts --site S01 --region west --app backup --org ops-field --label contractors --group internet-business --provider microsoft-365 --tag teams-unmarked --host 192.0.2.25 --search port:445 --last 24h", "security contacts --port 443 --router s01-wan-r01 --interface s01-wan-r01:Te0/0/0 --circuit 801 --direction in --period yesterday", "security contacts --from 08:00 --to 09:00",
	"security fan-out --site S01 --region west --app backup --org ops-field --label contractors --group internet-business --provider microsoft-365 --tag teams-unmarked --host 192.0.2.25 --search port:445 --last 24h", "security fan-out --port 443 --router s01-wan-r01 --interface s01-wan-r01:Te0/0/0 --circuit 801 --direction in --period yesterday --order bytes", "security fan-out --from 08:00 --to 09:00",
	"security new-destinations --site S01 --region west --app backup --org ops-field --label contractors --group internet-business --provider microsoft-365 --tag teams-unmarked --host 192.0.2.25 --search port:445 --last 24h", "security new-destinations --port 443 --router s01-wan-r01 --interface s01-wan-r01:Te0/0/0 --circuit 801 --direction in --period yesterday", "security new-destinations --from 08:00 --to 09:00",
	"security rare-ports --site S01 --region west --app backup --org ops-field --label contractors --group internet-business --provider microsoft-365 --tag teams-unmarked --host 192.0.2.25 --search port:445 --last 24h", "security rare-ports --port 443 --router s01-wan-r01 --interface s01-wan-r01:Te0/0/0 --circuit 801 --direction in --period yesterday", "security rare-ports --from 08:00 --to 09:00",
	"connections --last 7d", "connections --period yesterday", "connections --from 08:00 --to 09:00", "connections show VPN~East --last 7d", "connections show VPN~East --period yesterday", "connections show VPN~East --from 08:00 --to 09:00", "import connections testdata/ranges.csv --plan --replace",
	"disabled list --kind tag --older-than 30d", "disabled enable --all --kind tag --older-than 30d --reason Why --yes", "disabled enable --all --dry-run",
	"disabled delete --all --kind tag --older-than 30d --reason Why --yes", "disabled delete --all --kind tag --older-than 30d --dry-run",
	"flows remove --before 2026-12-20 --reason Why --yes", "flows remove --before 2026-12-20T08:30 --summaries --dry-run",
	"audit clear --before 2026-06-01 --reason Why --yes", "audit clear --before 2026-06-01T08:30 --dry-run",
	"servers list", "servers list --find payroll --site DC1 --public yes --ended", "servers show payroll",
	"servers add Backup --address 192.0.2.20~tcp~443~8000-8100 --address 2001:db8:1::20~tcp~443~public --address 192.0.2.21~tcp~8443~public~at~203.0.113.81~443 --note Example --since 2026-12-14", "servers add Backup --address 192.0.2.20 --dry-run",
	"servers change payroll --add 192.0.2.0/28 --remove 198.18.101.20 --name Pay --note Example --since 2026-12-14", "servers change payroll --name Pay --dry-run",
	"servers end payroll --at 2026-12-31", "servers end payroll --undo", "servers end payroll", "servers delete payroll --yes",
	"names clear --range 192.0.2.0/24 --yes", "names clear --dry-run",
	"user list", "user add example --name Example --role operator", "user password example-operator", "user role example-operator admin", "user enable example-operator", "user disable example-operator", "user delete example-operator --yes",
	"user token list", "user token add Report --file NEW --days 90 --role operator", "user token end 7",
}

func TestWhatEachOptionSends(t *testing.T) {
	secret := regexp.MustCompile(`"password":"[^"]*"`) // a new one each time
	var b strings.Builder
	for n, line := range asks {
		var sent []string
		own := routes{"*": func(_ http.ResponseWriter, r *http.Request) {
			body, err := io.ReadAll(r.Body)
			if err != nil {
				t.Error(err)
			}
			r.Body = io.NopCloser(bytes.NewReader(body))
			path := strings.TrimPrefix(r.URL.RequestURI(), "/api/v1")
			text := strings.TrimSpace(r.Method + " " + path + " " + secret.ReplaceAllString(string(body), `"password":"..."`))
			if path != "/version" && (len(sent) == 0 || sent[len(sent)-1] != text) { // it asks again until a work is done
				sent = append(sent, text)
			}
		}}
		args := strings.ReplaceAll(line, "NEW", filepath.Join(t.TempDir(), fmt.Sprint(n)))
		if _, errOut, code := runOver(t, own, "", "", cutAtSpaces(args)...); code == ExitUsage {
			t.Errorf("flo %s was typed wrong: %s", line, errOut)
		}
		fmt.Fprintf(&b, "$ flo %s\n%s\n\n", line, strings.Join(sent, "\n"))
	}
	sameAsKept(t, "requests", b.String())
}

// A new option without a line in asks could be dropped, and no other test would see it.
func TestEachOptionIsInTheTestOfTheRequests(t *testing.T) {
	used, tops := map[string]map[string]bool{}, map[string]bool{}
	for _, line := range asks {
		c, rest, err := New(&App{}).Find(cutAtSpaces(line))
		if err != nil {
			t.Fatal(err)
		}
		if err := c.ParseFlags(rest); err != nil {
			t.Fatal(err)
		}
		path := pathOf(c)
		if used[path] == nil {
			used[path] = map[string]bool{}
		}
		tops[strings.Fields(path)[1]] = true
		c.Flags().Visit(func(f *pflag.Flag) { used[path][f.Name] = true })
	}
	for _, leaf := range leaves(New(&App{})) {
		if !tops[strings.Fields(leaf.CommandPath())[1]] { // it asks the collector, or belongs to another part and its tests
			continue
		}
		have := used[pathOf(leaf)]
		if have == nil {
			t.Errorf("%s has no line in asks", leaf.CommandPath())
		}
		leaf.LocalNonPersistentFlags().VisitAll(func(f *pflag.Flag) {
			if !f.Hidden && f.Name != "help" && !have[f.Name] {
				t.Errorf("--%s of %s is in no line of asks", f.Name, leaf.CommandPath())
			}
		})
	}
}

// pathOf names a command. All kinds of flo import are made by one function, so they have one name here.
func pathOf(c *cobra.Command) string {
	for _, k := range importKinds {
		if c.CommandPath() == "flo import "+k.name {
			return "flo import KIND"
		}
	}
	return c.CommandPath()
}
