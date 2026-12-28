package api

import (
	"bytes"
	"encoding/csv"
	"encoding/json/v2"
	"fmt"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/audit"
	"github.com/robert-patrick-texas/flo/internal/format"
	"github.com/robert-patrick-texas/flo/internal/safetext"
)

func init() { add((*Server).auditRoutes) }

// Limits of the file of the audit. An entry can have several KB, so the number of entries alone is no limit. The contract names both.
const (
	mostAuditRows = 50_000
	mostAuditFile = 32 << 20
)

func (s *Server) auditRoutes() handlers {
	return handlers{
		"listAudit": func(c *call) (any, error) {
			f := auditFilter(c)
			f.Cursor, f.Limit = c.text("cursor"), int(c.number("limit"))
			return s.Settings.Audit(c.ctx(), c.actor(), f)
		},
		"getAuditFile": func(c *call) (any, error) { return s.auditFile(c, mostAuditRows, mostAuditFile) },
		"clearAudit": func(c *call) (any, error) {
			in, err := read[apitypes.AuditClearing](c)
			if err != nil {
				return nil, err
			}
			return s.Settings.ClearAudit(c.ctx(), c.actor(), in, c.dry())
		},
	}
}

func auditFilter(c *call) audit.Filter {
	return audit.Filter{Find: c.text("find"), Kind: c.text("kind"), Action: c.text("action"), By: c.text("by"), From: c.moment("from"), To: c.moment("to")}
}

// auditFile makes the whole file before it sends any of it: a fault half way is an error then, and no file that looks whole.
func (s *Server) auditFile(c *call, rows, size int) (any, error) {
	var out bytes.Buffer
	w := csv.NewWriter(&out)
	_ = w.Write([]string{"time", "by", "address", "action", "kind", "id", "name", "reason", "before", "after"}) // out takes everything
	n, cut := 0, false
	total, err := s.Settings.AuditFile(c.ctx(), c.actor(), auditFilter(c), func(e apitypes.AuditEntry) bool {
		if cut = n == rows || out.Len() >= size; cut {
			return false
		}
		n++
		line := []string{e.At.UTC().Format(time.RFC3339), e.By, e.Address, e.Action, e.Kind, e.ObjectId, e.Name, e.Reason, asText(e.Before), asText(e.After)}
		for i := range line {
			line[i] = safetext.Cell(line[i])
		}
		_ = w.Write(line)
		w.Flush() // out.Len must know it
		return true
	})
	if err != nil {
		return nil, err
	}
	if cut {
		_ = w.Write([]string{fmt.Sprintf("These are the newest %s of %s entries that match. A file has %s at most, and about %d MB. For the others, choose an earlier end.", format.Count(float64(n)), format.Count(float64(max(total, int64(n)+1))), format.Count(float64(rows)), size>>20)})
	}
	w.Flush()
	after := chosen(c)
	after["rows"] = n
	if err := audit.Write(c.ctx(), s.DB, audit.Entry{Who: c.actor(), Action: audit.Exported, Kind: "csv", Name: "audit", After: after}); err != nil {
		return nil, err
	}
	return s.file(c, "text/csv; charset=utf-8", "flo-audit-"+s.Now().UTC().Format("2006-01-02-1504")+".csv", out.Bytes())
}

// chosen gives the filters that the person set, by their names, for the entry about the file.
func chosen(c *call) map[string]any {
	out := map[string]any{}
	for _, name := range []string{"find", "kind", "action", "by", "from", "to"} {
		if v := c.text(name); v != "" {
			out[name] = v
		}
	}
	return out
}

// asText gives the fields of a change in one cell, with each sign as it is: who looks for R&D finds it. Without any the cell is empty.
func asText(fields map[string]any) string {
	if len(fields) == 0 {
		return ""
	}
	raw, _ := json.Marshal(fields, json.Deterministic(true)) // it came from JSON
	return string(raw)
}
