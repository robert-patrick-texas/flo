package auth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/netip"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/audit"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/settings"
)

// tokenPrefix makes a token easy to find in a file where it does not belong.
const tokenPrefix = "flo_"

const (
	maxTokens    = 500 // that are in use
	maxTokenDays = 365
)

const tokenRows = `SELECT to_jsonb(q) FROM (SELECT t.id, t.kind, t.name, t.role, t.created_at, coalesce(a.name, 'root') AS created_by, t.expires_at, t.last_used_at,
	CASE WHEN d.id IS NOT NULL THEN jsonb_build_object('kind', 'dashboard', 'id', d.id::text, 'name', d.name) END AS dashboard
	FROM token t LEFT JOIN account a ON a.id = t.created_by LEFT JOIN dashboard d ON d.id = t.dashboard_id WHERE t.deleted_at IS NULL`

// Tokens lists the tokens, also those that have expired: an admin then sees why a script stopped.
func (a *Auth) Tokens(ctx context.Context, who audit.Actor) ([]apitypes.Token, error) {
	if err := settings.Check(who.Viewer, "listTokens"); err != nil {
		return nil, err
	}
	rows, err := a.db.Query(ctx, tokenRows+" ORDER BY t.name, t.id LIMIT 1000) q")
	if err != nil {
		return nil, err
	}
	return pgx.AppendRows([]apitypes.Token{}, rows, token)
}

func token(row pgx.CollectableRow) (t apitypes.Token, err error) {
	var raw []byte
	if err = row.Scan(&raw); err == nil {
		err = json.Unmarshal(raw, &t)
	}
	t.CreatedAt, t.ExpiresAt = t.CreatedAt.UTC(), t.ExpiresAt.UTC() // PostgreSQL writes them in the zone of the connection
	if !t.LastUsedAt.IsZero() {
		t.LastUsedAt = t.LastUsedAt.UTC()
	}
	return t, err
}

// checkToken gives the dashboard of a display token.
func checkToken(in *apitypes.TokenInput) (dashboard *int64, err error) {
	p := apitypes.Problem{Code: "invalid", Status: http.StatusBadRequest, Title: "The request has a mistake.", Next: "Correct the fields that are named."}
	bad := func(field, message string) {
		p.Fields = append(p.Fields, apitypes.FieldProblem{Field: field, Message: message})
	}
	in.Name = strings.TrimSpace(in.Name)
	if n := len([]rune(in.Name)); n < 1 || n > 120 {
		bad("name", "has 1 to 120 characters")
	}
	if strings.ContainsRune(in.Name, 0) {
		bad("name", "holds a control character")
	}
	if in.Days < 1 || in.Days > maxTokenDays {
		bad("days", fmt.Sprintf("is from 1 to %d", maxTokenDays))
	}
	switch in.Kind {
	case "service":
		if !in.Role.Allows(model.ReadOnly) {
			bad("role", "is read-only, operator or admin")
		}
	case "display":
		in.Role, dashboard = model.ReadOnly, &in.DashboardId
	default:
		bad("kind", "is service or display")
	}
	if len(p.Fields) > 0 {
		return nil, p
	}
	return dashboard, nil
}

// NewToken makes one. Its secret is shown now and never again.
func (a *Auth) NewToken(ctx context.Context, who audit.Actor, in apitypes.TokenInput) (*apitypes.NewToken, error) {
	if err := settings.Check(who.Viewer, "createToken"); err != nil {
		return nil, err
	}
	dashboard, err := checkToken(&in)
	if err != nil {
		return nil, err
	}
	out := &apitypes.NewToken{Secret: secretText(tokenPrefix)}
	err = pgx.BeginFunc(ctx, a.db, func(tx pgx.Tx) error {
		now := a.now()
		var used int
		var shared bool
		if err := tx.QueryRow(ctx, "SELECT (SELECT count(*) FROM token WHERE deleted_at IS NULL AND expires_at > $1), EXISTS (SELECT FROM dashboard WHERE id = $2 AND deleted_at IS NULL AND (shared OR key IS NOT NULL))", now, dashboard).Scan(&used, &shared); err != nil {
			return err
		}
		if used >= maxTokens {
			return apitypes.Problem{Code: "not_possible", Status: http.StatusUnprocessableEntity, Title: fmt.Sprintf("There are %d tokens already.", used), Next: "End those that nobody uses."}
		}
		if dashboard != nil && !shared {
			return apitypes.Problem{Code: "not_possible", Status: http.StatusUnprocessableEntity, Title: "A wall screen shows a shared dashboard, and this is none.", Next: "Share the dashboard first."}
		}
		var id int64
		err := tx.QueryRow(ctx, "INSERT INTO token (kind, name, role, token_hash, dashboard_id, expires_at, created_at, created_by, updated_by) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $8) RETURNING id",
			string(in.Kind), in.Name, string(in.Role), hashOf(out.Secret), dashboard, now.AddDate(0, 0, int(in.Days)), now, who.ID()).Scan(&id)
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, tokenRows+" AND t.id = $1) q", id)
		if err != nil {
			return err
		}
		if out.Token, err = pgx.CollectExactlyOneRow(rows, token); err != nil {
			return err
		}
		return audit.Write(ctx, tx, audit.Entry{Who: who, Action: audit.Created, Kind: "token", ObjectID: objectID(id), Name: in.Name,
			After: map[string]any{"kind": in.Kind, "role": in.Role, "expires_at": out.Token.ExpiresAt}})
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// EndToken stops a token at once, with the wall screens that it opened.
func (a *Auth) EndToken(ctx context.Context, who audit.Actor, id int64) error {
	if err := settings.Check(who.Viewer, "deleteToken"); err != nil {
		return err
	}
	return pgx.BeginFunc(ctx, a.db, func(tx pgx.Tx) error {
		var name string
		err := tx.QueryRow(ctx, "UPDATE token SET deleted_at = $2, updated_at = $2, updated_by = $3 WHERE id = $1 AND deleted_at IS NULL RETURNING name", id, a.now(), who.ID()).Scan(&name)
		if errors.Is(err, pgx.ErrNoRows) {
			return apitypes.Problem{Code: "not_found", Status: http.StatusNotFound, Title: "There is no such token.", Next: "Look in the list. It may have ended."}
		}
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "DELETE FROM session WHERE display_token_id = $1", id); err != nil {
			return err
		}
		return audit.Write(ctx, tx, audit.Entry{Who: who, Action: audit.Deleted, Kind: "token", ObjectID: objectID(id), Name: name})
	})
}

// Bearer gives who has a token.
func (a *Auth) Bearer(ctx context.Context, secret string) (*Identity, error) {
	who, _, err := a.token(ctx, secret, "")
	return who, err
}

func (a *Auth) token(ctx context.Context, secret, kind string) (*Identity, int64, error) {
	if !strings.HasPrefix(secret, tokenPrefix) {
		return nil, 0, notSignedIn()
	}
	now, who := a.now(), &Identity{}
	var id int64
	var is string
	var used *time.Time
	var dashboard *int64
	err := a.db.QueryRow(ctx, "SELECT id, kind, name, role, expires_at, last_used_at, dashboard_id FROM token WHERE token_hash = $1 AND expires_at > $2 AND deleted_at IS NULL AND disabled_at IS NULL AND ($3 = '' OR kind = $3)", hashOf(secret), now, kind).
		Scan(&id, &is, &who.Me.Name, &who.Me.Role, &who.Me.ExpiresAt, &used, &dashboard)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, 0, notSignedIn()
	}
	if err != nil {
		return nil, 0, fmt.Errorf("the settings database does not answer: %w", err)
	}
	if used == nil || now.Sub(*used) > seenEvery {
		if _, err := a.db.Exec(ctx, "UPDATE token SET last_used_at = $2 WHERE id = $1", id, now); err != nil {
			return nil, 0, err
		}
	}
	who.Me.Display = is == "display"
	who.finish(&id, dashboard)
	return who, id, nil
}

// SignInDisplay opens a wall screen with its token, and gives a cookie that lasts as long as the token. A wall screen has
// nobody who could sign in again, so it does not end when nothing happens.
func (a *Auth) SignInDisplay(ctx context.Context, in apitypes.DisplaySignIn, address netip.Addr) (string, *Identity, error) {
	who, id, err := a.token(ctx, in.Token, "display")
	if err != nil {
		return "", nil, err
	}
	cookie, now := secretText(""), a.now()
	err = pgx.BeginFunc(ctx, a.db, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "DELETE FROM session WHERE display_token_id = $1 AND token_hash IN (SELECT token_hash FROM session WHERE display_token_id = $1 ORDER BY seen_at DESC OFFSET $2)", id, maxSessions-1); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "INSERT INTO session (token_hash, display_token_id, created_at, seen_at, expires_at) VALUES ($1, $2, $3, $3, $4)", hashOf(cookie), id, now, who.Me.ExpiresAt); err != nil {
			return err
		}
		return audit.Write(ctx, tx, audit.Entry{Who: audit.Actor{Viewer: who.Viewer, Address: address}, Action: audit.SignedIn, Kind: "token", ObjectID: objectID(id), Name: who.Name})
	})
	if err != nil {
		return "", nil, err
	}
	who, err = a.Cookie(ctx, cookie)
	return cookie, who, err
}
