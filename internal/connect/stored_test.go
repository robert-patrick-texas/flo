package connect

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/audit"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/settings"
	"github.com/robert-patrick-texas/flo/internal/testdb"
)

// connected reads one source of each kind, as flo-worker does.
func connected(t *testing.T) map[string]*model.Import {
	t.Helper()
	f := newFakeInfoblox(t)
	f.add("networkcontainer", "default", "203.0.113.0/24", "")
	f.add("network", "default", "203.0.113.0/26", `"Trust": {"value": "internal"}, "Use": {"value": "none"}`)
	config, err := os.Open("testdata/firewall.xml")
	if err != nil {
		t.Fatal(err)
	}
	defer config.Close()
	x, err := ExtractPaloAlto(config, noon)
	if err != nil {
		t.Fatal(err)
	}
	// One port and all ports of one public address, which two servers may not have at the same time.
	x.Rules = append(x.Rules, NATRule{Firewall: "vsys1", Name: "web", From: x.Rules[0].From, To: x.Rules[0].To, Destination: []string{"198.51.100.99"}, Services: []string{"tcp/443"}, DestinationNAT: "fixed", DestinationTo: []string{"192.0.2.1"}},
		NATRule{Firewall: "vsys1", Name: "all", From: x.Rules[0].From, To: x.Rules[0].To, Destination: []string{"198.51.100.99"}, Services: []string{"any"}, DestinationNAT: "fixed", DestinationTo: []string{"192.0.2.2"}})
	firewall, _, err := x.Suggest(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]*model.Import{"palo-alto": firewall}
	folder := t.TempDir()
	for name, text := range map[string]string{"provider": microsoft365File, "as-data": asTSV} {
		if err := os.WriteFile(filepath.Join(folder, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, s := range []Source{f.source(`{"fields": {"class": "Trust", "function": "Use"}}`), {Kind: "provider", Address: filepath.Join(folder, "provider"), Options: option("microsoft-365")}, {Kind: "as-data", Address: filepath.Join(folder, "as-data")}} {
		if out[s.Kind], err = f.read(t, s); err != nil {
			t.Fatal(err)
		}
	}
	return out
}

// store writes what a source gives, in one change of the settings.
func store(ctx context.Context, db *settings.Store, tx *settings.Tx, source int64, got *model.Import) error {
	var rows []settings.Entry
	for _, r := range got.Ranges {
		rows = append(rows, settings.Entry{SourceRange: r})
	}
	if _, _, _, err := tx.PutEntries(ctx, source, rows, nil); err != nil {
		return err
	}
	for _, p := range got.Providers {
		var texts []string
		for _, r := range p.Prefixes {
			texts = append(texts, r.String())
		}
		if _, err := tx.PutProvider(ctx, source, p.Name, texts); err != nil {
			return err
		}
	}
	for _, x := range got.Servers {
		in := apitypes.PublishedServerInput{Name: x.Name, Protocol: int64(x.Protocol), PublicAddress: x.PublicAddress.String(), PublicPort: int64(x.PublicPort), ServerAddress: x.ServerAddress.String(), ServerPort: int64(x.ServerPort), From: x.From}
		if _, _, err := db.Servers.CreateIn(ctx, tx, in); err != nil {
			return fmt.Errorf("%s, port %d: %w", x.Name, x.PublicPort, err)
		}
	}
	return nil
}

// The settings store takes what the connectors give, as it is, and publishes it.
func TestStored(t *testing.T) {
	t.Parallel()
	folder := t.TempDir()
	pool := testdb.Postgres(t)
	db := settings.New(pool, settings.Options{Directory: folder, Keep: func() time.Duration { return 24 * time.Hour }})
	root := audit.Actor{Viewer: model.Viewer{Key: "root", Name: "root", Role: model.Admin}}
	all := connected(t)
	for kind, got := range all {
		var id int64
		s, _, err := db.Sources.Create(t.Context(), root, apitypes.SourceInput{Kind: apitypes.SourceInputKind(kind), Name: kind, EveryMinutes: 60, Enabled: true}, false)
		switch {
		case kind == "palo-alto": // a person imports its file, so it is no source, and what it suggests stands beside the CSV files
			if err == nil {
				t.Error("a firewall was taken as a source that flo reads by itself")
			}
			err = pool.QueryRow(t.Context(), "SELECT id FROM source WHERE kind = 'csv'").Scan(&id)
		case err == nil:
			id = s.Id
		}
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.Change(t.Context(), root, false, func(ctx context.Context, tx *settings.Tx) error { return store(ctx, db, tx, id, got) }); err != nil {
			t.Fatalf("%s: %v", kind, err)
		}
	}
	s := db.Current()
	facts := map[string]string{}
	for _, r := range s.Ranges {
		facts[r.Prefix.String()] = r.Scope.String() + " " + r.Class.String() + " " + r.Function
	}
	for prefix, want := range map[string]string{"203.0.113.0/26": "registered-no-nat internal ", "198.51.100.0/27": "firewall-nat internal outbound user pool", "198.51.100.80/32": "firewall-nat internal published servers", "198.51.100.90/32": "firewall-nat internal Web farm"} {
		if facts[prefix] != want {
			t.Errorf("%s is %q, want %q", prefix, facts[prefix], want)
		}
	}
	if len(s.Providers) != 2 || s.Providers[0].Slug != "microsoft-teams" {
		t.Errorf("the lists are %+v", s.Providers)
	}
}
