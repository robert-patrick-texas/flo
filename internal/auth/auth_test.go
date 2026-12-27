package auth

import (
	"context"
	"errors"
	"net/netip"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/audit"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/settings"
	"github.com/robert-patrick-texas/flo/internal/testdb"
)

const password = "four words not together"

var (
	desk  = netip.MustParseAddr("192.0.2.25")
	other = netip.MustParseAddr("192.0.2.26")
	root  = audit.Actor{Viewer: Root}
)

// benches is how many tests work at the same time: the server allows 100 connections to all projects.
var benches = make(chan struct{}, 4)

type bench struct {
	*Auth
	t     *testing.T
	store *settings.Store
	clock *model.TestClock
	id    int64 // example-operator
}

func newBench(t *testing.T) *bench {
	t.Helper()
	t.Parallel()
	benches <- struct{}{}
	t.Cleanup(func() { <-benches })
	db := testdb.Postgres(t)
	b := &bench{t: t, clock: new(model.TestClock), store: settings.New(db, settings.Options{Directory: t.TempDir()})}
	b.clock.Set(time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC))
	b.Auth = New(db, func() Limits {
		return Limits{Idle: 30 * time.Minute, Lifetime: 12 * time.Hour, PasswordLength: 15, WaitAfter: 5, LongestWait: 30 * time.Second}
	})
	b.now, b.passwords = b.clock.Now, newPasswords(cost{memory: 64, passes: 1, threads: 1})
	b.id = b.account("example-operator", model.Operator)
	return b
}

func (b *bench) account(name string, role apitypes.AccountRole) int64 {
	b.t.Helper()
	a, _, err := b.store.Accounts.Create(b.t.Context(), root, apitypes.AccountInput{SignIn: name, Name: "Example " + name, Role: role, Enabled: true}, false)
	must(b.t, err)
	must(b.t, b.SetPassword(b.t.Context(), root, a.Id, apitypes.NewPassword{Password: password}))
	return a.Id
}

func must(t testing.TB, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func word(err error) string {
	if p, ok := errors.AsType[apitypes.Problem](err); ok {
		return p.Code
	}
	if err != nil {
		return err.Error()
	}
	return ""
}

func (b *bench) try(name, password string, from netip.Addr) (string, *Identity, error) {
	return b.SignIn(b.t.Context(), apitypes.SignIn{SignIn: name, Password: password}, from, "")
}

func (b *bench) signedIn() (string, *Identity) {
	b.t.Helper()
	cookie, who, err := b.try("example-operator", password, desk)
	must(b.t, err)
	return cookie, who
}

func (b *bench) wantCookie(cookie, code, when string) *Identity {
	b.t.Helper()
	who, err := b.Cookie(b.t.Context(), cookie)
	if word(err) != code {
		b.t.Errorf("%s: %v, want %q", when, err, code)
	}
	return who
}

func (b *bench) count(sql string, args ...any) (n int) {
	b.t.Helper()
	must(b.t, b.db.QueryRow(b.t.Context(), sql, args...).Scan(&n))
	return n
}

func TestSignIn(t *testing.T) {
	b := newBench(t)
	cookie, who, err := b.try(" Example-Operator ", password, desk)
	must(t, err)
	if who.Role != model.Operator || who.Account != b.id || who.Me.SignIn != "example-operator" || !who.Session() || who.Me.Display || who.Me.MustChange || CheckCSRF(cookie, who.Me.CsrfToken) != nil {
		t.Errorf("signed in as %+v", who)
	}
	if CheckCSRF(cookie, "") == nil || CheckCSRF(secretText(""), who.Me.CsrfToken) == nil {
		t.Error("a forged request passes")
	}
	b.account("example-none", model.ReadOnly)
	_, err = b.db.Exec(t.Context(), "UPDATE account SET password_hash = '!' WHERE sign_in = 'example-none'")
	must(t, err)
	b.account("example-off", model.ReadOnly)
	_, err = b.db.Exec(t.Context(), "UPDATE account SET disabled_at = now() WHERE sign_in = 'example-off'")
	must(t, err)
	// Nobody learns which names there are. The audit tells an admin.
	for name, x := range map[string]struct{ password, why string }{"example-operator": {"another made-up one", "wrong password"}, "nobody": {password, "unknown name"},
		"example-off": {password, "disabled account"}, "example-none": {"!", "no password yet"}, "": {"", "unknown name"}, "example-operator ": {strings.Repeat("x", 5000), "wrong password"},
		"example\x00operator": {password, "unknown name"}, "example-\xff": {password, "unknown name"}} {
		_, _, err := b.try(name, x.password, desk)
		if p, ok := errors.AsType[apitypes.Problem](err); !ok || p.Code != "wrong_sign_in" || p.Status != 401 || p.Text() != wrong().Error() {
			t.Errorf("%q: %v", name, err)
		}
		if b.count("SELECT count(*) FROM audit WHERE action = 'sign-in-failed' AND reason = $1", x.why) == 0 {
			t.Errorf("%q: the audit does not say %q", name, x.why)
		}
	}
	if b.count("SELECT count(*) FROM audit WHERE action = 'signed-in' AND address = '192.0.2.25'") != 1 {
		t.Error("the audit does not say who signed in, and from where")
	}
}

// A password or a cookie is in no table. People type a password as the name by mistake, too.
func TestNoSecretIsStored(t *testing.T) {
	b := newBench(t)
	cookie, _ := b.signedIn()
	_, _, _ = b.try("a typed passphrase", "x", desk) // it fails
	made, err := b.NewToken(t.Context(), root, apitypes.TokenInput{Kind: "service", Name: "Report script", Role: model.ReadOnly, Days: 30})
	must(t, err)
	for _, table := range []string{"account", "session", "token", "audit", "sign_in_failure"} {
		for _, secret := range []string{password, cookie, "typed passphrase", made.Secret} {
			if b.count("SELECT count(*) FROM "+table+" t WHERE strpos(to_jsonb(t)::text, $1) > 0", secret) > 0 {
				t.Errorf("the table %s holds a secret", table)
			}
		}
	}
}

func TestTheWaitGrows(t *testing.T) {
	b := newBench(t)
	for range 5 {
		if _, _, err := b.try("example-operator", "wrong", desk); word(err) != "wrong_sign_in" {
			t.Fatal(err)
		}
	}
	for _, want := range []time.Duration{1, 2, 4, 8, 16, 30, 30} {
		_, _, err := b.try("example-operator", password, desk) // the right one must wait too
		w, ok := errors.AsType[Waiting](err)
		if !ok || w.After != want*time.Second || word(err) != "too_many" {
			t.Fatalf("got %v, want a wait of %d seconds", err, want)
		}
		if _, _, err := b.try("example-operator", password, other); err != nil {
			t.Fatalf("another address waits too: %v", err)
		}
		b.clock.Add(want * time.Second)
		if _, _, err := b.try("example-operator", "wrong", desk); word(err) != "wrong_sign_in" {
			t.Fatalf("after %d seconds: %v", want, err)
		}
	}
	b.clock.Add(30 * time.Second)
	b.signedIn()
	if _, _, err := b.try("example-operator", "wrong", desk); word(err) != "wrong_sign_in" {
		t.Errorf("the right password did not clear the failures: %v", err)
	}
}

func TestOneAddressTriesManyNames(t *testing.T) {
	b := newBench(t)
	addresses := []netip.Addr{netip.MustParseAddr("2001:db8::1"), netip.MustParseAddr("2001:db8::2"), netip.MustParseAddr("2001:db8::ffff")} // one /64
	for i := range 50 {
		if _, _, err := b.try("name-"+string(rune('a'+i%26))+strings.Repeat("x", i), "wrong", addresses[i%3]); word(err) != "wrong_sign_in" {
			t.Fatalf("try %d: %v", i, err)
		}
	}
	if _, _, err := b.try("example-operator", password, addresses[0]); word(err) != "too_many" {
		t.Errorf("after 50 names, the address goes on: %v", err)
	}
	b.signedIn() // from another one
	b.clock.Add(forgotten + time.Second)
	if _, _, err := b.try("example-operator", password, addresses[0]); err != nil {
		t.Errorf("after a quiet time: %v", err)
	}
}

// Tries at the same moment count like tries one after another.
func TestManyTriesAtOnce(t *testing.T) {
	b := newBench(t)
	b.passwords.wait = time.Minute
	var wrongs atomic.Int32
	var all sync.WaitGroup
	for range 40 {
		all.Go(func() {
			if _, _, err := b.try("example-operator", "wrong", desk); word(err) == "wrong_sign_in" {
				wrongs.Add(1)
			}
		})
	}
	all.Wait()
	if n := wrongs.Load(); n != 5 {
		t.Errorf("%d passwords were tried in one moment, want 5", n)
	}
}

func TestOnlyFourChecksAtOnce(t *testing.T) {
	b := newBench(t)
	b.passwords.wait = time.Millisecond
	for range checksAtOnce {
		done, err := b.passwords.turn(t.Context())
		must(t, err)
		defer done()
	}
	if _, _, err := b.try("example-operator", password, desk); word(err) != "too_many" {
		t.Errorf("a fifth check: %v", err)
	}
}

func TestTheEndOfASession(t *testing.T) {
	b := newBench(t)
	cookie, _ := b.signedIn()
	for range 5 {
		b.clock.Add(29 * time.Minute)
		b.wantCookie(cookie, "", "used each 29 minutes")
	}
	b.clock.Add(30*time.Minute + time.Second)
	b.wantCookie(cookie, "not_signed_in", "idle for 30 minutes")

	cookie, _ = b.signedIn()
	for range 24 {
		b.clock.Add(29 * time.Minute)
		b.wantCookie(cookie, "", "within 12 hours")
	}
	b.clock.Add(29 * time.Minute)
	b.wantCookie(cookie, "not_signed_in", "after 12 hours")

	cookie, who := b.signedIn()
	must(t, b.SignOut(t.Context(), who))
	b.wantCookie(cookie, "not_signed_in", "signed out")
	b.wantCookie("", "not_signed_in", "no cookie")

	first, _ := b.signedIn()
	_, _, err := b.SignIn(t.Context(), apitypes.SignIn{SignIn: "example-operator", Password: password}, desk, first)
	must(t, err)
	b.wantCookie(first, "not_signed_in", "signed in again in the same browser")
	for range maxSessions {
		b.clock.Add(time.Second)
		b.signedIn()
	}
	if n := b.count("SELECT count(*) FROM session"); n != maxSessions {
		t.Errorf("one account has %d sessions, want %d at most", n, maxSessions)
	}
}

// A role that is taken away is gone with the next request, and so is a person.
// PostgreSQL answers and takes no changes, as a standby after a failover. Only the time of the last use is not kept.
func TestASessionLivesWhileNothingCanBeWritten(t *testing.T) {
	b := newBench(t)
	cookie, _ := b.signedIn()
	made, err := b.NewToken(t.Context(), root, apitypes.TokenInput{Kind: "service", Name: "Script", Role: model.ReadOnly, Days: 30})
	must(t, err)
	c := b.db.Config().Copy()
	c.AfterConnect = func(ctx context.Context, conn *pgx.Conn) error {
		_, err := conn.Exec(ctx, "SET default_transaction_read_only = on")
		return err
	}
	b.db, err = pgxpool.NewWithConfig(t.Context(), c)
	must(t, err)
	t.Cleanup(b.db.Close)
	b.clock.Add(2 * time.Minute)
	b.wantCookie(cookie, "", "two minutes later")
	b.wantToken(made.Secret, "", "a token")
	b.clock.Add(time.Hour)
	b.wantCookie(cookie, "not_signed_in", "after the idle time")
}

func TestAnAccountChangesDuringItsSession(t *testing.T) {
	b := newBench(t)
	cookie, _ := b.signedIn()
	in := apitypes.AccountInput{SignIn: "example-operator", Name: "Example", Role: model.ReadOnly, Enabled: true}
	_, _, err := b.store.Accounts.Update(t.Context(), root, b.id, 1, in, false)
	must(t, err)
	if who := b.wantCookie(cookie, "", "another role"); who.Role != model.ReadOnly {
		t.Errorf("the role is still %s", who.Role)
	}
	in.Enabled = false
	_, _, err = b.store.Accounts.Update(t.Context(), root, b.id, 2, in, false)
	must(t, err)
	b.wantCookie(cookie, "not_signed_in", "disabled")
	in.Enabled = true
	_, _, err = b.store.Accounts.Update(t.Context(), root, b.id, 3, in, false)
	must(t, err)
	b.wantCookie(cookie, "not_signed_in", "enabled again: the old session stays ended")
	cookie, _ = b.signedIn()
	must(t, b.store.Accounts.Delete(t.Context(), root, b.id, 4))
	b.wantCookie(cookie, "not_signed_in", "deleted")
	if _, _, err := b.try("example-operator", password, desk); word(err) != "wrong_sign_in" {
		t.Errorf("a deleted account signs in: %v", err)
	}
}

func TestChangeAPassword(t *testing.T) {
	b := newBench(t)
	mine, who := b.signedIn()
	others, _ := b.signedIn()
	change := func(old, new string) error {
		return b.ChangePassword(t.Context(), who, desk, apitypes.PasswordChange{Old: old, New: new})
	}
	for name, err := range map[string]error{"the wrong old one": change("wrong", "five other words of mine"), "too short": change(password, "short"), "the same": change(password, password)} {
		if word(err) != "invalid" {
			t.Errorf("%s: %v", name, err)
		}
	}
	for range 7 { // whoever knows the old password guesses nothing
		if err := change(password, "short"); word(err) != "invalid" {
			t.Errorf("a weak new one, again: %v", err)
		}
	}
	for range 5 {
		_ = change("wrong", "five other words of mine")
	}
	if err := change(password, "five other words of mine"); word(err) != "too_many" {
		t.Errorf("a stolen session guesses the password: %v", err)
	}
	b.clock.Add(time.Minute)
	must(t, change(password, "five other words of mine"))
	b.wantCookie(mine, "", "the session that changed it")
	b.wantCookie(others, "not_signed_in", "another session of the person")
	if _, _, err := b.try("example-operator", password, other); word(err) != "wrong_sign_in" {
		t.Errorf("the old password still works: %v", err)
	}
	must(t, b.SetPassword(t.Context(), root, b.id, apitypes.NewPassword{Password: password, MustChange: true}))
	b.wantCookie(mine, "not_signed_in", "an admin set the password")
	_, who = b.signedIn()
	if !who.Me.MustChange {
		t.Error("the person need not choose another password")
	}
	must(t, change(password, "six words and none of them old"))
	if who, err := b.Cookie(t.Context(), ""); err == nil {
		t.Errorf("no cookie is %+v", who)
	}
	for _, role := range []apitypes.AccountRole{model.ReadOnly, model.Operator} {
		if err := b.SetPassword(t.Context(), audit.Actor{Viewer: model.Viewer{Role: role}}, b.id, apitypes.NewPassword{Password: password}); word(err) != "refused" {
			t.Errorf("%s sets the password of another: %v", role, err)
		}
	}
	if err := b.SetPassword(t.Context(), root, 9999, apitypes.NewPassword{Password: password}); word(err) != "not_found" {
		t.Error(err)
	}
}

// An admin sets a password while the holder of a session changes it, with the old one that was right a moment ago. That of the
// admin stays.
func TestTheAdminsPasswordStays(t *testing.T) {
	b := newBench(t)
	_, who := b.signedIn()
	tx, err := b.db.Begin(t.Context())
	must(t, err)
	defer func() { _ = tx.Rollback(context.WithoutCancel(t.Context())) }()
	fresh := b.passwords.hash("the words of the admin")
	_, err = tx.Exec(t.Context(), "UPDATE account SET password_hash = $2 WHERE id = $1", b.id, fresh)
	must(t, err)
	changed := make(chan error, 1)
	go func() {
		changed <- b.ChangePassword(t.Context(), who, desk, apitypes.PasswordChange{Old: password, New: "the words of the thief"})
	}()
	for end := time.Now().Add(20 * time.Second); b.count("SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'") == 0; {
		if time.Now().After(end) {
			t.Fatal("the change of the password never waited for that of the admin")
		}
		time.Sleep(5 * time.Millisecond)
	}
	must(t, tx.Commit(t.Context()))
	if err := <-changed; word(err) != "wrong_revision" {
		t.Errorf("the change says %v", err)
	}
	if b.count("SELECT count(*) FROM account WHERE id = $1 AND password_hash = $2", b.id, fresh) != 1 {
		t.Error("the password of the admin is gone")
	}
}
