// Package audit keeps who changed or opened what. A change and its record are written in one transaction, so neither
// exists without the other.
package audit

import (
	"context"
	"fmt"
	"net/netip"
	"reflect"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/pgjson"
)

// Actor is who does something, from where, and why when a reason was given.
type Actor struct {
	model.Viewer
	Address netip.Addr
	Reason  string
}

// System is flo itself: the worker, on its own schedule.
var System = Actor{Viewer: model.Viewer{Key: "system", Name: "flo", Role: model.Admin}}

// ID gives the account for a column that may be NULL: a token, root and flo itself have none.
func (a Actor) ID() *int64 { return model.OrNil(a.Account) }

// Shown is the name for people, in the audit and on the versions. A token has a name that a person chose, so it could be
// that of another person, or root: the word token tells them apart.
func (a Actor) Shown() string {
	if strings.HasPrefix(a.Key, "token:") {
		return "token " + a.Name
	}
	return a.Name
}

// The words of Entry.Action. The page Audit filters by them.
const (
	Created      = "created"
	Changed      = "changed"
	Disabled     = "disabled"
	Enabled      = "enabled"
	Deleted      = "deleted"
	Opened       = "opened"
	Viewed       = "viewed"
	Exported     = "exported"
	SignedIn     = "signed-in"
	SignInFailed = "sign-in-failed"
	Corrected    = "corrected"
	Searched     = "searched" // in a table of its own: see List
	Cleared      = "cleared"  // no clearing removes it: see Clear
)

// Entry is one line. Before and After hold only the fields that differ, and never a secret.
type Entry struct {
	Who           Actor
	Action        string
	Kind          string // the word of a Ref, such as label
	ObjectID      string
	Name          string
	Before, After map[string]any
}

// DB is a pool, a connection or a transaction.
type DB interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
	Query(context.Context, string, ...any) (pgx.Rows, error)
}

// maxText bounds a name or a reason: both can come from outside.
const maxText = 500

func cut(s string) *string {
	if s == "" {
		return nil
	}
	s = strings.ToValidUTF8(strings.ReplaceAll(s, "\x00", ""), "?") // PostgreSQL takes neither
	if r := []rune(s); len(r) > maxText {
		s = string(r[:maxText])
	}
	return &s
}

// Write adds an entry. Give it the transaction of the change.
func Write(ctx context.Context, db DB, e Entry) error {
	var address *netip.Addr
	if e.Who.Address.IsValid() {
		plain := e.Who.Address.WithZone("")
		address = &plain
	}
	_, err := db.Exec(ctx, `INSERT INTO audit (account_id, actor, address, action, kind, object_id, name, before, after, reason)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)`,
		e.Who.ID(), e.Who.Shown(), address, e.Action, e.Kind, cut(e.ObjectID), cut(e.Name), object(e.Before), object(e.After), cut(e.Who.Reason))
	if err != nil {
		return fmt.Errorf("the audit cannot be written, so nothing was changed: %w", err)
	}
	return nil
}

func object(m map[string]any) any {
	if len(m) == 0 {
		return nil
	}
	return m
}

// Diff keeps the fields that differ. For a new thing before is nil, and for one that is gone after is nil.
func Diff(before, after map[string]any) (map[string]any, map[string]any) {
	if before == nil || after == nil {
		return before, after
	}
	b, a := map[string]any{}, map[string]any{}
	for k, v := range before {
		if !reflect.DeepEqual(v, after[k]) {
			b[k], a[k] = v, after[k]
		}
	}
	for k, v := range after {
		if _, there := before[k]; !there {
			a[k] = v
		}
	}
	return b, a
}

// Filter chooses entries. The zero value means all of them.
type Filter struct {
	Find, Kind, Action, By string
	From, To               time.Time
	Cursor                 string
	Limit                  int
}

// MaxPage is how many entries one page can have.
const MaxPage = 1000

// searches are the lines of the log of searches in the form of entries.
const searches = `(SELECT id, at, account_id, actor, NULL::inet AS address, 'searched' AS action, 'search' AS kind, NULL AS object_id, text AS name, NULL::jsonb AS before, NULL::jsonb AS after, NULL AS reason FROM search_log)`

// from gives the table and the condition of a filter, and args its values. What people searched for comes only to who asks for that
// action: there are many of them, and they would hide the changes.
func (f Filter) from() string {
	table := "audit"
	if f.Action == Searched {
		table = searches
	}
	return " FROM " + table + ` a WHERE (@find = '' OR position(lower(@find COLLATE "pg_c_utf8") IN lower(concat_ws(' ', a.name, a.object_id, a.actor, a.reason) COLLATE "pg_c_utf8")) > 0)
		AND (@kind = '' OR a.kind = @kind) AND (@action = '' OR a.action = @action) AND (@by = '' OR a.account_id::text = @by)
		AND (@from::timestamptz IS NULL OR a.at >= @from) AND (@to::timestamptz IS NULL OR a.at < @to)`
}

func (f Filter) args() pgx.NamedArgs {
	return pgx.NamedArgs{"find": f.Find, "kind": f.Kind, "action": f.Action, "by": f.By, "from": model.OrNil(f.From), "to": model.OrNil(f.To)}
}

// Count says how many entries match.
func Count(ctx context.Context, db DB, f Filter) (int64, error) {
	rows, err := db.Query(ctx, "SELECT count(*)"+f.from(), f.args())
	if err != nil {
		return 0, err
	}
	return pgx.CollectExactlyOneRow(rows, pgx.RowTo[int64])
}

// Page gives the next entries that match, newest first, and the cursor of those behind them.
func Page(ctx context.Context, db DB, f Filter) (items []apitypes.AuditEntry, next string, err error) {
	if f.Limit < 1 || f.Limit > MaxPage {
		f.Limit = 200
	}
	args := f.args()
	args["before"], args["limit"] = nil, f.Limit+1
	if f.Cursor != "" {
		id, err := strconv.ParseInt(f.Cursor, 10, 64)
		if err != nil {
			return nil, "", apitypes.BadCursor()
		}
		args["before"] = id
	}
	rows, err := db.Query(ctx, `SELECT to_jsonb(q) FROM (SELECT a.id, a.at, a.actor AS "by", a.address, a.action, a.kind, a.object_id, a.name, a.before, a.after, a.reason`+f.from()+` AND (@before::bigint IS NULL OR a.id < @before) ORDER BY a.id DESC LIMIT @limit) q`, args)
	if err != nil {
		return nil, "", err
	}
	items, err = pgx.AppendRows([]apitypes.AuditEntry{}, rows, pgjson.Row[apitypes.AuditEntry])
	if len(items) > f.Limit {
		items = items[:f.Limit]
		next = strconv.FormatInt(items[f.Limit-1].Id, 10)
	}
	return items, next, err
}

// List gives a page, and how many match in all.
func List(ctx context.Context, db DB, f Filter) (*apitypes.AuditEntryList, error) {
	total, err := Count(ctx, db, f)
	if err != nil {
		return nil, err
	}
	items, next, err := Page(ctx, db, f)
	if err != nil {
		return nil, err
	}
	return &apitypes.AuditEntryList{Items: items, Total: total, Next: next}, nil
}
