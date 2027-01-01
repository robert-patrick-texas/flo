package demo

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io/fs"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/audit"
	"github.com/robert-patrick-texas/flo/internal/connect"
	"github.com/robert-patrick-texas/flo/internal/flogen"
	"github.com/robert-patrick-texas/flo/internal/imports"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/settings"
)

// files are the CSV files of package flogen, in the order in which they build on one another.
var files = []string{"sites", "organizations", "routers", "interfaces", "circuits", "ranges", "labels", "published-servers"}

// define makes the network of the story, and gives the settings of package flogen.
func define(ctx context.Context, db *pgxpool.Pool, store *settings.Store, folder string, s *story) (*model.Settings, error) {
	r := &flogen.Run{Scenario: s.hour(s.begin)}
	if err := r.Prepare(); err != nil {
		return nil, err
	}
	rates(r.Network.Settings)
	return r.Network.Settings, Define(ctx, db, store, folder, r.Network)
}

// Define puts a made-up network into an empty settings database, as an admin would: the files first, and then what no file brings. The
// load tests use it too.
func Define(ctx context.Context, db *pgxpool.Pool, store *settings.Store, folder string, network *flogen.Network) error {
	dir, err := os.MkdirTemp("", "flo-demo-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(dir) }() // MkdirTemp made it
	if err := network.WriteFiles(dir); err != nil {
		return err
	}
	in := imports.New(imports.Options{DB: db, Store: store, Folder: folder, Stop: func() int { return 100 }, Files: map[string]func(context.Context, []byte) (*model.Import, error){
		"provider": func(context.Context, []byte) (*model.Import, error) {
			return &model.Import{Providers: providers(network.Settings)}, nil
		},
		"as-data": func(_ context.Context, text []byte) (*model.Import, error) {
			return connect.ReadAS(bytes.NewReader(text))
		},
	}})
	for _, kind := range append(files, "provider", "as-data", "connections") { // a tunnel can lead to a provider list
		text := []byte("made up by flogen")
		if kind != "provider" {
			text, err = os.ReadFile(filepath.Join(dir, kind+".csv"))
			if kind == "connections" && errors.Is(err, fs.ErrNotExist) {
				continue // a network without a VPN
			}
			if err != nil {
				return err
			}
			if kind == "published-servers" {
				text = []byte(publicNames.Replace(string(text)))
			}
		}
		if err := bring(ctx, in, kind, text); err != nil {
			return fmt.Errorf("the file %s of the made-up network: %w", kind, err)
		}
	}
	for _, do := range []func(context.Context, *pgxpool.Pool, *settings.Store) error{definitions, alertRules, enterpriseServers, old, hostNames} {
		if err := do(ctx, db, store); err != nil {
			return err
		}
	}
	return nil
}

// rates gives the circuits of the field sites rates that their traffic fits: a few are nearly full, and most are not.
func rates(n *model.Settings) {
	const mega = 1_000_000
	for i := range n.Circuits {
		c := &n.Circuits[i]
		site, line, _ := strings.Cut(c.Name, " ")
		switch {
		case site[0] != 'S':
			continue
		case line == "backup":
			c.RateIn = 50 * mega
		case site == narrowSite:
			c.RateIn = 25 * mega
		case site[len(site)-1] == '0' && site != growingSite:
			c.RateIn = 200 * mega
		default:
			c.RateIn = 100 * mega
		}
		c.RateOut = c.RateIn
	}
}

// bring imports one file: flo checks it, and then applies it.
func bring(ctx context.Context, in *imports.Imports, kind string, text []byte) error {
	made, err := in.Create(ctx, audit.System, apitypes.ImportInput{Kind: apitypes.ImportInputKind(kind), Name: kind + ".csv", Content: string(text)})
	if err != nil {
		return err
	}
	job, err := json.Marshal(map[string]int64{"import": made.Id})
	if err != nil {
		return err
	}
	if _, err := in.Kinds()["import-check"](ctx, job, func(float64) {}); err != nil {
		return err
	}
	if made, err = in.Get(ctx, audit.System, made.Id); err != nil {
		return err
	}
	if len(made.Plan.Mistakes) > 0 {
		return fmt.Errorf("line %d: %s", made.Plan.Mistakes[0].Line, made.Plan.Mistakes[0].Message)
	}
	_, err = in.Apply(ctx, audit.System, made.Id, apitypes.ImportChoice{})
	return err
}

func providers(n *model.Settings) (out []model.ImportedProvider) {
	for _, p := range n.Providers {
		out = append(out, model.ImportedProvider{Name: p.Name, Prefixes: p.Prefixes})
	}
	return out
}

// definitions are the rule and the group that use the lists of the providers, as package flogen has them.
func definitions(ctx context.Context, _ *pgxpool.Pool, store *settings.Store) error {
	now := store.Current()
	var microsoft int64
	lists, err := store.Providers.List(ctx, audit.System, settings.Filter{Limit: 10})
	if err != nil {
		return err
	}
	for _, p := range lists.Items {
		if p.Name == "Microsoft 365" {
			microsoft = p.Id
		}
	}
	for _, c := range now.Categories {
		if c.Name != "Microsoft 365" {
			continue
		}
		have, err := store.Categories.Get(ctx, audit.System, int64(c.ID))
		if err != nil {
			return err
		}
		rule := apitypes.RuleTests{Protocols: []int64{6, 17}, Ports: []string{"443"}, Providers: []int64{microsoft}}
		if _, _, err := store.Categories.Update(ctx, audit.System, have.Id, have.Revision, apitypes.CategoryInput{Name: have.Name, Slot: have.Slot, Enabled: true, Rules: []apitypes.RuleTests{rule}}, false); err != nil {
			return err
		}
	}
	var labels []int64
	for _, l := range now.Labels {
		if l.Name == "Contractors" || l.Name == "Cloud servers" {
			labels = append(labels, int64(l.ID))
		}
	}
	if _, _, err = store.Groups.Create(ctx, audit.System, apitypes.GroupInput{Name: "Contractors and cloud", Enabled: true, Includes: apitypes.GroupMembers{Labels: labels}}, false); err != nil {
		return err
	}
	return store.RenewDashboards(ctx)
}

// alertRules find what the story hides. The page Security calls a contact with a watched range allowed, so it is no critical alert.
func alertRules(ctx context.Context, db *pgxpool.Pool, store *settings.Store) error {
	var threats, watched []int64
	if err := db.QueryRow(ctx, "SELECT array_agg(id) FILTER (WHERE class = 'threat'), array_agg(id) FILTER (WHERE class = 'watched') FROM watch_range").Scan(&threats, &watched); err != nil {
		return err
	}
	for _, r := range []apitypes.AlertRuleInput{
		{Name: "A router is silent", Kind: "router", Severity: "critical", Enabled: true, Content: apitypes.RuleContent{SilentMinutes: 10}},
		{Name: "A circuit is nearly full", Kind: "circuit", Severity: "warning", Enabled: true, Content: apitypes.RuleContent{Percent: 80, ForMinutes: 10}},
		{Name: "Contact with a threat range", Kind: "contact", Severity: "critical", Enabled: true, Content: apitypes.RuleContent{Ranges: threats}},
		{Name: "Contact with a watched range", Kind: "contact", Severity: "warning", Enabled: true, Content: apitypes.RuleContent{Ranges: watched}},
	} {
		if _, _, err := store.AlertRules.Create(ctx, audit.System, r, false); err != nil {
			return fmt.Errorf("the alert rule %q: %w", r.Name, err)
		}
	}
	return nil
}

// old makes the network a year old. Else no page would show traffic from before today: a range and an interface count from the day on
// which flo learned of them.
func old(ctx context.Context, db *pgxpool.Pool, store *settings.Store) error {
	for _, sql := range []string{
		"UPDATE range_number SET since = now() - interval '1 year' WHERE ended_at IS NULL",
		"UPDATE interface_index SET valid = tstzrange(now() - interval '1 year', NULL)",
		"UPDATE published_server SET valid = tstzrange(now() - interval '1 year', NULL)",
	} {
		if _, err := db.Exec(ctx, sql); err != nil {
			return err
		}
	}
	_, err := store.Republish(ctx)
	return err
}

// hostNames names the hosts by their place and their work, as reverse DNS would.
func hostNames(ctx context.Context, db *pgxpool.Pool, store *settings.Store) error {
	words := map[string]string{"users": "pc", "voice": "phone", "servers": "srv", "storage": "backup"}
	now := store.Current()
	codes := map[uint32]string{}
	for _, s := range now.Sites {
		codes[s.ID] = strings.ToLower(s.Code)
	}
	var rows [][]any
	at, had := time.Now(), map[netip.Addr]bool{}
	for _, r := range now.Ranges {
		word, code := words[r.Function], codes[r.Site]
		if word == "" || code == "" {
			continue
		}
		if r.Class&model.ClassExtranet != 0 {
			word = "guest"
		}
		a := r.Prefix.Addr()
		for range 10 { // the ones before are routers
			a = a.Next()
		}
		for i := 1; i <= 200 && r.Prefix.Contains(a); i++ {
			if !had[a] {
				had[a] = true
				rows = append(rows, []any{a, fmt.Sprintf("%s-%s-%03d.example.com", word, code, i), at})
			}
			a = a.Next()
		}
	}
	_, err := db.CopyFrom(ctx, pgx.Identifier{"host_name"}, []string{"address", "name", "looked_up_at"}, pgx.CopyFromRows(rows))
	return err
}
