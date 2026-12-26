package query

import (
	"cmp"
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// job is one Query on its way to an Answer.
type job struct {
	q        *Querier
	qu       *question
	in       model.Query
	kept     *kept
	periods  []*period
	cells    cells
	column   string // b, p or f
	perSec   float64
	limit    int
	maxLimit int
	a        *model.Answer

	alone        *question // the same without group_by: for the total, and for the points of the total
	alonePeriods []*period
}

// Query answers one question.
func (q *Querier) Query(ctx context.Context, v model.Viewer, in model.Query) (*model.Answer, error) {
	return q.query(ctx, v, in, 500, 0)
}

// query is Query with the most rows that it may give, and the time that it may take. 0: query.timeout.
func (q *Querier) query(ctx context.Context, v model.Viewer, in model.Query, maxLimit int, timeout time.Duration) (*model.Answer, error) {
	begin := time.Now()
	j := &job{q: q, in: in, limit: int(cmp.Or(in.Limit, 10)), maxLimit: maxLimit}
	question := model.Question{View: in.View, GroupBy: in.GroupBy, Whole: slices.Contains(in.GroupBy, "conversation")}
	qu, err := q.question(ctx, v, question, in.Selection, in.Search)
	if err != nil {
		return nil, err
	}
	j.qu = qu
	if err := j.check(); err != nil {
		return nil, err
	}
	from, to, err := model.Resolve(in.Time, model.Settled(q.o.Clock.Now()), q.o.Zone())
	if err != nil {
		return nil, err
	}
	to = j.settled(from, to)
	times := [][2]time.Time{{from, to}}
	if in.Compare.With != "" {
		bf, bt, err := q.other(in.Compare, from, to)
		if err != nil {
			return nil, err
		}
		times = append(times, [2]time.Time{bf, j.settled(bf, bt)})
	}
	err = q.gated(ctx, v, cmp.Or(timeout, q.o.Limits().Timeout), func(ctx context.Context) error {
		if err := j.plan(ctx, times); err != nil {
			return err
		}
		return j.run(ctx)
	})
	if err != nil {
		return nil, err
	}
	j.a.Info.TookMs = time.Since(begin).Milliseconds()
	return j.a, nil
}

// settled ends a period with the newest full minute. The two minutes after it still fill up: a total of them is too low.
func (j *job) settled(from, to time.Time) time.Time {
	if full := model.Settled(j.q.o.Clock.Now()); to.After(full) && from.Before(full) {
		return full
	}
	return to
}

// question checks and looks up what all kinds of questions have in common.
func (q *Querier) question(ctx context.Context, v model.Viewer, in model.Question, selection []model.Term, search string) (*question, error) {
	in.Terms = slices.Clone(selection)
	if search != "" {
		p, err := q.Parse(ctx, v, search)
		if err != nil {
			return nil, err
		}
		if len(p.Mistakes) > 0 {
			return nil, apitypes.Problem{Code: "unknown_name", Status: 422, Title: p.Mistakes[0].Message, Next: "Correct the text in the search box."}
		}
		in.Terms = append(in.Terms, p.Terms...)
	}
	if err := v.Check(in); err != nil {
		return nil, err
	}
	ix := q.current()
	terms, err := q.resolve(ctx, ix, v, in.Terms)
	if err != nil {
		return nil, err
	}
	qu := &question{ix: ix, reader: !v.Role.Allows(model.Operator), view: in.View, by: columnsOf(in.GroupBy), zone: q.o.Zone()}
	for _, t := range terms {
		if t.field == "bytes" || t.field == "packets" || t.field == "seconds" {
			qu.sizes = append(qu.sizes, t)
			continue
		}
		qu.terms = append(qu.terms, t)
	}
	return qu, nil
}

func checkView(v apitypes.QueryView, next string) error {
	switch v {
	case apitypes.QueryViewCounted, apitypes.QueryViewInterface, apitypes.QueryViewOutside:
		return nil
	}
	return apitypes.Invalid("The question has no view.", next)
}

// check looks at what belongs to a Query alone, and prepares the question.
func (j *job) check() error {
	in := &j.in
	if err := checkView(in.View, "Use counted, interface or outside."); err != nil {
		return err
	}
	switch {
	case (in.Kind == apitypes.QueryKindRanking || in.Kind == apitypes.QueryKindCross) && len(in.GroupBy) == 0:
		return apitypes.Invalid("A ranking needs to know what its rows are.", "Give group_by, such as app.")
	case len(in.GroupBy) > 4:
		return apitypes.Invalid("Too many columns.", "Group by 4 fields at most.")
	case j.limit < 1 || j.limit > j.maxLimit:
		return apitypes.Invalid("The limit is not possible.", "Use 1 to "+itoa(j.maxLimit)+".")
	case len(j.qu.sizes) > 0 && (in.Kind != apitypes.QueryKindRanking || len(in.GroupBy) != 1):
		return apitypes.NotPossible("A size or a duration belongs to one conversation, so each row must be one.", "Ask for a ranking by conversation alone, or open Conversations.")
	case in.Kind == apitypes.QueryKindTotal && j.qu.has("data_center"):
		return apitypes.NotPossible("The data center on the way has no total: traffic that crosses two of them stands in both rows.", "Ask for a ranking. Its total is the sum of the rows.")
	}
	if in.Kind == apitypes.QueryKindTotal {
		j.qu.by = nil
	}
	in.Measure = cmp.Or(in.Measure, apitypes.MeasureBytes)
	j.column, j.perSec = "b", 0
	switch in.Measure {
	case apitypes.MeasureBitsPerSecond:
		j.perSec = 8
	case apitypes.MeasurePackets:
		j.column = "p"
	case apitypes.MeasurePacketsPerSecond:
		j.column, j.perSec = "p", 1
	case apitypes.MeasureFlows:
		j.column = "f"
	case apitypes.MeasureHosts:
		j.qu.hosts = true
	case apitypes.MeasureBytes:
	default:
		return apitypes.Invalid("The measure is not known.", "Use bytes, bits_per_second, packets, packets_per_second, flows or hosts.")
	}
	j.qu.dir = directionOf(string(in.Direction))
	return j.qu.prepare()
}

func directionOf(word string) model.Direction {
	switch word {
	case "in":
		return model.In
	case "out":
		return model.Out
	}
	return 0
}

// other gives the period to compare with. A day has the same hours in the time zone of flo, also where clocks change.
func (q *Querier) other(c apitypes.Compare, from, to time.Time) (time.Time, time.Time, error) {
	back := func(days int) (time.Time, time.Time, error) {
		z := q.o.Zone()
		a := from.In(z).AddDate(0, 0, -days)
		return a, a.Add(to.Sub(from)), nil
	}
	switch c.With {
	case apitypes.CompareWithPrevious:
		return from.Add(from.Sub(to)), from, nil
	case apitypes.CompareWithDayBefore:
		return back(1)
	case apitypes.CompareWithWeekBefore:
		return back(7)
	case apitypes.CompareWithPeriod:
		return model.Resolve(c.Period, model.Settled(q.o.Clock.Now()), q.o.Zone())
	}
	return from, to, apitypes.Invalid("The other period is not clear.", "Use previous, day-before, week-before or period.")
}

// plan chooses the tables, the cells and reads the coverage of each period.
func (j *job) plan(ctx context.Context, times [][2]time.Time) error {
	k, err := j.q.horizon(ctx)
	if err != nil {
		return err
	}
	j.kept = k
	oldest := times[0][0]
	if len(times) > 1 && times[1][0].Before(oldest) {
		oldest = times[1][0]
	}
	j.qu.renumber(max(oldest.UnixMilli(), k.begin))
	for _, t := range times {
		j.periods = append(j.periods, j.qu.plan(k, t[0], t[1]))
	}
	j.planAlone()
	p := j.periods[0]
	switch {
	case j.in.Kind == apitypes.QueryKindSeries:
		j.cells = cut(p, max(p.coarsest(), j.alonePeriods[0].coarsest()), j.in.Step*1000, 600, j.qu.zone)
	case j.in.Trend:
		j.cells = cut(p, p.coarsest(), 0, 48, j.qu.zone)
	}
	now := model.Settled(j.q.o.Clock.Now()).UnixMilli()
	for i, p := range j.periods {
		c := j.cells
		if i > 0 {
			c = cells{}
		}
		if p.cov, err = j.q.coverage(ctx, j.qu, p, c, now); err != nil {
			return err
		}
	}
	return nil
}

// apart says that the rows do not add up to the total, or leave out flows: then the total is asked by itself.
func (j *job) apart() bool {
	return j.qu.hosts || j.qu.has("tag") || (j.qu.family[0] == hosts5m[0] && !j.qu.hostTerm())
}

// planAlone makes the question without group_by. Asked by itself, it chooses its own tables.
func (j *job) planAlone() {
	alone := *j.qu
	alone.by = nil
	j.alone, j.alonePeriods = &alone, j.periods
	if len(j.qu.by) == 0 || !j.apart() {
		return
	}
	alone.need, alone.parts, alone.notes = map[string]bool{}, 0, nil
	for _, t := range alone.terms {
		alone.needs(t.field, t.ids)
	}
	alone.family = alone.pick()
	j.alonePeriods = nil
	for _, p := range j.periods {
		j.alonePeriods = append(j.alonePeriods, alone.plan(j.kept, time.UnixMilli(p.from), time.UnixMilli(p.to)))
	}
}

var niceSteps = []int64{60, 300, 900, 1800, 3600, 7200, 14400, 21600, 43200, 86400, 7 * 86400, 30 * 86400}

// cut chooses the length of a point: what was asked for, where the tables have it and it gives most points or fewer.
// coarsest is the longest step of those tables.
// Points of a day or a part of one begin at midnight in the time zone of flo.
func cut(p *period, coarsest, step int64, most int, zone *time.Location) cells {
	fits := func(s int64) bool {
		return s >= coarsest && s%max(coarsest, 1000) == 0 && (p.to-p.from)/s < int64(most)
	}
	if step > 0 && !fits(step) {
		step = 0
	}
	for i := 0; step == 0 && i < len(niceSteps); i++ {
		if s := niceSteps[i] * 1000; fits(s) || i == len(niceSteps)-1 {
			step = s
		}
	}
	shift := int64(0)
	if step > hour {
		_, offset := time.UnixMilli(p.from).In(zone).Zone()
		shift = int64(offset) * 1000
	}
	return cells{origin: (p.from+shift)/step*step - shift, step: step}
}

// worth gives what a unit of an amount is worth in each period: 1, or 8 bits over the seconds that have data.
func (j *job) worth() [2][3]float64 {
	var w [2][3]float64
	for i, p := range j.periods {
		for _, d := range []model.Direction{model.In, model.Out} {
			w[i][d] = 1
			if j.qu.dir != 0 && j.qu.dir != d {
				w[i][d] = 0 // not asked for
			} else if j.perSec > 0 {
				w[i][d] = 0
				if s := p.cov.seconds[d]; s > 0 {
					w[i][d] = j.perSec / float64(s)
				}
			}
		}
	}
	return w
}

// value turns an amount into the measure. nil: no data, which is not 0.
func (j *job) value(n uint64, seconds int64, d model.Direction) *float64 {
	if (j.qu.dir != 0 && j.qu.dir != d) || (seconds == 0 && (n == 0 || j.perSec > 0)) {
		return nil
	}
	v := float64(n)
	if j.perSec > 0 {
		v *= j.perSec / float64(seconds)
	}
	return &v
}

func (j *job) row(a amount, keys []apitypes.Key) model.Row {
	s := j.periods[0].cov.seconds
	r := model.Row{Key: keys, In: j.value(a.in, s[model.In], model.In), Out: j.value(a.out, s[model.Out], model.Out)}
	if len(j.periods) > 1 {
		s := j.periods[1].cov.seconds
		r.BeforeIn, r.BeforeOut = j.value(a.wasIn, s[model.In], model.In), j.value(a.wasOut, s[model.Out], model.Out)
	}
	return r
}

func (q *Querier) info(ix *index, p *period, k *kept) model.Info {
	i := model.Info{From: time.UnixMilli(p.from).UTC(), To: time.UnixMilli(p.to).UTC(), Resolution: p.resolution(), SettingsVersion: int64(ix.s.Version), Demo: q.o.Demo()}
	if k.newest > 0 {
		i.Newest = time.UnixMilli(k.newest).UTC()
		i.AgeSeconds = max(0, int64(q.o.Clock.Now().Sub(i.Newest).Seconds()))
	}
	if p.cov != nil {
		i.Coverage, i.SecondsIn, i.SecondsOut = p.cov.out, p.cov.seconds[model.In], p.cov.seconds[model.Out]
	}
	return i
}

// keysOf names the keys of many rows at once.
func (q *Querier) keysOf(ctx context.Context, ix *index, by []column, rows []group) [][]apitypes.Key {
	out := make([][]apitypes.Key, 0, len(rows))
	for batch := range slices.Chunk(rows, exportBatch) {
		hosts, as := q.namesFor(ctx, by, batch)
		for _, g := range batch {
			var keys []apitypes.Key
			for c, text := range g.keys {
				k := otherKey
				if text != cutOff {
					k = ix.key(by[c].field, text, hosts, as)
				}
				keys = append(keys, k)
			}
			out = append(out, keys)
		}
	}
	return out
}

// otherKey stands for all values that a limit cut off.
var otherKey = apitypes.Key{Name: "Other", Rest: true}

func numbersIn(text string) uint32 {
	n, _ := strconv.ParseUint(text, 10, 32) // the database wrote it
	return uint32(n)
}

func splitConversation(text string) []string { return strings.Split(text, " ") }
