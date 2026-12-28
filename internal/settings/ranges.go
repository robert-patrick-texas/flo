package settings

import (
	"cmp"
	"context"
	"net/netip"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/ranges"
)

// WatchList is the name of the source of watched and threat ranges, where flo explains an address.
const WatchList = "Watch list"

// today is the day of now in the zone of flo.
func (s *Store) today() string { return time.Now().In(s.o.Zone).Format(time.DateOnly) }

// notExpired is a condition: the day in expires is not over.
func (s *Store) notExpired() string { return "(expires IS NULL OR expires >= '" + s.today() + "')" }

// Expired says that a last day is over, as notExpired does.
func (s *Store) Expired(day time.Time) bool {
	return !day.IsZero() && day.Format(time.DateOnly) < s.today()
}

// entryRows has what each source says of each prefix. A source that is gone says nothing.
const entryRows = `SELECT o.name, o.kind, e.prefix, coalesce(s.code, e.site), e.scope, e.class, coalesce(g.code, e.organization), e.function, e.tags, coalesce(e.overrule, ''), e.expires
	FROM range_entry e JOIN source o ON o.id = e.source_id AND o.deleted_at IS NULL
	LEFT JOIN site s ON upper(s.code) = upper(e.site) AND s.deleted_at IS NULL
	LEFT JOIN organization g ON lower(g.code) = lower(e.organization) AND g.deleted_at IS NULL WHERE `

const watchRows = "SELECT prefix, class, expires FROM watch_range WHERE deleted_at IS NULL AND disabled_at IS NULL AND "

// said reads what the sources and the watch list say. more narrows both, such as to the ranges that hold an address.
func (s *Store) said(ctx context.Context, db querier, more string, args ...any) ([]model.SourceRange, error) {
	order, err := ranking(ctx, db)
	if err != nil {
		return nil, err
	}
	rows, err := db.Query(ctx, entryRows+s.notExpired()+more+" ORDER BY e.source_id, e.prefix", args...)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (r model.SourceRange, err error) {
		var kind string
		var site, scope, class, organization, function *string
		var expires *time.Time
		if err := row.Scan(&r.Source, &kind, &r.Prefix, &site, &scope, &class, &organization, &function, &r.Tags, &r.Overrule, &expires); err != nil {
			return r, err
		}
		r.Rank = slices.Index(order.Addresses, kind)
		if r.Rank < 0 {
			r.Rank = len(order.Addresses)
		}
		if expires != nil {
			r.Expires = *expires
		}
		r.Site, r.Organization, r.Function = cleared(site), cleared(organization), cleared(function)
		for k, v := range r.Tags {
			if v == "none" {
				r.Tags[k] = ""
			}
		}
		if scope != nil {
			r.Scope = new(model.Scope)
			if *scope != "none" {
				err = r.Scope.UnmarshalText([]byte(*scope))
			}
		}
		if class != nil {
			r.Class = new(model.Class)
			if *class != "none" {
				err = cmp.Or(err, r.Class.UnmarshalText([]byte(*class)))
			}
		}
		return r, err
	})
	if err != nil {
		return nil, err
	}
	watched, err := s.watchedRanges(ctx, db, more, args...)
	return append(out, watched...), err
}

func (s *Store) watchedRanges(ctx context.Context, db querier, more string, args ...any) ([]model.SourceRange, error) {
	rows, err := db.Query(ctx, watchRows+s.notExpired()+more+" ORDER BY prefix, class", args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (r model.SourceRange, err error) {
		var word string
		var expires *time.Time
		if err := row.Scan(&r.Prefix, &word, &expires); err != nil {
			return r, err
		}
		if expires != nil {
			r.Expires = *expires
		}
		r.Source, r.Class = WatchList, new(model.Class)
		return r, r.Class.UnmarshalText([]byte(word))
	})
}

// cleared turns the word none into the empty value of a SourceRange.
func cleared(s *string) *string {
	if s != nil && *s == "none" {
		return new(string)
	}
	return s
}

// mergeAll makes the merged table, each range with its number. New prefixes get a number, and those that nothing names any
// more end.
func (tx *Tx) mergeAll(ctx context.Context, n *model.Settings, since time.Time) ([]model.RangeConflict, error) {
	rows, err := tx.s.said(ctx, tx, "")
	if err != nil {
		return nil, err
	}
	labels, err := tx.labelRanges(ctx)
	if err != nil {
		return nil, err
	}
	// Each prefix that a label, a group or a rule names is a range too. Such a row says nothing.
	bare := func(list []netip.Prefix) {
		for _, p := range list {
			rows = append(rows, model.SourceRange{Source: "flo", Rank: 1 << 10, Prefix: p})
		}
	}
	for p := range labels {
		bare([]netip.Prefix{p})
	}
	for _, g := range n.Groups {
		bare(g.Includes.Prefixes)
		bare(g.Excludes.Prefixes)
	}
	eachRule(n, func(r *model.Rule) { bare(r.Prefixes) })
	merged, conflicts, err := ranges.MergeRanges(rows, n)
	if err != nil {
		return nil, err
	}
	known := map[netip.Prefix]bool{} // from elsewhere than the watch list
	for _, r := range rows {
		known[r.Prefix.Masked()] = known[r.Prefix.Masked()] || r.Source != WatchList || r.Class == nil || !r.Class.Restricted()
	}
	for i := range merged {
		merged[i].WatchOnly = !known[merged[i].Prefix]
	}
	if n.Ranges, err = tx.number(ctx, merged, since); err != nil {
		return nil, err
	}
	enabled := map[netip.Prefix]uint32{}
	for p, l := range labels {
		if !l.disabled {
			enabled[p] = l.id
		}
	}
	ranges.Finish(n.Ranges, enabled)
	slices.SortFunc(n.Ranges, func(a, b model.Range) int { return cmp.Compare(a.Number, b.Number) })
	return conflicts, nil
}

func eachRule(n *model.Settings, do func(*model.Rule)) {
	for i := range n.Categories {
		for j := range n.Categories[i].Rules {
			do(&n.Categories[i].Rules[j])
		}
	}
	for i := range n.Tags {
		for j := range n.Tags[i].Rules {
			do(&n.Tags[i].Rules[j])
		}
	}
}

type labelled struct {
	id       uint32
	disabled bool
}

func (tx *Tx) labelRanges(ctx context.Context) (map[netip.Prefix]labelled, error) {
	rows, err := tx.Query(ctx, "SELECT r.prefix, l.id, l.disabled_at IS NOT NULL FROM label_range r JOIN label l ON l.id = r.label_id WHERE l.deleted_at IS NULL")
	if err != nil {
		return nil, err
	}
	out := map[netip.Prefix]labelled{}
	var p netip.Prefix
	var l labelled
	_, err = pgx.ForEachRow(rows, []any{&p, &l.id, &l.disabled}, func() error { out[p] = l; return nil })
	return out, err
}

// ahead is how much later than now a new range begins. The collector looks for new settings every 2 seconds, and must not
// store a flow with the old number after the time in Range.Since: a question about the new range would miss it.
const ahead = 10 * time.Second

// number gives each range its number, and adds those that have ended and whose number stored flows still carry.
func (tx *Tx) number(ctx context.Context, merged []model.Range, since time.Time) ([]model.Range, error) {
	all, watched := make([]netip.Prefix, len(merged)), make([]bool, len(merged))
	for i, r := range merged {
		all[i], watched[i] = r.Prefix, r.WatchOnly
	}
	if _, err := tx.Exec(ctx, "UPDATE range_number SET ended_at = clock_timestamp() WHERE ended_at IS NULL AND prefix IS NOT NULL AND NOT EXISTS (SELECT FROM unnest($1::cidr[]) p WHERE p = prefix)", all); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO range_number (prefix, since) SELECT p, clock_timestamp() + make_interval(secs => $2) FROM unnest($1::cidr[]) p
		WHERE NOT EXISTS (SELECT FROM range_number n WHERE n.prefix = p AND n.ended_at IS NULL) ORDER BY p`, all, ahead.Seconds()); err != nil {
		return nil, err
	}
	// A range that has ended keeps what it was then.
	if _, err := tx.Exec(ctx, "UPDATE range_number n SET watch_only = m.w FROM unnest($1::cidr[], $2::boolean[]) m (p, w) WHERE n.prefix = m.p AND n.ended_at IS NULL AND n.watch_only <> m.w", all, watched); err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, "SELECT number, prefix, since, ended_at, watch_only FROM range_number WHERE prefix IS NOT NULL AND (ended_at IS NULL OR ended_at > $1)", since)
	if err != nil {
		return nil, err
	}
	active, ended := map[netip.Prefix]model.Range{}, []model.Range{}
	_, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (r model.Range, err error) {
		if err = row.Scan(&r.Number, &r.Prefix, &r.Since, &r.Ended, &r.WatchOnly); err != nil {
			return r, err
		}
		if r.Since = r.Since.UTC(); r.Ended != nil {
			at := r.Ended.UTC()
			r.Ended = &at
			ended = append(ended, r)
		} else {
			active[r.Prefix] = r
		}
		return r, nil
	})
	for i := range merged {
		n := active[merged[i].Prefix]
		merged[i].Number, merged[i].Since = n.Number, n.Since
	}
	return append(merged, ended...), err
}

// maxConflicts is how many are kept. A person looks at them one by one.
const maxConflicts = 10_000

// keepConflicts makes the list of ranges on which sources disagree. One that a person accepted stays so while both say the same.
func (tx *Tx) keepConflicts(ctx context.Context, all []model.RangeConflict) error {
	all = all[:min(len(all), maxConflicts)]
	columns := make([][]string, 6)
	masked := make([]bool, len(all))
	for i, c := range all {
		for j, v := range []string{c.Prefix.String(), c.Field, c.Winner, c.WinnerValue, c.Loser, c.LoserValue} {
			columns[j] = append(columns[j], v)
		}
		masked[i] = c.Masked
	}
	const given = "unnest($1::text[], $2::text[], $3::text[], $4::text[], $5::text[], $6::text[], $7::boolean[]) AS n (object, field, winner, winner_value, loser, loser_value, masked)"
	args := []any{columns[0], columns[1], columns[2], columns[3], columns[4], columns[5], masked}
	if _, err := tx.Exec(ctx, "DELETE FROM conflict c WHERE c.kind = 'range' AND NOT EXISTS (SELECT FROM "+given+" WHERE n.object = c.object AND n.field = c.field AND n.loser = c.loser_source)", args...); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `INSERT INTO conflict (kind, object, field, winner_source, winner_value, loser_source, loser_value, masked)
		SELECT DISTINCT ON (object, field, loser) 'range', object, field, winner, winner_value, loser, loser_value, masked FROM `+given+`
		ON CONFLICT (kind, object, field, loser_source) DO UPDATE SET winner_source = EXCLUDED.winner_source, winner_value = EXCLUDED.winner_value, loser_value = EXCLUDED.loser_value, masked = EXCLUDED.masked,
			accepted_at = CASE WHEN (conflict.winner_value, conflict.loser_value) IS NOT DISTINCT FROM (EXCLUDED.winner_value, EXCLUDED.loser_value) THEN conflict.accepted_at END,
			accepted_by = CASE WHEN (conflict.winner_value, conflict.loser_value) IS NOT DISTINCT FROM (EXCLUDED.winner_value, EXCLUDED.loser_value) THEN conflict.accepted_by END`, args...)
	return err
}
