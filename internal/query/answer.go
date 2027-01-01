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
	question := model.Question{View: in.View, GroupBy: in.GroupBy, Whole: slices.Contains(in.GroupBy, "conversation"), Kind: in.Kind, Measure: in.Measure, BothEnds: in.BothEnds}
	qu, err := q.question(ctx, v, question, in.Selection, in.Search)
	if err != nil {
		return nil, err
	}
	j.qu, qu.both = qu, in.BothEnds && !qu.namesEnd()
	if err := j.check(); err != nil {
		return nil, err
	}
	if qu.wide && !qu.ofServers() {
		return nil, tooWide
	}
	from, to, err := model.Resolve(in.Time, model.Settled(q.o.Clock.Now()), q.o.Zone())
	if err != nil {
		return nil, err
	}
	err = q.gated(ctx, v, timeout, func(ctx context.Context) error {
		return q.steady(ctx, qu, j.oldest(from, to), func(ctx context.Context) error {
			times, err := j.times(from, j.settled(from, to))
			if err == nil {
				err = j.plan(ctx, times)
			}
			if err != nil {
				return err
			}
			if err := j.run(ctx); err != nil {
				return err
			}
			return j.seenAs(ctx)
		})
	})
	if err != nil {
		return nil, err
	}
	j.a.Info.TookMs = time.Since(begin).Milliseconds()
	return j.a, nil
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
	if in.ByServer() {
		r, err := q.roster(ctx)
		if err != nil {
			return nil, err
		}
		ix = ix.with(r)
	}
	terms, err := q.resolve(ctx, ix, v, in.Terms)
	if err != nil {
		return nil, err
	}
	qu := &question{ix: ix, reader: !v.Role.Allows(model.Operator), view: in.View, by: columnsOf(in.GroupBy), zone: q.o.Zone(), paired: q.o.Limits().Pairs, pairsFirst: q.pairsFirst}
	for _, t := range terms {
		if t.field == "bytes" || t.field == "packets" || t.field == "seconds" {
			qu.sizes = append(qu.sizes, t)
			continue
		}
		qu.terms = append(qu.terms, t)
	}
	if ix.servers != nil {
		_, n := ix.servers.piecesOf(qu.serverIDs())
		if qu.wide = n > maxPieces; qu.wide && in.Kind == "" { // it is no Query, and only the records answer
			return nil, tooWide
		}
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

const maxStep = 86400 // contract/openapi/query.yaml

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
	case in.Step < 0 || in.Step > maxStep:
		return apitypes.Invalid("The step is not possible.", "Use 1 to "+itoa(maxStep)+" seconds, or 0 to let flo choose.")
	case len(j.qu.sizes) > 0 && (in.Kind != apitypes.QueryKindRanking || len(in.GroupBy) != 1):
		return apitypes.NotPossible("A size or a duration belongs to one conversation, so each row must be one.", "Ask for a ranking by conversation alone, or open Conversations.")
	case in.Kind == apitypes.QueryKindTotal && j.qu.has("data_center"):
		return apitypes.NotPossible("The data center on the way has no total: traffic that crosses two of them is in both rows.", "Ask for a ranking. Its total is the sum of the rows.")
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
	if j.perSec > 0 && (in.Kind == apitypes.QueryKindSeries || in.Trend) && len(j.qu.clocks()) > 0 {
		return apitypes.NotPossible("The points of an hour of the day or of a weekday have no rate.", "Ask for bytes, packets or flows.")
	}
	j.qu.dir, j.qu.points = directionOf(string(in.Direction)), in.Kind == apitypes.QueryKindSeries || in.Trend
	j.qu.byHour = !j.qu.hosts && j.column == "b" && (!j.qu.points || in.Step*1000 >= hour && in.Step*1000%hour == 0)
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

// plan chooses the tables, the cells and reads the coverage of each period.
func (j *job) plan(ctx context.Context, times []stretch) error {
	k, err := j.q.horizon(ctx)
	if err != nil {
		return err
	}
	j.kept = k
	all := times[0]
	for _, t := range times {
		all = stretch{slices.MinFunc([]time.Time{all.from, t.from}, time.Time.Compare), slices.MaxFunc([]time.Time{all.to, t.to}, time.Time.Compare)}
	}
	if j.qu.eitherEnd() {
		if j.qu.strangers, err = j.q.strangers(ctx, j.qu.view, all); err != nil {
			return err
		}
		j.qu.pick()
	}
	j.qu.renumber(max(all.from.UnixMilli(), k.begin))
	if err := j.planEach(times); err != nil {
		return err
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
		if gatewayAt(j.qu.by) >= 0 {
			if err := j.q.blindGateways(ctx, j.qu, p, now); err != nil {
				return err
			}
		}
	}
	return nil
}

// apart says that the rows do not add up to the total, or leave out flows: then the total is asked by itself.
func (j *job) apart() bool {
	return j.qu.hosts || j.qu.has("tag") || j.qu.both || (j.qu.family[0] == hosts5m[0] && !j.qu.hostTerm())
}

// planAlone makes the question without group_by. Asked by itself, it chooses its own tables.
func (j *job) planAlone() {
	alone := *j.qu
	alone.by, alone.both = nil, false
	j.alone, j.alonePeriods = &alone, j.periods
	if len(j.qu.by) == 0 || !j.apart() {
		return
	}
	alone.need, alone.parts, alone.notes = map[string]bool{}, 0, nil
	for _, t := range alone.terms {
		alone.needs(t.field, t.ids)
	}
	alone.pick()
	if alone.ofCounted() && alone.family[0] != j.qu.family[0] {
		alone.family = records // nobody looked how far those tables go
	}
	j.alonePeriods = nil
	for _, p := range j.periods {
		j.alonePeriods = append(j.alonePeriods, alone.plan(j.kept, time.UnixMilli(p.from), time.UnixMilli(p.to)))
	}
}

// worth gives what a unit of an amount is worth in each direction: 1, or 8 bits over the seconds that have data.
func (j *job) worth(seconds [3]int64) (w [3]float64) {
	for _, d := range j.qu.directions() { // 0 for one that is not asked for
		switch s := seconds[d]; {
		case j.perSec == 0:
			w[d] = 1
		case s > 0:
			w[d] = j.perSec / float64(s)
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

// seconds is how long a period has data. A row of an hour of the day or of a weekday has its own time.
func (j *job) seconds(p *period, keys []apitypes.Key) [3]int64 {
	if p.cov.clocks == nil || len(keys) == 0 {
		return p.cov.seconds
	}
	var clocks []string
	for i, c := range j.qu.by {
		if isClock(c.field) {
			clocks = append(clocks, keys[i].Id)
		}
	}
	return p.cov.clocks[strings.Join(clocks, " ")]
}

func (j *job) row(a amount, keys []apitypes.Key) model.Row {
	s := j.seconds(j.periods[0], keys)
	r := model.Row{Key: keys, In: j.value(a.in, s[model.In], model.In), Out: j.value(a.out, s[model.Out], model.Out)}
	since := j.countedSince(keys)
	if since > j.periods[0].from {
		r.In, r.Out = notZero(r.In), notZero(r.Out)
	}
	if len(j.periods) > 1 && since <= j.periods[1].from { // nobody can compare with a part
		s := j.seconds(j.periods[1], keys)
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
