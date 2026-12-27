package settings

import (
	"os"
	"strings"
	"testing"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// The search reads names in any case, so two that differ only in it cannot both be there.
func TestNamesInAnotherCase(t *testing.T) {
	b := newBench(t)
	site := b.site("S01")
	other := b.site("S02")
	b.router("s01-wan-r01", "192.0.2.1", site)
	_, _, err := b.Routers.Create(b.ctx, b.admin, apitypes.RouterInput{Name: "S01-WAN-R01", Address: "192.0.2.2", SiteId: site, InterfacesFrom: "router", Enabled: true}, false)
	b.wants(err, "taken")
	circuit := func(name string) apitypes.CircuitInput {
		return apitypes.CircuitInput{Name: name, RateIn: 1, RateOut: 1, Enabled: true}
	}
	_, _, err = b.Circuits.Create(b.ctx, b.admin, circuit("S01 main"), false)
	must(t, err)
	_, _, err = b.Circuits.Create(b.ctx, b.admin, circuit("s01 MAIN"), false)
	b.wants(err, "taken")
	_, _, err = b.Regions.Create(b.ctx, b.admin, apitypes.RegionInput{Name: "École", Enabled: true}, false)
	must(t, err)
	for _, name := range []string{"ÉCOLE", "école "} {
		_, _, err = b.Regions.Create(b.ctx, b.admin, apitypes.RegionInput{Name: name, Enabled: true}, false)
		b.wants(err, "taken")
	}
	zed, _, err := b.Locations.Create(b.ctx, b.admin, apitypes.LocationInput{Name: "Zed", SiteId: site, Enabled: true}, false)
	must(t, err)
	_, _, err = b.Locations.Create(b.ctx, b.admin, apitypes.LocationInput{Name: "ZED", SiteId: site, Enabled: true}, false)
	b.wants(err, "taken")
	_, _, err = b.Locations.Create(b.ctx, b.admin, apitypes.LocationInput{Name: "ZED", SiteId: other, Enabled: true}, false)
	must(t, err)
	_, _, err = b.Locations.Update(b.ctx, b.admin, zed.Id, zed.Revision, apitypes.LocationInput{Name: "ZED", SiteId: site, Enabled: true}, false)
	must(t, err)
}

func TestAnInterfaceHasOneCircuit(t *testing.T) {
	b := newBench(t)
	r := b.router("s01-wan-r01", "192.0.2.1", b.site("S01"))
	b.observe(r.Id, "csv", model.ImportedInterface{Name: "Te0", Index: 1})
	var id int64
	must(t, b.db.QueryRow(b.ctx, "SELECT id FROM interface").Scan(&id))
	in := apitypes.CircuitInput{Name: "S01 main", InterfaceId: &id, RateIn: 1, RateOut: 1, Enabled: true}
	first, _, err := b.Circuits.Create(b.ctx, b.admin, in, false)
	must(t, err)
	second := in
	second.Name = "Second"
	_, _, err = b.Circuits.Create(b.ctx, b.admin, second, false)
	if b.wants(err, "taken"); err == nil || !strings.Contains(err.Error(), "S01 main") {
		t.Errorf("got %v", err)
	}
	in.Carrier = "Example Carrier"
	first, _, err = b.Circuits.Update(b.ctx, b.admin, first.Id, first.Revision, in, false)
	must(t, err)
	in.Enabled = false
	_, _, err = b.Circuits.Update(b.ctx, b.admin, first.Id, first.Revision, in, false)
	must(t, err)
	_, _, err = b.Circuits.Create(b.ctx, b.admin, second, false)
	must(t, err)
	now, err := b.Circuits.Get(b.ctx, b.admin, first.Id)
	must(t, err)
	in.Enabled = true
	_, _, err = b.Circuits.Update(b.ctx, b.admin, first.Id, now.Revision, in, false)
	b.wants(err, "taken")
}

func TestANameIsOneLine(t *testing.T) {
	b := newBench(t)
	for _, name := range []string{"a\nb", "a\tb"} {
		_, _, err := b.Sites.Create(b.ctx, b.admin, apitypes.SiteInput{Code: "S09", Name: name, Kind: "field", Enabled: true}, true)
		b.wants(err, "invalid")
		_, _, err = b.Accounts.Create(b.ctx, b.admin, apitypes.AccountInput{SignIn: "example-9", Name: name, Role: "operator", Enabled: true}, true)
		b.wants(err, "invalid")
	}
}

// What a person typed stands in the answer, and not its last piece.
func TestTheWordsOfADryRunOfARange(t *testing.T) {
	b := newBench(t)
	dry := func(in apitypes.RangeEntryInput) *Preview {
		_, p, err := b.Entries.Create(b.ctx, b.admin, in, true)
		must(t, err)
		return p
	}
	if p := dry(apitypes.RangeEntryInput{Prefix: "0.0.0.0-127.255.255.254"}); !strings.HasPrefix(p.Summary, "31 ranges will be created, from 0.0.0.0/2 to 127.255.255.254/32.") {
		t.Error(p.Summary)
	}
	if p := dry(apitypes.RangeEntryInput{Prefix: "198.18.9.0/24", Expires: "2020-01-01"}); len(p.Warnings) != 1 || !strings.Contains(p.Warnings[0], "no effect") {
		t.Errorf("a range that has expired: %q", p.Warnings)
	}
	if p := dry(apitypes.RangeEntryInput{Prefix: "198.18.9.0/24", Expires: "2099-01-01"}); len(p.Warnings) != 0 {
		t.Errorf("%q", p.Warnings)
	}
}

func TestAFirstAndALastAddressOfIPv6(t *testing.T) {
	b := newBench(t)
	const from, to = "2001:db8:aaaa:bbbb:cccc:dddd:eeee:100", "2001:db8:aaaa:bbbb:cccc:dddd:eeee:1ff"
	b.label("Printers", from+"-"+to)
	_, _, err := b.Watched.Create(b.ctx, b.admin, apitypes.WatchRangeInput{Prefix: from + "-" + to, Class: "watched", Owner: "Security desk", Reason: "Ticket 1234", Enabled: true}, false)
	must(t, err)
}

// Whoever changes something has no journal, and must learn why it was not saved.
func TestWhyTheSettingsWereNotPublished(t *testing.T) {
	b := newBench(t)
	b.site("S01")
	must(t, os.Chmod(b.o.Directory, 0o500))
	defer func() { must(t, os.Chmod(b.o.Directory, 0o700)) }()
	_, _, err := b.Sites.Create(b.ctx, b.admin, apitypes.SiteInput{Code: "S02", Name: "Example", Kind: "field", Enabled: true}, false)
	if b.wants(err, "not_published"); err == nil || !strings.Contains(err.Error(), "nothing was changed: permission denied.") {
		t.Errorf("got %v", err)
	}
}
