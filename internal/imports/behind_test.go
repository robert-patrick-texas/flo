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
	return b.text("SELECT coalesce((SELECT g.code FROM site g WHERE g.id = s.behind_id), '') FROM site s WHERE s.code = $1 AND s.deleted_at IS NULL", code)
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
	_, _, err := b.store.Sites.Update(b.ctx, b.admin, id, 1, apitypes.SiteInput{Code: "DMZ-EAST", Name: "DMZ", Kind: "field", BehindId: &dc1, Enabled: true}, false)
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
