package imports

import (
	"strings"
	"testing"
)

// A file says of an interface where it is measured. One that does not name the column, or leaves the field empty, changes nothing.
func TestTheMeasuringOfAnInterfaceFromAFile(t *testing.T) {
	b := newBench(t)
	b.network()
	measured := func() string {
		return b.text("SELECT measured FROM interface WHERE name = $1 AND deleted_at IS NULL", "Te0/0/1")
	}
	const port = "s01-wan-r01,Te0/0/1,"
	for _, x := range []struct{ file, want string }{
		{"router,name,measured\n" + port + "leaving\n", "leaving"},
		{"router,name,role\n" + port + "wan\n", "leaving"},
		{"router,name,role,measured\n" + port + "hosts,\n", "leaving"},
		{"router,name,measured\n" + port + "arriving\n", "arriving"},
	} {
		if b.load("interfaces", x.file); measured() != x.want {
			t.Errorf("%q: it is measured %s, want %s", x.file, measured(), x.want)
		}
	}
	i := b.planOf(b.admin, "interfaces", "router,name,measured\n"+port+"leaving\n", false)
	if len(i.Plan.Rows) != 1 || i.Plan.Rows[0].Before["measured"] != "arriving" || i.Plan.Rows[0].After["measured"] != "leaving" || !strings.Contains(strings.Join(i.Plan.Effect.Warnings, " "), "from now on") {
		t.Errorf("the plan is %+v, %q", i.Plan.Rows, i.Plan.Effect.Warnings)
	}
	if i := b.planOf(b.admin, "interfaces", "router,name,measured\n"+port+"arriving\n", false); i.Plan.Same != 1 {
		t.Errorf("the same again: %+v", i.Plan.Rows)
	}
	must(t, second(b.db.Exec(b.ctx, "INSERT INTO interface (router_id, name) SELECT r.id, 'Vi' || n FROM router r, generate_series(1, 5000) n WHERE r.name = 's01-wan-r01'")))
	if i := b.planOf(b.admin, "interfaces", "router,name\ns01-wan-r01,Te9/9/9\n", false); len(i.Plan.Mistakes) != 1 || !strings.Contains(i.Plan.Mistakes[0].Message, "flo keeps 5000") {
		t.Errorf("one interface too many: %+v", i.Plan.Mistakes)
	}
	if i := b.planOf(b.admin, "interfaces", "router,name,measured\n"+port+"both\n", false); len(i.Plan.Mistakes) != 1 || i.Plan.Mistakes[0].Field != "measured" || i.Plan.Mistakes[0].Line != 2 {
		t.Errorf("a word that is none: %+v", i.Plan.Mistakes)
	}
}
