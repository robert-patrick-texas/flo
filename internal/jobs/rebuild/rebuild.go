// Package rebuild corrects stored flows: their marks after a change of a role, the facts of a new range, their category and their tags.
// Then it makes the summaries of that time again, and the coverage. Raw fields never change.
//
// It works on one day at a time: it writes the day beside the table, and puts it in place in one step. The four rules in
// contract/clickhouse/0002_summaries.sql hold: flod delivers nothing between the last copy and the swap, each partition keeps the
// highest batch number of each collector, rows outside the period stay as they are, and a record counts in the hour after its start too.
//
// A job that stops half way begins again from its start. What it did already comes out the same.
package rebuild

import (
	"cmp"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"time"

	"github.com/ClickHouse/ch-go"
	"github.com/ClickHouse/ch-go/chpool"
	"github.com/ClickHouse/ch-go/proto"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/audit"
	"github.com/robert-patrick-texas/flo/internal/chdb"
	"github.com/robert-patrick-texas/flo/internal/control"
	"github.com/robert-patrick-texas/flo/internal/jobs"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/settings"
)

// Options say what a Rebuilder works with. Count needs no Collector, and a user of the flow database who may only read.
type Options struct {
	Flows     func(context.Context) (*chpool.Pool, error)
	DB        *pgxpool.Pool
	Store     Store
	Folder    string // settings.directory, where the AS data is
	Collector control.Collector
	Search    model.Querier // reads the text of tag-add

	poll time.Duration // between two looks at flod. 0: a second
}

// Store is what a rebuild needs of the settings. Package settings has it.
type Store interface {
	Refresh(context.Context) error
	Current() *model.Settings
	NoteRebuilt(ctx context.Context, number uint32, from time.Time) error
}

// Rebuilder does one rebuild at a time: jobs runs one job of a kind.
type Rebuilder struct{ o Options }

// New makes a Rebuilder.
func New(o Options) *Rebuilder {
	o.poll = cmp.Or(o.poll, time.Second)
	return &Rebuilder{o}
}

// Kind is the kind of the job. Its input is settings.RoleRebuild.
const Kind = "rebuild"

// Longest is how long a rebuild may take: many days of many flows.
const Longest = 48 * time.Hour

// Kinds gives the job.
func (r *Rebuilder) Kinds() map[string]model.JobFunc { return map[string]model.JobFunc{Kind: r.run} }

const (
	day  = 24 * time.Hour
	hour = time.Hour
)

// Result is what a rebuild did.
type Result struct {
	Summary string `json:"summary"`
	Changed uint64 `json:"records_changed"`
	Read    uint64 `json:"records_read"`
	Days    int    `json:"days"`
}

// ErrInput is a request that no rebuild can do.
func errInput(title, next string) error { return apitypes.NotPossible(title, next) }

// run does the job. What is away now may be back later. What the flow database refuses, such as for a lack of memory, is tried three times.
func (r *Rebuilder) run(ctx context.Context, input []byte, progress func(float64)) (any, error) {
	out, err := r.do(ctx, input, progress)
	if err = jobs.IfAway(err); errors.As(err, new(*ch.Exception)) {
		err = jobs.Again(err, 10*time.Minute)
	}
	return out, err
}

func (r *Rebuilder) do(ctx context.Context, input []byte, progress func(float64)) (any, error) {
	var in settings.RoleRebuild
	if err := json.Unmarshal(input, &in); err != nil {
		return nil, err
	}
	w, err := r.work(ctx, in)
	if err != nil {
		return nil, err
	}
	if err := r.loaded(ctx, w.settings.Version); err != nil {
		return nil, err
	}
	if err := r.untilNow(ctx, w, in.To); err != nil {
		return nil, err
	}
	defer func() { _ = w.clear(context.WithoutCancel(ctx)) }() // the next rebuild clears them too
	if err := w.clear(ctx); err != nil {
		return nil, err
	}
	days, gone, err := w.days(ctx)
	if err != nil {
		return nil, err
	}
	out := Result{Days: len(days)}
	for n, d := range days {
		read, changed, err := w.day(ctx, r.o.Collector, d)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", d.from.Format(time.DateOnly), err)
		}
		out.Read, out.Changed = out.Read+read, out.Changed+changed
		progress(float64(n+1) / float64(len(days)))
	}
	if len(days) > 0 && w.known != nil {
		if err := w.known(ctx, days[0].from); err != nil {
			return nil, err
		}
	}
	out.Summary = fmt.Sprintf("%d of %d records changed, in %d days.", out.Changed, out.Read, out.Days)
	if gone > 0 {
		out.Summary += fmt.Sprintf(" The records of %d days are gone, so their summaries stay as they were.", gone)
	}
	return out, r.log(ctx, in, out)
}

// longestWait is how long one try waits for the flows in the spool.
const longestWait = 10 * time.Minute

// loaded makes sure that the collector stores only flows by the settings of this rebuild from now on. It has them, and no flow from before
// waits in its spool any more: that one would be stored behind the rebuild as it was marked.
func (r *Rebuilder) loaded(ctx context.Context, version uint32) error {
	var last uint64 // the newest batch that can have such flows
	for look, end := 0, time.Now().Add(longestWait); ; look++ {
		s, err := r.o.Collector.Status(ctx)
		if err != nil {
			return jobs.Away(fmt.Errorf("flod does not answer, and a rebuild must hold its delivery: %w", err), time.Minute)
		}
		if s.Settings < version {
			return jobs.Away(fmt.Errorf("flod still has version %d of the settings, and the newest is %d", s.Settings, version), time.Minute)
		}
		if look == 1 { // at the first look a flow could still be on its way to the spool
			last = s.Spool.Batch
		}
		if look > 0 && !slices.ContainsFunc(s.Spool.Databases, func(f control.Feed) bool { return f.Stored < last }) {
			return nil
		}
		if time.Now().After(end) {
			return jobs.Away(errors.New("flows from before the change still wait in the spool of flod, and must be stored first: look at flo spool status"), time.Minute)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(r.o.poll):
		}
	}
}

// clocks is how far the clock of a router may be ahead before flo corrects its times (internal/model, ClockIsOff).
const clocks = time.Minute

// untilNow moves the end of a period that lasts until the change behind it is in force: whoever added the job could only guess when
// that would be. A period that ended before the job was made stays as it is.
func (r *Rebuilder) untilNow(ctx context.Context, w *work, to time.Time) error {
	id := jobs.ID(ctx)
	if id == 0 {
		return nil
	}
	var open bool
	if err := r.o.DB.QueryRow(ctx, "SELECT created_at <= $2 FROM job WHERE id = $1", id, to).Scan(&open); err != nil {
		return err
	}
	if open {
		w.to = later(w.to, time.Now().UTC().Add(clocks+time.Second).Truncate(time.Second))
	}
	return nil
}

// Count says how many records a rebuild would change, and reads the flow database only.
func (r *Rebuilder) Count(ctx context.Context, in settings.RoleRebuild) (changed uint64, err error) {
	w, err := r.work(ctx, in)
	if err != nil {
		return 0, err
	}
	days, _, err := w.days(ctx)
	if err != nil {
		return 0, err
	}
	for _, d := range days {
		_, n, err := w.read(ctx, d, "true", nil)
		if err != nil {
			return 0, err
		}
		changed += n
	}
	return changed, nil
}

// log notes the rebuild in the audit: who, why, and how many records changed.
func (r *Rebuilder) log(ctx context.Context, in settings.RoleRebuild, out Result) error {
	who := audit.System
	who.Reason = in.Reason
	if id := jobs.ID(ctx); id != 0 {
		var account *int64
		var name *string
		if err := r.o.DB.QueryRow(ctx, "SELECT j.created_by, a.name FROM job j LEFT JOIN account a ON a.id = j.created_by WHERE j.id = $1", id).Scan(&account, &name); err != nil {
			return err
		}
		if account != nil && name != nil {
			who.Viewer = model.Viewer{Key: "account:" + strconv.FormatInt(*account, 10), Account: *account, Name: *name}
		}
	}
	return audit.Write(ctx, r.o.DB, audit.Entry{Who: who, Action: audit.Corrected, Kind: "flows", Name: string(in.Kind),
		After: map[string]any{"from": in.From, "to": in.To, "id": in.Id, "match": in.Match, "records_changed": out.Changed, "records_read": out.Read}})
}

// work is one rebuild, made ready.
type work struct {
	flows    *chpool.Pool
	settings *model.Settings
	from, to time.Time
	where    string // which records may change. It holds numbers only
	change   func(*block) (changed int)
	sums     bool                                   // the summaries depend on what changes
	coverage bool                                   // and the coverage
	lists    []uint32                               // the numbers that are lists of providers, or were
	known    func(context.Context, time.Time) error // notes from when on the summaries know a range
}

func (r *Rebuilder) work(ctx context.Context, in settings.RoleRebuild) (*work, error) {
	if !in.From.Before(in.To) {
		return nil, errInput("The period ends before it begins.", "Give an end that is later than the start.")
	}
	if err := r.o.Store.Refresh(ctx); err != nil {
		return nil, err
	}
	w := &work{settings: r.o.Store.Current(), from: in.From.UTC().Truncate(time.Second), to: in.To.UTC().Truncate(time.Second), where: "true"}
	if w.settings.Version == 0 {
		return nil, errInput("There are no settings yet.", "Register a router first.")
	}
	if w.settings.ASFile != "" {
		s := *w.settings
		s.ASFile = filepath.Join(r.o.Folder, filepath.Base(s.ASFile))
		w.settings = &s
	}
	if err := r.choose(ctx, w, in); err != nil {
		return nil, err
	}
	for _, x := range w.settings.Providers {
		w.lists = append(w.lists, x.Number)
	}
	rows, err := r.o.DB.Query(ctx, "SELECT number FROM range_number WHERE provider_id IS NOT NULL")
	if err != nil {
		return nil, err
	}
	gone, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return nil, err
	}
	for _, n := range gone {
		w.lists = append(w.lists, uint32(n))
	}
	if w.flows, err = r.o.Flows(ctx); err != nil {
		return nil, jobs.Away(err, time.Minute)
	}
	return w, nil
}

// span is the part of one day that a rebuild changes.
type span struct {
	partition uint32
	from, to  time.Time
}

// days gives the days of the period that still have their records, and counts the others. The first hour of a day holds a part of the
// records of the day before: where those are gone, the rebuild begins an hour later, or it would lose that part.
func (w *work) days(ctx context.Context) (out []span, gone int, err error) {
	there, err := w.partitions(ctx, "flow")
	if err != nil {
		return nil, 0, err
	}
	removed, err := numbersOf(ctx, w.flows, "SELECT toYYYYMMDD(day) AS n FROM removed_day")
	if err != nil {
		return nil, 0, err
	}
	whole := func(t time.Time) bool { n := ymd(t); return slices.Contains(there, n) && !slices.Contains(removed, n) }
	for d := w.from.Truncate(day); d.Before(w.to); d = d.Add(day) {
		x := span{ymd(d), later(d, w.from), earlier(d.Add(day), w.to)}
		had := func(from time.Time, length time.Duration) (bool, error) {
			n, err := chdb.Number(ctx, w.flows, fmt.Sprintf("SELECT count() AS n FROM (SELECT 1 FROM interface_1h WHERE time >= %d AND time < %d LIMIT 1)", from.Unix(), from.Add(length).Unix()))
			return n > 0, err
		}
		if !whole(d) {
			lost, err := had(d, day)
			if err != nil {
				return nil, 0, err
			}
			if lost {
				gone++
			}
			continue
		}
		if !whole(d.Add(-day)) && x.from.Before(d.Add(hour)) {
			lost, err := had(d.Add(-hour), hour)
			if err != nil {
				return nil, 0, err
			}
			if lost {
				x.from = d.Add(hour)
			}
		}
		if x.from.Before(x.to) {
			out = append(out, x)
		}
	}
	return out, gone, nil
}

func later(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

func earlier(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

func ymd(t time.Time) uint32 { return uint32(t.Year()*10_000 + int(t.Month())*100 + t.Day()) }

func (w *work) partitions(ctx context.Context, table string) ([]uint32, error) {
	return numbersOf(ctx, w.flows, "SELECT DISTINCT toUInt32OrZero(partition) AS n FROM system.parts WHERE database = currentDatabase() AND active AND table = '"+table+"' ORDER BY n")
}

func numbersOf(ctx context.Context, db *chpool.Pool, sql string) (out []uint32, err error) {
	var n proto.ColUInt32
	err = db.Do(ctx, ch.Query{Body: sql, Result: proto.Results{{Name: "n", Data: &n}}, OnResult: func(context.Context, proto.Block) error {
		out = append(out, n...)
		return nil
	}})
	return out, err
}

// day corrects one day.
func (w *work) day(ctx context.Context, c control.Collector, d span) (read, changed uint64, err error) {
	if err := w.room(ctx, d.partition); err != nil {
		return 0, 0, err
	}
	if err := w.empty(ctx, "flow"); err != nil {
		return 0, 0, err
	}
	// Batches come in order. So all but the newest one of each collector are stored whole, and most of the day is copied while flod
	// goes on.
	complete, err := w.complete(ctx, d.partition)
	if err != nil {
		return 0, 0, err
	}
	read, changed, err = w.read(ctx, d, complete, new("rebuild_flow"))
	if err != nil {
		return 0, 0, err
	}
	h := &held{by: c}
	if err := h.take(ctx); err != nil {
		return 0, 0, err
	}
	defer func() {
		if free := c.Release(context.WithoutCancel(ctx), h.id); free != nil && err == nil {
			err = free
		}
	}()
	more, too, err := w.read(ctx, d, "NOT ("+complete+")", new("rebuild_flow"))
	if err != nil {
		return 0, 0, err
	}
	read, changed = read+more, changed+too
	if err := w.sameRecords(ctx, d.partition); err != nil {
		return 0, 0, err
	}
	if err := h.swap(ctx, w, "flow", d.partition); err != nil {
		return 0, 0, err
	}
	if err := w.totals(ctx, h, d.from.Truncate(hour), d.to.Add(2*hour-time.Second).Truncate(hour)); err != nil {
		return 0, 0, fmt.Errorf("the records of this day are corrected, and a part of its totals is not, until this job has run to its end: %w", err)
	}
	return read, changed, nil
}

// totals makes again what adds up the records.
func (w *work) totals(ctx context.Context, h *held, begin, end time.Time) error {
	if w.sums {
		if err := w.summaries(ctx, h, begin, end); err != nil {
			return err
		}
	}
	if w.coverage {
		return w.measures(ctx, h, begin, end)
	}
	return nil
}

// complete is the condition for the batches of a day that are stored whole.
func (w *work) complete(ctx context.Context, partition uint32) (string, error) {
	var collector proto.ColUInt16
	var batch proto.ColUInt64
	out := "false"
	err := w.flows.Do(ctx, ch.Query{Body: fmt.Sprintf("SELECT collector, max(batch) AS b FROM flow WHERE toYYYYMMDD(time) = %d GROUP BY collector", partition),
		Result: proto.Results{{Name: "collector", Data: &collector}, {Name: "b", Data: &batch}}, OnResult: func(context.Context, proto.Block) error {
			for i := range collector.Rows() {
				out += fmt.Sprintf(" OR (collector = %d AND batch < %d)", collector.Row(i), batch.Row(i))
			}
			return nil
		}})
	return out, err
}

// sameRecords holds the copy of a day against the day: a rebuild never loses or adds a record.
func (w *work) sameRecords(ctx context.Context, partition uint32) error {
	const all = "SELECT count(), sum(bytes), sum(packets), sum(cityHash64(router, src_addr, dst_addr, start, end, batch)) FROM "
	n, err := chdb.Number(ctx, w.flows, fmt.Sprintf("SELECT count() AS n FROM (%sflow WHERE toYYYYMMDD(time) = %d INTERSECT %srebuild_flow)", all, partition, all))
	if err == nil && n != 1 {
		return jobs.Again(errors.New("the records of the day changed while they were copied, so nothing was replaced"), time.Minute)
	}
	return err
}
