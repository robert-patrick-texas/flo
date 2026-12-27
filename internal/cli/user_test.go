package cli

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
)

func TestANewAccountGetsAPasswordOnce(t *testing.T) {
	var in apitypes.AccountInput
	var set apitypes.NewPassword
	own := routes{"POST /accounts": keeps(t, &in, says(201, `{"id":105,"sign_in":"example","name":"Example","role":"operator","enabled":true,"revision":1}`)),
		"PUT /accounts/105/password": keeps(t, &set, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(204) })}
	args := []string{"user", "add", "example", "--name", "Example", "--role", "operator"}
	out, errOut, code := runOver(t, own, "", "", args...)
	if code != ExitOK || in.SignIn != "example" || in.Role != "operator" || !in.Enabled {
		t.Errorf("it ended with %d (%s) and sent %+v", code, errOut, in)
	}
	if len(set.Password) < 15 || !set.MustChange || !strings.Contains(out, set.Password) || strings.Contains(errOut, set.Password) {
		t.Errorf("the password has %d letters, must change: %v; the output: %s", len(set.Password), set.MustChange, out)
	}
	first := set.Password
	runOver(t, own, "", "", args...)
	if set.Password == first {
		t.Error("two accounts got the same password")
	}
	own["PUT /accounts/105/password"] = says(503, `{"code":"database_away","title":"The settings database does not answer.","next":"Try again.","status":503}`)
	out, errOut, code = runOver(t, own, "", "", args...)
	if code != ExitFailed || out != "" {
		t.Errorf("without a password it gave %q and %d", out, code)
	}
	holds(t, "standard error", errOut, "the account example is there, but nobody can sign in", "flo user password example")
}

func TestATokenGoesToAFileAndNotToTheScreen(t *testing.T) {
	file := filepath.Join(t.TempDir(), "report.token")
	out, errOut, code := runMock(t, "", "user", "token", "add", "Report script", "--file", file, "--days", "90")
	secret, err := os.ReadFile(file)
	if code != ExitOK || err != nil || len(secret) < 2 || strings.Contains(out+errOut, strings.TrimSpace(string(secret))) {
		t.Errorf("it ended with %d, wrote %d bytes (%v), and said %s%s", code, len(secret), err, out, errOut)
	}
	if info, err := os.Stat(file); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("others can read the token: %v", err)
	}
	if _, _, code = runMock(t, "", "user", "token", "add", "Report script", "--file", file); code != ExitFailed {
		t.Errorf("over a file that is there it ended with %d", code)
	}
	refusedFile := filepath.Join(t.TempDir(), "x")
	if _, _, code = runMock(t, "role=operator", "user", "token", "add", "Report script", "--file", refusedFile); code != ExitRefused {
		t.Errorf("an operator got %d", code)
	}
	if _, err := os.Stat(refusedFile); !os.IsNotExist(err) {
		t.Errorf("a refusal leaves a file: %v", err)
	}
}
