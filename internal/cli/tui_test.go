package cli

import (
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/client"
	"github.com/robert-patrick-texas/flo/internal/mockapi"
)

func TestTUINeedsATerminal(t *testing.T) {
	for _, args := range [][]string{{"tui"}, {"tui", "-o", "json"}} {
		if out, errOut, code := runMock(t, "", args...); code != ExitUsage || out != "" || !strings.Contains(errOut, "flo top") {
			t.Errorf("%v gave %q, %q and %d", args, out, errOut, code)
		}
	}
}

// /dev/null is a device and no terminal. Without a keyboard, no screen may open that nobody can close.
func TestWhatIsATerminal(t *testing.T) {
	null, err := os.OpenFile(os.DevNull, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer null.Close()
	if isTerminal(null) || isTerminal(strings.NewReader("")) {
		t.Error("that is no terminal")
	}
}

func TestTUIAsksWhoIsThere(t *testing.T) {
	mock, err := mockapi.New()
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(mock)
	defer server.Close()
	o, err := (&App{api: client.Server(server.URL, "")}).tuiOptions(t.Context())
	if err != nil || o.Zone.String() != "America/New_York" || o.Me.Role != apitypes.AccountRoleAdmin {
		t.Errorf("%+v, %v", o, err)
	}
	if _, err := (&App{api: client.Socket("/nowhere/flo.sock")}).tuiOptions(t.Context()); exitCode(err) != ExitAway {
		t.Errorf("without flo-api it said %v", err)
	}
}
