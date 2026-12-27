//go:build load

package load

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/chdb"
)

// batchTime is the usual spool.batch_time: how often flod stores flows.
const batchTime = 3 * time.Second

// arrive goes on to store flows while the pages are open, as flod does: a batch every three seconds, and what it measures of the routers
// once a minute. flo gives an answer again only while nothing new is stored, so without this the pages would look faster than they are.
// The rows are those of the last hour, one hour later. So they lie after every period that a page asks for, and no total changes.
func (h *history) arrive(t *testing.T) (stop func()) {
	t.Helper()
	records := max(1, int(h.records)/(h.days*24*3600)*int(batchTime.Seconds()))
	var flows, health []string
	for name, s := range space(t, h.flows) {
		if s[1] == 0 || name == "migration" || name == "load_history" {
			continue
		}
		var names, values []string
		for _, c := range columns(t, h.flows, name) {
			value := c[0]
			if strings.HasPrefix(c[1], "DateTime") {
				value += " + toIntervalHour(1)"
			}
			names, values = append(names, c[0]), append(values, value)
		}
		sql := fmt.Sprintf("INSERT INTO %s (%s) SELECT %s FROM %s WHERE time >= %%d AND time < %d LIMIT %%d", name, strings.Join(names, ", "), strings.Join(values, ", "), name, h.to.Unix())
		switch {
		case slices.Contains([]string{"router_1m", "coverage_1m", "collector_1m"}, name):
			health = append(health, fmt.Sprintf(sql, h.to.Unix()-60, 1_000_000))
		case name == "flow":
			flows = append(flows, fmt.Sprintf(sql, h.to.Unix()-300, records))
		default:
			flows = append(flows, fmt.Sprintf(sql, h.to.Unix()-3600, records))
		}
	}
	ctx, end := context.WithCancel(t.Context())
	var work sync.WaitGroup
	work.Go(func() {
		tick := time.NewTicker(batchTime)
		defer tick.Stop()
		for n := 0; ; n++ {
			batch := flows
			if n%int(time.Minute/batchTime) == 0 {
				batch = slices.Concat(flows, health)
			}
			for _, sql := range batch {
				if err := chdb.Exec(ctx, h.flows, sql); err != nil && ctx.Err() == nil {
					t.Errorf("a batch cannot be stored: %v", err)
					return
				}
			}
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
			}
		}
	})
	return func() { end(); work.Wait() }
}
