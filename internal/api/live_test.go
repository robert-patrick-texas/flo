package api

import (
	"bufio"
	"net/http"
	"strings"
	"testing"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
)

// listen opens the live updates and gives their lines.
func (b *bench) listen(who person) (<-chan string, func()) {
	b.t.Helper()
	resp, err := http.DefaultClient.Do(b.request(who, "GET", "/live", nil))
	must(b.t, err)
	if resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "text/event-stream" {
		b.t.Fatalf("%d %v", resp.StatusCode, resp.Header)
	}
	lines := make(chan string, 1000)
	go func() {
		defer close(lines)
		for in := bufio.NewScanner(resp.Body); in.Scan(); {
			lines <- in.Text()
		}
	}()
	return lines, func() { _ = resp.Body.Close() }
}

func TestLiveUpdates(t *testing.T) {
	b := newBench(t)
	ours, stop := b.listen(b.operator)
	defer stop()
	theirs, end := b.listen(b.reader)
	defer end()
	_, err := b.db.Exec(t.Context(), `INSERT INTO alert_rule (name, kind, restricted, content) VALUES ('Contact', 'contact', true, '{}'), ('Traffic', 'traffic', false, '{}')`)
	must(t, err)
	_, err = b.db.Exec(t.Context(), `INSERT INTO alert (rule_id, cause_key, restricted, severity, opened_at, last_at, title, detail) SELECT id, 'x', restricted, severity, now(), now(), name, '{}' FROM alert_rule`)
	must(t, err)
	made[apitypes.Export](b, b.operator, "POST", "/exports", flowsOfADay)
	made[apitypes.Label](b, b.operator, "POST", "/labels", apitypes.LabelInput{Name: "New", Ranges: []string{}, Enabled: true})
	wait := func(lines <-chan string, want ...string) string {
		all := ""
		eventually(t, strings.Join(want, ", "), func() bool {
			for {
				select {
				case line := <-lines:
					all += line + "\n"
					continue
				default:
				}
				break
			}
			for _, x := range want {
				if !strings.Contains(all, x) {
					return false
				}
			}
			return true
		})
		return all
	}
	wait(ours, "event: alerts\ndata: {\"open\":2}\n\n", "event: settings\ndata: {\"version\":2}", "event: job\ndata: {\"id\":1,")
	if all := wait(theirs, "event: alerts\ndata: {\"open\":1}\n\n", "event: settings"); strings.Contains(all, "\"open\":2") || strings.Contains(all, "event: job") {
		t.Errorf("a reader hears of a restricted alert, or of a job of another person: %s", all)
	}
	for range streamsOfOne - 1 {
		_, stop := b.listen(b.reader)
		defer stop()
	}
	b.wants(b.reader, "GET", "/live", nil, 429, "too_many")
}
