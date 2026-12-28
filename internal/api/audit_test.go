package api

import (
	"encoding/csv"
	"mime"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/audit"
	"github.com/robert-patrick-texas/flo/internal/auth"
)

// TestTheFileOfAnImport: the bytes go out as they are, with the name that the file had. A spreadsheet is not asked, an import is.
func TestTheFileOfAnImport(t *testing.T) {
	b := newBench(t)
	r := b.send(b.admin, "GET", "/imports/1/file", nil)
	_, params, err := mime.ParseMediaType(r.header.Get("Content-Disposition"))
	if err != nil || params["filename"] != `Étiquettes "new".csv` || r.status != 200 || string(r.body) != "label,range\n=1+1,192.0.2.0/27\n" {
		t.Errorf("%d %v %q, %v", r.status, params, r.body, err)
	}
}

// sheetOf reads a CSV of the API.
func sheetOf(t *testing.T, body []byte) [][]string {
	t.Helper()
	in := csv.NewReader(strings.NewReader(string(body)))
	in.FieldsPerRecord = -1 // the last line can be a remark
	rows, err := in.ReadAll()
	must(t, err)
	return rows
}

// TestTheAuditAsAFile: the file has what the page shows with the same filters, and says when it has not all of it.
func TestTheAuditAsAFile(t *testing.T) {
	b := newBench(t)
	who := b.actor(b.operator)
	who.Reason = "+1 for me"
	for _, name := range []string{"=HYPERLINK(1)", "second", "third"} {
		must(t, audit.Write(t.Context(), b.db, audit.Entry{Who: who, Action: audit.Changed, Kind: "site", ObjectID: "101", Name: name, Before: map[string]any{"name": "a"}, After: map[string]any{"name": name}}))
	}
	_, err := b.db.Exec(t.Context(), "INSERT INTO search_log (actor, text) VALUES ('Example operator', '192.0.2.25')")
	must(t, err)
	q := url.Values{"kind": {"site"}, "by": {text(b.operator.id)}, "action": {"changed"}}
	r := b.send(b.admin, "GET", "/audit/file?"+q.Encode(), nil)
	rows := sheetOf(t, r.body)
	if r.status != 200 || !strings.HasPrefix(r.header.Get("Content-Type"), "text/csv") || !strings.Contains(r.header.Get("Content-Disposition"), "flo-audit-") || len(rows) != 4 {
		t.Fatalf("%d %v\n%s", r.status, r.header, r.body)
	}
	if want := []string{"Example operator", "192.0.2.25", "changed", "site", "101", "'=HYPERLINK(1)", "'+1 for me", `{"name":"a"}`, `{"name":"=HYPERLINK(1)"}`}; !slices.Equal(rows[3][1:], want) || !strings.HasSuffix(rows[3][0], "Z") || rows[1][6] != "third" {
		t.Errorf("the lines are\n%s\nand the oldest has to be %q", r.body, want)
	}
	if rows := sheetOf(t, b.send(b.admin, "GET", "/audit/file?action=searched", nil).body); len(rows) != 2 || rows[1][6] != "192.0.2.25" {
		t.Errorf("the searches are %q", rows)
	}
	for _, who := range []person{b.reader, b.operator} {
		b.wants(who, "GET", "/audit/file", nil, 403, "refused")
	}
	saved := made[listOf[apitypes.AuditEntry]](b, b.admin, "GET", "/audit?action=exported", nil)
	if saved.Total != 2 || saved.Items[0].Name != "audit" || saved.Items[0].After["filter"] != "action=searched" || saved.Items[0].After["rows"] != 1.0 {
		t.Errorf("the audit has %+v", saved.Items)
	}
}

// TestALongAuditIsCut: more entries than one page of the store has come in order, and each limit ends the file with a remark.
func TestALongAuditIsCut(t *testing.T) {
	b := newBench(t)
	_, err := b.db.Exec(t.Context(), "INSERT INTO audit (actor, action, kind, name) SELECT 'Example', 'changed', 'site', 'n' || n FROM generate_series(1, 2500) n")
	must(t, err)
	file := func(rows, size int) [][]string {
		w := httptest.NewRecorder()
		_, err := b.s.auditFile(&call{s: b.s, w: w, r: httptest.NewRequestWithContext(t.Context(), "GET", "/api/v1/audit/file?kind=site", nil), who: &auth.Identity{Viewer: b.actor(b.admin).Viewer}}, rows, size)
		must(t, err)
		return sheetOf(t, w.Body.Bytes())
	}
	if rows := file(mostAuditRows, mostAuditFile); len(rows) != 2501 || rows[1][6] != "n2500" || rows[1001][6] != "n1500" || rows[2500][6] != "n1" {
		t.Errorf("%d lines, from %q to %q", len(rows), rows[1], rows[len(rows)-1])
	}
	if rows := file(1200, mostAuditFile); len(rows) != 1202 || rows[1200][6] != "n1301" || !strings.HasPrefix(rows[1201][0], "These are the newest 1,200 of 2,500 entries that match.") {
		t.Errorf("%d lines, and the last is %q", len(rows), rows[len(rows)-1])
	}
	if rows := file(mostAuditRows, 10_000); len(rows) > 400 || !strings.Contains(rows[len(rows)-1][0], " of 2,500 entries that match.") {
		t.Errorf("%d lines, and the last is %q", len(rows), rows[len(rows)-1])
	}
}

// TestClearTheAuditOverTheAPI: only an admin may, a dry run changes nothing, and a token stands in the entry with its name.
func TestClearTheAuditOverTheAPI(t *testing.T) {
	b := newBench(t)
	_, err := b.db.Exec(t.Context(), "INSERT INTO audit (at, actor, action, kind, name) VALUES ('2025-01-02T03:04:05Z', 'Example', 'changed', 'site', 'old')")
	must(t, err)
	program := person{secret: made[apitypes.NewToken](b, b.admin, "POST", "/tokens", apitypes.TokenInput{Kind: "service", Name: "Script", Role: "admin", Days: 1}).Secret}
	in := map[string]any{"before": "2026-01-01T00:00:00Z", "reason": "Yearly cleanup"}
	for _, who := range []person{b.reader, b.operator} {
		b.wants(who, "POST", "/audit/clear?dry_run=true", in, 403, "refused")
	}
	for _, path := range []string{"/audit/clear?dry_run=true", "/audit/clear"} {
		if x := made[apitypes.AuditCleared](b, program, "POST", path, in); x.Entries != 1 || x.Searches != 0 || !x.FirstAt.Equal(x.LastAt) || x.FirstAt.Year() != 2025 {
			t.Errorf("%s: %+v", path, x)
		}
	}
	list := made[listOf[apitypes.AuditEntry]](b, b.admin, "GET", "/audit?action=cleared", nil)
	if list.Total != 1 || list.Items[0].By != "token Script" || list.Items[0].Reason != "Yearly cleanup" {
		t.Errorf("%+v", list)
	}
	b.wants(b.admin, "POST", "/audit/clear", map[string]any{"before": "2999-01-01T00:00:00Z", "reason": "x"}, 400, "invalid")
	b.wants(b.admin, "POST", "/audit/clear", map[string]any{"before": "2026-01-01T00:00:00Z"}, 400, "invalid")
}
