package connect

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/audit"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/ranges"
	"github.com/robert-patrick-texas/flo/internal/settings"
	"github.com/robert-patrick-texas/flo/internal/testdb"
)

// The settings store takes what the connectors give, as it is, and publishes it.
func TestStored(t *testing.T) {
	t.Parallel()
	folder := t.TempDir()
	store := settings.New(testdb.Postgres(t), settings.Options{Directory: folder, Keep: func() time.Duration { return 24 * time.Hour }})
	root := audit.Actor{Viewer: model.Viewer{Key: "root", Name: "root", Role: model.Admin}}
	source := func(kind apitypes.SourceInputKind) int64 {
		s, _, err := store.Sources.Create(t.Context(), root, apitypes.SourceInput{Kind: kind, Name: string(kind), EveryMinutes: 60, Enabled: true}, false)
		if err != nil {
			t.Fatal(err)
		}
		return s.Id
	}
	f := newFakeInfoblox(t)
	f.add("networkcontainer", "default", "203.0.113.0/24", "")
	f.add("network", "default", "203.0.113.0/26", `"Trust": {"value": "internal"}, "Use": {"value": "none"}`)
	networks, err := f.read(t, f.source(`{"fields": {"class": "Trust", "function": "Use"}}`))
	if err != nil {
		t.Fatal(err)
	}
	config, err := os.Open("testdata/firewall.xml")
	if err != nil {
		t.Fatal(err)
	}
	defer config.Close()
	x, err := ExtractPaloAlto(config, noon)
	if err != nil {
		t.Fatal(err)
	}
	firewall, _ := x.Suggest()
	teams, err := readMicrosoft365(strings.NewReader(microsoft365File))
	if err != nil {
		t.Fatal(err)
	}
	providers, err := apart(teams)
	if err != nil {
		t.Fatal(err)
	}
	as, err := ReadAS(strings.NewReader(asTSV))
	if err != nil {
		t.Fatal(err)
	}
	file, err := os.Create(filepath.Join(folder, "as-data.csv"))
	if err != nil {
		t.Fatal(err)
	}
	if err := WriteAS(file, as.AS); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}

	of := map[int64]*model.Import{source("infoblox"): networks, source("palo-alto"): firewall}
	list := source("provider")
	_, err = store.Change(t.Context(), root, false, func(ctx context.Context, tx *settings.Tx) error {
		for id, got := range of {
			var rows []settings.Entry
			for _, r := range got.Ranges {
				rows = append(rows, settings.Entry{SourceRange: r})
			}
			if _, _, _, err := tx.PutEntries(ctx, id, rows, nil); err != nil {
				return err
			}
		}
		for _, p := range providers.Providers {
			var texts []string
			for _, r := range p.Prefixes {
				texts = append(texts, r.String())
			}
			if _, err := tx.PutProvider(ctx, list, p.Name, texts); err != nil {
				return err
			}
		}
		return tx.SetASFile(ctx, "as-data.csv")
	})
	if err != nil {
		t.Fatal(err)
	}

	s := store.Current()
	facts := map[string]string{}
	for _, r := range s.Ranges {
		facts[r.Prefix.String()] = r.Scope.String() + " " + r.Class.String() + " " + r.Function
	}
	// Infoblox ranks above the firewall, which only says of this range that it has no NAT.
	for prefix, want := range map[string]string{"203.0.113.0/26": "registered-no-nat internal ", "198.51.100.0/27": "firewall-nat internal outbound user pool", "198.51.100.80/32": "firewall-nat internal published servers"} {
		if facts[prefix] != want {
			t.Errorf("%s is %q, want %q", prefix, facts[prefix], want)
		}
	}
	if len(s.Providers) != 2 || s.Providers[0].Slug != "microsoft-teams" {
		t.Errorf("the lists are %+v", s.Providers)
	}
	if _, err := ranges.ReadAS(filepath.Join(folder, s.ASFile)); err != nil {
		t.Errorf("the collector cannot read the AS data: %v", err)
	}
}
