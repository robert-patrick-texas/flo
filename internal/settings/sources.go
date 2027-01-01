package settings

import (
	"context"
	"errors"
	"net/url"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/audit"
	"github.com/robert-patrick-texas/flo/internal/config"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/ranges"
	"github.com/robert-patrick-texas/flo/internal/secret"
)

const sourceUse = "source"

// OpenSource opens the column source.secrets: the password or token of the other system.
func OpenSource(o *secret.Opener, sealed []byte) (string, error) {
	plain, err := o.Open(sourceUse, sealed)
	return string(plain), err
}

var sourceKinds = []apitypes.SourceInputKind{apitypes.SourceInputKindInfoblox, apitypes.SourceInputKindHirdir, apitypes.SourceInputKindVakr,
	apitypes.SourceInputKindProvider, apitypes.SourceInputKindAsData, apitypes.SourceInputKindPaloAlto}

// A disabled source is not read any more, and what it said last stays in use. To take that away, delete the source.
func (s *Store) sources() *Set[apitypes.SourceInput, apitypes.Source] {
	return &Set[apitypes.SourceInput, apitypes.Source]{s: s, kind: "source", op: "Source", table: "source", publishes: true,
		fields: storedFields + `, x.kind, x.name, x.address, x.user_name AS user, x.options, x.secrets IS NOT NULL AS has_secret, x.every_minutes,
			x.last_good_at, x.last_run_at, x.last_error,
			(SELECT count(*) FROM range_entry e WHERE e.source_id = x.id) + (SELECT count(*) FROM provider p WHERE p.source_id = x.id AND p.deleted_at IS NULL)
				+ (SELECT count(*) FROM router o WHERE o.source = x.kind AND x.kind <> 'csv' AND o.deleted_at IS NULL)
				+ (SELECT count(*) FROM as_name WHERE x.kind = 'as-data' AND x.last_good_at IS NOT NULL) AS objects`,
		order: "x.name", find: "concat_ws(' ', x.name, x.kind, x.address)",
		filters: map[string]string{"kind": "x.kind = @kind"},
		// Its provider lists go with it, so what uses one of them uses the source.
		uses:   "SELECT DISTINCT v.r FROM provider p CROSS JOIN LATERAL (" + strings.ReplaceAll(usesOfProvider, "{id}", "p.id") + ") v (r) WHERE p.source_id = {id} AND p.deleted_at IS NULL",
		taken:  map[string]string{"source_name_key": "name"},
		secret: func(in *apitypes.SourceInput) bool { return in.Secret != "" },
		seals: func(in *apitypes.SourceInput) (string, []byte, error) {
			if in.Secret == "" {
				return "", nil, nil
			}
			return sourceUse, []byte(in.Secret), nil
		},
		check: func(_ context.Context, _ *Tx, old *apitypes.Source, in *apitypes.SourceInput) error {
			if old != nil && old.Kind == "csv" {
				return apitypes.NotPossible("This source is what people and CSV files say. It is always there.", "Import a file, or change a range.")
			}
			var m mistakes
			m.line("name", &in.Name, 1)
			m.text("user", &in.User, 0)
			if !slices.Contains(sourceKinds, in.Kind) {
				m.add("kind", "is not one that flo reads")
			}
			if old != nil && string(in.Kind) != old.Kind {
				m.add("kind", "cannot change: add another source")
			}
			m.sourceAddress(in)
			if old != nil && old.HasSecret && in.Secret == "" && in.Address != old.Address {
				m.add("secret", "is missing: the stored one was for the old address, and flo sends it to no other")
			}
			return m.problem()
		},
		columns: func(in *apitypes.SourceInput) map[string]any {
			options := in.Options
			if options == nil {
				options = map[string]any{}
			}
			return map[string]any{"kind": string(in.Kind), "name": in.Name, "address": in.Address, "user_name": model.OrNil(in.User), "options": options, "every_minutes": in.EveryMinutes}
		},
		removes: func(ctx context.Context, tx *Tx, id int64, old *apitypes.Source) error {
			if old.Kind == "csv" {
				return apitypes.NotPossible("This source is what people and CSV files say. It is always there.", "Remove single ranges instead.")
			}
			if old.Enabled && old.Objects > 0 {
				return conflict("in_use", "The source "+old.Name+" still supplies data, and all of it would go.", "Disable the source first, look at the pages, then delete it.")
			}
			if _, err := tx.Exec(ctx, "UPDATE provider SET deleted_at = now(), updated_at = now(), updated_by = $2 WHERE source_id = $1 AND deleted_at IS NULL", id, tx.Who.ID()); err != nil {
				return err
			}
			_, err := tx.Exec(ctx, "DELETE FROM range_entry WHERE source_id = $1", id)
			return err
		},
	}
}

// OwnFile says that a path leads into the folder with flo's own options, keys and passwords.
func OwnFile(path string) bool {
	return strings.HasPrefix(filepath.Clean(path)+"/", config.Directory+"/")
}

// sourceAddress checks where a source is read. Only a list that its provider publishes at a fixed place needs none (internal/connect).
func (m *mistakes) sourceAddress(in *apitypes.SourceInput) {
	m.link("address", in.Address, true)
	if in.Kind == apitypes.SourceInputKindPaloAlto && in.Address != "" { // the source of its imported files has none
		m.add("address", "is not possible: a person approves what the rules of a firewall suggest. Import the file of flo firewall extract")
	}
	if list := in.Options["list"]; in.Kind == apitypes.SourceInputKindProvider && in.Address == "" && (list == "azure" || list == "plain") {
		m.add("address", "is missing: flo knows no fixed one for this list. Give a URL, or the path of a file on this server")
	}
}

// link checks an address of the web. Where file is true, a path on this server will do too.
func (m *mistakes) link(field, text string, file bool) {
	if text == "" || file && strings.HasPrefix(text, "/") {
		if OwnFile(text) {
			m.add(field, "is a file of flo itself, with its settings and keys: give the source a file of its own")
		}
		return
	}
	u, err := url.Parse(strings.NewReplacer("{name}", "x", "{code}", "x", "{interface}", "x").Replace(text))
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		m.add(field, "is not an address such as https://tool.example.com")
		return
	}
	if _, has := u.User.Password(); has {
		m.add(field, "holds a password: everyone who sees the address would read it. Put it in the secret")
	}
}

// usesOfProvider gives the groups, categories, tags and connections that name a provider list.
var usesOfProvider = union(inGroups("providers"), inRules("providers"), usedByConnections("t.provider_id = {id}"))

// PutProvider writes a published address list as it came. Changes that people made to it stay beside it.
func (tx *Tx) PutProvider(ctx context.Context, source int64, name string, list []string) (id int64, err error) {
	var m mistakes
	list = m.ranges("prefixes", list, 100_000)
	if err := m.problem(); err != nil {
		return 0, err
	}
	var before int
	var same bool
	err = tx.QueryRow(ctx, "SELECT cardinality(prefixes), prefixes = $2 AND source_id IS NOT DISTINCT FROM $3 FROM provider WHERE slug = $1 AND deleted_at IS NULL", model.Slug(name), ranges.Prefixes(list...), source).Scan(&before, &same)
	added := errors.Is(err, pgx.ErrNoRows)
	if err != nil && !added {
		return 0, err
	}
	err = tx.QueryRow(ctx, `INSERT INTO provider (name, slug, source_id, prefixes, fetched_at, created_by, updated_by) VALUES ($1, $2, $3, $4, now(), $5, $5)
		ON CONFLICT (slug) WHERE deleted_at IS NULL DO UPDATE SET prefixes = EXCLUDED.prefixes, source_id = EXCLUDED.source_id, fetched_at = now(),
			revision = provider.revision + CASE WHEN provider.prefixes = EXCLUDED.prefixes THEN 0 ELSE 1 END, updated_at = now() RETURNING id`,
		name, model.Slug(name), source, ranges.Prefixes(list...), tx.Who.ID()).Scan(&id)
	if err != nil || same {
		return id, err
	}
	tx.publish = true
	action, was := audit.Changed, map[string]any{"prefixes": before}
	if added {
		action, was = audit.Created, nil
	}
	tx.count(action, "provider list", name)
	return id, audit.Write(ctx, tx, audit.Entry{Who: tx.Who, Action: action, Kind: "provider", ObjectID: strconv.FormatInt(id, 10), Name: name, Before: was, After: map[string]any{"prefixes": len(list), "source": source}})
}

func (s *Store) providers() *Set[apitypes.ProviderInput, apitypes.Provider] {
	return &Set[apitypes.ProviderInput, apitypes.Provider]{s: s, kind: "provider", word: "provider list", op: "Provider", table: "provider", publishes: true,
		fields: `x.id, x.revision, x.name, x.slug, to_jsonb(x.added) AS added, to_jsonb(x.left_out) AS left_out, cardinality(x.prefixes) AS prefixes, x.fetched_at,
			coalesce((SELECT n.number FROM range_number n WHERE n.provider_id = x.id AND n.ended_at IS NULL), 0) AS number, ` + ref("source", "o.id", "o.name", "o.kind") + " AS source",
		from: "LEFT JOIN source o ON o.id = x.source_id", order: "x.name", find: "x.name",
		uses: usesOfProvider,
		check: func(_ context.Context, _ *Tx, _ *apitypes.Provider, in *apitypes.ProviderInput) error {
			var m mistakes
			in.Added = m.ranges("added", in.Added, 1000)
			in.LeftOut = m.ranges("left_out", in.LeftOut, 1000)
			return m.problem()
		},
		columns: func(in *apitypes.ProviderInput) map[string]any {
			return map[string]any{"added": ranges.Prefixes(in.Added...), "left_out": ranges.Prefixes(in.LeftOut...)}
		}}
}
