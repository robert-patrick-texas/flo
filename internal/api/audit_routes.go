package api

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"mime"
	"net/http"
	"strconv"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/audit"
	"github.com/robert-patrick-texas/flo/internal/format"
	"github.com/robert-patrick-texas/flo/internal/safetext"
)

func init() { add((*Server).auditRoutes) }

// Limits of the file of the audit. An entry about a dashboard can hold all of it, so the number of entries alone is no limit. The
// contract names both.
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
	if err := audit.Write(c.ctx(), s.DB, audit.Entry{Who: c.actor(), Action: audit.Exported, Kind: "csv", Name: "audit", After: map[string]any{"rows": n, "filter": c.r.URL.RawQuery}}); err != nil {
		return nil, err
	}
	return s.file(c, "text/csv; charset=utf-8", "flo-audit-"+s.Now().UTC().Format("2006-01-02-1504")+".csv", out.Bytes())
}

// asText gives the fields of a change in one cell. Without any the cell is empty.
func asText(fields map[string]any) string {
	if len(fields) == 0 {
		return ""
	}
	raw, _ := json.Marshal(fields) // it came from JSON
	return string(raw)
}

// file sends a file that is in memory.
func (s *Server) file(c *call, kind, name string, content []byte) (any, error) {
	h := c.w.Header()
	h.Set("Content-Type", kind)
	h.Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
	h.Set("Content-Length", strconv.Itoa(len(content)))
	_ = http.NewResponseController(c.w).SetWriteDeadline(time.Now().Add(writeTime)) // a test has no connection
	if _, err := c.w.Write(content); err != nil {
		s.Log.Debug("a file did not arrive", "path", c.r.Pattern, "error", err)
	}
	return sent{}, nil
}
