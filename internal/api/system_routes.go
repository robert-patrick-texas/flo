package api

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/robert-patrick-texas/flo"
	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/healthcheck"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/query"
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
			alerts, err := s.openAlerts(c.ctx())
			if err != nil {
				return nil, err
			}
			st.AlertsOpen = alerts[1]
			if c.reader() {
				st.AlertsOpen = alerts[0]
			}
			return st, nil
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
	for _, p := range prefixes(s.Config().List("api.metrics_from")) {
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

// health says that both databases answer, and that the collector measured in the last minutes.
func (s *Server) health(ctx context.Context) (bool, error) {
	ctx, stop := context.WithTimeout(ctx, pingTime)
	defer stop()
	if err := s.DB.Ping(ctx); err != nil {
		return false, nil
	}
	c, err := s.collectors(ctx, own)
	return err == nil && len(c) > 0 && s.Now().Sub(c[0].Newest) < silentAfter+time.Minute, nil
}

// openAlerts counts the open alerts: those that everybody sees, and all of them.
func (s *Server) openAlerts(ctx context.Context) (n [2]int64, err error) {
	err = s.DB.QueryRow(ctx, "SELECT count(*) FILTER (WHERE NOT (a.restricted OR r.restricted)), count(*) FROM alert a JOIN alert_rule r ON r.id = a.rule_id WHERE a.closed_at IS NULL").Scan(&n[0], &n[1])
	return n, err
}

// status gives a copy of what the header shows, without the alerts.
func (s *Server) status(ctx context.Context) (*apitypes.Status, error) {
	st, err := s.state.try(ctx, s.Now(), s.readStatus)
	if err != nil {
		return nil, err
	}
	out := *st
	return &out, nil
}

func (s *Server) readStatus(ctx context.Context) (*apitypes.Status, error) {
	newest, err := s.Questions.Newest(ctx)
	if err != nil {
		return nil, err
	}
	now, st := s.Now(), &apitypes.Status{Newest: newest, Faults: []string{}}
	fault := func(format string, args ...any) { st.Faults = append(st.Faults, fmt.Sprintf(format, args...)) }
	if newest.IsZero() {
		fault("No flow has arrived yet.")
	} else {
		st.AgeSeconds = max(0, int64(now.Sub(newest).Seconds()))
	}
	all, err := s.collectors(ctx, own)
	if err != nil {
		return nil, err
	}
	if len(all) == 0 {
		fault("The collector has not measured anything yet. On the server: systemctl status flod.")
	}
	for _, c := range all {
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
	health, err := s.routerHealth(ctx, own, nil)
	if err != nil {
		return nil, err
	}
	var silent []string
	for _, r := range s.Settings.Current().Routers {
		if r.Retired {
			continue
		}
		st.RoutersExpected++
		if h := health[r.ID]; h != nil && h.State == "reporting" {
			st.RoutersReporting++
		} else {
			silent = append(silent, r.Name)
		}
	}
	if len(silent) > 0 {
		fault("%s", silentWords(silent))
	}
	if st.CoverageHour, err = s.coverageHour(ctx); err != nil {
		return nil, err
	}
	waiting, err := s.senders(ctx, own, false)
	st.SendersWaiting = int64(len(waiting))
	if len(st.Faults) > maxFaults {
		st.Faults = st.Faults[:maxFaults]
	}
	return st, err
}

const maxFaults = 20

func silentWords(names []string) string {
	switch {
	case len(names) == 1:
		return names[0] + " is silent."
	case len(names) <= 3:
		return strings.Join(names, ", ") + " are silent."
	}
	return fmt.Sprintf("%s and %d more routers are silent.", strings.Join(names[:3], ", "), len(names)-3)
}

// coverageHour is the coverage of the total of the enterprise in the past hour.
func (s *Server) coverageHour(ctx context.Context) (*float64, error) {
	a, err := s.Questions.Query(ctx, own, model.Query{View: apitypes.QueryViewCounted, Kind: apitypes.QueryKindTotal, Time: model.TimeRange{Last: "1h"}})
	if err != nil {
		return nil, err
	}
	return a.Info.Coverage.Share, nil
}

// metrics writes the figures in the text form of Prometheus. What is not known is left out, and never 0.
func (s *Server) metrics(c *call) (any, error) {
	f := healthcheck.Figures{Version: flo.Version(), Commit: commit()}
	var err error
	if f.Status, err = s.status(c.ctx()); err != nil {
		s.Log.Warn("the figures for Prometheus lack those of the flow database", "error", err)
	} else if f.Collector, err = s.lastMinute(c.ctx()); err != nil {
		s.Log.Warn("the figures for Prometheus lack those of the collector", "error", err)
	}
	if alerts, err := s.openAlerts(c.ctx()); err == nil {
		f.Alerts = &alerts[0]
		if c.who != nil && !c.reader() {
			f.Alerts = &alerts[1]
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
	rows, err := rowsOf[model.CollectorMinute](ctx, s, own, `SELECT toInt64(toUnixTimestamp(time)) AS Time, packets AS Packets, records AS Records, peak_10s AS Peak10s, kernel_drops AS KernelDrops, unknown AS Unknown, broken AS Broken,
		not_stored AS NotStored, oldest_ms AS OldestMs, write_ms AS WriteMs, searchable_ms AS SearchableMs, cpu_percent AS CPUPercent, memory_used AS MemoryUsed, memory_all AS MemoryAll, disk_used AS DiskUsed, disk_all AS DiskAll
		FROM collector_1m FINAL WHERE collector = `+a.Number(int64(s.Config().Int("node.collector")))+` AND time >= `+a.Moment(s.Now().Add(-silentAfter-time.Minute))+` ORDER BY collector_1m.time DESC LIMIT 1`, a)
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	return &rows[0], nil
}
