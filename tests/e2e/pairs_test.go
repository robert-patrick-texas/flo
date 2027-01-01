//go:build e2e

package e2e

import (
	"fmt"
	"strconv"
	"testing"
)

// hostPairs: flo pairs prints the same rows as the list Host pairs of the page Relationships, for the busiest host of a site and for two hosts.
func hostPairs(t *testing.T, f *demoFlo) {
	from, to := f.period("")
	busiest := f.ask(t, ranking, f.named(t, `{"view":"counted","kind":"ranking","group_by":["near.host"],"limit":1,"measure":"bytes","selection":[{"field":"site","values":["{S03}"]}]}`), from, to)
	host, _ := at(busiest, "rows.0.key.0.id").(string)
	if host == "" {
		t.Fatalf("S03 has no host: %v", busiest)
	}
	selection, typed := fmt.Sprintf(`{"field":"near.host","values":[%q]}`, host), "pairs "+host+" --limit 1000"
	for range 2 {
		items, _ := at(f.ask(t, "/relations/pairs", `{"limit":1000,"order":"-bytes","selection":[`+selection+`]}`, from, to), "items").([]any)
		lines := f.flo(t, typed, from, to)
		if len(items) == 0 || len(items) != len(lines) {
			t.Fatalf("the page has %d rows, and flo %s prints %d", len(items), typed, len(lines))
		}
		other := ""
		for i, line := range lines {
			names := map[string]string{"other": "server.id", "sent": "sent", "received": "received", "hours": "hours", "application": "application.name"}
			if value(items[i], "client.id") != host {
				names["other"], names["sent"], names["received"] = "client.id", "received", "sent"
			}
			for column, field := range names {
				if want := value(items[i], field); !equal(line[column], want) {
					t.Errorf("line %d of flo %s has %s %q, and the page %v", i+1, typed, column, line[column], want)
				}
			}
			if n, err := strconv.ParseFloat(line["hours"], 64); err != nil || n < 1 {
				t.Errorf("line %d of flo %s: %v", i+1, typed, line)
			}
			if other == "" {
				other = line["other"]
			}
		}
		selection += fmt.Sprintf(`,{"field":"far.host","values":[%q]}`, other)
		typed = "pairs " + host + " " + other
	}
}
