package imports

import (
	"strings"
	"testing"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/audit"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// lies gives the code of the site whose firewall a site lies behind.
func (b *bench) lies(code string) string {
	b.t.Helper()
	return b.text("SELECT coalesce((SELECT string_agg(g.code, ' ' ORDER BY w.place) FROM site_gateway w JOIN site g ON g.id = w.gateway_id WHERE w.site_id = s.id), '') FROM site s WHERE s.code = $1 AND s.deleted_at IS NULL", code)
}

// A file names the firewall of a site before the line of the site that has it. A later file moves it, leaves it, and takes it away.
func TestSitesBehindAFirewallFromAFile(t *testing.T) {
	b := newBench(t)
	const head = "code,name,kind,behind\n"
	b.load("sites", head+"DMZ-EAST,DMZ,data-center,dc1\nVPN-EAST,VPN,field,DC1\nDC1,Center 1,gateway,\nDC2,Center 2,gateway,\n")
	if b.lies("DMZ-EAST") != "DC1" || b.lies("VPN-EAST") != "DC1" || b.lies("DC1") != "" {
		t.Errorf("DMZ-EAST lies behind %q, VPN-EAST behind %q and DC1 behind %q", b.lies("DMZ-EAST"), b.lies("VPN-EAST"), b.lies("DC1"))
	}
	if i := b.planOf(b.admin, "sites", head+"DMZ-EAST,DMZ,data-center,DC1\nVPN-EAST,VPN,field,\n", false); i.Plan.Same != 2 {
		t.Errorf("the same again, and a field that says nothing: %+v", i.Plan.Rows)
	}
	b.load("sites", head+"DC1,Center 1,gateway,DC2\nDMZ-EAST,DMZ,data-center,none\nVPN-EAST,VPN,field,DC2\n") // DC1 can move only after the two went
	if b.lies("DMZ-EAST") != "" || b.lies("VPN-EAST") != "DC2" || b.lies("DC1") != "DC2" {
		t.Errorf("moved: DMZ-EAST lies behind %q, VPN-EAST behind %q and DC1 behind %q", b.lies("DMZ-EAST"), b.lies("VPN-EAST"), b.lies("DC1"))
	}
	for text, want := range map[string]string{"DMZ-EAST,DMZ,data-center,DC9\n": `"DC9" is not the code of a site`, "DMZ-EAST,DMZ,data-center,VPN-EAST\n": "lies behind the firewall of DC2 itself"} {
		i := b.planOf(b.admin, "sites", head+text, false)
		if len(i.Plan.Mistakes) != 1 || i.Plan.Mistakes[0].Line != 2 || i.Plan.Mistakes[0].Field != "behind" || !strings.Contains(i.Plan.Mistakes[0].Message, want) {
			t.Errorf("%s gives %+v", text, i.Plan.Mistakes)
		}
	}
	// A whole file without them: a gateway goes after those behind it.
	i := b.planOf(b.admin, "sites", "code,name\nDMZ-EAST,DMZ\n", true)
	if i.Plan.Removed != 3 || len(i.Plan.Mistakes) != 0 {
		t.Errorf("%d go, with the mistakes %+v", i.Plan.Removed, i.Plan.Mistakes)
	}
}

// hirdir does not know the firewall of a site, so its next run leaves it.
func TestASourceLeavesTheFirewallOfASite(t *testing.T) {
	b := newBench(t)
	b.load("sites", "code,name\nDC1,Center 1\n")
	source := b.count("INSERT INTO source (kind, name) VALUES ('hirdir', 'x') RETURNING id")
	bring := func(x model.ImportedSite) {
		t.Helper()
		x.Code, x.HirdirID = "DMZ-EAST", "key-1"
		_, _, err := b.run(b.ctx, audit.System, origin{source: int64(source), kind: "hirdir", name: "x"}, choice{}, &data{Import: model.Import{Sites: []model.ImportedSite{x}}}, false, nil)
		must(t, err)
	}
	bring(model.ImportedSite{Name: "DMZ"})
	dc1, id := int64(b.count("SELECT id FROM site WHERE code = 'DC1'")), int64(b.count("SELECT id FROM site WHERE code = 'DMZ-EAST'"))
	_, _, err := b.store.Sites.Update(b.ctx, b.admin, id, 1, apitypes.SiteInput{Code: "DMZ-EAST", Name: "DMZ", Kind: "field", BehindIds: []int64{dc1}, Enabled: true}, false)
	must(t, err)
	bring(model.ImportedSite{Name: "A new name"})
	if b.lies("DMZ-EAST") != "DC1" {
		t.Errorf("after a new name it lies behind %q", b.lies("DMZ-EAST"))
	}
	bring(model.ImportedSite{Ended: true})
	if b.lies("DMZ-EAST") != "DC1" {
		t.Errorf("after its end it lies behind %q", b.lies("DMZ-EAST"))
	}
}

// A file names the sites whose traffic enters at an interface, in the order of the file, and in any case of the letters. An empty field leaves them, and the word
// none takes them away.
func TestTheSitesOfAnInterfaceFromAFile(t *testing.T) {
	b := newBench(t)
	b.load("sites", "code,name\nDC1,Center 1\nDC2,Center 2\nPOOL1,A pool\n")
	b.load("routers", "name,address,site\ndc2-hub-r01,192.0.2.1,DC2\n")
	const head = "router,name,index,role,addresses,only_sites\n"
	is := func(when, want string) {
		t.Helper()
		if got := b.text("SELECT coalesce((SELECT string_agg(s.code, ' ' ORDER BY u.n) FROM unnest(i.only_sites) WITH ORDINALITY u (id, n) JOIN site s ON s.id = u.id), '') FROM interface i WHERE i.name = 'Te0/0/1'"); got != want {
			t.Errorf("%s: only %q, want %q", when, got, want)
		}
	}
	b.load("interfaces", head+"dc2-hub-r01,Te0/0/1,2,hosts,192.0.2.129,dc2  DC1\n")
	is("a new interface", "DC2 DC1")
	if i := b.planOf(b.admin, "interfaces", head+"dc2-hub-r01,Te0/0/1,2,hosts,192.0.2.129,DC2 dc1\n", false); i.Plan.Same != 1 || len(i.Plan.Mistakes) != 0 {
		t.Errorf("the same again: %+v", i.Plan)
	}
	b.load("interfaces", head+"dc2-hub-r01,Te0/0/1,2,,,\n")
	is("a field that says nothing", "DC2 DC1")
	i := b.planOf(b.admin, "interfaces", head+"dc2-hub-r01,Te0/0/1,,,,DC1\n", false)
	if len(i.Plan.Rows) != 1 || i.Plan.Rows[0].Before["only_sites"] != "DC2 DC1" || i.Plan.Rows[0].After["only_sites"] != "DC1" || !strings.Contains(strings.Join(i.Plan.Effect.Warnings, " "), "start a rebuild of the role: dc2-hub-r01 Te0/0/1") {
		t.Errorf("the plan: %+v, %q", i.Plan.Rows, i.Plan.Effect.Warnings)
	}
	b.load("interfaces", head+"dc2-hub-r01,Te0/0/1,,,,DC1\n")
	is("one of them", "DC1")
	b.load("interfaces", head+"dc2-hub-r01,Te0/0/1,,,,None\n")
	is("none", "")
	for text, want := range map[string]string{"dc2-hub-r01,Te0/0/1,,,,DC1 DC9\n": `"DC9" is not the code of a site`, "dc2-hub-r01,Te0/0/1,,wan,,DC1\n": "goes with the role Users and servers (hosts), or cloud", "dc2-hub-r01,Te0/0/1,,,,DC1 dc1\n": "names the same site twice"} {
		i := b.planOf(b.admin, "interfaces", head+text, false)
		if len(i.Plan.Mistakes) != 1 || i.Plan.Mistakes[0].Line != 2 || !strings.Contains(i.Plan.Mistakes[0].Message, want) {
			t.Errorf("%s gives %+v", text, i.Plan.Mistakes)
		}
	}
}
