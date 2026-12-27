package rebuild

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/ClickHouse/ch-go"

	"github.com/robert-patrick-texas/flo/internal/chdb"
	"github.com/robert-patrick-texas/flo/internal/control"
)

// aside is how the names of the tables begin that a rebuild fills beside the real ones.
const aside = "rebuild_"

// beside are the tables that a rebuild writes.
var beside = []string{"flow", "interface_1m", "interface_1h", "site_pair_1m", "site_pair_1h", "range_pair_5m", "range_pair_1h", "outside_5m", "outside_1h", "host_5m", "router_1m", "coverage_1m"}

var noLimit = []ch.Setting{ch.SettingInt("max_table_size_to_drop", 0), ch.SettingInt("max_partition_size_to_drop", 0)} // else ClickHouse refuses above 50 GB

func (w *work) clear(ctx context.Context) error {
	for _, t := range beside {
		if err := w.flows.Do(ctx, ch.Query{Body: "DROP TABLE IF EXISTS " + aside + t + " SYNC", Settings: noLimit}); err != nil {
			return fmt.Errorf("a table of an earlier rebuild cannot be removed: %w", err)
		}
	}
	return nil
}

// empty makes the table beside t, without rows.
func (w *work) empty(ctx context.Context, t string) error {
	if err := chdb.Exec(ctx, w.flows, "CREATE TABLE IF NOT EXISTS "+aside+t+" AS "+t); err != nil {
		return err
	}
	return w.flows.Do(ctx, ch.Query{Body: "TRUNCATE TABLE " + aside + t + " SYNC", Settings: noLimit})
}

// swap puts a partition in place. It asks right before whether flod still holds its delivery, and leaves time for the swap itself.
func (h *held) swap(ctx context.Context, w *work, t string, partition uint32) error {
	now, err := h.by.Held(ctx, h.id)
	if err != nil {
		return err
	}
	if time.Until(now.Ends) < swapTime {
		return errors.New("the copy took longer than flod may hold its delivery: rebuild a shorter period")
	}
	ctx, stop := context.WithTimeout(ctx, swapTime/2)
	defer stop()
	if err := w.flows.Do(ctx, ch.Query{Body: fmt.Sprintf("ALTER TABLE %s REPLACE PARTITION %d FROM %s%s", t, partition, aside, t), Settings: noLimit}); err != nil {
		return fmt.Errorf("the partition %d of %s cannot be replaced: %w", partition, t, err)
	}
	return nil
}

const swapTime = time.Minute

// held is the hold of the delivery of flod.
type held struct {
	by control.Collector
	id string
}
