package query

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/ClickHouse/ch-go"
	"github.com/ClickHouse/ch-go/proto"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/format"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// Top talkers are eight short lists about one selection. Five of them are rankings, and Query answers those. The other three count
// connections, and the hosts that began them. The connections need ports, so they come from the flow records. Host pairs know the hosts, and reach
// back further.

const (
	usualTalkers = 10
	mostTalkers  = 50
)

// exactly is up to how many records flo counts connections and hosts one by one. With more of them it takes a sketch: that needs little
// memory, and is off by less than 1% nearly always.
const exactly = 100_000_000

var talkerFields = map[apitypes.TopTalkersQueryBy]string{
	apitypes.TopTalkersQueryByHost: "near.host", apitypes.TopTalkersQueryBySite: "near.site", apitypes.TopTalkersQueryByApp: "app"}

// talkers is one TopTalkersQuery on its way.
type talkers struct {
	q       *Querier
	v       model.Viewer
	ask     model.Query // what its questions have in common
	limit   int
	exactly float64
	out     *apitypes.TopTalkers
	compare model.Info // of the list of what grew: the time that it is about
}

// TopTalkers answers all lists at once. Each of its questions waits in the line of the account, and has the limits of a question.
func (q *Querier) TopTalkers(ctx context.Context, v model.Viewer, in apitypes.TopTalkersQuery) (*apitypes.TopTalkers, error) {
	return q.topTalkers(ctx, v, in, exactly)
}

func (q *Querier) topTalkers(ctx context.Context, v model.Viewer, in apitypes.TopTalkersQuery, exactly float64) (*apitypes.TopTalkers, error) {
	begin := time.Now()
	empty := apitypes.TalkerList{Rows: []apitypes.TalkerRow{}} // these can stay so, with a note
	t := &talkers{q: q, v: v, limit: int(cmp.Or(in.Limit, usualTalkers)), exactly: exactly, out: &apitypes.TopTalkers{Connections: empty, Clients: empty, Destinations: empty, Grew: empty}}
	if err := t.read(ctx, in); err != nil {
		return nil, err
	}
	o, previous := t.out, apitypes.Compare{With: apitypes.CompareWithPrevious}
	err := Together(ctx,
		func(ctx context.Context) error {
			a, err := t.rank(ctx, &o.Volume, model.Query{}, inAndOut)
			if err == nil {
				o.Info, o.BothEnds = a.Info, a.BothEnds
			}
			return err
		},
		func(ctx context.Context) error { return t.oneWay(ctx, &o.Received, apitypes.QueryOrderIn) },
		func(ctx context.Context) error { return t.oneWay(ctx, &o.Sent, apitypes.QueryOrderOut) },
		func(ctx context.Context) error {
			_, err := t.rank(ctx, &o.Packets, model.Query{Measure: apitypes.MeasurePackets}, inAndOut)
			return err
		},
		func(ctx context.Context) error {
			a, err := t.rank(ctx, &o.Grew, model.Query{Order: apitypes.QueryOrderGrew, Compare: previous}, inAndOut)
			if err == nil {
				t.compare, o.Before = a.Info, a.Before
			}
			return lacks(err, &o.Grew) // it reads two periods, so it is the first to be too large
		},
		t.count)
	if err != nil {
		return nil, err
	}
	t.sayGrew()
	if in.By == apitypes.TopTalkersQueryByHost {
		t.nameServers(ctx)
	}
	o.Info.TookMs = time.Since(begin).Milliseconds()
	return o, nil
}

// read checks what is asked. All questions get the same two moments: some wait in line, and the clock goes on.
func (t *talkers) read(ctx context.Context, in apitypes.TopTalkersQuery) error {
	field := talkerFields[in.By]
	switch {
	case field == "":
		return apitypes.Invalid("It is not clear what the rows are.", "Use host, site or app.")
	case t.limit < 1 || t.limit > mostTalkers:
		return apitypes.Invalid("The limit is not possible.", "Use 1 to "+itoa(mostTalkers)+".")
	}
	from, to, err := model.Resolve(in.Time, model.Settled(t.q.o.Clock.Now()), t.q.o.Zone())
	if err != nil {
		return err
	}
	if from.Before(to) {
		in.Time = model.TimeRange{From: from, To: to}
	}
	terms, err := t.q.Terms(ctx, t.v, apitypes.Focus{Selection: in.Selection, Search: in.Search})
	if err != nil {
		return err
	}
	t.ask = model.Query{View: model.ViewFor(apitypes.QueryViewCounted, terms), GroupBy: []string{field}, Selection: terms,
		Direction: apitypes.QueryDirection(in.Direction), Time: in.Time}
	return nil
}

// inAndOut adds both directions. One that is not asked for, or not known, is nil: the coverage says what is missing.
func inAndOut(in, out *float64) *float64 {
	if in != nil && out != nil {
		return new(*in + *out)
	}
	return cmp.Or(in, out)
}

// rank fills a list from a ranking. more says what the ranking has beside the common part, and of which number a row shows. When nobody measured
// one of the two directions, each list that would have it says so.
func (t *talkers) rank(ctx context.Context, into *apitypes.TalkerList, more model.Query, of func(in, out *float64) *float64) (*model.Answer, error) {
	in := t.ask
	in.Kind, in.Order, in.Measure, in.Compare = apitypes.QueryKindRanking, more.Order, more.Measure, more.Compare
	in.BothEnds, in.Limit = in.GroupBy[0] != "app", int64(t.limit+1) // one more says that there are more
	a, err := t.q.Query(ctx, t.v, in)
	if err != nil {
		return nil, err
	}
	rows := []apitypes.TalkerRow{}
	for _, r := range a.Rows {
		if v := of(r.In, r.Out); v != nil && *v > 0 {
			row := apitypes.TalkerRow{Key: r.Key[0], Value: *v}
			if half := r.In != nil && r.BeforeIn == nil || r.Out != nil && r.BeforeOut == nil; !half { // else both directions would stand against one
				row.Before = of(r.BeforeIn, r.BeforeOut)
			}
			rows = append(rows, row)
		}
	}
	into.More, into.Rows = len(rows) > t.limit, rows[:min(len(rows), t.limit)]
	if d := t.ask.Direction; d == "" || d == apitypes.QueryDirectionBoth {
		switch {
		case a.Total.In == nil && a.Total.Out != nil && more.Order != apitypes.QueryOrderOut:
			into.Note = "Only what was sent is known."
		case a.Total.Out == nil && a.Total.In != nil && more.Order != apitypes.QueryOrderIn:
			into.Note = "Only what was received is known."
		}
	}
	return a, nil
}

// oneWay fills the list of what came in, or of what went out. A page that shows the other direction alone has none.
func (t *talkers) oneWay(ctx context.Context, into *apitypes.TalkerList, way apitypes.QueryOrder) error {
	if d := t.ask.Direction; d != "" && d != apitypes.QueryDirectionBoth && string(d) != string(way) {
		into.Rows, into.Note = []apitypes.TalkerRow{}, "This is only about the other direction. Choose both directions to see this list."
		return nil
	}
	_, err := t.rank(ctx, into, model.Query{Order: way}, func(in, out *float64) *float64 {
		if way == apitypes.QueryOrderIn {
			return in
		}
		return out
	})
	return err
}

// sayGrew says what the list of what grew lacks, and when enough is missing to doubt it. A row of which not all is known before did not grow, as
// far as flo knows.
func (t *talkers) sayGrew() {
	o, l := t.out, &t.out.Grew
	if o.Before.From.IsZero() { // it was too large, so nobody knows how complete the period before is
		o.Before = o.Info
		o.Before.From, o.Before.To, o.Before.SecondsIn, o.Before.SecondsOut = o.Info.From.Add(o.Info.From.Sub(o.Info.To)), o.Info.From, 0, 0
		o.Before.Coverage = apitypes.Coverage{Status: apitypes.CoverageStatusIncomplete, Silent: []apitypes.Silence{}, Notes: []string{}}
		return
	}
	all := len(l.Rows)
	l.Rows = slices.DeleteFunc(l.Rows, func(r apitypes.TalkerRow) bool { return r.Before == nil })
	if len(l.Rows) < all {
		l.Note, l.More = "Not enough is known of the period before. Choose a shorter or a later period.", false
		return
	}
	notes := []string{l.Note}
	if from, to := t.compare.From, t.compare.To; !from.Equal(o.Info.From) || !to.Equal(o.Info.To) {
		day := (&planner{p: &period{to: to.UnixMilli()}, zone: t.q.o.Zone()}).day
		notes = append(notes, "This list is about "+day(from.UnixMilli())+" to "+day(to.UnixMilli())+": finer detail of the period before has expired.")
	}
	if now, before := t.compare.Coverage, o.Before.Coverage; format.Unsure(now, before) {
		notes = append(notes, "Not sure what grew. This period: "+format.Covered(now)+". The period before: "+format.Covered(before)+".")
	}
	l.Note = strings.TrimSpace(strings.Join(notes, " "))
}

// count fills the three lists that no ranking has. When the flows are too many, the lists say what to choose, and the others stay.
func (t *talkers) count(ctx context.Context) error {
	in := t.ask
	in.Kind, in.Measure, in.GroupBy, in.Direction = apitypes.QueryKindTotal, apitypes.MeasureFlows, nil, ""
	a, err := t.q.Query(ctx, t.v, in)
	if err == nil {
		n := inAndOut(a.Total.In, a.Total.Out)
		err = t.begun(ctx, n != nil && *n > t.exactly)
	}
	return lacks(err, &t.out.Connections, &t.out.Clients, &t.out.Destinations)
}

// lacks says in some lists that their question was too large, and what to choose. The other lists stay. Any other fault ends all of them.
func lacks(err error, lists ...*apitypes.TalkerList) error {
	p, ok := errors.AsType[apitypes.Problem](err)
	if !ok || p.Code != "not_possible" && p.Code != "too_slow" {
		return err
	}
	for _, l := range lists {
		l.Note = strings.TrimSpace(p.Title + " " + p.Next)
	}
	return nil
}

// begunRow is a row that is in at least one of the three lists. Its places count from 1.
type begunRow struct {
	K0         string
	N1, N2, N3 int64
	O1, O2, O3 int64
	Unknown    *float64
}

// begun counts the connections of each row, the hosts that began one to it, and those to which it began one. One read of the records gives all three. Where
// Host pairs have a part of the time, they give the hosts, and the records the connections.
func (t *talkers) begun(ctx context.Context, about bool) error {
	q, o := t.q, t.out
	qu, err := q.question(ctx, t.v, model.Question{View: t.ask.View, GroupBy: t.ask.GroupBy}, t.ask.Selection, "")
	if err != nil {
		return err
	}
	qu.hosts = !qu.has("app") // as for the number of hosts: without a selection a flow stands at both of its ends
	if err := qu.prepare(); err != nil {
		return err
	}
	asked, err := q.settledPeriod(t.ask.Time)
	if err != nil {
		return err
	}
	qu.whoMet()
	return q.gated(ctx, t.v, 0, func(ctx context.Context) error {
		return q.steady(ctx, qu, asked.from, func(ctx context.Context) error {
			k, err := q.horizon(ctx)
			if err != nil {
				return err
			}
			old := *qu
			p := qu.fit(k, *asked)
			if !slices.ContainsFunc(p.pieces, func(x piece) bool { return x.t.ofPairs() }) {
				return t.fill(ctx, qu, p, about, &o.Connections, &o.Clients, &o.Destinations)
			}
			old.family = records
			part := func(qu *question, p *period, about bool, lists ...*apitypes.TalkerList) func(context.Context) error {
				return func(ctx context.Context) error {
					return lacks(problemOf(ctx, t.fill(ctx, qu, p, about, lists...)), lists...)
				}
			}
			return Together(ctx, part(&old, old.fit(k, *asked), about, &o.Connections), part(qu, p, false, &o.Clients, &o.Destinations))
		})
	})
}

// fill asks for some of the three lists.
func (t *talkers) fill(ctx context.Context, qu *question, p *period, about bool, lists ...*apitypes.TalkerList) error {
	q, o := t.q, t.out
	if p.from >= p.to {
		return nil
	}
	talks, hosts := slices.Contains(lists, &o.Connections), slices.Contains(lists, &o.Clients)
	var rows []begunRow
	for err := error(nil); ; about = true { // very many: one by one they do not fit into the memory of a question
		a := &args{}
		rows, err = rowsBy[begunRow](ctx, q, qu.begunSQL(a, p, t.limit+1, directionOf(string(t.ask.Direction)), about, talks, hosts), a)
		if e, ok := errors.AsType[*ch.Exception](err); !about && ok && e.IsCode(proto.ErrMemoryLimitExceeded) {
			continue
		}
		if err != nil {
			return err
		}
		break
	}
	groups := make([]group, len(rows))
	for i, r := range rows {
		groups[i].keys = []string{r.K0}
		if hosts {
			o.Clients.Unstarted, o.Destinations.Unstarted = r.Unknown, r.Unknown // the same in each row
		}
	}
	keys := q.keysOf(ctx, qu.ix, qu.by, groups)
	for _, l := range lists {
		l.About, l.Note = about, strings.Join(p.notes, " ")
		l.Rows = make([]apitypes.TalkerRow, t.limit+1)
		for i, r := range rows {
			value, place := r.N1, r.O1
			switch l {
			case &o.Clients:
				value, place = r.N2, r.O2
			case &o.Destinations:
				value, place = r.N3, r.O3
			}
			if value > 0 && place <= int64(len(l.Rows)) {
				l.Rows[place-1] = apitypes.TalkerRow{Key: keys[i][0], Value: float64(value)}
			}
		}
		l.Rows = slices.DeleteFunc(l.Rows, func(r apitypes.TalkerRow) bool { return r.Value == 0 })
		l.More, l.Rows = len(l.Rows) > t.limit, l.Rows[:min(len(l.Rows), t.limit)]
	}
	return nil
}

// begunSQL gives the first rows of each of the three lists, with their places. st says who began, seen from the row: 1 the row, 2 the other
// end, 3 nobody knows. An application has no end, so all who began something in it are its clients. A connection and an address stand there as
// 64 bits, in half of the time and of the memory. With 100 million of them the chance that a number is one too low is 1 in 3,000. The sum of the two
// ends is the same for both directions. talks and hosts say which lists it is for: the first one, and the other two.
func (q *question) begunSQL(a *args, p *period, limit int, d model.Direction, about, talks, hosts bool) string {
	b := &builder{q: q, a: a, t: flow, p: p}
	uniq, by, to, way := "uniqExactIf(", "st = 2", "st = 1", "1"
	if about {
		uniq = "uniqCombined64If("
	}
	if q.has("app") {
		by, to = "st != 3", "st != 3"
	}
	if d != 0 {
		way = "d = " + itoa(d)
	}
	once, ours := "1", ""
	if q.eachEnd() { // only the enterprise has rows, and a flow between two of them counts once in the share
		once, ours = "(c_o OR "+b.col("site", "src")+" IN (1, 3))", " WHERE k0 NOT IN (1, 3)"
		if q.has("host") {
			ours = " WHERE sc BETWEEN 1 AND 3"
			if q.view != apitypes.QueryViewCounted { // a router outside the firewall sees the address of the firewall in place of each host
				ours = " WHERE sc BETWEEN 1 AND 4"
			}
		}
	}
	asked := func(fact string) string { return "if(initiator = 1, dst_" + fact + ", src_" + fact + ")" }
	port := func(side string) string {
		return "cityHash64(protocol, " + side + "_addr, if(protocol IN " + a.ids(portProtocols()) + ", " + side + "_port, toUInt16(0)))" // ICMP has its type there
	}
	talk := "toUInt64(0)"
	if talks {
		talk = port("src") + " + " + port("dst")
	}
	more := []string{talk + " AS talk", b.fact("initiator") + " AS st", "cityHash64(if(initiator = 1, src_addr, dst_addr)) AS client", "cityHash64(" + asked("addr") + ") AS server",
		asked("site") + " != " + itoa(model.SiteNone) + " AS serves", "toBool(" + once + ") AS once", "if(c_o, src_scope, dst_scope) AS sc"}
	parts := q.selects(a, p, shape{keys: q.by, more: more})
	count := func(asked bool, what, when string) string {
		if !asked {
			return "toInt64(0)"
		}
		return "toInt64(" + uniq + what + ", " + when + "))"
	}
	rows := "SELECT k0, " + count(talks, "talk", way) + " AS n1, " + count(hosts, "client", by) + " AS n2, " + count(hosts, "server", to+" AND serves") + " AS n3, sumIf(b, once AND st = 3) AS u, sumIf(b, once) AS every FROM (" +
		strings.Join(parts, " UNION ALL ") + ")" + ours + " GROUP BY k0"
	place := func(asked bool, n string) string {
		if !asked {
			return "toInt64(" + itoa(limit+1) + ") AS o" + n
		}
		return "toInt64(row_number() OVER (ORDER BY n" + n + " DESC, k0)) AS o" + n
	}
	return "SELECT toString(k0) AS k0, n1, n2, n3, o1, o2, o3, unknown FROM (SELECT k0, n1, n2, n3, " + place(talks, "1") + ", " + place(hosts, "2") + ", " + place(hosts, "3") + ", sum(u) OVER () / sum(every) OVER () AS unknown FROM (" + rows +
		")) WHERE least(o1, o2, o3) <= " + itoa(limit)
}

// nameServers names the enterprise server that has the address of each host. Without an answer the lists stay, and the log says so.
func (t *talkers) nameServers(ctx context.Context) {
	known, err := t.q.roster(ctx)
	if err != nil {
		slog.WarnContext(ctx, "the top talkers show hosts without their servers", "error", err)
		return
	}
	now, o := t.q.o.Clock.Now(), t.out
	for _, l := range []*apitypes.TalkerList{&o.Volume, &o.Received, &o.Sent, &o.Packets, &o.Connections, &o.Clients, &o.Destinations, &o.Grew} {
		for i := range l.Rows {
			a, _ := netip.ParseAddr(l.Rows[i].Key.Id) // flo wrote it
			l.Rows[i].Server = known.serverAt(a, now)
		}
	}
}
