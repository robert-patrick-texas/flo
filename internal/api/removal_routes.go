package api

import (
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/audit"
	"github.com/robert-patrick-texas/flo/internal/chstore"
	"github.com/robert-patrick-texas/flo/internal/jobs"
	"github.com/robert-patrick-texas/flo/internal/query"
)

func init() { add((*Server).removalRoutes) }

func (s *Server) removalRoutes() handlers { return handlers{"removeFlows": s.removeFlows} }

// removeFlows says what goes, and leaves the work to flo-worker: flo-api can only read the flow database.
func (s *Server) removeFlows(c *call) (any, error) {
	in, err := read[apitypes.FlowRemoval](c)
	if err != nil {
		return nil, err
	}
	in.Reason = strings.TrimSpace(in.Reason)
	var wrong []apitypes.FieldProblem
	if in.Before.After(s.Now()) {
		wrong = append(wrong, apitypes.FieldProblem{Field: "before", Message: "is in the future"})
	}
	if in.Reason == "" && !c.dry() {
		wrong = append(wrong, apitypes.FieldProblem{Field: "reason", Message: "is missing: the audit keeps it"})
	}
	if err := apitypes.Mistakes(wrong); err != nil {
		return nil, err
	}
	out, err := s.olderFlows(c, in.Before.UTC().Truncate(day), in.Summaries)
	if err != nil || c.dry() {
		return out, err
	}
	who := c.actor()
	who.Reason = in.Reason
	return out, pgx.BeginFunc(c.ctx(), s.DB, func(tx pgx.Tx) error {
		// One key for all of them: the second one finds the first, and the page Jobs forgets a failure when a later one is good.
		rows, err := tx.Query(c.ctx(), "INSERT INTO job (kind, input, unique_key, created_by, actor) VALUES ($1, $2, 'flows', $3, $4) ON CONFLICT DO NOTHING RETURNING id",
			jobs.RemoveFlows, jobs.Removal{Before: out.Before, Summaries: in.Summaries}, who.ID(), who.Shown())
		if err != nil {
			return err
		}
		ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
		if err != nil {
			return err
		}
		if len(ids) == 0 {
			return apitypes.Problem{Code: "busy", Status: http.StatusConflict, Title: "Another removal of flow records is not done yet.", Next: "Wait for its end. The page Admin, Jobs shows it."}
		}
		out.JobId = &ids[0]
		return audit.Write(c.ctx(), tx, audit.Entry{Who: who, Action: audit.Deleted, Kind: "flows", Name: "Flow records before " + out.Before.Format(time.DateOnly),
			After: map[string]any{"before": out.Before, "summaries": in.Summaries, "days": out.Days, "records": out.Records, "job": ids[0]}})
	})
}

// olderFlows counts what ends by a midnight in UTC. The database knows each of these numbers from its parts, without reading a row, because
// the conditions name whole partitions.
func (s *Server) olderFlows(c *call, before time.Time, summaries bool) (*apitypes.FlowsRemoved, error) {
	out, a := &apitypes.FlowsRemoved{Before: before}, &query.Args{}
	y, m, d := before.Date()
	month := time.Date(y, m, 1, 0, 0, 0, 0, time.UTC)
	firstMonth := a.Number(int64(y*100 + int(m)))
	firstDay := a.Number(int64((y*100+int(m))*100 + d))
	days, err := query.Rows[struct{ Records, Oldest, Newest int64 }](c.ctx(), s.Questions, c.who.Viewer, "SELECT count() AS Records, toUnixTimestamp(min(time)) AS Oldest, toUnixTimestamp(max(time)) AS Newest FROM flow WHERE toYYYYMMDD(time) < "+firstDay+" GROUP BY toYYYYMMDD(time) ORDER BY Oldest", a)
	if err != nil {
		return nil, err
	}
	for _, x := range days {
		out.Days, out.Records = out.Days+1, out.Records+x.Records
	}
	if len(days) > 0 {
		out.Oldest, out.Newest = new(unix(days[0].Oldest)), new(unix(days[len(days)-1].Newest))
	}
	if !summaries {
		return out, nil
	}
	var each []string
	summaryTables := chstore.Summaries(chstore.KeepFrom(s.Config()))
	for i, table := range summaryTables {
		older := "toYYYYMMDD(time) < " + firstDay
		if table.ByMonth {
			older = "toYYYYMM(time) < " + firstMonth
		}
		each = append(each, fmt.Sprintf("SELECT %d AS Place, count() AS N FROM %s WHERE %s", i, table.Table, older))
	}
	older, err := query.Rows[struct{ Place, N int64 }](c.ctx(), s.Questions, c.who.Viewer, "SELECT Place, N FROM ("+strings.Join(each, " UNION ALL ")+") WHERE N > 0 ORDER BY Place", a)
	if err != nil {
		return nil, err
	}
	for _, x := range older {
		gone := apitypes.SummaryGone{Table: summaryTables[x.Place].Name, Before: before}
		if summaryTables[x.Place].ByMonth {
			gone.Before = month
		}
		out.Summaries = append(out.Summaries, gone)
	}
	return out, nil
}
