package cli

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
)

// cell gives a cell as a table shows it.
func cell(t *testing.T, table *Table, row int, column string) string {
	t.Helper()
	i := slices.IndexFunc(table.Columns, func(c Column) bool { return c.Name == column })
	switch v := table.Rows[row][i]; {
	case v == nil:
		return ""
	case table.Columns[i].Show != nil:
		return table.Columns[i].Show(v)
	default:
		s, _ := v.(string)
		return s
	}
}

// TestNoiseIsNoGrowth: a circuit whose busy hours only go up and down does not stand above one that grows, and shows no figure.
func TestNoiseIsNoGrowth(t *testing.T) {
	use := func(name string, grows *float64, steady bool) apitypes.CircuitUse {
		return apitypes.CircuitUse{Circuit: apitypes.Circuit{Name: name}, Grows: grows, Steady: steady, Assumptions: []string{"Why " + name + "."}}
	}
	answer := apitypes.CircuitUses{Items: []apitypes.CircuitUse{use("unknown", nil, false), use("noise", new(1.33), true), use("less", new(-0.1), false), use("more", new(0.2), false)}}
	table := capacityTable(answer, asked{zone: time.UTC}, "grows", 20, true)
	var names, grows []string
	for i := range table.Rows {
		names, grows = append(names, cell(t, &table, i, "circuit")), append(grows, cell(t, &table, i, "grows"))
	}
	if !slices.Equal(names, []string{"more", "noise", "less", "unknown"}) || !slices.Equal(grows, []string{"+20%", "about the same", "-10%", ""}) {
		t.Errorf("%q grow by %q", names, grows)
	}
	one := capacityTable(apitypes.CircuitUses{Items: answer.Items[1:2]}, asked{zone: time.UTC}, "grows", 20, true)
	if !slices.Contains(one.Notes, "Why noise.") || strings.Contains(strings.Join(table.Notes, " "), "Why") {
		t.Errorf("one circuit has the notes %q, and four have %q", one.Notes, table.Notes)
	}
	data := capacityTable(answer, asked{zone: time.UTC}, "full", 20, false)
	if i := slices.IndexFunc(data.Columns, func(c Column) bool { return c.Name == "steady" }); data.Rows[1][i] != true || cell(t, &data, 1, "assumptions") != "Why noise." || cell(t, &data, 1, "grows") != "+133%" {
		t.Errorf("a program gets %v", data.Rows[1])
	}
}

// TestACompleteCircuitSays100: only where nothing is missing.
// TestAPeakOverTheRate: that is a wrong rate, and not a circuit that is very full.
func TestAPeakOverTheRate(t *testing.T) {
	for peak, wrong := range map[float64]bool{99: false, 100: false, 126: true} {
		use := apitypes.CircuitUse{Out: apitypes.UseOneWay{Rate: 100, Peak: new(peak)}}
		table := capacityTable(apitypes.CircuitUses{Items: []apitypes.CircuitUse{use}}, asked{zone: time.UTC}, "full", 20, true)
		if strings.Contains(strings.Join(table.Notes, " "), "the rate that flo has is too low") != wrong {
			t.Errorf("a peak of %g%%: %q", peak, table.Notes)
		}
	}
}

func TestACompleteCircuitSays100(t *testing.T) {
	answer := apitypes.CircuitUses{Items: []apitypes.CircuitUse{{Coverage: apitypes.Coverage{Share: new(1.0)}}, {Coverage: apitypes.Coverage{Share: new(0.9999)}}, {}}}
	table := capacityTable(answer, asked{zone: time.UTC}, "full", 20, true)
	for i, want := range []string{"100%", "99.9%", ""} {
		if got := cell(t, &table, i, "covered"); got != want {
			t.Errorf("circuit %d is covered by %q, want %q", i, got, want)
		}
	}
}

// TestAPoorHourHasNoChange: some routers were silent, so less traffic is no change.
func TestAPoorHourHasNoChange(t *testing.T) {
	ten, twenty := new(10.0), new(20.0)
	table := usualTable(apitypes.Usual{Step: 3600, Value: []*float64{ten, ten}, Usual: []*float64{twenty, twenty}, Sound: []bool{true, false}}, asked{zone: time.UTC}, "flows")
	if a, b := cell(t, &table, 0, "change_percent"), cell(t, &table, 1, "change_percent"); a != "-50%" || b != "" {
		t.Errorf("the change is %q, and in the poor hour %q", a, b)
	}
}
