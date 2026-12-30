package imports

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/audit"
	"github.com/robert-patrick-texas/flo/internal/format"
	"github.com/robert-patrick-texas/flo/internal/jobs"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/pgjson"
	"github.com/robert-patrick-texas/flo/internal/settings"
)

// needAdmin refuses what only an admin may do. An operator imports labels only.
func needAdmin(who audit.Actor, operation, kind string) error {
	if err := settings.Check(who.Viewer, operation); err != nil {
		return err
	}
	if kind != "labels" && !who.Role.Allows(model.Admin) {
		return apitypes.Problem{Code: "refused", Status: http.StatusForbidden, Role: model.Admin, Title: "Your role imports labels only.", Next: "Ask an admin to import this file."}
	}
	return nil
}

// Create takes a file. flo-worker checks it within seconds: its state goes from checking to refused or planned.
func (i *Imports) Create(ctx context.Context, who audit.Actor, in apitypes.ImportInput) (*apitypes.Import, error) {
	kind := string(in.Kind)
	if err := needAdmin(who, "createImport", kind); err != nil {
		return nil, err
	}
	isFile := kind == hirdirKind || i.o.Files[kind] != nil
	switch _, isCSV := readers[kind]; {
	case !isCSV && !isFile:
		return nil, apitypes.Invalid("flo does not import files of this kind.", "Choose one of the kinds in the list.")
	case len(in.Content) > MaxFile:
		return nil, apitypes.Problem{Code: "too_large", Status: http.StatusRequestEntityTooLarge, Title: fmt.Sprintf("The file has more than %d MB.", MaxFile>>20), Next: "Cut it into parts."}
	case in.Name == "" || len(in.Name) > 200 || !utf8.ValidString(in.Name) || !settings.OneLine(in.Name):
		return nil, apitypes.Invalid("The name of the file is missing, or has a character that no name has.", "Give it another name, such as "+kind+".csv.")
	}
	source, err := i.sourceOf(ctx, who, kind, isFile)
	if err != nil {
		return nil, err
	}
	var id int64
	err = pgx.BeginFunc(ctx, i.o.DB, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, "INSERT INTO import (kind, source_id, name, content, replace, account_id, actor) VALUES ($1, $2, $3, $4, $5, $6, $7) RETURNING id", kind, source, in.Name, []byte(in.Content), in.Replace, who.ID(), who.Shown()).Scan(&id)
		if err == nil {
			_, err = tx.Exec(ctx, jobs.TrimImports)
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	return i.read(ctx, id)
}

// sourceOf gives the source that a file belongs to. A file of another tool belongs to the source of that kind, so that its values keep
// their rank. Without one, flo adds one that it never reads by itself.
func (i *Imports) sourceOf(ctx context.Context, who audit.Actor, kind string, isFile bool) (id int64, err error) {
	if !isFile {
		kind = "csv"
	}
	err = i.o.DB.QueryRow(ctx, "SELECT id FROM source WHERE kind = $1 AND deleted_at IS NULL ORDER BY id LIMIT 1", kind).Scan(&id)
	if !errors.Is(err, pgx.ErrNoRows) {
		return id, err
	}
	made, _, err := i.o.Store.Sources.Create(ctx, who, apitypes.SourceInput{Kind: apitypes.SourceInputKind(kind), Name: kind + " (files)", EveryMinutes: 1440, Enabled: true}, false)
	if err != nil {
		return 0, err
	}
	return made.Id, nil
}

const importFields = `SELECT to_jsonb(q) FROM (SELECT i.id, i.kind, i.name, jsonb_build_object('kind', 'source', 'id', s.id::text, 'name', s.name, 'detail', s.kind) AS source, i.state, i.needs_approval,
	i.plan, i.at, coalesce(a.name, i.actor, CASE WHEN i.kind = 'source' THEN 'flo' ELSE 'root' END) AS by, i.applied_at, i.settings_version, ` + hasFile + ` AS has_file FROM import i JOIN source s ON s.id = i.source_id LEFT JOIN account a ON a.id = i.account_id WHERE `

func (i *Imports) read(ctx context.Context, id int64) (*apitypes.Import, error) {
	rows, err := i.o.DB.Query(ctx, importFields+"i.id = $1) q", id)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectExactlyOneRow(rows, pgjson.Row[apitypes.Import])
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, apitypes.NotFound("import")
	}
	return &out, err
}

// Get reads one with its plan. For an operator one of another kind is not there.
func (i *Imports) Get(ctx context.Context, who audit.Actor, id int64) (*apitypes.Import, error) {
	if err := settings.Check(who.Viewer, "getImport"); err != nil {
		return nil, err
	}
	out, err := i.read(ctx, id)
	if err == nil && out.Kind != "labels" && !who.Role.Allows(model.Admin) {
		return nil, apitypes.NotFound("import")
	}
	return out, err
}

// List gives past imports without their plans, newest first.
func (i *Imports) List(ctx context.Context, who audit.Actor, kind, cursor string, limit int) (*apitypes.ImportList, error) {
	if err := settings.Check(who.Viewer, "listImports"); err != nil {
		return nil, err
	}
	if limit < 1 || limit > 1000 {
		limit = 200
	}
	before := int64(1) << 62
	if cursor != "" {
		n, err := strconv.ParseInt(cursor, 10, 64)
		if err != nil {
			return nil, apitypes.BadCursor()
		}
		before = n
	}
	out := &apitypes.ImportList{Items: []apitypes.Import{}}
	if err := i.o.DB.QueryRow(ctx, "SELECT count(*) FROM import WHERE $1 = '' OR kind = $1", kind).Scan(&out.Total); err != nil {
		return nil, err
	}
	rows, err := i.o.DB.Query(ctx, "SELECT i - 'plan' FROM ("+importFields+"($1 = '' OR i.kind = $1) AND i.id < $2 ORDER BY i.id DESC LIMIT $3) q) z (i)", kind, before, limit+1)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, pgjson.Row[apitypes.Import])
	if err != nil {
		return nil, err
	}
	if len(list) > limit {
		list = list[:limit]
		out.Next = strconv.FormatInt(list[limit-1].Id, 10)
	}
	out.Items = append(out.Items, list...)
	return out, nil
}

// waiting is an import as it stands in the table.
type waiting struct {
	id      int64
	kind    string
	from    origin
	content []byte
	replace bool
	state   string
	needs   string
	account *int64
}

func load(ctx context.Context, db interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}, id int64, tail string) (*waiting, error) {
	w := &waiting{id: id}
	var source string
	err := db.QueryRow(ctx, `SELECT i.kind, i.source_id, s.kind, s.name, i.name, i.content, i.replace, i.state, coalesce(i.needs_approval, ''), i.account_id
		FROM import i JOIN source s ON s.id = i.source_id WHERE i.id = $1`+tail, id).Scan(&w.kind, &w.from.source, &w.from.kind, &source, &w.from.name, &w.content, &w.replace, &w.state, &w.needs, &w.account)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, apitypes.NotFound("import")
	}
	if w.from.file = w.from.kind == "csv"; !w.from.file {
		w.from.name = source
	}
	w.from.csv = w.kind
	return w, err
}

// parse reads the content of an import: a CSV, a file of another tool, or what a source said when it was read.
func (i *Imports) parse(ctx context.Context, w *waiting) (*data, error) {
	if w.from.file {
		return readCSV(w.kind, w.content), nil
	}
	w.content = bytes.TrimPrefix(w.content, []byte("\ufeff")) // some editors write this mark, and JSON has no place for it
	if w.kind == hirdirKind {
		return readBundle(w.content)
	}
	if w.kind == sourceRun {
		in := new(stored)
		if err := json.Unmarshal(w.content, in, plainNumbers); err != nil {
			return nil, fmt.Errorf("what the source said is damaged: %w", err)
		}
		return in.data(), nil
	}
	in, err := i.o.Files[w.kind](ctx, w.content)
	if err != nil {
		return nil, err
	}
	return dataOf(in), nil
}

// hirdirKind is the kind of hirdir's bundle, as an import and as a source. vakrKind is a source only.
const (
	hirdirKind = "hirdir"
	vakrKind   = "vakr"
)

// sourceRun is the kind of an import that came from a run of a source, and not from a file.
const sourceRun = "source"

// check makes the plan of a file, and says whether it can be applied.
func (i *Imports) check(ctx context.Context, input []byte, _ func(float64)) (any, error) {
	var in struct {
		Import int64 `json:"import"`
	}
	if err := json.Unmarshal(input, &in); err != nil {
		return nil, err
	}
	w, err := load(ctx, i.o.DB, in.Import, "")
	if err != nil {
		return nil, err
	}
	if w.state != "checking" {
		return jobs.Result{Summary: "The file was checked already."}, nil
	}
	who, err := i.actor(ctx, w.account)
	if err != nil {
		return nil, err
	}
	d, err := i.parse(ctx, w)
	var plan *apitypes.ImportPlan
	if err == nil {
		var p *settings.Preview
		if plan, p, err = i.run(ctx, who, w.from, choice{replace: w.replace}, d, true, nil); p != nil {
			i.measure(ctx, p, &plan.Effect)
		}
	}
	if p, ok := errors.AsType[apitypes.Problem](err); ok && p.Status < 500 { // the whole file is wrong, and not one line
		plan, err = wrongFile(p.Text()), nil
	}
	if err != nil {
		return nil, err
	}
	state := "planned"
	if len(plan.Mistakes) > 0 {
		state = "refused"
	}
	if err := i.save(ctx, w.id, state, plan); err != nil {
		return nil, err
	}
	return jobs.Result{Summary: fmt.Sprintf("%s: %d to add, %d to change, %d to remove, %s.", w.from.name, plan.Added, plan.Changed, plan.Removed, format.Plural(len(plan.Mistakes), "mistake"))}, nil
}

// wrongFile is the plan of a file that cannot be read at all.
func wrongFile(why string) *apitypes.ImportPlan {
	plan := newPlan()
	plan.Mistakes = []apitypes.FieldProblem{{Field: "file", Message: why}}
	plan.Effect.Summary = "Nothing changes."
	return plan
}

func (i *Imports) save(ctx context.Context, id int64, state string, plan *apitypes.ImportPlan) error {
	raw, err := json.Marshal(plan)
	if err != nil {
		return err
	}
	_, err = i.o.DB.Exec(ctx, "UPDATE import SET state = $2, plan = $3, needs_approval = nullif($4, '') WHERE id = $1 AND state = 'checking'", id, state, raw, plan.Effect.NeedsApproval)
	return err
}

// actor gives the person who brought a file, with the role of today. Without an account it was root or a token, and those that may
// import are admins.
func (i *Imports) actor(ctx context.Context, account *int64) (audit.Actor, error) {
	if account == nil {
		return audit.System, nil
	}
	who := audit.Actor{Viewer: model.Viewer{Key: "account:" + strconv.FormatInt(*account, 10), Account: *account}}
	err := i.o.DB.QueryRow(ctx, "SELECT name, role FROM account WHERE id = $1 AND deleted_at IS NULL AND disabled_at IS NULL", *account).Scan(&who.Name, &who.Role)
	if errors.Is(err, pgx.ErrNoRows) {
		return who, apitypes.NotPossible("The account that brought this file is gone or disabled.", "Import the file again with another account.")
	}
	return who, err
}

// Apply does what the plan says. The data may have changed since then, so the plan is made again, and the stored one becomes that of
// what was done. A mistake that is new refuses it.
func (i *Imports) Apply(ctx context.Context, who audit.Actor, id int64, ch apitypes.ImportChoice) (*apitypes.Import, error) {
	w, err := load(ctx, i.o.DB, id, "")
	if err != nil {
		return nil, err
	}
	if err := needAdmin(who, "applyImport", w.kind); err != nil {
		return nil, err
	}
	if w.needs != "" && !who.Role.Allows(model.Admin) {
		return nil, apitypes.Problem{Code: "refused", Status: http.StatusForbidden, Role: model.Admin, Title: "This import waits for an admin. " + w.needs, Next: "Ask an admin to apply it."}
	}
	if w.state != "planned" {
		return nil, notPlanned(w.state)
	}
	d, err := i.parse(ctx, w)
	if err != nil {
		return nil, err
	}
	plan, _, err := i.run(ctx, who, w.from, choice{replace: w.replace, edits: ch.ReplaceEdits}, d, false, func(ctx context.Context, tx *settings.Tx) error {
		made(tx, &id)
		tag, err := tx.Exec(ctx, "UPDATE import SET state = 'applied', applied_at = now() WHERE id = $1 AND state = 'planned'", id)
		if err == nil && tag.RowsAffected() == 0 {
			return notPlanned("applied")
		}
		if err == nil { // a source without an address has no other runs than its files
			_, err = tx.Exec(ctx, "UPDATE source SET last_run_at = now(), last_good_at = now() WHERE id = $1 AND address = ''", w.from.source)
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	if len(plan.Mistakes) > 0 {
		return nil, apitypes.Problem{Code: "not_possible", Status: http.StatusUnprocessableEntity, Title: "The data in flo has changed since the check, and the import does not fit it any more.", Next: "Check the file again.",
			Fields: slices.Clone(plan.Mistakes[:min(len(plan.Mistakes), 100)])}
	}
	ctx = context.WithoutCancel(ctx) // it is applied, also when the browser has gone away
	was, err := i.read(ctx, id)
	if err != nil {
		return nil, err
	}
	plan.Effect.BytesDay, plan.Effect.ShareDay, plan.Effect.RecordsChanged = was.Plan.Effect.BytesDay, was.Plan.Effect.ShareDay, was.Plan.Effect.RecordsChanged // the check measured them
	if err := i.done(ctx, id, plan); err != nil {
		return nil, err
	}
	return i.read(ctx, id)
}

// made keeps the version of the settings that an import makes, in the same transaction: RollBack needs it.
func made(tx *settings.Tx, id *int64) {
	tx.AtEnd(func(ctx context.Context, version uint32) error {
		_, err := tx.Exec(ctx, "UPDATE import SET settings_version = nullif($2, 0) WHERE id = $1", *id, int64(version))
		return err
	})
}

// done writes down what was done.
func (i *Imports) done(ctx context.Context, id int64, plan *apitypes.ImportPlan) error {
	raw, err := json.Marshal(plan)
	if err != nil {
		return err
	}
	_, err = i.o.DB.Exec(context.WithoutCancel(ctx), "UPDATE import SET plan = $2 WHERE id = $1", id, raw)
	return err
}

func notPlanned(state string) error {
	word := map[string]string{"checking": "is still being checked", "refused": "has mistakes", "applied": "was applied already", "rolled-back": "was taken back", "dropped": "is out of date: there is a newer one"}[state]
	return apitypes.Problem{Code: "not_planned", Status: http.StatusConflict, Title: "This import " + word + ".", Next: "Open it again and look at its state."}
}

// RollBack takes an import back: the settings get the content of the version before it. That is refused when a person or another import
// has changed something since, because that would go too.
func (i *Imports) RollBack(ctx context.Context, who audit.Actor, id int64) (*apitypes.Import, error) {
	if err := settings.Check(who.Viewer, "rollBackImport"); err != nil {
		return nil, err
	}
	var version *int64
	var state, kind string
	err := i.o.DB.QueryRow(ctx, "SELECT settings_version, state, kind FROM import WHERE id = $1", id).Scan(&version, &state, &kind)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, apitypes.NotFound("import")
	}
	if err != nil {
		return nil, err
	}
	if state != "applied" {
		return nil, apitypes.Problem{Code: "not_applied", Status: http.StatusConflict, Title: "Only an import that was applied can be taken back.", Next: "Open it again and look at its state."}
	}
	if version == nil {
		return nil, apitypes.Problem{Code: "not_possible", Status: http.StatusConflict, Title: "This import made no new version of the settings, so there is none to go back to.", Next: "Correct what it changed on the page of each thing. Published servers, names of hosts and AS data are such things."}
	}
	var later, before *int64
	err = i.o.DB.QueryRow(ctx, `SELECT (SELECT min(v.version) FROM settings_version v WHERE v.version > $1 AND (v.actor <> $2 OR EXISTS (SELECT FROM import i WHERE i.settings_version = v.version))),
		(SELECT max(version) FROM settings_version WHERE version < $1 AND source IS NOT NULL)`, *version, audit.System.Shown()).Scan(&later, &before)
	if err != nil {
		return nil, err
	}
	if later != nil {
		return nil, apitypes.Problem{Code: "changed_since", Status: http.StatusConflict, Title: fmt.Sprintf("Something else has changed since then, with version %d of the settings, and would go too.", *later),
			Next: "Correct single things on their pages. Or go back to an older version in the list Versions of the page Settings, under Admin: that takes everything since then back."}
	}
	if before == nil {
		return nil, apitypes.Problem{Code: "not_possible", Status: http.StatusConflict, Title: "The version before this import is not stored any more.", Next: "Correct what it changed on the page of each thing."}
	}
	if _, err := i.o.Store.Restore(ctx, who, uint32(*before), false); err != nil {
		return nil, err
	}
	if _, err := i.o.DB.Exec(context.WithoutCancel(ctx), "UPDATE import SET state = 'rolled-back' WHERE id = $1", id); err != nil {
		return nil, err
	}
	return i.read(ctx, id)
}
