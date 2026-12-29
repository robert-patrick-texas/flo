package flogen

import (
	"maps"
	"path/filepath"
	"strings"
	"testing"

	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/truth"
)

func load(t testing.TB, name string) *Scenario {
	t.Helper()
	s, err := Load(filepath.Join("../../testdata/scenarios", name+".toml"))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// TestTheWholeNetwork works out every total of a part of the hour twice: from the conversations, and from the packets by the roles.
func TestTheWholeNetwork(t *testing.T) {
	s := load(t, "hour")
	s.Minutes = 6
	_, want, c, _ := play(t, s)
	agree(t, want, c)
	t.Logf("total %+v, outside %+v, marks of %d kinds", want.Total, want.Outside, len(c.marks))
}

// TestEveryCase works each small scenario out twice. Where packets are taken away on purpose, the total that is left must be
// exactly the one that the truth promises.
func TestEveryCase(t *testing.T) {
	files, err := filepath.Glob("../../testdata/scenarios/*-*.toml")
	if err != nil || len(files) < 40 {
		t.Fatalf("%d scenarios, %v", len(files), err)
	}
	for _, f := range files {
		name := strings.TrimSuffix(filepath.Base(f), ".toml")
		if strings.HasPrefix(name, "load-") {
			continue
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := load(t, name)
			if len(s.Faults) == 0 && len(s.Flows) == 0 {
				s.Minutes = min(s.Minutes, 3) // the rest is more of the same
			}
			_, want, c, _ := play(t, s)
			var missing model.Amount
			for _, s := range want.Sent {
				missing.Add(s.Missing)
			}
			if missing == (model.Amount{}) {
				agree(t, want, c)
				return
			}
			if got := truth.MustShow(want); c.got.Total != got {
				t.Errorf("the packets give %+v, and the truth promises %+v", c.got.Total, got)
			}
		})
	}
}

// flows are those of contract/flows.md, and the marks that each router's records must get, in IPv4 and in IPv6.
var flows = map[string]struct {
	row   string // "" : no router counts it
	marks map[string]int
}{
	"flow-01": {"S01>DC1", map[string]int{"s01-wan-r01 counted": 1, "dc1-hub-r01 kept": 1}},
	"flow-02": {"DC1>S01", map[string]int{"dc1-hub-r01 counted": 1, "s01-wan-r01 kept": 1}},
	"flow-03": {"S01>outside", map[string]int{"s01-wan-r01 counted": 1, "dc1-hub-r01 kept": 1, "dc1-inside-r01 kept": 1, "dc1-inet-r01 outside": 1}},
	"flow-04": {"outside>S01", map[string]int{"dc1-inside-r01 counted": 1, "dc1-inet-r01 outside": 1, "dc1-hub-r01 kept": 1, "s01-wan-r01 kept": 1}},
	"flow-05": {"S01>S02", map[string]int{"s01-wan-r01 counted": 1, "s02-wan-r01 kept": 1}},
	"flow-06": {"S01>S01", map[string]int{"s01-wan-r01 counted": 1}},
	"flow-07": {"S01>DC1", map[string]int{"s01-wan-r01 counted": 1, "s01-wan-r02 kept": 1, "dc1-hub-r01 kept": 1}},
	"flow-08": {"S10>DC1", map[string]int{"s10-core-r01 counted": 1, "s10-wan-r01 kept": 1, "dc1-hub-r01 kept": 1}},
	"flow-09": {"CLOUD1>S01", map[string]int{"dc1-cloud-r01 counted": 1, "dc1-hub-r01 kept": 1, "s01-wan-r01 kept": 1}},
	"flow-10": {"outside>DC1", map[string]int{"dc1-inside-r01 counted": 1, "dc1-inet-r01 outside": 1, "dc1-hub-r01 kept": 1}},
	"flow-11": {"S01>DC1", map[string]int{"s01-wan-r01 counted": 1, "dc1-hub-r01 kept": 2, "dc1-inside-r01 kept": 2}},
	"flow-12": {"S02>DC1", map[string]int{"s02-wan-r01 counted": 1, "dc1-hub-r01 kept": 2}},
	"flow-13": {"S01>none", map[string]int{"s01-wan-r01 counted": 1, "dc1-hub-r01 kept": 1}},
	"flow-14": {"outside>DC1", map[string]int{"dc1-inside-r01 counted": 1, "dc1-hub-r01 kept": 1}},
	"flow-15": {"unknown>DC1", map[string]int{"s01-wan-r01 counted": 1, "dc1-hub-r01 kept": 1}},
	"flow-16": {"DC1>outside", map[string]int{"dc1-hub-r01 counted": 1, "dc1-inside-r01 kept": 1, "dc1-inet-r01 outside": 1}},
	"flow-17": {"outside>S05", map[string]int{"s05-wan-r01 counted": 1}},
	"flow-18": {"S02>DC1", map[string]int{"s02-wan-r01 counted": 1, "dc1-inet-r01 outside": 1, "dc1-inside-r01 kept": 1, "dc1-hub-r01 kept": 2}},
	"flow-19": {"outside>DC1", map[string]int{"dc1-inside-r01 counted": 1, "dc1-inet-r01 outside": 1, "dc1-inet-r02 kept": 1, "dc1-hub-r01 kept": 1}},
	"flow-20": {"", map[string]int{"dc1-hub-r01 kept": 1}},
	"flow-21": {"VPN1>DC1", map[string]int{"dc1-inside-r01 counted": 1, "dc1-hub-r01 kept": 1}},
	"flow-22": {"DMZ1>S01", map[string]int{"dc1-inside-r01 counted": 1, "dc1-hub-r01 kept": 1, "s01-wan-r01 kept": 1}},
	"flow-23": {"VPN1>outside", map[string]int{"dc1-inside-r01 counted": 1, "dc1-inet-r01 outside": 1}},
	"flow-24": {"outside>S06", map[string]int{"s06-wan-r01 counted": 1}},
	"flow-25": {"DC1>S06", map[string]int{"dc1-hub-r01 counted": 1, "s06-wan-r01 kept": 1}},
	"flow-26": {"S06>S06", map[string]int{"s06-wan-r01 counted": 1, "s06-wan-r01 extra": 1}},
	"flow-27": {"outside>S06", map[string]int{"s06-wan-r01 counted": 1, "s06-wan-r01 extra": 1}},
}

func TestTheWorkedFlows(t *testing.T) {
	for name, f := range flows {
		_, want, c, _ := play(t, load(t, name))
		marks := map[string]int{}
		for k, n := range f.marks {
			marks[k] = 2 * n // the two families
		}
		if !maps.Equal(c.marks, marks) {
			t.Errorf("%s: the marks are %v, and contract/flows.md says %v", name, c.marks, marks)
		}
		rows := map[string]model.Amount{}
		if f.row != "" {
			rows[f.row] = model.Amount{Bytes: 12000, Packets: 20, Flows: 2}
		}
		if !maps.Equal(want.SitePairs, rows) {
			t.Errorf("%s: the rows are %v, and must be %v", name, want.SitePairs, rows)
		}
	}
}
