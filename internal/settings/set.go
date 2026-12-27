package settings

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"golang.org/x/text/unicode/norm"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/audit"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/pgjson"
	"github.com/robert-patrick-texas/flo/internal/ranges"
)

// Set is one kind of thing: how to list, read, create, change, disable and delete it. In is what a person sends, and Out
// what the API answers. Both are types of the contract, so PostgreSQL makes the JSON of Out, and nobody writes the
// fields down a second time. Text in a Set that becomes SQL is written here, and never comes from outside.
type Set[In, Out any] struct {
	s     *Store
	kind  string // the word in the audit, in the history and in a Ref, such as label
	word  string // the same for people. "" means kind
	op    string // the end of its operationIds: createLabel has Label
	table string
	key   string // its column with the ID. "" means id

	fields  string            // SELECT list with the JSON names of Out, for the row x. {uses} becomes the list of its users
	from    string            // joins after "table x"
	order   string            // a text: lists are sorted by it
	find    string            // a text: where Filter.Find looks
	around  string            // a condition with @range: a search for an address or a range finds what is around it, or inside, too
	filters map[string]string // name of Filter.By to a condition with @name
	visible string            // a condition: what @viewer and @viewer_role may see. "" means all
	uses    string            // queries with one jsonb Ref each: what uses the thing {id}
	asked   map[string]string // columns of a new one that a query gives
	taken   map[string]string // unique index to the field that it protects

	publishes bool // the collector or the query layer needs it
	history   bool // each saved content is kept
	watched   bool // reading it goes to the audit (D-26)
	owned     bool // it belongs to the person who makes it
	hard      bool // a deleted row is removed
	sourced   bool // it has a column source: flo, csv, hirdir or vakr

	check   func(context.Context, *Tx, *Out, *In) error // old is nil for a new one. It also brings the input into its normal form
	columns func(*In) map[string]any
	first   map[string]any                                                      // columns of a new one that nobody sends
	keeps   func(old *Out, in *In, args map[string]any) error                   // columns that hold on to a part of what is there
	after   func(ctx context.Context, tx *Tx, id int64, old *Out, in *In) error // the rows in other tables
	secret  func(*In) bool                                                      // the input brings a new secret
	brings  func(*In) bool                                                      // the input changes something that its JSON does not show
	seals   func(*In) (use string, plain []byte, err error)                     // that secret, for the column secrets
	removes func(context.Context, *Tx, int64, *Out) error                       // refuses, or ends what belongs to it
	fix     func(model.Viewer, *Out)                                            // what is easier in Go than in SQL, and what this viewer may not see
	listed  func(context.Context, audit.Actor, []Out) error                     // what the audit says of a look at these
}

// Filter chooses things of a list. The zero value means the enabled ones.
type Filter struct {
	Find   string
	State  string // on, disabled or all
	Cursor string
	Limit  int
	By     map[string]any // further conditions of the kind, by the names of the contract's parameters
	Logged bool           // this look at a list that is watched is in the audit already
}

// Page is a part of a list.
type Page[Out any] struct {
	Items []Out
	Next  string
	Total int64
}

const (
	usualPage = 200
	maxPage   = 1000
)

func (t *Set[In, Out]) name() string {
	if t.word != "" {
		return t.word
	}
	return t.kind
}

func (t *Set[In, Out]) id() string {
	if t.key != "" {
		return "x." + t.key
	}
	return "x.id"
}

func (t *Set[In, Out]) args(v model.Viewer) pgx.NamedArgs {
	return pgx.NamedArgs{"viewer": v.Account, "viewer_role": string(v.Role)}
}

// where gives the conditions that hold for every read.
func (t *Set[In, Out]) where() string {
	w := "true"
	if !t.hard {
		w = "x.deleted_at IS NULL"
	}
	if t.visible != "" {
		w += " AND (" + t.visible + ")"
	}
	return w
}

func (t *Set[In, Out]) body(where, tail string) string {
	fields := strings.ReplaceAll(t.fields, "{uses}", "coalesce((SELECT jsonb_agg(u.r) FROM (SELECT * FROM ("+strings.ReplaceAll(t.uses, "{id}", t.id())+") v (r) LIMIT 100) u), '[]')")
	return "SELECT to_jsonb(q) - '~key', q.\"~key\", q.id FROM (SELECT " + t.order + " AS \"~key\", " + fields + " FROM " + t.table + " x " + t.from + " WHERE " + where + tail + ") q"
}

// List gives a page, sorted by name or place.
func (t *Set[In, Out]) List(ctx context.Context, who audit.Actor, f Filter) (*Page[Out], error) {
	if err := Check(who.Viewer, "list"+plural(t.op)); err != nil {
		return nil, err
	}
	where, args, err := t.conditions(who.Viewer, f)
	if err != nil {
		return nil, err
	}
	p := &Page[Out]{Items: []Out{}}
	if err := t.s.db.QueryRow(ctx, "SELECT count(*) FROM "+t.table+" x "+t.from+" WHERE "+where, args).Scan(&p.Total); err != nil {
		return nil, explain(err, t.name(), nil)
	}
	if f.Cursor != "" {
		if args["key"], args["after"], err = readCursor(f.Cursor); err != nil {
			return nil, err
		}
		where += " AND ((" + t.order + ") COLLATE \"C\", " + t.id() + ") > (@key, @after::bigint)"
	}
	limit := f.Limit
	if limit < 1 || limit > maxPage {
		limit = usualPage
	}
	args["limit"] = limit + 1
	rows, err := t.s.db.Query(ctx, t.body(where, " ORDER BY ("+t.order+") COLLATE \"C\", "+t.id()+" LIMIT @limit"), args)
	if err != nil {
		return nil, explain(err, t.name(), nil)
	}
	var key, last string
	var id int64
	var raw []byte
	_, err = pgx.ForEachRow(rows, []any{&raw, &key, &id}, func() error {
		if len(p.Items) == limit {
			p.Next = "more"
			return nil
		}
		out, err := t.read(who.Viewer, raw)
		if err != nil {
			return err
		}
		p.Items = append(p.Items, *out)
		last = cursor(key, id)
		return nil
	})
	if p.Next != "" {
		p.Next = last
	}
	if err == nil && t.watched && !f.Logged {
		err = audit.Write(ctx, t.s.db, audit.Entry{Who: who, Action: audit.Viewed, Kind: t.kind, Name: f.Find})
	}
	if err == nil && t.listed != nil {
		err = t.listed(ctx, who, p.Items)
	}
	return p, err
}

func (t *Set[In, Out]) conditions(v model.Viewer, f Filter) (string, pgx.NamedArgs, error) {
	args, where := t.args(v), t.where()
	if !t.hard {
		switch f.State {
		case "", "on":
			where += " AND x.disabled_at IS NULL"
		case "disabled":
			where += " AND x.disabled_at IS NOT NULL"
		}
	}
	if err := plainSearch(f.Find); err != nil {
		return "", nil, err
	}
	if f.Find != "" {
		args["find"] = norm.NFC.String(f.Find) // as mistakes.text stores it
		found := `position(lower(@find::text COLLATE "pg_c_utf8") IN lower((` + t.find + `) COLLATE "pg_c_utf8")) > 0`
		if p, ok := ranges.Typed(f.Find); ok && t.around != "" {
			args["range"] = p
			found = "(" + found + " OR " + t.around + ")"
		}
		where += " AND " + found
	}
	for _, name := range slices.Sorted(maps.Keys(f.By)) {
		condition, ok := t.filters[name]
		if !ok {
			return "", nil, fmt.Errorf("a list of %s has no filter %s", plural(t.name()), name)
		}
		args[name] = f.By[name]
		where += " AND " + condition
	}
	return where, args, nil
}

func plainSearch(text string) error {
	var m mistakes
	if !plain(text) {
		m.add("find", badCharacter)
	}
	return m.problem()
}

func (t *Set[In, Out]) read(v model.Viewer, raw []byte) (*Out, error) {
	out := new(Out)
	if err := pgjson.Read(raw, out); err != nil {
		return nil, fmt.Errorf("a stored %s does not fit the contract: %w", t.name(), err)
	}
	if t.fix != nil {
		t.fix(v, out)
	}
	return out, nil
}

// Get reads one. One that the viewer may not see is not found.
func (t *Set[In, Out]) Get(ctx context.Context, who audit.Actor, id int64) (*Out, error) {
	if err := Check(who.Viewer, "get"+t.op); err != nil {
		return nil, err
	}
	out, err := t.one(ctx, t.s.db, who.Viewer, id)
	if err == nil && t.watched {
		err = audit.Write(ctx, t.s.db, audit.Entry{Who: who, Action: audit.Viewed, Kind: t.kind, ObjectID: strconv.FormatInt(id, 10)})
	}
	return out, err
}

func (t *Set[In, Out]) one(ctx context.Context, db querier, v model.Viewer, id int64) (*Out, error) {
	args := t.args(v)
	args["id"] = id
	var raw []byte
	if err := db.QueryRow(ctx, t.body(t.where()+" AND "+t.id()+" = @id", ""), args).Scan(&raw, nil, nil); err != nil {
		return nil, explain(err, t.name(), nil)
	}
	return t.read(v, raw)
}

// content gives the fields of In as they are stored, so without any secret. It goes to the audit and the history.
func (t *Set[In, Out]) content(out *Out) (map[string]any, error) {
	raw, err := json.Marshal(out)
	if err != nil {
		return nil, err
	}
	in := new(In)
	if err := json.Unmarshal(raw, in); err != nil {
		return nil, err
	}
	return fieldsOf(in)
}

func fieldsOf(v any) (map[string]any, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	var m map[string]any
	return m, json.Unmarshal(raw, &m)
}

// users gives what uses a thing.
func (t *Set[In, Out]) users(ctx context.Context, db querier, v model.Viewer, id int64) ([]apitypes.Ref, error) {
	if t.uses == "" {
		return nil, nil
	}
	args := t.args(v)
	args["id"] = id
	return list[apitypes.Ref](ctx, db, strings.ReplaceAll(t.uses, "{id}", "@id::bigint")+" LIMIT "+strconv.Itoa(maxUsers+1), args)
}

func plural(word string) string {
	if strings.HasSuffix(word, "y") {
		return word[:len(word)-1] + "ies"
	}
	return word + "s"
}

// list reads rows of one jsonb value.
func list[T any](ctx context.Context, db querier, sql string, args ...any) ([]T, error) {
	rows, err := db.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgjson.Row[T])
}

func cursor(key string, id int64) string {
	raw, _ := json.Marshal([]string{key, strconv.FormatInt(id, 10)}) // two strings
	return base64.RawURLEncoding.EncodeToString(raw)
}

func readCursor(text string) (key string, id int64, err error) {
	var parts []string
	raw, err := base64.RawURLEncoding.DecodeString(text)
	if err == nil {
		err = json.Unmarshal(raw, &parts)
	}
	if err == nil && len(parts) == 2 {
		if id, err = strconv.ParseInt(parts[1], 10, 64); err == nil {
			return parts[0], id, nil
		}
	}
	return "", 0, apitypes.BadCursor()
}
