package rebuild

import (
	"context"
	"fmt"
	"time"

	"github.com/ClickHouse/ch-go"
	"github.com/ClickHouse/ch-go/chpool"

	"github.com/robert-patrick-texas/flo/internal/chdb"
	"github.com/robert-patrick-texas/flo/internal/control"
	"github.com/robert-patrick-texas/flo/internal/jobs"
)

// aside is how the names of the tables begin that a rebuild fills beside the real ones.
const aside = "rebuild_"

// beside are the tables that a rebuild writes.
var beside = []string{"flow", "interface_1m", "interface_1h", "site_pair_1m", "site_pair_1h", "range_pair_5m", "range_pair_1h", "outside_5m", "outside_1h", "host_5m", "router_1m", "coverage_1m"}

var noLimit = []ch.Setting{ch.SettingInt("max_table_size_to_drop", 0), ch.SettingInt("max_partition_size_to_drop", 0)} // else ClickHouse refuses above 50 GB

func clear(ctx context.Context, flows *chpool.Pool, tables ...string) error {
	for _, t := range tables {
		if err := flows.Do(ctx, ch.Query{Body: "DROP TABLE IF EXISTS " + aside + t + " SYNC", Settings: noLimit}); err != nil {
			return fmt.Errorf("a table of an earlier rebuild cannot be removed: %w", err)
		}
	}
	return nil
}

// Room refuses work whose copies would not leave space for the flows that arrive: they go first. The job waits then. It may have corrected the
// records of a day already and not their totals, so it must go on by itself when there is space. For parts, copies and more see Space. work and
// options are for the words.
func Room(ctx context.Context, flows *chpool.Pool, parts string, copies, more uint64, work, options string) error {
	need, free, err := Space(ctx, flows, parts, copies, more)
	if err != nil || free >= need {
		return err
	}
	return jobs.Away(errInput(fmt.Sprintf("The flow database needs %d MB of free space %s, and has %d MB.", need>>20, work, free>>20), "Make space on its disk, or keep fewer days ("+options+"). The job then goes on by itself."), 10*time.Minute)
}

// Space gives how many bytes some work needs, and how many are free. parts says in SQL what is copied. The work needs that size some times over, and
// more bytes beside it.
func Space(ctx context.Context, flows *chpool.Pool, parts string, copies, more uint64) (need, free uint64, err error) {
	size, err := chdb.Number(ctx, flows, "SELECT sum(bytes_on_disk) AS n FROM system.parts WHERE database = currentDatabase() AND active AND ("+parts+")")
	if err != nil {
		return 0, 0, err
	}
	free, err = chdb.Number(ctx, flows, "SELECT free_space AS n FROM system.disks WHERE name = 'default'")
	return copies*size + more, free, err
}

// usualCopies is how much space a day needs, in times of its records: the copy, the summaries beside it, and as much again for new flows.
const usualCopies = 3

// empty makes the table beside t, without rows. After a swap it is the table that t was before.
func (w *work) empty(ctx context.Context, t string) error {
	if err := chdb.Exec(ctx, w.flows, "CREATE TABLE IF NOT EXISTS "+aside+t+" AS "+t); err != nil {
		return err
	}
	return w.flows.Do(ctx, ch.Query{Body: "TRUNCATE TABLE " + aside + t + " SYNC", Settings: noLimit})
}

// swap puts a partition in place. The table beside gets every other partition too, as links to the same files, and then the two tables
// change their names in one step. REPLACE PARTITION is no such step: when ClickHouse is killed in it, the old rows and the new ones both
// count after its start.
//
// It asks right before whether the records are still there, and whether flod still holds its delivery. It leaves time for the exchange itself.
// first runs between the two.
func (h *held) swap(ctx context.Context, w *work, t string, partition uint32, first ...string) error {
	all, err := w.partitions(ctx, t)
	if err != nil {
		return err
	}
	for _, p := range all {
		if p == partition {
			continue
		}
		if err := chdb.Exec(ctx, w.flows, fmt.Sprintf("ALTER TABLE %s%s ATTACH PARTITION %d FROM %s", aside, t, p, t)); err != nil {
			return fmt.Errorf("the partition %d of %s cannot be linked: %w", p, t, err)
		}
	}
	if err := w.still(ctx, h.day); err != nil {
		return err
	}
	now, err := h.by.Held(ctx, h.id)
	if err != nil {
		return jobs.Away(err, time.Minute) // flod started again, for example
	}
	if time.Until(now.Ends) < swapTime {
		return jobs.Again(fmt.Errorf("the copy of %s took longer than flod may hold its delivery. Give the flow database more to work with, or keep fewer days", t), time.Minute)
	}
	ctx, stop := context.WithTimeout(ctx, swapTime/2)
	defer stop()
	for _, sql := range first {
		if err := chdb.Exec(ctx, w.flows, sql); err != nil {
			return err
		}
	}
	h.open = t
	if err := chdb.Exec(ctx, w.flows, "EXCHANGE TABLES "+t+" AND "+aside+t); err != nil {
		return fmt.Errorf("the partition %d of %s cannot be replaced: %w", partition, t, err)
	}
	h.open = ""
	return nil
}

const swapTime = time.Minute

// held is the hold of the delivery of flod.
type held struct {
	by   control.Collector
	day  span // that is corrected
	id   string
	ends time.Time
	open string // the table of an exchange without an answer. "": there is none
}

// Free ends a hold that a killed flo-worker left: no flow is stored until it ends by itself. Only a rebuild asks for one, and one
// rebuild runs at a time. So call it only while none of this program holds the delivery.
func Free(ctx context.Context, c control.Collector, flows func(context.Context) (*chpool.Pool, error)) error {
	ctx, stop := context.WithTimeout(ctx, swapTime)
	defer stop()
	s, err := c.Status(ctx)
	if err != nil || s.Spool.Hold == nil {
		return err
	}
	db, err := flows(ctx)
	if err == nil {
		err = clear(ctx, db, beside...) // for the reason at release
	}
	if err != nil {
		return err
	}
	return c.Release(ctx, s.Spool.Hold.ID)
}

// release gives the delivery back. An exchange without an answer may still run later, and would take away the flows that flod stores from
// now on. So its table beside goes first: then it does nothing. As long as the flow database refuses that, the hold stays in force. Once it is
// given back, a second call does nothing.
func (h *held) release(ctx context.Context, flows *chpool.Pool) error {
	if h.id == "" {
		return nil
	}
	for h.open != "" {
		one, stop := context.WithTimeout(context.WithoutCancel(ctx), swapTime/2)
		err := clear(one, flows, h.open)
		stop()
		if err == nil {
			break
		}
		select {
		case <-ctx.Done():
			return err
		case <-time.After(time.Until(h.ends)):
			return err
		case <-time.After(time.Second):
		}
	}
	err := h.by.Release(context.WithoutCancel(ctx), h.id)
	if err == nil {
		h.id = ""
	}
	return err
}

func (h *held) take(ctx context.Context) error {
	hold, err := h.by.Hold(ctx, control.MaxHold)
	if err != nil {
		return jobs.Away(err, 5*time.Minute)
	}
	h.id, h.ends = hold.ID, hold.Ends
	return nil
}

// fresh takes a new hold when half of the time is over, or the hold is. It is for the moment between two tables: each one is made from what
// is there then, so flows may arrive in between.
func (h *held) fresh(ctx context.Context) error {
	if now, err := h.by.Held(ctx, h.id); err == nil && time.Until(now.Ends) > control.MaxHold/2 {
		return nil
	}
	_ = h.by.Release(ctx, h.id) // it may be over already
	return h.take(ctx)
}
