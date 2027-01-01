package api

import (
	"cmp"
	"context"
	"slices"
	"strconv"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/query"
)

func init() { add((*Server).checkRoutes) }

// checkRoutes check new routers (docs/DECISIONS.md, D-79), and give the numbers by which flo judges them and the tunnels (D-84).
func (s *Server) checkRoutes() handlers {
	return handlers{
		"listRouterChecks": s.routerChecks,
		"getCheckLimits":   func(c *call) (any, error) { return s.Settings.CheckLimits(c.ctx()) },
		"setCheckLimits": func(c *call) (any, error) {
			in, err := read[apitypes.CheckLimitsInput](c)
			if err != nil {
				return nil, err
			}
			return s.Settings.SetCheckLimits(c.ctx(), c.actor(), c.number("revision"), in)
		},
	}
}

func (s *Server) limits() model.Limits { return s.Settings.Current().Limits() }

// checksOver is the period that the checks look at. It is short, so that a router that somebody mended is good soon.
const checksOver = time.Hour

// lookedAt is what flo knows of all routers when it checks them.
type lookedAt struct {
	limits    model.Limits
	fresh     bool                 // the settings are so new that a router can have no row yet
	until     time.Time            // when flo last knew whether a router sends
	since     map[uint32]time.Time // from when on the days of each accepted router count
	seen      map[uint32]*measured
	faults    map[uint32][]apitypes.RouterFault // the same as on Data quality
	learned   map[uint32]learned
	states    map[uint32]routerTimes
	metered   *metered
	proposals map[uint32]int
	once      *apitypes.CountedOnce
	bytes     map[uint32]*lines
}

// routerTimes is what the state of a router says of its timeouts, in ms. 0: not seen yet.
type routerTimes struct {
	Router       uint32
	First        int64 // the first packet that flo knows
	Active, Idle int64
}

// routerChecks says of each new router whether it is measured right.
func (s *Server) routerChecks(c *call) (any, error) {
	only := uint32(c.number("router"))
	at, err := s.look(c, only)
	if err != nil {
		return nil, err
	}
	if _, there := at.since[only]; only != 0 && !there {
		return nil, apitypes.NotFound("router")
	}
	out := &apitypes.RouterChecksList{Items: []apitypes.RouterChecks{}, Limits: at.limits.List(model.LimitRouterDays, model.LimitBytesLow, model.LimitBytesHigh)}
	for _, r := range s.Settings.Current().Routers {
		since, there := at.since[r.ID]
		if !there || only != 0 && r.ID != only {
			continue
		}
		x := at.checks(&r, since, s.Now())
		x.Router, x.Site = s.Questions.Ref("router", r.ID), s.Questions.Ref("site", r.Site)
		if !x.Shown && only == 0 && !c.yes("all") {
			continue
		}
		if toFix(x) {
			out.Fix++
		}
		out.Items = append(out.Items, x)
	}
	slices.SortStableFunc(out.Items, func(a, b apitypes.RouterChecks) int {
		first := func(x apitypes.RouterChecks) int {
			if toFix(x) {
				return 0
			}
			return 1
		}
		return cmp.Or(first(a)-first(b), b.AcceptedAt.Compare(a.AcceptedAt), cmp.Compare(a.Router.Name, b.Router.Name))
	})
	out.Total = int64(len(out.Items))
	return out, nil
}

// idOf reads the number of a router out of its name in an answer.
func idOf(r apitypes.Ref) uint32 {
	id, _ := strconv.ParseUint(r.Id, 10, 32) // flo wrote it a moment ago
	return uint32(id)
}

func toFix(x apitypes.RouterChecks) bool {
	return slices.ContainsFunc(x.Checks, func(c apitypes.RouterCheck) bool { return c.State == "fix" })
}

// begun gives from when on the days of each accepted router count, and what the states of all routers say. A file can name a router long before it
// begins to send. So its days count from its first packet.
func (s *Server) begun(ctx context.Context, v model.Viewer) (map[uint32]time.Time, map[uint32]routerTimes, error) {
	sent, err := query.Rows[routerTimes](ctx, s.Questions, v, `SELECT router AS Router, toUnixTimestamp(min(parseDateTimeBestEffort(JSONExtractString(state, 'first'), 'UTC'))) AS First,
		toInt64(maxIf(JSONExtractInt(state, 'active_ms'), live)) AS Active, toInt64(maxIf(JSONExtractInt(state, 'idle_ms'), live)) AS Idle FROM `+query.RouterStates+" GROUP BY router", &query.Args{})
	if err != nil {
		return nil, nil, err
	}
	since, states := map[uint32]time.Time{}, map[uint32]routerTimes{}
	for _, x := range sent {
		states[x.Router] = x
	}
	rows, err := s.DB.Query(ctx, "SELECT id, created_at FROM router WHERE state = 'accepted' AND deleted_at IS NULL")
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var at time.Time
		if err := rows.Scan(&id, &at); err != nil {
			return nil, nil, err
		}
		if first := unix(states[uint32(id)].First); first.After(at) {
			at = first
		}
		since[uint32(id)] = at.UTC()
	}
	return since, states, rows.Err()
}

// anyNew says that a router is in its first days.
func (s *Server) anyNew(ctx context.Context) (bool, error) {
	since, _, err := s.begun(ctx, own)
	for _, at := range since {
		if s.Now().Sub(at) < time.Duration(s.limits().Of(model.LimitRouterDays))*day {
			return true, err
		}
	}
	return false, err
}

// look reads everything that the checks need, once for all routers.
func (s *Server) look(c *call, only uint32) (*lookedAt, error) {
	now, to := s.Settings.Current(), model.Settled(s.Now())
	from, end := to.Add(-checksOver), to
	at := &lookedAt{limits: now.Limits(), fresh: now.Fresh(s.Now()), faults: map[uint32][]apitypes.RouterFault{}, proposals: map[uint32]int{}}
	err := query.Together(c.ctx(), func(context.Context) (err error) {
		at.seen, at.until, end, err = s.measuredIn(c, from, to)
		return err
	}, func(ctx context.Context) (err error) {
		if at.learned, err = s.learned(c); err != nil {
			return err
		}
		if at.metered, err = s.metered(ctx, c.who.Viewer, only); err != nil {
			return err
		}
		open, err := s.proposals(ctx, at.metered, at.learned)
		for _, p := range open {
			at.proposals[idOf(p.Router)]++
		}
		return err
	}, func(ctx context.Context) (err error) {
		at.since, at.states, err = s.begun(ctx, c.who.Viewer)
		return err
	}, func(ctx context.Context) (err error) {
		at.once, err = s.countedOnce(ctx)
		return err
	}, func(ctx context.Context) (err error) {
		at.bytes, err = s.againstCounters(ctx, c.who.Viewer, only)
		return err
	})
	if err != nil {
		return nil, err
	}
	for _, f := range s.faultsOf(at.seen, at.learned, from, at.until, end) {
		id := idOf(f.Router)
		at.faults[id] = append(at.faults[id], f)
	}
	return at, nil
}
