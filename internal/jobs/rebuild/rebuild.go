// Package rebuild corrects stored flows: their marks after a change of a role, the facts of a new range, their category and their tags.
// Then it makes the summaries of that time again, and the coverage. Raw fields never change.
//
// It works on one day at a time: it writes the day beside the table, and puts it in place in one step. The six rules in
// contract/clickhouse/0002_summaries.sql hold: flod delivers nothing between the last copy and the swap, each partition keeps the
// highest batch number of each collector, rows outside the period stay as they are, and a record counts in the hour after its start too.
//
// A job that stops half way begins again from its start. What it did already comes out the same. A person who stops one stops it between
// two days: the records of a day and its totals change together.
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
	"github.com/robert-patrick-texas/flo/internal/format"
	"github.com/robert-patrick-texas/flo/internal/jobs"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/settings"
)

// Options say what a Rebuilder works with.
type Options struct {
	Flows     func(context.Context) (*chpool.Pool, error)
	DB        *pgxpool.Pool
	Store     Store
	Folder    string // settings.directory, where the AS data is
	Collector control.Collector
	Search    model.Querier // reads the text of tag-add

	poll   time.Duration // between two looks at flod. 0: a second
	copies uint64        // see usualCopies. A test asks for more than any disk has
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
	o.poll, o.copies = cmp.Or(o.poll, time.Second), cmp.Or(o.copies, usualCopies)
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
	defer func() { _ = clear(context.WithoutCancel(ctx), w.flows, beside...) }() // the next rebuild clears them too
	if err := clear(ctx, w.flows, beside...); err != nil {
		return nil, err
	}
	days, gone, err := w.days(ctx)
	if err != nil {
		return nil, err
	}
	out := Result{Days: len(days)}
	for n, d := range days {
		read, err := w.day(ctx, r.o, d)
		if err != nil {
			err = fmt.Errorf("%s: %w", d.from.Format(time.DateOnly), err)
			if ctx.Err() != nil {
				err = fmt.Errorf("%w. Corrected: %d of %s", jobs.Why(ctx, err), n, format.Plural(len(days), "day"))
			}
			return nil, err
		}
		out.Read += read
		progress(float64(n+1) / float64(len(days)))
	}
	ctx = context.WithoutCancel(ctx) // every day is corrected, so a stop comes too late
	for _, n := range w.changed {
		out.Changed += n
	}
	if len(days) > 0 && w.known != nil {
		if err := w.known(ctx, days[0].from); err != nil {
			return nil, err
		}
	}
	out.Summary = fmt.Sprintf("%s of %s changed, in %s.", format.Count(float64(out.Changed)), format.Plural(int64(out.Read), "record"), format.Plural(out.Days, "day"))
	if gone > 0 {
		out.Summary += fmt.Sprintf(" The records of %s are gone, so the summaries stay as they were.", format.Plural(gone, "day"))
	}
	return out, r.log(ctx, in, out)
}

// log notes the rebuild in the audit: who, why, and how many records changed.
func (r *Rebuilder) log(ctx context.Context, in settings.RoleRebuild, out Result) error {
	who := audit.System
	who.Reason = in.Reason
	if id := jobs.ID(ctx); id != 0 {
		var account *int64
		var name *string
		if err := r.o.DB.QueryRow(ctx, "SELECT j.created_by, coalesce(a.name, j.actor) FROM job j LEFT JOIN account a ON a.id = j.created_by WHERE j.id = $1", id).Scan(&account, &name); err != nil {
			return err
		}
		switch {
		case account != nil && name != nil:
			who.Viewer = model.Viewer{Key: "account:" + strconv.FormatInt(*account, 10), Account: *account, Name: *name}
		case name != nil: // root, or a token: its name says so already
			who.Viewer = model.Viewer{Name: *name}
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
	changed  map[uint32]uint64                      // how many records of each day, over all tries of the job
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
	var err error
	if w.changed, err = jobs.Kept[map[uint32]uint64](ctx, r.o.DB); err != nil {
		return nil, err
	}
	if err := r.choose(ctx, w, in); err != nil {
		if p, _ := errors.AsType[apitypes.Problem](err); p.Code != "not_found" || len(w.changed) == 0 {
			return nil, err
		}
		// An earlier try changed records, and then the interface or the range went, such as by flo restore. The records stay as they are, and
		// their totals follow them.
		w.sums, w.coverage, w.change = true, true, func(*block) int { return 0 }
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
	if err := w.behind(ctx); err != nil {
		return nil, err
	}
	return w, w.ends(ctx)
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
		x := span{ymd(d), model.Later(d, w.from), model.Earlier(d.Add(day), w.to)}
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

func ymd(t time.Time) uint32 { return uint32(t.Year()*10_000 + int(t.Month())*100 + t.Day()) }

func (w *work) partitions(ctx context.Context, table string) ([]uint32, error) {
	return numbersOf(ctx, w.flows, "SELECT DISTINCT toUInt32OrZero(partition) AS n FROM system.parts WHERE database = currentDatabase() AND active AND table = '"+table+"' ORDER BY n")
}

func numbersOf(ctx context.Context, db *chpool.Pool, sql string, settings ...ch.Setting) (out []uint32, err error) {
	var n proto.ColUInt32
	err = db.Do(ctx, ch.Query{Body: sql, Settings: settings, Result: proto.Results{{Name: "n", Data: &n}}, OnResult: func(context.Context, proto.Block) error {
		out = append(out, n...)
		return nil
	}})
	return out, err
}

// day corrects one day.
func (w *work) day(ctx context.Context, o Options, d span) (read uint64, err error) {
	if err := w.empty(ctx, "flow"); err != nil { // it may still hold what the day before had
		return 0, err
	}
	if err := w.room(ctx, d.partition, o.copies); err != nil {
		return 0, err
	}
	// Batches come in order. So all but the newest one of each collector are stored whole, and most of the day is copied while flod
	// goes on.
	complete, err := w.complete(ctx, d.partition)
	if err != nil {
		return 0, err
	}
	read, changed, err := w.read(ctx, d, complete)
	if err != nil {
		return 0, err
	}
	begin, end, err := w.half(ctx, d)
	if err != nil {
		return 0, err
	}
	h := &held{by: o.Collector}
	if err := h.take(ctx); err != nil {
		return 0, err
	}
	defer func() {
		if free := h.release(ctx, w.flows); free != nil && err == nil {
			err = free
		}
	}()
	more, too, err := w.read(ctx, d, "NOT ("+complete+")")
	if err != nil {
		return 0, err
	}
	if err := w.sameRecords(ctx, d.partition); err != nil {
		return 0, err
	}
	// A try that ended after the swap leaves nothing to change in this day for the next one.
	w.changed[d.partition] = max(w.changed[d.partition], changed+too)
	if err := jobs.Keep(ctx, o.DB, w.changed); err != nil {
		return 0, err
	}
	return read + more, jobs.Finish(ctx, func(ctx context.Context) error {
		if !w.sums && !w.coverage {
			return h.swap(ctx, w, "flow", d.partition)
		}
		if err := h.swap(ctx, w, "flow", d.partition, fmt.Sprintf("INSERT INTO half_day SELECT %d, %d, %d", d.partition, begin.Unix(), end.Unix())); err != nil {
			return err
		}
		if err := w.totals(ctx, h, begin, end); err != nil {
			return fmt.Errorf("the records of this day are corrected, and a part of its totals is not, until this job has run to its end: %w", err)
		}
		return chdb.Exec(ctx, w.flows, fmt.Sprintf("ALTER TABLE half_day DROP PARTITION %d", d.partition))
	})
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
