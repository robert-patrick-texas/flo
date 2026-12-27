package api

import (
	"context"
	"encoding/csv"
	"fmt"
	"maps"
	"mime"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/audit"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/safetext"
)

// sheets are the files of contract/csv.md: their columns, and the query that gives them as text. An import takes each one as it
// is. NULL is an empty field: not said.
var sheets = map[string]struct{ columns, from string }{
	"sites": {"code, name, region, kind, latitude, longitude", `SELECT s.code, s.name, r.name, s.kind, s.latitude::text, s.longitude::text FROM site s LEFT JOIN region r ON r.id = s.region_id AND r.deleted_at IS NULL WHERE s.deleted_at IS NULL AND s.disabled_at IS NULL ORDER BY s.code`},
	"routers": {"name, address, site, location, position, interfaces_from", `SELECT r.name, host(r.address), s.code, l.name, nullif(r.position, ''), r.interfaces_from FROM router r JOIN site s ON s.id = r.site_id LEFT JOIN location l ON l.id = r.location_id
		WHERE r.deleted_at IS NULL AND r.state = 'accepted' ORDER BY r.name`},
	"interfaces": {"router, name, index, description, speed, role, class, addresses", `SELECT r.name, i.name, (SELECT p.index::text FROM interface_index p WHERE p.interface_id = i.id AND upper_inf(p.valid) ORDER BY lower(p.valid) DESC LIMIT 1), nullif(i.description, ''), i.speed::text,
		nullif(i.role, 'not-set'), nullif(i.class, ''), nullif((SELECT string_agg(host(a), ';') FROM unnest(i.addresses) a), '') FROM interface i JOIN router r ON r.id = i.router_id WHERE i.deleted_at IS NULL AND r.deleted_at IS NULL AND r.state = 'accepted' ORDER BY r.name, i.name`},
	"circuits": {"name, router, interface, rate_in, rate_out, carrier, backup, internet", `SELECT c.name, r.name, i.name, c.rate_in::text, c.rate_out::text, nullif(c.carrier, ''), CASE WHEN c.backup THEN 'yes' ELSE 'no' END, CASE WHEN c.internet THEN 'yes' ELSE 'no' END
		FROM circuit c LEFT JOIN interface i ON i.id = c.interface_id LEFT JOIN router r ON r.id = i.router_id WHERE c.deleted_at IS NULL AND c.disabled_at IS NULL ORDER BY c.name`},
	"organizations": {"code, name, parent", `SELECT o.code, o.name, p.code FROM organization o LEFT JOIN organization p ON p.id = o.parent_id WHERE o.deleted_at IS NULL AND o.disabled_at IS NULL ORDER BY o.code`},
	"labels":        {"label, range", `SELECT l.name, r.prefix::text FROM label l JOIN label_range r ON r.label_id = l.id WHERE l.deleted_at IS NULL AND l.disabled_at IS NULL ORDER BY l.name, r.prefix`},
	"published-servers": {"application, protocol, public_address, public_port, server_address, server_port, site", `SELECT p.name, CASE p.protocol WHEN 6 THEN 'tcp' WHEN 17 THEN 'udp' ELSE p.protocol::text END, host(p.public_address), p.public_port::text, host(p.server_address), p.server_port::text, s.code
		FROM published_server p LEFT JOIN site s ON s.id = p.site_id WHERE p.deleted_at IS NULL AND p.disabled_at IS NULL AND upper_inf(p.valid) ORDER BY p.name, p.public_address, p.public_port`},
}

const rangeColumns = "prefix, site, scope, class, organization, function, tags, overrule, expires, reason"

// getCSV gives the current data in the form that an import takes. Text that a spreadsheet would run gets an apostrophe.
func (s *Server) getCSV(c *call) (any, error) {
	kind := c.r.PathValue("kind")
	sheet, ok := sheets[kind]
	if !ok && kind != "ranges" {
		return nil, apitypes.NotFound("CSV file")
	}
	if kind != "organizations" && kind != "labels" && !c.who.Role.Allows(model.Admin) {
		return nil, apitypes.Problem{Code: "refused", Status: http.StatusForbidden, Role: model.Admin, Title: "Your role reads the files of organizations and labels only.", Next: "Ask an admin for this one."}
	}
	var rows [][]string
	var err error
	if kind == "ranges" {
		sheet.columns = rangeColumns
		rows, err = s.rangeSheet(c.ctx(), c.actor())
	} else {
		rows, err = s.sheet(c.ctx(), sheet.from)
	}
	if err != nil {
		return nil, err
	}
	if err := audit.Write(c.ctx(), s.DB, audit.Entry{Who: c.actor(), Action: audit.Exported, Kind: "csv", Name: kind}); err != nil {
		return nil, err
	}
	h := c.w.Header()
	h.Set("Content-Type", "text/csv; charset=utf-8")
	h.Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": "flo-" + kind + ".csv"}))
	_ = http.NewResponseController(c.w).SetWriteDeadline(time.Now().Add(writeTime)) // a test has no connection
	c.w.WriteHeader(http.StatusOK)
	w := csv.NewWriter(c.w)
	_ = w.Write(strings.Split(sheet.columns, ", ")) // w keeps the first error
	for _, row := range rows {
		for i := range row {
			if _, err := strconv.ParseFloat(row[i], 64); err != nil { // a longitude can begin with a minus
				row[i] = safetext.Cell(row[i])
			}
		}
		_ = w.Write(row)
	}
	w.Flush()
	if err := w.Error(); err != nil {
		s.Log.Debug("a CSV did not arrive", "error", err)
	}
	return sent{}, nil
}

func (s *Server) sheet(ctx context.Context, sql string) ([][]string, error) {
	rows, err := s.DB.Query(ctx, sql)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) ([]string, error) {
		cells := make([]*string, len(row.FieldDescriptions()))
		into := make([]any, len(cells))
		for i := range cells {
			into[i] = &cells[i]
		}
		if err := row.Scan(into...); err != nil {
			return nil, err
		}
		out := make([]string, len(cells))
		for i, x := range cells {
			if x != nil {
				out[i] = *x
			}
		}
		return out, nil
	})
}

// rangeSheet has the entries that people and CSV files made, and the watched and threat ranges: an import takes those from the
// same file. Reading them goes to the audit.
func (s *Server) rangeSheet(ctx context.Context, who audit.Actor) ([][]string, error) {
	rows, err := s.DB.Query(ctx, `SELECT e.prefix::text, coalesce(e.site, ''), coalesce(e.scope, ''), coalesce(e.class, ''), coalesce(e.organization, ''), coalesce(e.function, ''), coalesce(e.tags, '{}'), coalesce(e.overrule, ''), coalesce(e.expires::text, ''), coalesce(e.reason, '')
		FROM range_entry e JOIN source o ON o.id = e.source_id AND o.kind = 'csv' AND o.deleted_at IS NULL ORDER BY e.prefix`)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) ([]string, error) {
		cells, tags := make([]string, 10), map[string]string{}
		err := row.Scan(&cells[0], &cells[1], &cells[2], &cells[3], &cells[4], &cells[5], &tags, &cells[7], &cells[8], &cells[9])
		words := []string{}
		for _, k := range slices.Sorted(maps.Keys(tags)) {
			words = append(words, k+"="+tags[k])
		}
		cells[6] = strings.Join(words, ";")
		return cells, err
	})
	if err != nil {
		return nil, err
	}
	at := map[string]int{}
	for i, row := range out {
		at[row[0]] = i
	}
	watched, err := s.sheet(ctx, "SELECT prefix::text, string_agg(class, ';' ORDER BY class), min(expires)::text, string_agg(DISTINCT reason, '; ') FROM watch_range WHERE deleted_at IS NULL AND disabled_at IS NULL GROUP BY prefix ORDER BY prefix")
	if err != nil {
		return nil, err
	}
	for _, w := range watched {
		if i, there := at[w[0]]; there {
			if out[i][3] == "none" { // a class that is cleared, and the watch list goes on
				out[i][3] = ""
			}
			out[i][3] = strings.Trim(out[i][3]+";"+w[1], ";")
			continue
		}
		out = append(out, []string{w[0], "", "", w[1], "", "", "", "", w[2], w[3]})
	}
	if len(watched) > 0 {
		err = audit.Write(ctx, s.DB, audit.Entry{Who: who, Action: audit.Viewed, Kind: "watch", Name: fmt.Sprintf("the file of ranges, with %s of them", strconv.Itoa(len(watched)))})
	}
	return out, err
}
