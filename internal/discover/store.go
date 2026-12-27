package discover

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"regexp"
	"slices"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/audit"
	"github.com/robert-patrick-texas/flo/internal/format"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/settings"
)

// leftOut begins the note on the page of a router whose answer was good, but not whole. It is no reason to ask again.
const leftOut = "flo leaves out "

func noteLeftOut(n int) string {
	return fmt.Sprintf(leftOut+"%s of this router, because another one has the same name, or it has none. Its traffic has no role. Give each interface a name of its own on the router", format.Plural(n, "interface"))
}

// store writes one answer into the settings. An answer older than the stored one is no news, unless that one is from a clock that was ahead.
func store(ctx context.Context, tx *settings.Tx, a *answer, r *Result) error {
	var still, older bool
	err := tx.QueryRow(ctx, `SELECT r.interfaces_from = $2, coalesce(a.at > $3 AND a.at <= $4, false) FROM router r LEFT JOIN router_asked a ON a.router_id = r.id
		WHERE r.id = $1 AND r.deleted_at IS NULL AND r.state = 'accepted'`, a.ID, a.Source, a.at, time.Now().Add(pause)).Scan(&still, &older)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && (!still || older) {
		return nil // it was changed, removed or asked again while flo asked it
	}
	if err != nil {
		return err
	}
	if a.asked {
		r.Asked++
		_, err := tx.Exec(ctx, `INSERT INTO router_asked AS a (router_id, at, failures, addressed) VALUES ($1, $2, $3, $4) ON CONFLICT (router_id) DO UPDATE
			SET at = $2, failures = CASE WHEN $3 = 0 THEN 0 ELSE a.failures + 1 END, addressed = a.addressed OR $4`,
			a.ID, a.at, map[bool]int{true: 0, false: 1}[a.said != nil], a.said != nil && a.said.Addressed)
		if err != nil {
			return err
		}
	}
	if a.said == nil {
		r.Failed = append(r.Failed, Failed{a.Name, a.problem})
		if !a.asked {
			r.NotAsked++
		}
		if a.Source != "snmp" {
			return nil // the page of the router is not about SNMP then
		}
		return tx.Discovered(ctx, a.ID, a.problem)
	}
	if err := take(ctx, tx, a, r); err != nil {
		return err
	}
	if err := tx.Discovered(ctx, a.ID, ""); err != nil || len(a.said.Unclear) == 0 {
		return err
	}
	_, err = tx.Exec(ctx, "UPDATE router SET discover_error = $2 WHERE id = $1", a.ID, noteLeftOut(len(a.said.Unclear)))
	return err
}

// held is an interface as flo has it, with the last number that it had.
type held struct {
	ID        int64
	Name      string
	Revision  int64
	Role      bool // it has a role or a class
	Addresses bool
	Described bool
	Index     int64     // 0: it never had one
	From      time.Time // of the number
	Ended     *time.Time
}

func holding(ctx context.Context, tx *settings.Tx, router int64) (map[int64]held, error) {
	rows, err := tx.Query(ctx, `SELECT i.id, i.name, i.revision, i.role <> 'not-set' OR i.class <> '', i.addresses <> '{}', i.description <> '', coalesce(p.index, 0), coalesce(lower(p.valid), 'epoch'), upper(p.valid)
		FROM interface i LEFT JOIN LATERAL (SELECT index, valid FROM interface_index WHERE interface_id = i.id ORDER BY lower(valid) DESC LIMIT 1) p ON true
		WHERE i.router_id = $1 AND i.deleted_at IS NULL`, router)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[held])
	out := make(map[int64]held, len(list))
	for _, h := range list {
		out[h.ID] = h
	}
	return out, err
}

func (h held) numbered() bool { return h.Index != 0 && h.Ended == nil }

// standIn is the name that package settings gives to a number that only flows name.
var standIn = regexp.MustCompile("^ifIndex[0-9]+$")

// take brings the interfaces of a router to what it said. That was all of them, so what is missing is gone. Package settings
// alone would keep it: a CSV with some interfaces says nothing of the others.
func take(ctx context.Context, tx *settings.Tx, a *answer, r *Result) error {
	now, since := time.Now().Truncate(time.Microsecond), a.since() // as PostgreSQL keeps it
	before, err := holding(ctx, tx, a.ID)
	if err != nil {
		return err
	}
	seen, err := a.named(ctx, tx, before, since)
	if err != nil {
		return err
	}
	found, err := tx.Observe(ctx, a.ID, "snmp", seen)
	if err != nil {
		return err
	}
	if since.IsZero() {
		since = now
	}
	gone, err := a.end(ctx, tx, before, seen, since)
	if err != nil {
		return err
	}
	after, err := holding(ctx, tx, a.ID)
	if err != nil {
		return err
	}
	// Flows since a new number began, or an old one ended, carry the mark of the role that the number had before, or of none.
	from, changed := found.RebuildFrom, 0
	for id, h := range after {
		was, had := before[id]
		moved := h.Index != was.Index || !h.From.Equal(was.From) || h.numbered() != was.numbered()
		if had && !slices.Contains(gone, id) && (moved || h.Revision != was.Revision) {
			changed++
		}
		at := h.From
		if h.Ended != nil {
			at = *h.Ended
		}
		if moved && h.Role && at.Before(now) && (from.IsZero() || at.Before(from)) {
			from = at
		}
	}
	r.Answered, r.Found, r.LeftOut = r.Answered+1, r.Found+len(seen), r.LeftOut+len(a.said.Unclear)
	r.Added, r.Changed, r.Gone = r.Added+found.Added, r.Changed+changed, r.Gone+len(gone)
	if changed+len(gone) > 0 {
		tx.Publish()
	}
	if len(gone) > 0 || changed > 0 && found.Added+found.Changed == 0 { // Observe writes the rest into the audit
		if err := audit.Write(ctx, tx, audit.Entry{Who: tx.Who, Action: audit.Changed, Kind: "router", ObjectID: strconv.FormatInt(a.ID, 10), Name: a.Name,
			After: map[string]any{"interfaces_from": "snmp", "interfaces_changed": changed, "interfaces_gone": len(gone)}}); err != nil {
			return err
		}
	}
	if from.IsZero() {
		return nil
	}
	return rebuild(ctx, tx, a, from)
}

// named gives the interfaces as package settings takes them. One that flo knows by its long name, from a CSV, first gets the name
// that the router uses, so it keeps its role. A description that the router has no more goes.
func (a *answer) named(ctx context.Context, tx *settings.Tx, have map[int64]held, since time.Time) ([]model.ImportedInterface, error) {
	ids, long := map[string]int64{}, map[string]int{}
	for id, h := range have {
		ids[h.Name] = id
	}
	for _, i := range a.said.Interfaces {
		long[i.Descr]++
		long[i.Name] += 2 // the name of another one is no long name
	}
	out := make([]model.ImportedInterface, len(a.said.Interfaces))
	for n, i := range a.said.Interfaces {
		if i.Addresses == nil && a.Addressed {
			i.Addresses = []netip.Addr{}
		}
		i.Since = since
		id := ids[i.Name]
		if other := ids[i.Descr]; id == 0 && other != 0 && long[i.Descr] == 1 {
			id = other
			if _, err := tx.Exec(ctx, "UPDATE interface SET name = $2, revision = revision + 1, updated_at = now(), updated_by = $3 WHERE id = $1", id, i.Name, tx.Who.ID()); err != nil {
				return nil, err
			}
			h := have[id]
			h.Name = i.Name
			have[id] = h
		}
		if have[id].Described && i.NoDescription {
			if _, err := tx.Exec(ctx, "UPDATE interface SET description = '', revision = revision + 1, updated_at = now(), updated_by = $2 WHERE id = $1", id, tx.Who.ID()); err != nil {
				return nil, err
			}
		}
		if h := have[id]; h.Ended != nil && h.Index == int64(i.Index) && time.Since(*h.Ended) < away {
			if all, err := allTheTime(ctx, tx, a.ID, h); err != nil {
				return nil, err
			} else if all {
				i.Since = *h.Ended
			}
		}
		out[n] = i.ImportedInterface
	}
	return out, nil
}

// away is how long an interface may be missing, and still be the one that had its number all the time.
const away = 24 * time.Hour

// allTheTime says whether an interface that comes back with its old number had it all the time. A router that just started shows
// its slow cards some minutes later, so they were gone for flo. It is so unless another one was seen with the number.
func allTheTime(ctx context.Context, tx *settings.Tx, router int64, h held) (bool, error) {
	var taken bool
	err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT FROM interface_index p JOIN interface x ON x.id = p.interface_id
		WHERE p.router_id = $1 AND p.index = $2 AND p.interface_id <> $3 AND x.name !~ $4 AND (upper_inf(p.valid) OR upper(p.valid) > $5))`, router, h.Index, h.ID, standIn.String(), *h.Ended).Scan(&taken)
	return !taken, err
}

// end takes the number and the addresses from the interfaces that the router has no more, and gives their IDs. They keep the role
// for when they come back. One whose number still has its name is there, also when flo leaves it out. Numbers that only flows name
// stay: their flows say that they are there.
func (a *answer) end(ctx context.Context, tx *settings.Tx, before map[int64]held, seen []model.ImportedInterface, at time.Time) ([]int64, error) {
	there := map[string]bool{}
	for _, i := range seen {
		there[i.Name] = true
	}
	unclear := map[int64][]string{}
	for _, i := range a.said.Unclear {
		unclear[int64(i.Index)] = []string{i.Name, i.Descr}
	}
	var gone []int64
	for id, h := range before {
		if (h.numbered() || h.Addresses) && !there[h.Name] && !standIn.MatchString(h.Name) && !(h.numbered() && slices.Contains(unclear[h.Index], h.Name)) {
			gone = append(gone, id)
		}
	}
	if len(gone) == 0 {
		return nil, nil
	}
	if _, err := tx.Exec(ctx, "UPDATE interface_index SET valid = tstzrange(lower(valid), greatest($2, lower(valid) + interval '1 ms')) WHERE interface_id = ANY($1) AND upper_inf(valid)", gone, at); err != nil {
		return nil, err
	}
	_, err := tx.Exec(ctx, "UPDATE interface SET addresses = '{}', revision = revision + 1, updated_at = now(), updated_by = $2 WHERE id = ANY($1) AND addresses <> '{}'", gone, tx.Who.ID())
	return gone, err
}

// since is the restart of the router when flo has not asked it since then: new numbers began there. Zero: it did not restart,
// so nobody knows when a number changed.
func (a *answer) since() time.Time {
	known := a.Good
	switch {
	case known.IsZero():
		known = a.Created
	case a.Failures == 0 && !a.Asked.IsZero():
		known = a.Asked // before the answer, and Good is after it
	}
	if up := a.said.At.Add(-a.said.Up); up.After(known) {
		return up
	}
	return time.Time{}
}

// late is when flod has the new settings for sure. Flows until then may carry the old marks. The settings come out only at the end
// of a batch of routers, so this is longer than for the change of a role.
const late = time.Minute

// rebuild counts the flows since a moment again: they came in under the old numbers.
func rebuild(ctx context.Context, tx *settings.Tx, a *answer, from time.Time) error {
	rows, err := tx.Query(ctx, "SELECT DISTINCT interface_id::bigint FROM interface_index WHERE router_id = $1 AND (upper_inf(valid) OR upper(valid) >= $2) ORDER BY 1", a.ID, from)
	if err != nil {
		return err
	}
	interfaces, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return err
	}
	to := time.Now().UTC().Add(late)
	id, err := tx.Enqueue(ctx, "rebuild", settings.RoleRebuild{Interfaces: interfaces,
		Rebuild: apitypes.Rebuild{Kind: apitypes.RebuildKindRole, From: from.UTC(), To: to, Reason: "New interface numbers on " + a.Name}}, "")
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, "UPDATE job SET run_at = $2 WHERE id = $1", id, to)
	return err
}
