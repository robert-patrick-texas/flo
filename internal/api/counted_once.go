package api

import (
	"context"
	"net/netip"
	"sync"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/audit"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/query"
)

func init() { add((*Server).countedOnceRoutes) }

// oneIn is of how many conversations flo looks at one (docs/DECISIONS.md, D-87).
const oneIn = 64

const (
	onceAfter  = 10 * time.Minute // flo looks at an hour so long after its end: a router reports a flow a minute late, and some more
	onceAgain  = 10 * time.Minute // after a look that failed
	onceEdge   = 3 * time.Minute  // a conversation at the edge of the hour can be in it at one router, and not at the other one. A longer one had time to count
	onceEnough = 20               // packets by which two amounts say something
	maxOnce    = 100              // findings
)

// once is the last look at the sample.
type once struct {
	mu    sync.Mutex
	last  *apitypes.CountedOnce
	tried time.Time
}

// countedOnceRoutes say whether each conversation counted once.
func (s *Server) countedOnceRoutes() handlers {
	return handlers{"getCountedOnce": func(c *call) (any, error) { return s.countedOnce(c.ctx()) }}
}

// countedOnce gives the last look. First week takes its check from here too. From is nil while flo has not looked yet: then nothing is known.
func (s *Server) countedOnce(context.Context) (*apitypes.CountedOnce, error) {
	s.once.mu.Lock()
	defer s.once.mu.Unlock()
	if s.once.last == nil {
		return &apitypes.CountedOnce{OneIn: oneIn, Items: []apitypes.CountedOnceFinding{}}, nil
	}
	return s.once.last, nil
}

// lookEachHour looks at each hour once, when it is over. The first look comes a minute after the start.
func (s *Server) lookEachHour(ctx context.Context) {
	for tick := time.NewTicker(time.Minute); ; {
		select {
		case <-ctx.Done():
			tick.Stop()
			return
		case <-tick.C:
			if err := s.lookOnce(ctx); err != nil && ctx.Err() == nil {
				s.Log.Warn("flo cannot say whether each conversation counted once. It tries again in ten minutes", "error", err)
			}
		}
	}
}

// lookOnce looks at the last whole hour, unless it has.
func (s *Server) lookOnce(ctx context.Context) error {
	now := s.Now().UTC()
	to := now.Add(-onceAfter).Truncate(time.Hour)
	s.once.mu.Lock()
	due := (s.once.last == nil || s.once.last.To.Before(to)) && now.Sub(s.once.tried) >= onceAgain
	if due {
		s.once.tried = now
	}
	s.once.mu.Unlock()
	if !due {
		return nil
	}
	out, err := s.sampled(ctx, to.Add(-time.Hour), to)
	if err != nil || out == nil {
		return err
	}
	s.once.mu.Lock()
	s.once.last = out
	s.once.mu.Unlock()
	return nil
}

// sampled asks for one conversation in 64 of an hour. nil: nothing came in then, so nothing is known.
//
// It takes them by the address and the port of the source. So all that one source says from one port is in the sample or not: a firewall that turns a
// packet back changes its destination only, and the packet counts with one of the two. Each hour has others.
func (s *Server) sampled(ctx context.Context, from, to time.Time) (*apitypes.CountedOnce, error) {
	var groups []onceGroup
	arrived, whole := map[seat]float64{}, map[uint32]bool{}
	now := s.Settings.Current()
	err := query.Together(ctx, func(ctx context.Context) (err error) {
		a := &query.Args{}
		groups, err = query.Rows[onceGroup](ctx, s.Questions, audit.System.Viewer, onceSQL(a, now, from, to, oneIn), a)
		return err
	}, func(ctx context.Context) error {
		a := &query.Args{}
		rows, err := query.Rows[struct {
			At    seat
			Bytes float64
		}](ctx, s.Questions, audit.System.Viewer, "SELECT bitOr(bitShiftLeft(toUInt64(router), 32), toUInt64(interface)) AS At, sum(bytes) AS Bytes FROM interface_1h WHERE direction = 1 AND time = "+a.Moment(from)+" GROUP BY At", a)
		for _, r := range rows {
			arrived[r.At] = r.Bytes
		}
		return err
	}, func(ctx context.Context) error {
		a := &query.Args{}
		rows, err := query.Rows[struct{ Site uint32 }](ctx, s.Questions, audit.System.Viewer, "SELECT site AS Site FROM coverage_1m FINAL WHERE direction = 2 AND time >= "+a.Moment(from)+" AND time < "+a.Moment(to)+" GROUP BY site HAVING min(share) >= 0.999", a)
		for _, r := range rows {
			whole[r.Site] = true
		}
		return err
	})
	if err != nil || len(groups) == 0 {
		return nil, err
	}
	f := newFinder(now, to.UnixMilli()-1, arrived, whole)
	for i := range groups {
		f.take(&groups[i])
	}
	out := &apitypes.CountedOnce{From: &from, To: &to, OneIn: oneIn, Conversations: f.conversations}
	all := f.findings(s.Questions.Ref)
	out.Total, out.Items = int64(len(all)), all[:min(len(all), maxOnce)]
	return out, nil
}

// onceGroup is all conversations of the sample that went the same way: by the site of the source, and where they counted.
type onceGroup struct {
	Site    uint32
	Far     uint32 // of the destination, where they counted nowhere
	Counted []seat // where they counted
	Kept    []seat // where they came by, for those that counted nowhere
	Same    bool   // each of these counted the same packets, with 5 percent for what was at the edge of the hour
	Exact   bool   // to the packet and to the byte
	Judged  bool   // they are large enough, and none of their records began near the edge of the hour: then the same packets give the same amounts
	Public  bool   // they go to an address that a firewall translates
	Back    bool   // the source sends to such an address too: so what comes from a firewall can be a packet that was turned back there
	Number  int64
	Bytes   float64
	Largest float64 // of these bytes, at most: what one source sent from one port
}

// seat is an interface of a router by its index: router << 32 | index.
type seat uint64

// noHost is the condition of a record that no host sent: the outer packets of a tunnel, of which the inner ones count, and what a router sends itself, such as its flows.
// Such a packet enters nowhere, so it is no mistake that nobody counts it.
func noHost(a *query.Args, s *model.Settings) string {
	var own []string
	add := func(list ...netip.Addr) {
		for _, x := range list {
			if x.IsValid() {
				own = append(own, x.WithZone("").String())
			}
		}
	}
	for i := range s.Routers {
		add(s.Routers[i].Address)
	}
	for i := range s.Interfaces {
		add(s.Interfaces[i].Addresses...)
	}
	return `(protocol IN (4, 41, 47, 50) OR protocol = 17 AND (src_port IN (500, 4500, 4501) OR dst_port IN (500, 4500, 4501)) OR src_addr IN (SELECT toIPv6(arrayJoin(` + a.Texts(own) + `))))`
}

// onceSQL makes one row for each way that conversations took. Those of an ordinary way are one row for each interface where they counted.
func onceSQL(a *query.Args, s *model.Settings, from, to time.Time, of uint32) string {
	n := func(x uint32) string { return a.Number(int64(x)) }
	counted, kept := n(uint32(model.Counted)), n(uint32(model.Kept))
	inside := `min(since) >= ` + a.Moment(from.Add(onceEdge)) + ` AND max(until) < ` + a.Moment(to.Add(-onceEdge))
	return `SELECT site AS Site, far AS Far, counted AS Counted, kept AS Kept, toBool(same) AS Same, toBool(exact) AS Exact, toBool(judged) AS Judged, toBool(public) AS Public, toBool(back) AS Back, count() AS Number, toFloat64(sum(most)) AS Bytes, toFloat64(max(of_source)) AS Largest FROM (
	SELECT any(site_of) AS site, arraySort(groupUniqArrayIf(at, m = ` + counted + `)) AS counted, max(translated) AS turned,
		turned AND max(notEmpty(counted)) OVER (PARTITION BY source) OR max(turned AND notEmpty(counted)) OVER (PARTITION BY source) AS elsewhere,
		empty(counted) AND NOT elsewhere AND max(known) AND (` + inside + ` OR max(until) - min(since) > ` + a.Number(int64(2*onceEdge/time.Second)) + `) AS lost,
		if(lost, any(far_of), toUInt32(0)) AS far, if(lost, arraySort(groupUniqArrayIf(at, m = ` + kept + `)), []) AS kept, lost AND turned AS public, lost AND max(turned) OVER (PARTITION BY source) AS back,
		length(counted) > 1 AS several, several AND maxIf(p, m = ` + counted + `) - minIf(p, m = ` + counted + `) <= maxIf(p, m = ` + counted + `) / 20 AND maxIf(b, m = ` + counted + `) - minIf(b, m = ` + counted + `) <= maxIf(b, m = ` + counted + `) / 20 AS same,
		several AND maxIf(p, m = ` + counted + `) = minIf(p, m = ` + counted + `) AND maxIf(b, m = ` + counted + `) = minIf(b, m = ` + counted + `) AS exact,
		several AND minIf(p, m = ` + counted + `) >= ` + n(onceEnough) + ` AND ` + inside + ` AS judged,
		if(notEmpty(counted), maxIf(b, m = ` + counted + `), max(b)) AS most, sum(most) OVER (PARTITION BY source, counted) AS of_source
	FROM (SELECT cityHash64(src_addr, src_port, protocol) AS source, cityHash64(dst_addr, dst_port) AS target, bitOr(bitShiftLeft(toUInt64(router), 32), toUInt64(in_if)) AS at, mark AS m,
			any(src_site) AS site_of, any(dst_site) AS far_of, any((src_site >= ` + n(model.FirstNumber) + ` AND src_scope BETWEEN ` + n(uint32(model.ScopePrivate)) + ` AND ` + n(uint32(model.ScopeRegisteredRaw)) + ` OR src_site = ` + n(model.SiteOutside) + `) AND NOT ` + noHost(a, s) + `) AS known,
			any(dst_scope = ` + n(uint32(model.ScopeFirewallNAT)) + `) AS translated, sum(packets) AS p, sum(bytes) AS b, min(time) AS since, max(time) AS until
		FROM flow WHERE time >= ` + a.Moment(from) + ` AND time < ` + a.Moment(to) + ` AND mark IN (` + counted + `, ` + kept + `) AND cityHash64(src_addr, src_port, protocol) % ` + n(of) + ` = ` + a.Number(from.Unix()/3600%int64(of)) + `
		GROUP BY source, target, at, m)
	GROUP BY source, target) GROUP BY ALL`
}
