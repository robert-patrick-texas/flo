package api

import (
	"bytes"
	"context"
	"encoding/csv"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/audit"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/safetext"
)

// sheets are the files of contract/csv.md: their columns, and the query that gives them as text. An import takes each one as it
// is. NULL is an empty field: not said.
var sheets = map[string]struct{ columns, from string }{
	"sites": {"code, name, region, kind, latitude, longitude, behind", `SELECT s.code, s.name, r.name, s.kind, s.latitude::text, s.longitude::text, (SELECT string_agg(b.code, ' ' ORDER BY g.place) FROM site_gateway g JOIN site b ON b.id = g.gateway_id WHERE g.site_id = s.id) FROM site s LEFT JOIN region r ON r.id = s.region_id AND r.deleted_at IS NULL WHERE s.deleted_at IS NULL AND s.disabled_at IS NULL ORDER BY s.code`},
	"routers": {"name, address, site, location, position, interfaces_from", `SELECT r.name, host(r.address), s.code, l.name, nullif(r.position, ''), r.interfaces_from FROM router r JOIN site s ON s.id = r.site_id LEFT JOIN location l ON l.id = r.location_id
		WHERE r.deleted_at IS NULL AND r.state = 'accepted' ORDER BY r.name`},
	"interfaces": {"router, name, index, description, speed, role, class, addresses, measured, only_sites", `SELECT r.name, i.name, (SELECT p.index::text FROM interface_index p WHERE p.interface_id = i.id AND upper_inf(p.valid) ORDER BY lower(p.valid) DESC LIMIT 1), nullif(i.description, ''), i.speed::text,
		nullif(i.role, 'not-set'), nullif(i.class, ''), nullif((SELECT string_agg(host(a), ';') FROM unnest(i.addresses) a), ''), nullif(i.measured, 'arriving'),
		(SELECT string_agg(s.code, ' ' ORDER BY u.n) FROM unnest(i.only_sites) WITH ORDINALITY u (id, n) JOIN site s ON s.id = u.id) FROM interface i JOIN router r ON r.id = i.router_id WHERE i.deleted_at IS NULL AND r.deleted_at IS NULL AND r.state = 'accepted' ORDER BY r.name, i.name`},
	"circuits": {"name, router, interface, rate_in, rate_out, carrier, backup, internet", `SELECT c.name, r.name, i.name, c.rate_in::text, c.rate_out::text, nullif(c.carrier, ''), CASE WHEN c.backup THEN 'yes' ELSE 'no' END, CASE WHEN c.internet THEN 'yes' ELSE 'no' END
		FROM circuit c LEFT JOIN interface i ON i.id = c.interface_id LEFT JOIN router r ON r.id = i.router_id WHERE c.deleted_at IS NULL AND c.disabled_at IS NULL ORDER BY c.name`},
	"organizations": {"code, name, parent", `SELECT o.code, o.name, p.code FROM organization o LEFT JOIN organization p ON p.id = o.parent_id WHERE o.deleted_at IS NULL AND o.disabled_at IS NULL ORDER BY o.code`},
	"labels":        {"label, range", `SELECT l.name, r.prefix::text FROM label l JOIN label_range r ON r.label_id = l.id WHERE l.deleted_at IS NULL AND l.disabled_at IS NULL ORDER BY l.name, r.prefix`},
	"published-servers": {"application, protocol, public_address, public_port, server_address, server_port, site", `SELECT p.name, CASE p.protocol WHEN 6 THEN 'tcp' WHEN 17 THEN 'udp' ELSE p.protocol::text END, host(p.public_address), p.public_port::text, host(p.server_address), p.server_port::text, s.code
		FROM published_server p LEFT JOIN site s ON s.id = p.site_id WHERE p.deleted_at IS NULL AND p.disabled_at IS NULL AND (upper_inf(p.valid) OR upper(p.valid) > now()) ORDER BY p.name, p.public_address, p.public_port`},
	"servers": {"server, address, protocol, ports, public, public_address, public_port", `SELECT s.name, CASE WHEN masklen(p.range) = CASE family(p.range) WHEN 4 THEN 32 ELSE 128 END THEN host(p.range) ELSE p.range::text END,
		CASE p.protocol WHEN 0 THEN NULL WHEN 6 THEN 'tcp' WHEN 17 THEN 'udp' ELSE p.protocol::text END,
		(SELECT string_agg(lower(r) || CASE WHEN upper(r) - 1 > lower(r) THEN '-' || upper(r) - 1 ELSE '' END, ' ' ORDER BY r) FROM unnest(p.ports) r), p.public, host(p.public_address), nullif(p.public_port, 0)::text
		FROM server s JOIN server_part p ON p.server_id = s.id WHERE p.shown AND (upper_inf(p.valid) OR upper(p.valid) > now()) ORDER BY s.name, p.range, p.protocol, p.ports, p.public_address, p.public_port`},
	"connections": {"name, kind, outside, other_end, ends_at, use, site, ranges, hides, ports", `SELECT c.name, c.kind, (SELECT string_agg(host(a), ' ' ORDER BY n) FROM unnest(t.outside) WITH ORDINALITY u (a, n)),
		nullif(concat_ws(' ', (SELECT string_agg(a::text, ' ' ORDER BY n) FROM unnest(t.other_end) WITH ORDINALITY u (a, n)), 'provider:' || p.slug), ''), e.code, nullif(t.use, 'any'), s.code,
		(SELECT string_agg(a::text, ' ' ORDER BY n) FROM unnest(c.ranges) WITH ORDINALITY u (a, n)), CASE WHEN c.hides THEN 'yes' ELSE 'no' END, nullif(array_to_string(t.ports, ' '), '')
		FROM tunnel t JOIN connection c ON c.id = t.connection_id LEFT JOIN site s ON s.id = c.site_id LEFT JOIN site e ON e.id = t.ends_at_id LEFT JOIN provider p ON p.id = t.provider_id ORDER BY c.name, t.place`},
	"hosts": {"address, name", "SELECT host(address), name FROM given_name ORDER BY address"}, // with a looked-up one, an import would make it a given one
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
	var out bytes.Buffer
	w := csv.NewWriter(&out)
	_ = w.Write(strings.Split(sheet.columns, ", ")) // out takes everything
	for _, row := range rows {
		if strings.HasPrefix(row[0], "#") {
			row[0] = "'" + row[0] // an import takes the line for a comment
		}
		for i := range row {
			if _, err := strconv.ParseFloat(row[i], 64); err != nil { // a longitude can begin with a minus
				row[i] = safetext.Cell(row[i])
			}
		}
		_ = w.Write(row)
	}
	w.Flush()
	return s.file(c, "text/csv; charset=utf-8", "flo-"+kind+".csv", out.Bytes())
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
		err = s.sawWatched(ctx, who, "the file of ranges", len(watched))
	}
	return out, err
}
