package cli

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var rewrite = flag.Bool("update", false, "write testdata again. Read the difference before you keep it")

// one is a command as a person types it. in is the answer to its question.
type one struct {
	scene, in string
	args      string // cut at spaces; ~ stands for a space inside an argument
}

// kept has the commands of each file in testdata. Each command runs against the mock API.
var kept = map[string][]one{
	"status": {{args: "status"}, {args: "status -o jsonl"}, {args: "status -o csv"}, {scene: "state=failed", args: "status --socket testdata/none"}, {scene: "state=signed-out", args: "status"}},
	"top": {{args: "top hosts --site S01 --last 1h --limit 3"}, {args: "top apps --with yesterday --limit 3"}, {args: "top sites,apps --period today --limit 2 -o csv"},
		{args: "top circuits --router 301 --measure bits_per_second --limit 2"}, {args: "top circuits"}, {args: "top hosts --measure hosts --limit 2"}, {args: "top hosts --measure hosts --with yesterday"},
		{args: "top apps --direction in --limit 2 --with last-week -o jsonl"}, {scene: "state=partial", args: "top apps --limit 2"}, {scene: "state=empty", args: "top apps"},
		{args: "top apps --from 08:00 --to 09:00 --limit 1"}, {args: "top"}, {args: "top nothing"}, {args: "top apps --site S0X"}, {args: "top apps --order grew"}, {args: "top apps --limit 501"}, {args: "top apps --view outside --limit 1"},
		{scene: "state=failed,only=query", args: "top apps"}, {scene: "role=read-only", args: "top tags --limit 2"}, {args: "top routers --limit 1"}, {args: "top sites,data-centers --limit 1"}, {args: "top hours -o csv"}},
	"capacity": {{args: "capacity --site S01"}, {args: "capacity --last 24h --order soonest --limit 1 -o csv"}, {scene: "state=empty", args: "capacity"}, {scene: "state=partial", args: "capacity --order grows"}, {args: "capacity --app backup"},
		{args: "usual --site S01 --last 2h"}, {args: "usual --last 2h --measure flows -o csv"}, {args: "usual --view outside"}, {scene: "state=failed", args: "usual"}},
	"compare": {{args: "compare apps --site S01 --last 1h --with yesterday --limit 3"}, {scene: "state=partial", args: "compare sites --with yesterday --direction in --limit 2"}, // the mock knows no other period
		{args: "compare sites --with yesterday --with-from 2026-12-07"}, {args: "compare sites --with-from 2026-12-07"}, {args: "compare sites --last 1h --with-from 2026-12-07 --with-to 2026-12-08"}},
	"flows": {{args: "flows --host 192.0.2.25 --last 15m --limit 2"}, {args: "flows --limit 1 -o csv"}, {args: "flows --limit 1 -o jsonl"}, {args: "flows --limit 1 -o json"}, {scene: "state=empty", args: "flows"},
		{scene: "state=partial", args: "flows --limit 1 --view all --router 301"}, {args: "flows --host S01"}, {args: "flows --last 1x"}, {args: "flows --to 10:00"}, {args: "flows --last 1h --period today"}},
	"flows-remove": {{args: "flows remove --before 2026-12-20 --dry-run"}, {in: "n\n", args: "flows remove --before 2026-12-20 --reason Space"}, {in: "y\n", args: "flows remove --before 2026-12-20T08:30 --reason Space"},
		{args: "flows remove --before 2026-12-20 --reason Space --yes -o json"}, {args: "flows remove --before 2026-12-20 --dry-run -o csv"}, {scene: "role=operator", args: "flows remove --before 2026-12-20 --dry-run"},
		{args: "flows remove --before June --dry-run"}, {args: "flows remove --before 2026-12-20"}, {args: "flows remove --reason x"}, {args: "flows remove"}, {args: "flows removes"}},
	"conversations": {{args: "conversations --site S01 --limit 2"}, {args: "conversations --limit 1 -o csv"}, {args: "conversations --limit 1 -o jsonl"}, {scene: "state=empty", args: "conversations --one-way"}},
	"pairs":         {{args: "pairs 198.18.0.25 --limit 3"}, {args: "pairs 198.18.0.25 198.18.100.31 -o csv"}, {scene: "state=empty", args: "pairs 198.18.0.25"}, {scene: "role=read-only", args: "pairs 198.18.0.25 --order last -o jsonl"}, {args: "pairs"}, {args: "pairs 198.18.0.25 --order name"}, {scene: "state=partial", args: "pairs 198.18.0.25 --limit 1"}},
	"explain": {{args: "explain 198.18.0.10"}, {args: "explain 2001:db8::1"}, {args: "explain 198.18.0.10 -o csv"}, {args: "explain 198.18.0.10 -o json"}, {args: "explain --interface s01-wan-r01:Te0/0/0 --at 10:05"},
		{args: "explain --interface s01-wan-r01:Te9 --at 09:05"}, {args: "explain --interface s01-wan-r01"}, {args: "explain example"}, {args: "explain"}},
	"routers": {{args: "routers list --find s01"}, {args: "routers list --waiting"}, {args: "routers list --waiting --site S01"}, {args: "routers health --find s01"}, {args: "routers health --find s01 -o csv"}, {scene: "state=empty", args: "routers health --trouble"}, {args: "routers faults"},
		{args: "routers report s01-wan-r01"}, {args: "routers report none"}, {args: "routers events --router s01-wan-r01 --last 30d"}, {args: "routers balance"}, {args: "routers interfaces s01-wan-r01 --find s01-wan"},
		{args: "routers accept 192.0.2.77 --name s02-wan-r01 --site S02 --position site-edge"}, {args: "routers accept 192.0.2.77 --name s02-wan-r01"}, {scene: "role=operator", args: "routers accept 192.0.2.77 --name s02-wan-r01 --site S02"},
		{args: "routers ignore 192.0.2.77"}, {args: "routers ignore 192.0.2.77 --undo -o jsonl"}, {args: "routers discover s01-wan-r01 s02-wan-r01"},
		{args: "routers check"}, {args: "routers check s05-wan-r01"}, {args: "routers check s01-wan-r01"}, {args: "routers check --all -o csv"}, {scene: "state=empty", args: "routers check"}, {args: "routers check s05-wan-r01 --all"}, {scene: "role=operator", args: "routers check"}},
	"limits": {{args: "limits list"}, {args: "limits list -o csv"}, {args: "limits set bytes-low 85"}, {args: "limits set esp-low 80 esp-high 95 -o jsonl"}, {args: "limits set bytes-low shipped"}, {args: "limits set esp-low 90"}, {args: "limits set router-days 0"},
		{args: "limits set made-up 5"}, {args: "limits set bytes-low"}, {args: "limits set bytes-low many"}, {scene: "role=operator", args: "limits set bytes-low 85"}},
	"import": {{args: "import ranges testdata/ranges.csv --plan"}, {args: "import ranges testdata/ranges.csv"}, {args: "import ranges testdata/ranges.csv --yes"}, {args: "import ranges testdata/ranges.csv -o json"}, {args: "import ranges testdata/none.csv"},
		{args: "import show 42 -o csv"}, {args: "import history"}, {args: "import history --kind ranges -o csv"}, {args: "import rollback 42"}, {args: "import rollback x"}, {args: "import sources"}, {args: "import infoblox --plan"},
		{args: "import vakr"}, {args: "import download interfaces"}, {args: "import download hirdir"}, {args: "import download hosts"}},
	"tag": {{args: "tag list"}, {args: "tag rebuild teams-unmarked --from 2026-12-14 --to 2026-12-15 --dry-run"}, {in: "y\n", args: "tag add teams-unmarked --match site:S01~port:445 --from 2026-12-14 --to 2026-12-15 --reason Case~1234"},
		{args: "tag remove teams-unmarked --from 2026-12-14 --to 2026-12-15 --reason Renamed"}, {args: "tag remove teams-unmarked --from 2026-12-14 --to 2026-12-15 --reason Renamed --yes --no-wait -o jsonl"},
		{args: "tag add teams-unmarked --from 2026-12-14 --to 2026-12-15 --reason x"}, {args: "tag rebuild teams-unmarked --from 2026-12-14 --to 2026-12-15"}, {args: "tag rebuild teams-unmarked --from 2026-12-15 --to 2026-12-14 --dry-run"},
		{args: "tag rebuild none --from 2026-12-14 --to 2026-12-15 --dry-run"}, {scene: "role=operator", args: "tag rebuild teams-unmarked --from 2026-12-14 --to 2026-12-15 --dry-run"}},
	"site": {{args: "site list"}, {args: "site rebuild S01 --from 2026-12-14 --to 2026-12-15 --dry-run"}, {in: "y\n", args: "site rebuild S01 --from 2026-12-14 --to 2026-12-15 --reason It~lies~behind~DC1"},
		{args: "site rebuild S0X --from 2026-12-14 --to 2026-12-15 --dry-run"}},
	"category": {{args: "category list"}, {args: "category list -o csv"}, {args: "category rebuild --from 2026-12-14 --to 2026-12-15 --dry-run -o json"}},
	"alerts":   {{args: "alerts list"}, {args: "alerts list --state all --last 7d --kind circuit -o csv"}, {scene: "state=empty", args: "alerts list"}, {args: "alerts seen 81"}, {scene: "role=read-only", args: "alerts seen 81"}, {args: "alerts rules"}},
	"security": {{args: "security contacts"}, {args: "security contacts -o csv"}, {scene: "state=empty", args: "security contacts"}, {scene: "role=read-only", args: "security contacts"}, {args: "security contacts --view outside"}, {args: "security fan-out --order bytes"}, {args: "security new-destinations"}, {args: "security rare-ports"}},
	"audit": {{args: "audit clear --before 2026-06-01 --dry-run"}, {in: "y\n", args: "audit clear --before 2026-06-01 --reason Yearly~cleanup"}, {in: "n\n", args: "audit clear --before 2026-06-01T08:30 --reason Yearly~cleanup"},
		{args: "audit clear --before 2026-06-01 --reason Yearly~cleanup --yes -o json"}, {args: "audit clear --before 2026-06-01 --reason Yearly~cleanup --yes -o csv"}, {scene: "role=operator", args: "audit clear --before 2026-06-01 --dry-run"},
		{args: "audit clear --before June --dry-run"}, {args: "audit clear --before 2026-06-01"}, {args: "audit clear --reason x"}, {args: "audit clear"}},
	"servers": {{args: "servers list"}, {args: "servers list -o csv"}, {args: "servers list --public finding -o jsonl"}, {scene: "state=empty", args: "servers list"}, {scene: "state=empty", args: "servers list --ended"}, {args: "servers show payroll"}, {args: "servers show File~server~S27 -o csv"}, {args: "servers show none"},
		{args: "servers add Backup --address 192.0.2.20~tcp~443 --dry-run"}, {args: "servers add Backup"}, {args: "servers add Backup --address 192.0.2.300"}, {args: "servers add Backup --address 192.0.2.20~tcp~https"}, {args: "servers add Backup --address 192.0.2.20~public~203.0.113.80"},
		{args: "servers add Backup --address 192.0.2.20~443"}, {scene: "role=read-only", args: "servers add Backup --address 192.0.2.20"}, {args: "servers change payroll"}, {args: "servers change payroll --remove 192.0.2.99"}, {args: "servers end payroll --at 2026-12-31 --undo"},
		{in: "n\n", args: "servers delete payroll"}, {in: "y\n", args: "servers delete payroll"}, {scene: "role=operator", args: "servers delete payroll --yes"}},
	"connections": {{args: "connections"}, {args: "connections -o csv"}, {args: "connections --last 1x"}, {scene: "state=empty", args: "connections"}, {scene: "role=read-only", args: "connections show Example~partner"}, {args: "connections show cloud~access -o csv"}, {args: "connections show none"}},
	"names":       {{args: "names clear --dry-run"}, {in: "y\n", args: "names clear --range 192.0.2.0/24"}, {in: "n\n", args: "names clear"}, {args: "names clear --yes -o json"}, {scene: "role=operator", args: "names clear --dry-run"}, {args: "names clear 192.0.2.0/24"}},
	"disabled": {{args: "disabled list --older-than 30d"}, {scene: "state=empty", args: "disabled list"}, {args: "disabled enable --all --kind tag --dry-run"}, {in: "yes\n", args: "disabled enable --all --kind tag"},
		{args: "disabled delete --all --older-than 30d --reason Yearly~cleanup"}, {args: "disabled delete --all --older-than 30d --reason Yearly~cleanup --yes -o jsonl"}, {args: "disabled delete --all"}, {args: "disabled delete"}, {args: "disabled list --older-than 90m"}},
	"user": {{args: "user list"}, {args: "user role example-operator admin"}, {args: "user role example-operator boss"}, {args: "user disable example-operator -o csv"}, {args: "user add example"}, {in: "n\n", args: "user delete example-operator"},
		{args: "user delete example-operator --yes"}, {args: "user token list"}, {args: "user token end 7"}, {args: "user token end 8"}, {scene: "role=operator", args: "user list"}},
}

func TestTheOutputOfEachCommand(t *testing.T) {
	for name, list := range kept {
		t.Run(name, func(t *testing.T) {
			var b strings.Builder
			for _, x := range list {
				out, errOut, code := runWith(t, x.scene, x.in, cutAtSpaces(x.args)...)
				fmt.Fprintf(&b, "$ flo %s\n", x.args)
				if x.scene != "" {
					fmt.Fprintf(&b, "(%s)\n", x.scene)
				}
				b.WriteString(out)
				if errOut != "" {
					fmt.Fprintf(&b, "(standard error)\n%s", errOut)
				}
				fmt.Fprintf(&b, "\n(exit %d)\n\n", code)
			}
			sameAsKept(t, name, b.String())
		})
	}
}

// cutAtSpaces gives the arguments of a command. ~ stands for a space inside one.
func cutAtSpaces(typed string) []string {
	args := strings.Fields(typed)
	for i := range args {
		args[i] = strings.ReplaceAll(args[i], "~", " ")
	}
	return args
}

// sameAsKept holds a text against a file of testdata.
func sameAsKept(t *testing.T, name, got string) {
	t.Helper()
	file := filepath.Join("testdata", name+".txt")
	if *rewrite {
		if err := os.WriteFile(file, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if got != string(want) {
		t.Errorf("%s differs. If the change is right: go test ./internal/cli -run '^%s$' -update\n%s", file, strings.Split(t.Name(), "/")[0], firstDifference(got, string(want)))
	}
}

func firstDifference(got, want string) string {
	g, w := strings.Split(got, "\n"), strings.Split(want, "\n")
	for i := range g {
		if i >= len(w) || g[i] != w[i] {
			return fmt.Sprintf("line %d is  %q\nand not    %q", i+1, g[i], strings.Join(w[min(i, len(w)):min(i+1, len(w))], ""))
		}
	}
	return "the end is missing"
}
