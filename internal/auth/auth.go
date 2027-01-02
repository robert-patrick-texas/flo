package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"net/netip"
	"strings"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/audit"
	"github.com/robert-patrick-texas/flo/internal/config"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/ranges"
	"github.com/robert-patrick-texas/flo/internal/settings"
)

// Limits are the options auth.* in force.
type Limits struct {
	Idle, Lifetime time.Duration
	PasswordLength int
	WaitAfter      int
	LongestWait    time.Duration
	Trusted        []netip.Prefix // sources that never wait
}

// LimitsFrom reads the options.
func LimitsFrom(c *config.Config) Limits {
	return Limits{Trusted: ranges.Prefixes(c.List("auth.trusted_sources")...), Idle: c.Duration("auth.idle_timeout"), Lifetime: c.Duration("auth.lifetime"), PasswordLength: c.Int("auth.password_length"),
		WaitAfter: c.Int("auth.wait_after"), LongestWait: c.Duration("auth.longest_wait")}
}

// Auth is safe for several goroutines.
type Auth struct {
	db        *pgxpool.Pool
	limits    func() Limits // called each time: a reload changes them
	now       func() time.Time
	passwords *passwords
	tries     atomic.Uint64
}

// New makes one. It takes some tens of milliseconds, for a hash that stands in for unknown names.
func New(db *pgxpool.Pool, limits func() Limits) *Auth {
	return &Auth{db: db, limits: limits, now: time.Now, passwords: newPasswords(usual)}
}

// NewForTests is New with a hash that costs nothing, and so protects nothing. Hundreds of tests sign people in and are about something else: the
// real hash would be most of their work. TestNoProgramHasTheCheapHash holds that only tests call this.
func NewForTests(db *pgxpool.Pool, limits func() Limits) *Auth {
	return &Auth{db: db, limits: limits, now: time.Now, passwords: newPasswords(cost{memory: 64, passes: 1, threads: 1})}
}

// Root is who uses the socket on the server itself.
var Root = model.Viewer{Key: "root", Name: "root", Role: model.Admin}

// Identity is who sent a request.
type Identity struct {
	model.Viewer
	Me      apitypes.Me
	session []byte // the hash of its secret. nil: a token
}

// Session says that somebody signed in for it. A token and root have no session.
func (i *Identity) Session() bool { return i.session != nil }

// sessionPrefix tells the secret of a session from a token, and makes both easy to find in a file where they do not belong.
const sessionPrefix = "flo-session_"

// secretText makes the secret of a session or a token: 256 bits that nobody can guess.
func secretText(prefix string) string {
	raw := make([]byte, 32)
	_, _ = rand.Read(raw) // it never fails
	return prefix + base64.RawURLEncoding.EncodeToString(raw)
}

// hashOf is what is stored of a secret. They are random, so one round of SHA-256 is enough.
func hashOf(text string) []byte {
	sum := sha256.Sum256([]byte(text))
	return sum[:]
}

func notSignedIn() error {
	return apitypes.Problem{Code: "not_signed_in", Status: http.StatusUnauthorized, Title: "You are not signed in.", Next: "Sign in, or give a token."}
}

// wrong is one answer for an unknown name, a wrong password and a disabled account. The audit says which one it was.
func wrong() error {
	return apitypes.Problem{Code: "wrong_sign_in", Status: http.StatusUnauthorized, Title: "The name or the password is wrong.", Next: "Try again. An admin can set a new password."}
}

const maxSessions = 20 // of one account. The oldest end first

// SignIn checks a name and a password, and gives the secret of a new session. old is the one that the browser had: that session ends.
func (a *Auth) SignIn(ctx context.Context, in apitypes.SignIn, address netip.Addr, old string) (secret string, who *Identity, err error) {
	done, err := a.passwords.turn(ctx)
	if err != nil {
		return "", nil, err
	}
	defer done()
	if !utf8.ValidString(in.SignIn) || strings.ContainsRune(in.SignIn, 0) {
		in.SignIn = "" // PostgreSQL takes no such text, and nobody has such a name
	}
	name := nameKey(in.SignIn)
	if err := a.count(ctx, name, address); err != nil {
		return "", nil, err
	}
	var id int64
	var shown, stored string
	var disabled bool
	err = a.db.QueryRow(ctx, "SELECT id, name, password_hash, disabled_at IS NOT NULL FROM account WHERE sign_in = lower(btrim($1) COLLATE \"C\") AND deleted_at IS NULL", in.SignIn).Scan(&id, &shown, &stored, &disabled)
	unknown := errors.Is(err, pgx.ErrNoRows)
	if err != nil && !unknown {
		return "", nil, fmt.Errorf("the settings database does not answer: %w", err)
	}
	check, why := stored, ""
	switch {
	case unknown:
		check, why, shown = a.passwords.dummy, "unknown name", "unknown name"
	case stored == settings.NoPassword:
		check, why = a.passwords.dummy, "no password yet"
	case disabled:
		why = "disabled account"
	}
	if len(in.Password) > 4*maxPassword { // an account that nobody has can have such a password
		in.Password, check = "", a.passwords.dummy
	}
	ok, outdated, err := a.passwords.fits(check, in.Password)
	if err != nil {
		return "", nil, err
	}
	actor := audit.Actor{Viewer: model.Viewer{Account: id, Name: shown}, Address: address}
	if !ok || why != "" {
		if why == "" {
			why = "wrong password"
		}
		actor.Reason = why
		if err := audit.Write(ctx, a.db, audit.Entry{Who: actor, Action: audit.SignInFailed, Kind: "account", ObjectID: objectID(id), Name: shown}); err != nil {
			return "", nil, err
		}
		return "", nil, wrong()
	}
	fresh := stored
	if outdated {
		fresh = a.passwords.hash(in.Password)
	}
	secret, err = a.begin(ctx, actor, name, stored, fresh, old)
	if err != nil {
		return "", nil, err
	}
	who, err = a.Session(ctx, secret, true)
	return secret, who, err
}

func objectID(id int64) string {
	if id == 0 {
		return ""
	}
	return fmt.Sprint(id)
}

// begin starts the session, in one transaction with what else a good sign-in changes. An account that was disabled or got
// another password while this one was checked is refused.
func (a *Auth) begin(ctx context.Context, who audit.Actor, name, stored, fresh, old string) (string, error) {
	secret, now, l := secretText(sessionPrefix), a.now(), a.limits()
	err := pgx.BeginFunc(ctx, a.db, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, "UPDATE account SET last_sign_in = $2, password_hash = $4 WHERE id = $1 AND password_hash = $3 AND disabled_at IS NULL AND deleted_at IS NULL", who.Account, now, stored, fresh)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return wrong()
		}
		if err := cleared(ctx, tx, name, who.Address); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM session WHERE token_hash = $2 OR account_id = $1 AND (expires_at <= $3 OR seen_at <= $4 OR token_hash IN
			(SELECT token_hash FROM session WHERE account_id = $1 ORDER BY created_at DESC OFFSET $5))`, who.Account, hashOf(old), now, now.Add(-l.Idle), maxSessions-1); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "INSERT INTO session (token_hash, account_id, created_at, seen_at, expires_at) VALUES ($1, $2, $3, $3, $4)", hashOf(secret), who.Account, now, now.Add(l.Lifetime)); err != nil {
			return err
		}
		return audit.Write(ctx, tx, audit.Entry{Who: who, Action: audit.SignedIn, Kind: "account", ObjectID: objectID(who.Account), Name: who.Name})
	})
	return secret, err
}

// seenEvery is how exact the time of the last use of a session or a token is.
const seenEvery = time.Minute

// Who gives who has a secret: that of a session, or a token.
func (a *Auth) Who(ctx context.Context, secret string, used bool) (*Identity, error) {
	if strings.HasPrefix(secret, sessionPrefix) {
		return a.Session(ctx, secret, used)
	}
	return a.Bearer(ctx, secret)
}

// Session gives who has a session. The role is that of the account now, not that of the sign-in. used: the person asks for something, so
// the idle time begins again.
func (a *Auth) Session(ctx context.Context, secret string, used bool) (*Identity, error) {
	if secret == "" {
		return nil, notSignedIn()
	}
	hash, now, l := hashOf(secret), a.now(), a.limits()
	who := &Identity{session: hash}
	var seen time.Time
	var token, dashboard *int64
	err := a.db.QueryRow(ctx, `SELECT coalesce(a.id, 0), coalesce(a.sign_in, ''), coalesce(a.name, t.name), coalesce(a.role, 'read-only'), coalesce(a.must_change, false), s.expires_at, s.seen_at, t.id, t.dashboard_id
		FROM session s LEFT JOIN account a ON a.id = s.account_id LEFT JOIN token t ON t.id = s.display_token_id
		WHERE s.token_hash = $1 AND s.expires_at > $2 AND CASE WHEN s.account_id IS NULL THEN t.deleted_at IS NULL AND t.expires_at > $2 ELSE s.seen_at > $3 AND a.disabled_at IS NULL AND a.deleted_at IS NULL END`,
		hash, now, now.Add(-l.Idle)).Scan(&who.Me.Id, &who.Me.SignIn, &who.Me.Name, &who.Me.Role, &who.Me.MustChange, &who.Me.ExpiresAt, &seen, &token, &dashboard)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, notSignedIn()
	}
	if err != nil {
		return nil, fmt.Errorf("the settings database does not answer: %w", err)
	}
	if used && now.Sub(seen) > min(seenEvery, l.Idle/5) {
		// A database that takes no changes, such as a standby, locks nobody out: the session is good until its idle time ends.
		_, _ = a.db.Exec(ctx, "UPDATE session SET seen_at = $2 WHERE token_hash = $1", hash, now)
	}
	who.Me.ExpiresAt = who.Me.ExpiresAt.UTC()
	who.finish(token, dashboard)
	return who, nil
}

func (i *Identity) finish(token, dashboard *int64) {
	key := fmt.Sprintf("account:%d", i.Me.Id)
	if token != nil {
		key = fmt.Sprintf("token:%d", *token)
	}
	if dashboard != nil {
		i.Me.DashboardId = *dashboard
	}
	i.Me.Display = token != nil && i.session != nil || i.Me.Display
	i.Viewer = model.Viewer{Key: key, Account: i.Me.Id, Name: i.Me.Name, Role: i.Me.Role}
}

// SignOut ends the session of a request.
func (a *Auth) SignOut(ctx context.Context, who *Identity) error {
	_, err := a.db.Exec(ctx, "DELETE FROM session WHERE token_hash = $1", who.session)
	return err
}

// ChangePassword is for a person who knows the old one. It ends the other sessions of the person.
func (a *Auth) ChangePassword(ctx context.Context, who *Identity, address netip.Addr, in apitypes.PasswordChange) error {
	if who.Account == 0 {
		return apitypes.NotPossible("A token has no password.", "Sign in with an account.")
	}
	done, err := a.passwords.turn(ctx)
	if err != nil {
		return err
	}
	defer done()
	// A stolen session must not become a way to guess the password.
	name := nameKey(who.Me.SignIn)
	if err := a.count(ctx, name, address); err != nil {
		return err
	}
	var stored string
	if err := a.db.QueryRow(ctx, "SELECT password_hash FROM account WHERE id = $1", who.Account).Scan(&stored); err != nil {
		return err
	}
	if ok, _, err := a.passwords.fits(stored, in.Old); err != nil || !ok {
		return apitypes.Invalid("The old password is wrong.", "Type it again.", apitypes.FieldProblem{Field: "old", Message: "is wrong"})
	}
	if err := pgx.BeginFunc(ctx, a.db, func(tx pgx.Tx) error { return cleared(ctx, tx, name, address) }); err != nil { // it was no guess
		return err
	}
	if err := refuseWeak("new", in.New, who.Me.SignIn, a.limits().PasswordLength); err != nil {
		return err
	}
	if in.New == in.Old {
		return apitypes.Invalid("The new password is the old one.", "Choose another one.")
	}
	return a.store(ctx, audit.Actor{Viewer: who.Viewer, Address: address}, who.Account, in.New, false, who.session, &stored)
}

// SetPassword is for an admin, and for flo user on the server. It ends all sessions of the account.
func (a *Auth) SetPassword(ctx context.Context, who audit.Actor, id int64, in apitypes.NewPassword) error {
	if err := settings.Check(who.Viewer, "setPassword"); err != nil {
		return err
	}
	var signIn string
	err := a.db.QueryRow(ctx, "SELECT sign_in FROM account WHERE id = $1 AND deleted_at IS NULL", id).Scan(&signIn)
	if errors.Is(err, pgx.ErrNoRows) {
		return apitypes.NotFound("account")
	}
	if err != nil {
		return err
	}
	if err := NewPassword(in.Password, signIn, a.limits().PasswordLength); err != nil {
		return err
	}
	done, err := a.passwords.turn(ctx)
	if err != nil {
		return err
	}
	defer done()
	return a.store(ctx, who, id, in.Password, in.MustChange, nil, nil)
}

// store writes a new password and ends the sessions but one. checked is the hash that the old password was checked with: when
// another password came in the meantime, that one stays. nil: whatever is there goes.
func (a *Auth) store(ctx context.Context, who audit.Actor, id int64, password string, mustChange bool, but []byte, checked *string) error {
	hash := a.passwords.hash(password)
	return pgx.BeginFunc(ctx, a.db, func(tx pgx.Tx) error {
		var name string
		err := tx.QueryRow(ctx, "UPDATE account SET password_hash = $2, password_changed_at = $3, must_change = $4 WHERE id = $1 AND password_hash = coalesce($5, password_hash) RETURNING name", id, hash, a.now(), mustChange, checked).Scan(&name)
		if errors.Is(err, pgx.ErrNoRows) {
			return apitypes.Problem{Code: "wrong_revision", Status: http.StatusConflict, Title: "Your account got another password while you changed it.", Next: "Sign in with that one. An admin may have set it."}
		}
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "DELETE FROM session WHERE account_id = $1 AND token_hash IS DISTINCT FROM $2", id, but); err != nil {
			return err
		}
		return audit.Write(ctx, tx, audit.Entry{Who: who, Action: audit.Changed, Kind: "account", ObjectID: objectID(id), Name: name, After: map[string]any{"password": "a new one"}})
	})
}
