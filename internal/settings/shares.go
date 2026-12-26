package settings

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/audit"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// shared is what the table share keeps of a view: the input, and the revisions of the groups and labels that it names.
type shared struct {
	apitypes.ShareInput
	Versions map[string]int64 `json:"versions"` // "group:101" to its revision
}

const (
	maxShares = 5000 // of one person, token or root
	shareCode = 8    // characters of 32 kinds: nobody finds one by trying, and the reader signs in anyway
)

var pagePath = regexp.MustCompile(`^/[A-Za-z0-9/_.-]{0,200}$`)

// CreateShare keeps a view behind a short code.
func (s *Store) CreateShare(ctx context.Context, who audit.Actor, token int64, in apitypes.ShareInput) (*apitypes.Share, error) {
	if err := Check(who.Viewer, "createShare"); err != nil {
		return nil, err
	}
	if !pagePath.MatchString(in.Page) || strings.Contains(in.Page, "//") {
		return nil, apitypes.Problem{Code: "invalid", Status: 400, Title: "The page is not one of flo.", Next: "Give its path, such as /explore."}
	}
	var n int
	if err := s.db.QueryRow(ctx, "SELECT count(*) FROM share WHERE actor = $1 AND account_id IS NOT DISTINCT FROM $2", who.Shown(), who.ID()).Scan(&n); err != nil {
		return nil, err
	}
	if n >= maxShares {
		return nil, notPossible(fmt.Sprintf("You have made %d links, and no more are allowed.", n), "Copy the address of the page instead. A link that nobody opens for a year goes by itself.")
	}
	if err := plainSearch(in.Focus.Search); err != nil {
		return nil, err
	}
	versions, err := s.versionsIn(ctx, in.Focus)
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(shared{in, versions})
	if err != nil {
		return nil, err
	}
	var by *int64
	if token != 0 {
		by = &token
	}
	for {
		code := strings.ToLower(rand.Text()[:shareCode])
		tag, err := s.db.Exec(ctx, "INSERT INTO share (code, account_id, token_id, actor, content) VALUES ($1, $2, $3, $4, $5) ON CONFLICT DO NOTHING", code, who.ID(), by, who.Shown(), raw)
		if err != nil {
			return nil, explain(err, "link", nil)
		}
		if tag.RowsAffected() == 1 {
			return s.OpenShare(ctx, who, code)
		}
	}
}

// OpenShare gives the view behind a code, with the groups and labels that changed since it was made.
func (s *Store) OpenShare(ctx context.Context, who audit.Actor, code string) (*apitypes.Share, error) {
	if err := Check(who.Viewer, "getShare"); err != nil {
		return nil, err
	}
	out := &apitypes.Share{Code: code, Url: "/s/" + code, Changed: []apitypes.Ref{}}
	var raw []byte
	err := s.db.QueryRow(ctx, "UPDATE share SET opened_at = now() WHERE code = $1 RETURNING actor, at, content", code).Scan(&out.By, &out.At, &raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, notFound("link")
	}
	if err != nil {
		return nil, err
	}
	var was shared
	if err := json.Unmarshal(raw, &was); err != nil {
		return nil, err
	}
	out.At, out.Page, out.Focus, out.Options, out.Exact = out.At.UTC(), was.Page, was.Focus, was.Options, was.Exact
	out.Hidden = !who.Role.Allows(model.Operator) && restricted(was.Focus.Search, was.Focus.Selection)
	if out.Hidden {
		out.Focus = apitypes.Focus{Time: was.Focus.Time} // the selection itself says what is watched
	}
	for key, revision := range was.Versions {
		kind, id, _ := strings.Cut(key, ":")
		changed, err := list[apitypes.Ref](ctx, s.db, "SELECT "+ref(kind, "o.id", "o.name", "NULL")+" FROM "+tableOf[kind]+" o WHERE o.id = $1::bigint AND (o.revision <> $2 OR o.deleted_at IS NOT NULL)", id, revision)
		if err != nil {
			return nil, err
		}
		out.Changed = append(out.Changed, changed...)
	}
	slices.SortFunc(out.Changed, func(a, b apitypes.Ref) int { return strings.Compare(a.Kind+a.Name, b.Kind+b.Name) })
	return out, nil
}

var tableOf = map[string]string{"group": "traffic_group", "label": "label"}

var inSearch = regexp.MustCompile(`(?i)\b(group|label):([^\s"]+)`)

// versionsIn gives the revisions of the groups and labels that a view names, by ID or in its search text.
func (s *Store) versionsIn(ctx context.Context, f apitypes.Focus) (map[string]int64, error) {
	out := map[string]int64{}
	note := func(kind, column string, value any) error {
		rows, err := s.db.Query(ctx, "SELECT id::bigint, revision::bigint FROM "+tableOf[kind]+" WHERE "+column+" = $1 AND deleted_at IS NULL", value)
		if err != nil {
			return err
		}
		var id, revision int64
		_, err = pgx.ForEachRow(rows, []any{&id, &revision}, func() error { out[kind+":"+strconv.FormatInt(id, 10)] = revision; return nil })
		return err
	}
	for _, t := range f.Selection {
		kind := t.Field[strings.LastIndex(t.Field, ".")+1:]
		if tableOf[kind] == "" {
			continue
		}
		for _, v := range t.Values {
			id, err := strconv.ParseInt(v, 10, 32)
			if err != nil {
				continue // a word that is no ID: the query layer refuses it
			}
			if err := note(kind, "id", id); err != nil {
				return nil, err
			}
		}
	}
	for _, m := range inSearch.FindAllStringSubmatch(f.Search, 50) {
		if err := note(strings.ToLower(m[1]), "slug", strings.ToLower(m[2])); err != nil {
			return nil, err
		}
	}
	return out, nil
}
