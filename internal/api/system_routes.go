package api

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/robert-patrick-texas/flo"
	"github.com/robert-patrick-texas/flo/internal/alerts"
	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/format"
	"github.com/robert-patrick-texas/flo/internal/healthcheck"
	"github.com/robert-patrick-texas/flo/internal/jobs"
	"github.com/robert-patrick-texas/flo/internal/jobs/servercount"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/query"
	"github.com/robert-patrick-texas/flo/internal/ranges"
)

func init() { add((*Server).systemRoutes) }

func (s *Server) systemRoutes() handlers {
	return handlers{
		"getVersion": func(c *call) (any, error) {
			demo, err := s.Settings.Demo(c.ctx())
			if err != nil {
				s.Log.Warn("it is not known whether the pages show the demo network", "error", err) // the page of the sign-in works without it
			}
			return apitypes.Version{Version: flo.Version(), Commit: commit(), TimeZone: s.Config().Text("time.zone"), Demo: demo}, nil
		},
		"getHealth": func(c *call) (any, error) {
			if s.healthy.get(c.ctx(), s.Now(), s.health) {
				return apitypes.Health{Status: "ok"}, nil
			}
			return apitypes.Health{Status: "degraded"}, nil
		},
		"getStatus": func(c *call) (any, error) {
			st, err := s.status(c.ctx())
			if err != nil {
				return nil, err
			}
			open, err := alerts.CountOpen(c.ctx(), s.DB)
			if err != nil {
				return nil, err
			}
			st.AlertsOpen = open[1]
			if c.reader() {
				st.AlertsOpen = open[0]
			}
			return st.Status, nil
		},
		"getMetrics": s.metrics,
	}
}

// commit is what the program was built from.
func commit() string {
	_, rest, _ := strings.Cut(flo.VersionLine(""), "(")
	word, _, _ := strings.Cut(rest, ",")
	return word
}

// mayMeasure says that an address may read the figures without a token.
func (s *Server) mayMeasure(from origin) bool {
	for _, p := range ranges.Prefixes(s.Config().List("api.metrics_from")...) {
		if p.Contains(from.address) {
			return true
		}
	}
	return false
}

// own is flo-api itself, when it reads for everybody.
var own = model.Viewer{Key: "flo-api", Name: "flo", Role: model.Admin}

const (
	statusKept = 5 * time.Second // the header of each open page asks for it
	pingTime   = 2 * time.Second
)

// health says that both databases answer, that the collector measured in the last minutes, and that flo-worker works.
func (s *Server) health(ctx context.Context) (bool, error) {
	ctx, stop := context.WithTimeout(ctx, pingTime)
	defer stop()
	if err := s.DB.Ping(ctx); err != nil {
		return false, nil
	}
	c, err := s.collectors(ctx, own)
	if err != nil || len(c) == 0 {
		return false, nil
	}
	stopped, err := jobs.Stopped(ctx, s.DB)
	if err != nil || stopped != "" {
		return false, nil
	}
	held, err := s.held(ctx, c[0].Newest)
	return err == nil && (held || s.Now().Sub(c[0].Newest) < silentAfter+time.Minute), nil
}

// held says that a correction of stored flows holds up what the collector measured after newest. Without that the collector is away, or
// newest is of now.
func (s *Server) held(ctx context.Context, newest time.Time) (bool, error) {
	if s.Now().Sub(newest) <= silentAfter+time.Minute {
		return false, nil
	}
	return jobs.Held(ctx, s.DB, newest, s.Now())
}

// state is what the header shows, without the alerts.
type state struct {
	apitypes.Status
	silent []string // the routers that send nothing
	held   bool     // a correction holds up new data
}

// status gives a copy of the state.
func (s *Server) status(ctx context.Context) (*state, error) {
	st, err := s.state.try(ctx, s.Now(), s.readStatus)
	if err != nil {
		return nil, err
	}
	out := *st
	return &out, nil
}

// readStatus asks all at once: each of these questions waits in the line of the flow database, and everybody waits for the last of them.
func (s *Server) readStatus(ctx context.Context) (*state, error) {
	now, st := s.Now(), &state{Status: apitypes.Status{Faults: []string{}}}
	var all []apitypes.Collector
	var health map[uint32]*apitypes.RouterHealth
	var stopped, failed string
	var uncounted []string
	var waiting []apitypes.Sender
	err := query.Together(ctx,
		func(ctx context.Context) (err error) { st.Newest, err = s.Questions.Newest(ctx); return err },
		func(ctx context.Context) (err error) {
			if all, err = s.collectors(ctx, own); err == nil && len(all) > 0 {
				st.held, err = s.held(ctx, all[0].Newest)
			}
			return err
		},
		func(ctx context.Context) (err error) { health, err = s.routerHealth(ctx, own, nil); return err },
		func(ctx context.Context) (err error) { stopped, err = jobs.Stopped(ctx, s.DB); return err },
		func(ctx context.Context) (err error) { failed, err = jobs.Failed(ctx, s.DB); return err },
		func(ctx context.Context) (err error) { uncounted, err = servercount.Failed(ctx, s.DB); return err },
		func(ctx context.Context) (err error) {
			st.AlertRulesOn, st.AlertsCheckedSeconds, err = alerts.LastLook(ctx, s.DB)
			return err
		},
		func(ctx context.Context) (err error) { st.CoverageHour, err = s.coverageHour(ctx); return err },
		func(ctx context.Context) (err error) { waiting, err = s.senders(ctx, own, false); return err })
	if err != nil {
		return nil, err
	}
	st.SendersWaiting = int64(len(waiting))
	fault := func(format string, args ...any) { st.Faults = append(st.Faults, fmt.Sprintf(format, args...)) }
	if st.Newest.IsZero() {
		fault("No flow has arrived yet.")
	} else {
		st.AgeSeconds = new(max(0, int64(now.Sub(st.Newest).Seconds())))
	}
	st.Faults = append(st.Faults, s.FullDisks()...) // the collector's own warning comes by the database, which then takes nothing
	if len(all) == 0 {
		fault("The collector has not measured anything yet. On the server: systemctl status flod.")
	}
	st.add(all)
	s.lookAtRouters(health, st)
	for _, text := range append([]string{stopped, failed}, uncounted...) {
		if text != "" {
			st.Faults = append(st.Faults, text)
		}
	}
	if st.RecordsPerSecond > 0 && st.CoverageHour != nil && *st.CoverageHour == 0 { // flo works, and is of no use yet
		fault("Flows come, and none of the past hour counts in a total. Most often no interface has a role yet: Admin, Interfaces.")
	}
	if len(st.Faults) > maxFaults {
		st.Faults = st.Faults[:maxFaults]
	}
	return st, nil
}

// add sums up what the collectors measured. Servers, Host pairs and tunnels are counted up to the moment of the collector that is counted the least.
func (st *state) add(all []apitypes.Collector) {
	least := func(i int, all **time.Time, one *time.Time) {
		if i == 0 || one == nil || *all != nil && one.Before(**all) {
			*all = one
		}
	}
	for i, c := range all {
		least(i, &st.ServersCounted, c.ServersCounted)
		least(i, &st.PairsCounted, c.PairsCounted)
		least(i, &st.TunnelsCounted, c.TunnelsCounted)
		st.RecordsPerSecond += c.RecordsPerSecond
		st.SpoolRecords += c.SpoolRecords
		if c.SpoolLimit > 0 {
			st.SpoolShare = max(st.SpoolShare, float64(c.SpoolBytes)/float64(c.SpoolLimit))
		}
		if c.DiskDaysLeft != nil && (st.DiskDaysLeft == nil || *c.DiskDaysLeft < *st.DiskDaysLeft) {
			st.DiskDaysLeft = c.DiskDaysLeft
		}
		st.Faults = append(st.Faults, c.Warnings...)
	}
}

// lookAtRouters counts the routers that report, and names the others.
func (s *Server) lookAtRouters(health map[uint32]*apitypes.RouterHealth, st *state) {
	now := s.Settings.Current()
	for _, r := range now.Routers {
		if r.Retired {
			continue
		}
		st.RoutersExpected++
		switch h := health[r.ID]; {
		case h != nil && h.State == "reporting":
			st.RoutersReporting++
		case h == nil && now.Fresh(s.Now()): // it is new
		default:
			st.silent = append(st.silent, r.Name)
		}
	}
	if len(st.silent) > 0 {
		st.Faults = append(st.Faults, silentWords(st.silent))
	}
}

const maxFaults = 20

func silentWords(names []string) string {
	said := format.Some(names, 3)
	switch {
	case len(names) == 1:
		return said + " is silent."
	case len(names) <= 3:
		return said + " are silent."
	}
	return said + " routers are silent."
}

// coverageHour is the coverage of the total of the enterprise in the past hour. Coverage leaves out the newest minutes. So while only
// they hold flows that count, as in a new network, it is not known yet, and not 0: 0 would say that nothing counts.
func (s *Server) coverageHour(ctx context.Context) (*float64, error) {
	a, err := s.Questions.Query(ctx, own, model.Query{View: apitypes.QueryViewCounted, Kind: apitypes.QueryKindTotal, Time: model.TimeRange{Last: "1h"}})
	if err != nil {
		return nil, err
	}
	share, some := a.Info.Coverage.Share, func(v *float64) bool { return v != nil && *v > 0 }
	if !some(share) && (some(a.Total.In) || some(a.Total.Out)) {
		return nil, nil
	}
	return share, nil
}

// metrics writes the figures in the text form of Prometheus. What is not known is left out, and never 0.
func (s *Server) metrics(c *call) (any, error) {
	f := healthcheck.Figures{Version: flo.Version(), Commit: commit(), DaysWanted: s.Config().Int("retention.flow_days")}
	if st, err := s.status(c.ctx()); err != nil {
		s.Log.Warn("the figures for Prometheus lack those of the flow database", "error", err)
	} else {
		f.Status = &st.Status
		if f.Collector, err = s.lastMinute(c.ctx()); err != nil {
			s.Log.Warn("the figures for Prometheus lack those of the collector", "error", err)
		}
	}
	if open, err := alerts.CountOpen(c.ctx(), s.DB); err == nil {
		f.Alerts = &open[0]
		if c.who != nil && !c.reader() {
			f.Alerts = &open[1]
		}
	}
	c.w.Header().Set("Content-Type", healthcheck.ContentType)
	c.w.WriteHeader(http.StatusOK)
	_ = healthcheck.Metrics(c.w, f) // the reader went away
	return sent{}, nil
}

// lastMinute is what the collector of this server measured last, and nil when that is long ago.
func (s *Server) lastMinute(ctx context.Context) (*model.CollectorMinute, error) {
	a := &query.Args{}
	rows, err := query.Rows[model.CollectorMinute](ctx, s.Questions, own, `SELECT toInt64(toUnixTimestamp(time)) AS Time, packets AS Packets, records AS Records, peak_10s AS Peak10s, kernel_drops AS KernelDrops, unknown AS Unknown, broken AS Broken,
		not_stored AS NotStored, oldest_ms AS OldestMs, write_ms AS WriteMs, searchable_ms AS SearchableMs, cpu_percent AS CPUPercent, memory_used AS MemoryUsed, memory_all AS MemoryAll, disk_used AS DiskUsed, disk_all AS DiskAll,
		limit_by AS LimitBy, limit_bytes AS LimitBytes, limit_used AS LimitUsed, record_bytes AS RecordBytes, summary_bytes AS SummaryBytes, record_days AS RecordDays
		FROM collector_1m FINAL WHERE collector = `+a.Number(int64(s.Config().Int("node.collector")))+` AND time >= `+a.Moment(s.Now().Add(-silentAfter-time.Minute))+` AND time <= `+a.Moment(s.Now())+` ORDER BY collector_1m.time DESC LIMIT 1`, a)
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	return &rows[0], nil
}
