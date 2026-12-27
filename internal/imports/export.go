package imports

import (
	"context"
	"encoding/csv"
	"fmt"
	"io"
	"slices"

	"github.com/jackc/pgx/v5"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/audit"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/safetext"
	"github.com/robert-patrick-texas/flo/internal/settings"
)

// exports has a query for each CSV file, with the columns of model.CSVColumns as text and NULL for what nobody said. A range file has
// what people and CSV files said, and the watched and threat ranges: an import of the same file changes nothing.
var exports = map[string]string{
	"sites": `SELECT s.code, s.name, r.name, s.kind, s.latitude::text, s.longitude::text FROM site s LEFT JOIN region r ON r.id = s.region_id WHERE s.deleted_at IS NULL ORDER BY s.code`,
	"routers": `SELECT r.name, host(r.address), s.code, l.name, r.position, r.interfaces_from FROM router r JOIN site s ON s.id = r.site_id LEFT JOIN location l ON l.id = r.location_id
		WHERE r.deleted_at IS NULL AND r.state = 'accepted' ORDER BY r.name`,
	"interfaces": `SELECT r.name, i.name, (SELECT p.index::text FROM interface_index p WHERE p.interface_id = i.id AND upper_inf(p.valid) LIMIT 1), i.description, i.speed::text, nullif(i.role, 'not-set'), i.class,
		(SELECT string_agg(host(a), ';' ORDER BY a) FROM unnest(i.addresses) a) FROM interface i JOIN router r ON r.id = i.router_id WHERE i.deleted_at IS NULL AND r.deleted_at IS NULL AND r.state = 'accepted' ORDER BY r.name, i.name`,
	"circuits": `SELECT c.name, r.name, i.name, c.rate_in::text, c.rate_out::text, c.carrier, CASE WHEN c.backup THEN 'yes' ELSE 'no' END, CASE WHEN c.internet THEN 'yes' ELSE 'no' END
		FROM circuit c LEFT JOIN interface i ON i.id = c.interface_id LEFT JOIN router r ON r.id = i.router_id WHERE c.deleted_at IS NULL ORDER BY c.name`,
	"ranges": `WITH own AS (SELECT * FROM range_entry WHERE source_id = (SELECT id FROM source WHERE kind = 'csv' ORDER BY id LIMIT 1)),
		listed AS (SELECT prefix, string_agg(class, ';' ORDER BY class) AS class, min(expires) AS expires, min(reason) AS reason FROM watch_range WHERE deleted_at IS NULL AND disabled_at IS NULL GROUP BY prefix)
		SELECT coalesce(o.prefix, w.prefix)::text, o.site, o.scope, nullif(concat_ws(';', o.class, w.class), ''), o.organization, o.function,
		(SELECT string_agg(t.key || '=' || t.value, ';' ORDER BY t.key) FROM jsonb_each_text(o.tags) t), o.overrule, coalesce(o.expires, w.expires)::text, coalesce(w.reason, o.reason)
		FROM own o FULL JOIN listed w ON w.prefix = o.prefix ORDER BY coalesce(o.prefix, w.prefix)`,
	"organizations": `SELECT o.code, o.name, p.code FROM organization o LEFT JOIN organization p ON p.id = o.parent_id WHERE o.deleted_at IS NULL ORDER BY o.code`,
	"labels":        `SELECT l.name, r.prefix::text FROM label l JOIN label_range r ON r.label_id = l.id WHERE l.deleted_at IS NULL ORDER BY l.name, r.prefix`,
	"published-servers": `SELECT p.name, CASE p.protocol WHEN 6 THEN 'tcp' WHEN 17 THEN 'udp' ELSE p.protocol::text END, host(p.public_address), p.public_port::text, host(p.server_address), p.server_port::text, s.code
		FROM published_server p LEFT JOIN site s ON s.id = p.site_id WHERE p.deleted_at IS NULL AND p.valid @> now() ORDER BY p.name, p.public_address, p.public_port`,
}

// free are the columns with text that a person or a router wrote: a spreadsheet would run one that begins like a formula.
var free = []string{"name", "code", "region", "location", "description", "carrier", "organization", "function", "tags", "reason", "label", "application", "router", "interface", "parent", "site"}

// WriteCSV writes the data of now in the form that an import takes. Organizations and labels are for everybody, and the rest for
// admins.
func (i *Imports) WriteCSV(ctx context.Context, who audit.Actor, kind string, w io.Writer) error {
	if err := settings.Check(who.Viewer, "getCsv"); err != nil {
		return err
	}
	sql, there := exports[kind]
	if !there {
		return apitypes.NotFound("kind of CSV file")
	}
	if kind != "organizations" && kind != "labels" && !who.Role.Allows(model.Admin) {
		return apitypes.Problem{Code: "refused", Status: 403, Role: model.Admin, Title: "Your role does not see this file.", Next: "Ask an admin."}
	}
	rows, err := i.o.DB.Query(ctx, sql)
	if err != nil {
		return err
	}
	columns := model.CSVColumns[kind]
	out := csv.NewWriter(w)
	if err := out.Write(columns); err != nil {
		return err
	}
	cells, to := make([]*string, len(columns)), make([]any, len(columns))
	for n := range cells {
		to[n] = &cells[n]
	}
	line := make([]string, len(columns))
	_, err = pgx.ForEachRow(rows, to, func() error {
		for n, cell := range cells {
			if line[n] = or(cell); slices.Contains(free, columns[n]) {
				line[n] = safetext.Cell(line[n])
			}
		}
		return out.Write(line)
	})
	if err != nil {
		return fmt.Errorf("the file breaks off: %w", err)
	}
	out.Flush()
	return out.Error()
}
