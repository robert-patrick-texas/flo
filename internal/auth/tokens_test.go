package auth

import (
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/audit"
	"github.com/robert-patrick-texas/flo/internal/model"
)

func (b *bench) wantToken(secret, code, when string) *Identity {
	b.t.Helper()
	who, err := b.Bearer(b.t.Context(), secret)
	if word(err) != code {
		b.t.Errorf("%s: %v, want %q", when, err, code)
	}
	return who
}

func TestServiceTokens(t *testing.T) {
	b := newBench(t)
	made, err := b.NewToken(t.Context(), root, apitypes.TokenInput{Kind: "service", Name: "Report script", Role: model.Operator, Days: 30})
	must(t, err)
	who := b.wantToken(made.Secret, "", "a new token")
	if who.Role != model.Operator || who.Account != 0 || who.Session() || who.Me.Display || who.Key == "" || who.Name != "Report script" {
		t.Errorf("the token is %+v", who)
	}
	b.wantToken(made.Secret+"x", "not_signed_in", "another text")
	b.wantToken("", "not_signed_in", "no text")
	b.wantSession(made.Secret, "not_signed_in", "a token as a secret")
	if _, _, err := b.SignInDisplay(t.Context(), apitypes.DisplaySignIn{Token: made.Secret}, desk); word(err) != "wrong_token" {
		t.Errorf("a service token opens a wall screen: %v", err)
	}
	if _, _, err := b.SignInDisplay(t.Context(), apitypes.DisplaySignIn{Token: "hello"}, desk); err == nil || !strings.Contains(err.Error(), "wrong") {
		t.Errorf("a wrong token is answered with: %v", err)
	}
	list, err := b.Tokens(t.Context(), root)
	must(t, err)
	if len(list) != 1 || list[0].Name != "Report script" || list[0].LastUsedAt.IsZero() || list[0].CreatedBy != "root" {
		t.Errorf("the list is %+v", list)
	}
	b.clock.Add(30*24*time.Hour + time.Hour)
	b.wantToken(made.Secret, "not_signed_in", "after its last day")
	for _, in := range []apitypes.TokenInput{{Kind: "service", Name: "", Role: model.ReadOnly, Days: 30}, {Kind: "service", Name: "x", Role: "owner", Days: 30},
		{Kind: "service", Name: "x", Role: model.ReadOnly, Days: 366}, {Kind: "person", Name: "x", Role: model.ReadOnly, Days: 1}} {
		if _, err := b.NewToken(t.Context(), root, in); word(err) != "invalid" {
			t.Errorf("%+v: %v", in, err)
		}
	}
}

// A person chooses the name of a token, and it could be that of root.
func TestTheAuditKnowsATokenFromRoot(t *testing.T) {
	b := newBench(t)
	made, err := b.NewToken(t.Context(), root, apitypes.TokenInput{Kind: "service", Name: "root", Role: model.Admin, Days: 30})
	must(t, err)
	who := b.wantToken(made.Secret, "", "the token root")
	_, p, err := b.store.Accounts.Create(t.Context(), audit.Actor{Viewer: who.Viewer}, apitypes.AccountInput{SignIn: "example-new", Name: "Example", Role: model.ReadOnly, Enabled: true}, false)
	must(t, err)
	if b.count("SELECT count(*) FROM audit WHERE kind = 'account' AND name = 'Example' AND actor = 'token root'") != 1 {
		t.Errorf("the audit says that root did it: %+v", p)
	}
	for _, name := range []string{"a\x00", "a\xff", "wall\u202escreen", "a\x1b[31mred", "two\nlines", "a\ttab", "zero\u200bwidth"} {
		if _, err := b.NewToken(t.Context(), root, apitypes.TokenInput{Kind: "service", Name: name, Role: model.Admin, Days: 30}); word(err) != "invalid" {
			t.Errorf("%q: %v", name, err)
		}
	}
}

// Who can come in, and who made it so, is what an audit is for.
func TestTokensAndPasswordsAreInTheAudit(t *testing.T) {
	b := newBench(t)
	made, err := b.NewToken(t.Context(), root, apitypes.TokenInput{Kind: "service", Name: "Report script", Role: model.Operator, Days: 30})
	must(t, err)
	must(t, b.EndToken(t.Context(), root, made.Token.Id))
	for action, sql := range map[string]string{"a token was made": "action = 'created' AND kind = 'token' AND name = 'Report script' AND after->>'role' = 'operator'",
		"it was ended": "action = 'deleted' AND kind = 'token' AND name = 'Report script'", "the first password": "action = 'changed' AND kind = 'account' AND after ? 'password'"} {
		if n := b.count("SELECT count(*) FROM audit WHERE actor = 'root' AND " + sql); n != 1 {
			t.Errorf("%s: %d lines in the audit", action, n)
		}
	}
}

func TestTokensHaveALimit(t *testing.T) {
	b := newBench(t)
	run := func(sql string) {
		t.Helper()
		_, err := b.db.Exec(t.Context(), sql, b.clock.Now().Add(time.Hour))
		must(t, err)
	}
	run("INSERT INTO token (kind, name, role, token_hash, expires_at) SELECT 'service', 'x', 'read-only', n::text::bytea, $1 FROM generate_series(2, 500) n")
	in := apitypes.TokenInput{Kind: "service", Name: "Report script", Role: model.ReadOnly, Days: 30}
	made, err := b.NewToken(t.Context(), root, in)
	must(t, err)
	if _, err := b.NewToken(t.Context(), root, in); word(err) != "not_possible" {
		t.Errorf("token 501: %v", err)
	}
	b.wantToken(made.Secret, "", "a new token")
	run("UPDATE token SET disabled_at = $1")
	b.wantToken(made.Secret, "not_signed_in", "a disabled one")
}

func TestWallScreens(t *testing.T) {
	b := newBench(t)
	must(t, b.store.RenewDashboards(t.Context()))
	var board int64
	must(t, b.db.QueryRow(t.Context(), "SELECT id FROM dashboard WHERE key = 'network-today'").Scan(&board))
	made, err := b.NewToken(t.Context(), root, apitypes.TokenInput{Kind: "display", Name: "Hall", Role: model.Admin, Days: 30, DashboardId: board})
	must(t, err)
	if made.Token.Role != model.ReadOnly || made.Token.Dashboard.Name == "" {
		t.Errorf("a wall screen got %+v", made.Token)
	}
	secret, who, err := b.SignInDisplay(t.Context(), apitypes.DisplaySignIn{Token: made.Secret}, desk)
	must(t, err)
	if !who.Me.Display || who.Me.DashboardId != board || who.Role != model.ReadOnly || who.Me.Id != 0 {
		t.Errorf("the wall screen is %+v", who)
	}
	b.clock.Add(20 * 24 * time.Hour)
	b.wantSession(secret, "", "after 20 days in which nobody touched it")
	if err := b.store.Dashboards.Delete(t.Context(), root, board, 1); word(err) != "in_use" {
		t.Errorf("the dashboard of a wall screen can be deleted: %v", err)
	}
	must(t, b.EndToken(t.Context(), root, made.Token.Id))
	b.wantSession(secret, "not_signed_in", "after its token was ended")
	if _, err := b.NewToken(t.Context(), root, apitypes.TokenInput{Kind: "display", Name: "Hall", Role: model.ReadOnly, Days: 30, DashboardId: 1}); word(err) != "not_possible" {
		t.Errorf("a wall screen without a dashboard: %v", err)
	}
}

func TestOnlyAdminsHaveTokensToGive(t *testing.T) {
	b := newBench(t)
	for _, role := range []apitypes.AccountRole{model.ReadOnly, model.Operator, model.Admin} {
		who := audit.Actor{Viewer: model.Viewer{Role: role}}
		_, made := b.NewToken(t.Context(), who, apitypes.TokenInput{Kind: "service", Name: "x", Role: model.Admin, Days: 1})
		_, listed := b.Tokens(t.Context(), who)
		ended := b.EndToken(t.Context(), who, 9999)
		for name, err := range map[string]error{"make": made, "list": listed, "end": ended} {
			if refused := word(err) == "refused"; refused == (role == model.Admin) {
				t.Errorf("%s by %s: %v", name, role, err)
			}
		}
	}
}

func TestPasswords(t *testing.T) {
	p := newPasswords(cost{memory: 64, passes: 1, threads: 1})
	stored := p.hash("caf\u00e9 au lait, twice a day")
	if ok, old, err := p.fits(stored, "cafe\u0301 au lait, twice a day"); !ok || old || err != nil {
		t.Errorf("an accent typed in another way: %v, %v, %v", ok, old, err)
	}
	if ok, _, _ := p.fits(stored, "cafe au lait, twice a day"); ok {
		t.Error("another password fits")
	}
	if one, two := p.hash("x"), p.hash("x"); one == two {
		t.Error("two hashes of one password are the same")
	}
	dearer := newPasswords(cost{memory: 128, passes: 1, threads: 1})
	if ok, old, err := dearer.fits(stored, "caf\u00e9 au lait, twice a day"); !ok || !old || err != nil {
		t.Errorf("a hash of an older release: %v, %v, %v", ok, old, err)
	}
	for _, bad := range []string{"", "!", "$argon2id$v=19$m=65536,t=3,p=4$x", "$argon2id$v=19$m=99999999,t=3,p=4$c2FsdHNhbHQ$" + strings.Repeat("A", 43), "$2b$12$x"} {
		if ok, _, err := p.fits(bad, "x"); ok || err == nil {
			t.Errorf("%q is taken for a hash", bad)
		}
	}
	for text, strong := range map[string]bool{password: true, "fourteen chars": false, "passwordpassword": false, "aaaaaaaaaaaaaaaaaa": false, "123456789012345": false, "abcabcabcabcabcabc": false,
		"example-operator": false, "correct-horse-battery-staple": false, "tab\tinside the words": false, strings.Repeat("ab cd ef ", 40): false, "zwölf Boxkämpfer jagen": true} {
		if got := len(weak(text, "Example-Operator", 15)) == 0; got != strong {
			t.Errorf("%q: strong is %v, want %v", text, got, strong)
		}
	}
	for _, message := range weak("secret made-up", "x", 15) {
		if strings.Contains(message, "made-up") {
			t.Error("the message repeats the password")
		}
	}
}
