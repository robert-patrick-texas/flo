package imports

import (
	"fmt"
	"strings"
	"testing"

	"github.com/robert-patrick-texas/flo/internal/audit"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// A file comes back byte for byte, also what a spreadsheet would run and what an import refuses. The oldest of more than 20 is gone.
func TestTheFileOfAPastImport(t *testing.T) {
	b := newBench(t)
	const first = "\ufefflabel,range\r\n\"=1+1\",192.0.2.0/27\r\n"
	var ids []int64
	for n := range 21 {
		content := first
		if n > 0 {
			content = fmt.Sprintf("label,range\nnumber %d,not a range\n", n)
		}
		ids = append(ids, b.planOf(b.admin, "labels", content, false).Id)
		if n == 0 {
			name, got, err := b.File(b.ctx, b.admin, ids[0])
			must(t, err)
			if name != "labels.csv" || string(got) != content {
				t.Errorf("%s came back as %q", name, got)
			}
		}
	}
	if _, got, err := b.File(b.ctx, b.admin, ids[1]); err != nil || !strings.Contains(string(got), "number 1,") {
		t.Errorf("the 20th: %q, %v", got, err)
	}
	if _, got, err := b.File(b.ctx, b.admin, ids[0]); codeOf(err) != "file_gone" || !strings.Contains(err.Error(), "newest 20") || got != nil {
		t.Errorf("the 21st: %q, %v", got, err)
	}
	list, err := b.List(b.ctx, b.admin, "", "", 100)
	must(t, err)
	for _, x := range list.Items {
		one, err := b.Get(b.ctx, b.admin, x.Id)
		must(t, err)
		if want := x.Id != ids[0]; x.HasFile != want || one.HasFile != want {
			t.Errorf("import %d has a file: %t in the list, and %t alone", x.Id, x.HasFile, one.HasFile)
		}
	}
	if _, _, err := b.File(b.ctx, b.operator, ids[20]); codeOf(err) != "refused" {
		t.Errorf("an operator gets the file: %v", err)
	}
	if _, _, err := b.File(b.ctx, b.admin, 999999); codeOf(err) != "not_found" {
		t.Errorf("an import that is not there: %v", err)
	}
	saved, err := audit.List(b.ctx, b.db, audit.Filter{Action: audit.Exported, Kind: "csv"})
	must(t, err)
	if saved.Total != 2 || saved.Items[0].Name != "labels.csv" || saved.Items[0].By != b.admin.Name || fmt.Sprint(saved.Items[1].After["import"]) != fmt.Sprint(ids[0]) {
		t.Errorf("the audit has %+v", saved.Items)
	}
}

// What a source said is kept while the run waits for a yes, in a form of flo's own: no import takes it, so it is no file.
func TestARunOfASourceHasNoFile(t *testing.T) {
	b := newBench(t)
	id := int64(b.count("INSERT INTO import (kind, source_id, name, content, state) SELECT 'source', id, 'hirdir', '{}', 'planned' FROM source WHERE kind = 'csv' RETURNING id"))
	if x, err := b.Get(b.ctx, b.admin, id); err != nil || x.HasFile {
		t.Errorf("%+v, %v", x, err)
	}
	if _, _, err := b.File(b.ctx, b.admin, id); codeOf(err) != "file_gone" || !strings.Contains(err.Error(), "run of a source") {
		t.Errorf("its file: %v", err)
	}
}

// The check of a file is the work of who brought it, also when that is root or a token, which have no account. Else the page Jobs calls it routine.
func TestTheCheckIsOfWhoBroughtTheFile(t *testing.T) {
	b := newBench(t)
	for want, who := range map[string]audit.Actor{
		"Example admin": b.admin,
		"root":          {Viewer: model.Viewer{Key: "root", Name: "root", Role: model.Admin}},
		"token nightly": {Viewer: model.Viewer{Key: "token:1", Name: "nightly", Role: model.Admin}},
	} {
		i, err := b.Create(b.ctx, who, inputOf("sites", sitesFile))
		must(t, err)
		must(t, b.Begin(b.ctx))
		if got := b.text("SELECT coalesce(actor, '') FROM job WHERE kind = $1 AND unique_key = $2::bigint::text", checkJob, i.Id); got != want {
			t.Errorf("the check is by %q, want %q", got, want)
		}
	}
}
