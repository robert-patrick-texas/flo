package api

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/format"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/query"
)

func init() { add((*Server).qualityRoutes) }

func (s *Server) qualityRoutes() handlers {
	return handlers{
		"getQuality": s.quality, "getCoverage": s.coverageGrid, "getLoss": s.lossGrid, "listRouterFaults": s.routerFaults, "listUnknownTraffic": s.unknownTraffic,
		"listImportHealth": s.importHealth, "getBalance": s.balance, "getCollectorSeries": s.collectorSeries,
		"listCollectors": func(c *call) (any, error) {
			items, err := s.collectors(c.ctx(), c.who.Viewer)
			return &listOf[apitypes.Collector]{Items: items, Total: int64(len(items))}, err
		},
	}
}

const rankingRows = 500 // of a question. The contract allows no more

// quality is the headline of the page: what the totals of the period lack.
func (s *Server) quality(c *call) (any, error) {
	from, to, err := s.period(c)
	if err != nil {
		return nil, err
	}
	ask := func(by string, terms ...model.Term) model.Query {
		q := model.Query{View: apitypes.QueryViewCounted, Kind: apitypes.QueryKindTotal, Time: model.TimeRange{From: from, To: to}, Selection: terms}
		if by != "" {
			q.Kind, q.GroupBy, q.Limit = apitypes.QueryKindRanking, []string{by}, rankingRows
		}
		return q
	}
	questions := []model.Query{ask("app"), ask("near.organization"), ask("", model.Term{Field: "src.range", Values: []string{strconv.Itoa(int(model.RangeUnassigned))}})}
	// Everybody gets the figures of a read-only account: a range that only the watch list names is still an unknown one.
	who := c.who.Viewer
	who.Role = model.ReadOnly
	answers, faults := make([]*model.Answer, len(questions)), make([]error, len(questions))
	var all sync.WaitGroup
	for i, q := range questions {
		all.Go(func() { answers[i], faults[i] = s.Questions.Query(c.ctx(), who, q) })
	}
	all.Wait()
	for _, err := range faults {
		if err != nil {
			return nil, err
		}
	}
	part := func(n *float64) *float64 { // nil: nothing was counted at all, and the coverage says why
		all := model.Both(answers[0].Total)
		if all == nil {
			return nil
		}
		return share(n, *all)
	}
	row := func(a *model.Answer, id int) *float64 {
		for _, r := range a.Rows {
			if r.Key[0].Id == strconv.Itoa(id) {
				return model.Both(r)
			}
		}
		if len(a.Rows) >= rankingRows {
			return nil // it can stand below the last row
		}
		return new(0.0)
	}
	out := &apitypes.Quality{Coverage: answers[0].Info.Coverage.Share, Info: answers[0].Info, Unclassified: part(row(answers[0], int(model.Unclassified))), NoOrganization: part(row(answers[1], 0)), UnknownEnterprise: part(model.Both(answers[2].Total))}
	if err := s.DB.QueryRow(c.ctx(), "SELECT count(*) FROM conflict WHERE accepted_at IS NULL").Scan(&out.Conflicts); err != nil {
		return nil, err
	}
	wrong, err := s.faultsIn(c, from, to)
	if err != nil {
		return nil, err
	}
	routers := map[string]bool{}
	for _, f := range wrong {
		routers[f.Router.Id] = true
	}
	out.Headline = headline(out.Coverage, s.Settings.Current().Routers, len(routers))
	return out, nil
}

func headline(coverage *float64, all []model.Router, wrong int) string {
	if !slices.ContainsFunc(all, func(r model.Router) bool { return !r.Retired }) {
		return "flo has no router yet, so nothing is measured."
	}
	covered := "It is not known how complete the totals are: nothing was measured."
	if coverage != nil {
		covered = percent(*coverage) + " of site minutes are covered."
	}
	switch wrong {
	case 0:
		return covered + " No router needs attention."
	case 1:
		return covered + " 1 router needs attention."
	}
	return fmt.Sprintf("%s %d routers need attention.", covered, wrong)
}

// percent never rounds up to 100: that would call an answer complete.
func percent(share float64) string {
	n := float64(int64(share*1000)) / 10
	return strconv.FormatFloat(n, 'f', -1, 64) + "%"
}

// maxCells is the most cells of a line, as in the contract.
const maxCells = 800

// grid cuts a period into cells of an hour or more. The first one can begin before the period, and holds only what is in it.
type grid struct {
	first    time.Time // when the first cell begins
	from, to time.Time // the period
	step     time.Duration
	n        int
}

func (s *Server) grid(c *call) (grid, error) {
	from, to, err := s.period(c)
	if err != nil {
		return grid{}, err
	}
	step := time.Hour
	if to.Sub(from) <= 6*time.Hour {
		step = 5 * time.Minute
	}
	step = stepOf(from, to, maxCells-1, step)
	g := grid{first: from.Truncate(step), from: from, to: to, step: step}
	g.n = int((to.Sub(g.first) + step - 1) / step)
	return g, nil
}

func (g grid) cell(a *query.Args) string {
	return "toUInt32(intDiv(toUnixTimestamp(time) - " + a.Number(g.first.Unix()) + ", " + a.Number(int64(g.step.Seconds())) + "))"
}

func (g grid) when(a *query.Args) string {
	return "time >= " + a.Moment(g.from) + " AND time < " + a.Moment(g.to)
}

// minutes is how many minutes of a cell are in the period.
func (g grid) minutes(i int) float64 {
	begin := g.first.Add(time.Duration(i) * g.step)
	end := begin.Add(g.step)
	if begin.Before(g.from) {
		begin = g.from
	}
	if end.After(g.to) {
		end = g.to
	}
	return end.Sub(begin).Minutes()
}

// coverageGrid has a line for each site. A minute without a row counts as nothing covered. A cell without any row is not known.
func (s *Server) coverageGrid(c *call) (any, error) {
	g, err := s.grid(c)
	if err != nil {
		return nil, err
	}
	a := &query.Args{}
	rows, err := query.Rows[struct {
		Site, Expected, Rows uint32
		Direction            uint8
		Cell                 int
		Share                float64
	}](c.ctx(), s.Questions, c.who.Viewer, "SELECT site AS Site, direction AS Direction, "+g.cell(a)+" AS Cell, max(expected) AS Expected, count() AS Rows, sum(toFloat64(share)) AS Share FROM coverage_1m FINAL WHERE "+g.when(a)+" GROUP BY Site, Direction, Cell", a)
	if err != nil {
		return nil, err
	}
	lines := map[uint32]*apitypes.CoverageRow{}
	out := &apitypes.CoverageGrid{Start: g.first.UTC(), Step: int64(g.step.Seconds()), Sites: []apitypes.CoverageRow{}}
	sites := s.Settings.Current().Sites
	for _, x := range sites {
		lines[x.ID] = &apitypes.CoverageRow{Site: s.Questions.Ref("site", x.ID), Out: make([]*float64, g.n), In: make([]*float64, g.n), NoRouter: true}
	}
	for _, r := range rows {
		line := lines[r.Site]
		if line == nil || r.Cell >= g.n {
			continue
		}
		value := r.Share / float64(r.Rows)
		if r.Expected > 0 {
			value = min(1, r.Share/g.minutes(r.Cell))
		}
		if model.Direction(r.Direction) == model.Out {
			line.Out[r.Cell] = &value
			line.NoRouter = line.NoRouter && r.Expected == 0
		} else {
			line.In[r.Cell] = &value
		}
	}
	for _, x := range sites {
		out.Sites = append(out.Sites, *lines[x.ID])
	}
	slices.SortFunc(out.Sites, func(a, b apitypes.CoverageRow) int { return strings.Compare(a.Site.Name, b.Site.Name) })
	out.Sites = out.Sites[:min(len(out.Sites), maxLines)]
	return out, nil
}

const maxLines = 1000 // of a grid, as in the contract

func (s *Server) lossGrid(c *call) (any, error) {
	g, err := s.grid(c)
	if err != nil {
		return nil, err
	}
	a := &query.Args{}
	rows, err := query.Rows[struct {
		Router    uint32
		Cell      int
		Lost, All float64
		Heard     bool
	}](c.ctx(), s.Questions, c.who.Viewer, "SELECT router AS Router, "+g.cell(a)+" AS Cell, sum(lost_records + no_template + broken) AS Lost, sum(records + lost_records + no_template + broken) AS All, toBool(max(reporting)) AS Heard FROM router_1m FINAL WHERE "+g.when(a)+" GROUP BY Router, Cell", a)
	if err != nil {
		return nil, err
	}
	lines, sum := map[uint32]*apitypes.LossRow{}, map[string]float64{}
	for _, r := range rows {
		if lines[r.Router] == nil {
			lines[r.Router] = &apitypes.LossRow{Router: s.Questions.Ref("router", r.Router), Lost: make([]*float64, g.n)}
		}
		if !r.Heard || r.Cell >= g.n {
			continue
		}
		value := 0.0
		if r.All > 0 {
			value = r.Lost / r.All
		}
		lines[r.Router].Lost[r.Cell] = &value
		sum[lines[r.Router].Router.Id] += r.Lost
	}
	out := &apitypes.LossGrid{Start: g.first.UTC(), Step: int64(g.step.Seconds()), Routers: []apitypes.LossRow{}}
	for _, line := range lines {
		if sum[line.Router.Id] > 0 {
			out.Routers = append(out.Routers, *line)
		}
	}
	slices.SortFunc(out.Routers, func(a, b apitypes.LossRow) int {
		if x, y := sum[a.Router.Id], sum[b.Router.Id]; x != y {
			return int(max(-1, min(1, y-x)))
		}
		return strings.Compare(a.Router.Name, b.Router.Name)
	})
	out.Routers = out.Routers[:min(len(out.Routers), maxLines)]
	return out, nil
}

func (s *Server) routerFaults(c *call) (any, error) {
	from, to, err := s.period(c)
	if err != nil {
		return nil, err
	}
	items, err := s.faultsIn(c, from, to)
	return &listOf[apitypes.RouterFault]{Items: items, Total: int64(len(items))}, err
}

func (s *Server) faultsIn(c *call, from, to time.Time) ([]apitypes.RouterFault, error) {
	seen, until, end, err := s.measuredIn(c, from, to)
	if err != nil {
		return nil, err
	}
	learned, err := s.learned(c)
	if err != nil {
		return nil, err
	}
	return s.faultsOf(seen, learned, from, until, end), nil
}

// faultsOf lists what is wrong with the routers in a period: what the collector measured, what it learned from their templates, and what the
// settings lack. The times are those of measuredIn.
func (s *Server) faultsOf(seen map[uint32]*measured, learned map[uint32]learned, from, until, end time.Time) []apitypes.RouterFault {
	now, blind := s.Settings.Current(), s.withoutAddresses()
	ports, out := portsOf(now), []apitypes.RouterFault{}
	for _, r := range now.Routers {
		if r.Retired {
			continue
		}
		m := seen[r.ID]
		isNew := m == nil && now.Fresh(s.Now())
		if m == nil {
			m = &measured{}
		}
		var list []fault
		if !isNew {
			list = m.faults(until, end)
		}
		if m.Quiet > 0 && m.reports(until) {
			parts := ""
			if m.QuietTo-m.QuietFrom >= 60*m.Quiet {
				parts = ", in several parts"
			}
			list = append(list, fault{"silent", "Nothing came for " + format.Length(time.Duration(m.Quiet)*time.Minute) + " of this period" + parts + ". At its end the router sends again.", "Look at the router and at the way to flo.", unix(m.QuietFrom)})
		}
		fields := learned[r.ID].Missing
		if m.Undirected { // that is said already, with what it means here
			fields = learned[r.ID].besides("DIRECTION")
		}
		if f := fields; len(f) > 0 {
			list = append(list, fault{"missing-field", "It does not send " + strings.Join(f, ", ") + ".", "Add the fields to the flow record of the router. The guide for routers has one to copy.", from})
		}
		list = append(list, unlike(ports[r.ID], learned[r.ID].ArrivesToo, learned[r.ID].NotLeaving, from)...)
		if names := blind[r.ID]; len(names) > 0 {
			list = append(list, fault{"no-addresses", "Two routers of its site face hosts, and flo does not know the addresses of " + format.Some(names, 3) + ". Traffic between them can count twice.", "Give the addresses, link-local and shared ones too: by SNMP, vakr, a CSV or by hand.", from})
		}
		for _, f := range list {
			if f.since.IsZero() {
				f.since = from
			}
			x := apitypes.RouterFault{Router: s.Questions.Ref("router", r.ID), Site: s.Questions.Ref("site", r.Site), Fault: f.kind, Since: f.since.UTC(), Detail: f.detail, Next: f.next}
			if f.kind == "silent" && m.reports(until) {
				x.Until = unix(m.QuietTo + 60)
			}
			out = append(out, x)
		}
	}
	slices.SortStableFunc(out, worst)
	return out
}

// measuredIn gives what the collector measured of each router in a period, until when flo knows it, and from when a silence is measured.
func (s *Server) measuredIn(c *call, from, to time.Time) (seen map[uint32]*measured, until, end time.Time, err error) {
	if seen, err = s.measures(c.ctx(), c.who.Viewer, nil, from, to); err != nil {
		return nil, to, to, err
	}
	end = to
	if to.Equal(model.Settled(s.Now())) { // the period goes up to now, but for what is on its way: the page of the router says the same
		end = s.Now().Truncate(time.Minute)
		// A router that flo got a moment ago has only minutes that are newer.
		fresh, err := s.measures(c.ctx(), c.who.Viewer, nil, to, end)
		if err != nil {
			return nil, to, end, err
		}
		for id, m := range seen { // one that sent in the newest minutes is back
			if f := fresh[id]; f != nil && f.Last > 0 {
				m.Last, m.Seen, m.Reporting = f.Last, f.Seen, f.Reporting
			}
		}
		maps.Copy(fresh, seen)
		seen = fresh
	}
	if until, err = s.known(c.ctx(), seen, to); until.Before(to) {
		end = until
	}
	return seen, until, end, err
}

// withoutAddresses gives the interfaces that face hosts and have no address, by router, at sites where two routers do.
func (s *Server) withoutAddresses() map[uint32][]string {
	now := s.Settings.Current()
	site, facing, names := map[uint32]uint32{}, map[uint32]map[uint32]bool{}, map[uint32][]string{}
	for _, r := range now.Routers {
		if !r.Retired {
			site[r.ID] = r.Site
		}
	}
	for _, x := range now.Interfaces {
		at, ok := site[x.Router]
		if !ok || x.Role != model.RoleHosts && x.Role != model.RoleCloud {
			continue
		}
		if facing[at] == nil {
			facing[at] = map[uint32]bool{}
		}
		facing[at][x.Router] = true
		if len(x.Addresses) == 0 {
			names[x.Router] = append(names[x.Router], x.Name)
		}
	}
	for router := range names {
		if len(facing[site[router]]) < 2 {
			delete(names, router)
		}
	}
	return names
}
