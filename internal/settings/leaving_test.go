package settings

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

func (b *bench) port(name string) apitypes.Interface {
	b.t.Helper()
	page, err := b.Interfaces.List(b.ctx, b.admin, Filter{Find: name})
	must(b.t, err)
	if len(page.Items) != 1 {
		b.t.Fatalf("%d interfaces are called %s", len(page.Items), name)
	}
	return page.Items[0]
}

// leaves says of each published interface whether it is measured where its traffic leaves.
func (b *bench) leaves(name string) bool {
	for _, i := range b.published().Interfaces {
		if i.Name == name {
			return i.Leaving()
		}
	}
	b.t.Fatalf("no interface %s is published", name)
	return false
}

// An interface is measured as traffic arrives until an admin says otherwise. Other changes leave that, the published file has it only where it
// is not the usual way, and a warning says what the router must do.
func TestAnInterfaceMeasuredWhereTrafficLeaves(t *testing.T) {
	b := newBench(t)
	r := b.router("s01-wan-r01", "192.0.2.1", b.site("S01"))
	b.observe(r.Id, "router", model.ImportedInterface{Name: "Te0/0/1", Index: 2}, model.ImportedInterface{Name: "Te0/0/0", Index: 1})
	b.setRole("Te0/0/1", "firewall")
	b.setRole("Te0/0/0", "hosts")
	line, lan := b.port("Te0/0/1"), b.port("Te0/0/0")
	raw, err := json.Marshal(b.published())
	must(t, err)
	if line.Measured != "arriving" || strings.Contains(string(raw), "measured") {
		t.Errorf("at first it is measured %q: %s", line.Measured, raw)
	}
	before := b.published().Version
	in := apitypes.RoleChange{Role: "firewall", Measured: "leaving", Interfaces: []int64{line.Id}, RebuildFrom: time.Now().Add(-time.Hour)}
	p, err := b.SetRoles(b.ctx, b.admin, in, false)
	must(t, err)
	if len(p.Warnings) != 1 || !strings.Contains(p.Warnings[0], "on every LAN it needs a monitor with output") {
		t.Errorf("the warnings are %q", p.Warnings)
	}
	if !b.leaves("Te0/0/1") || b.leaves("Te0/0/0") || b.port("Te0/0/1").Measured != "leaving" {
		t.Error("only the line is measured where traffic leaves")
	}
	if n := b.count("SELECT count(*) FROM job WHERE kind = 'rebuild' AND input->>'reason' = 'New role: firewall, measured as traffic is leaving' AND input->'interfaces' @> to_jsonb($1::bigint)", line.Id); n != 1 {
		t.Errorf("%d jobs count the stored flows again", n)
	}
	if p, err = b.SetRoles(b.ctx, b.admin, apitypes.RoleChange{Measured: "leaving", Interfaces: []int64{line.Id, lan.Id}, RebuildFrom: time.Now().Add(-time.Hour)}, false); err != nil || b.roleOf("Te0/0/1") != model.RoleFirewall || b.roleOf("Te0/0/0") != model.RoleHosts || !b.leaves("Te0/0/0") {
		t.Errorf("without a role: %+v, %v", p, err)
	}
	if n := b.count("SELECT count(*) FROM job WHERE kind = 'rebuild' AND input->>'reason' = 'Measured as traffic is leaving'"); n != 1 {
		t.Errorf("%d jobs count the stored flows again", n)
	}
	_, err = b.SetRoles(b.ctx, b.admin, apitypes.RoleChange{Measured: "arriving", Interfaces: []int64{lan.Id}}, false)
	must(t, err)
	_, err = b.SetRoles(b.ctx, b.admin, apitypes.RoleChange{Interfaces: []int64{line.Id}, RebuildFrom: time.Now().Add(-time.Hour)}, false)
	b.wants(err, "invalid")
	b.setRole("Te0/0/1", "tunnel") // says nothing of it
	b.observe(r.Id, "snmp", model.ImportedInterface{Name: "Te0/0/1", Index: 9, Description: "Another text"})
	if !b.leaves("Te0/0/1") {
		t.Error("another role, or what a router says, took it away")
	}
	if p, err = b.SetRoles(b.ctx, b.admin, apitypes.RoleChange{Role: "hosts", Measured: "leaving", Interfaces: []int64{lan.Id}}, true); err != nil || len(p.Warnings) != 2 {
		t.Errorf("for a LAN: %q, %v", p.Warnings, err)
	}
	now := b.port("Te0/0/1")
	_, _, err = b.Interfaces.Update(b.ctx, b.admin, line.Id, now.Revision, apitypes.InterfaceInput{Measured: "both"}, false)
	b.wants(err, "invalid")
	after := b.published().Version

	if p, err = b.Restore(b.ctx, b.admin, before, false); err != nil || !strings.Contains(strings.Join(p.Warnings, "\n"), "1 interface is measured in its older way again: s01-wan-r01 Te0/0/1.") || b.leaves("Te0/0/1") {
		t.Errorf("back to the version before: %q, %v", p.Warnings, err)
	}
	if _, err = b.Restore(b.ctx, b.admin, after, false); err != nil || !b.leaves("Te0/0/1") {
		t.Errorf("and to the one after it: %v", err)
	}
	_, _, err = b.Interfaces.Update(b.ctx, b.admin, line.Id, b.port("Te0/0/1").Revision, apitypes.InterfaceInput{Measured: "arriving"}, false)
	if must(t, err); b.leaves("Te0/0/1") {
		t.Error("it cannot be taken away")
	}
}

// A version that a release before this one kept says nothing of it: then each interface is measured as traffic arrives.
func TestAnOlderVersionSaysNothingOfTheMeasuring(t *testing.T) {
	b := newBench(t)
	r := b.router("s01-wan-r01", "192.0.2.1", b.site("S01"))
	b.observe(r.Id, "router", model.ImportedInterface{Name: "Te0/0/1", Index: 2, Role: model.RoleWAN})
	old := b.published().Version
	var packed []byte
	must(t, b.db.QueryRow(b.ctx, "SELECT source FROM settings_version WHERE version = $1", old).Scan(&packed))
	raw, err := unpack(packed)
	must(t, err)
	older := bytes.ReplaceAll(raw, []byte(`"measured":"arriving",`), nil)
	if len(older) == len(raw) {
		t.Fatalf("the version has %s", raw)
	}
	packed, err = pack(older)
	must(t, err)
	_, err = b.db.Exec(b.ctx, "UPDATE settings_version SET source = $2 WHERE version = $1", old, packed)
	must(t, err)
	line := b.port("Te0/0/1")
	_, _, err = b.Interfaces.Update(b.ctx, b.admin, line.Id, line.Revision, apitypes.InterfaceInput{Measured: "leaving"}, false)
	must(t, err)
	if _, err := b.Restore(b.ctx, b.admin, old, false); err != nil || b.leaves("Te0/0/1") || b.roleOf("Te0/0/1") != model.RoleWAN {
		t.Errorf("after the way back: %v", err)
	}
}
