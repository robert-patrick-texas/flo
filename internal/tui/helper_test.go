package tui

import (
	"bytes"
	"flag"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/client"
	"github.com/robert-patrick-texas/flo/internal/mockapi"
)

var update = flag.Bool("update", false, "write the screens in testdata again")

// rig is the interface against the mock API, without a terminal.
type rig struct {
	*Model
	t     *testing.T
	scene string // the header X-Flo-Mock of the next questions
	// instead answers a request in place of the mock. false: the mock answers.
	instead func(w http.ResponseWriter, path string) bool

	lock  sync.Mutex
	asked []string // each request with its body
}

// since gives the requests after the last call, and forgets them.
func (r *rig) since() string {
	r.lock.Lock()
	defer r.lock.Unlock()
	out := strings.Join(r.asked, "\n")
	r.asked = nil
	return out
}

// theMock is shared: it stores nothing, and it takes long to make.
var theMock = sync.OnceValues(mockapi.New)

func newRig(t *testing.T, scene string, w, h int) *rig {
	t.Helper()
	mock, err := theMock()
	if err != nil {
		t.Fatal(err)
	}
	r := &rig{t: t, scene: scene}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		req.Header.Set("X-Flo-Mock", r.scene)
		body, _ := io.ReadAll(req.Body)
		req.Body = io.NopCloser(bytes.NewReader(body))
		path := strings.TrimPrefix(req.URL.RequestURI(), "/api/v1")
		r.lock.Lock()
		r.asked = append(r.asked, req.Method+" "+path+" "+string(body))
		r.lock.Unlock()
		if r.instead != nil && r.instead(w, path) {
			return
		}
		mock.ServeHTTP(w, req)
	}))
	t.Cleanup(server.Close)
	zone, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	role := apitypes.AccountRoleAdmin
	if _, name, found := strings.Cut(scene, "role="); found {
		role = apitypes.AccountRole(strings.Split(name, ",")[0])
	}
	r.Model = newModel(t.Context(), Options{API: client.Server(server.URL, ""), Me: apitypes.Me{Role: role}, Zone: zone})
	r.now = func() time.Time { return mockapi.Now }
	r.live.open = true
	r.do(tea.WindowSizeMsg{Width: w, Height: h})
	r.run(r.begin())
	return r
}

// run does what a command asks for, one after the other, and gives its messages back.
func (r *rig) run(cmd tea.Cmd) {
	r.t.Helper()
	if cmd == nil {
		return
	}
	msg := cmd()
	if list := reflect.ValueOf(msg); list.Kind() == reflect.Slice { // tea.BatchMsg, tea.sequenceMsg
		for i := range list.Len() {
			r.run(list.Index(i).Interface().(tea.Cmd))
		}
		return
	}
	r.do(msg)
}

func (r *rig) do(msg tea.Msg) {
	r.t.Helper()
	_, cmd := r.Update(msg)
	r.run(cmd)
}

var special = map[string]rune{"enter": tea.KeyEnter, "esc": tea.KeyEscape, "tab": tea.KeyTab, "up": tea.KeyUp, "down": tea.KeyDown, "left": tea.KeyLeft, "right": tea.KeyRight, "backspace": tea.KeyBackspace, "pgdown": tea.KeyPgDown, "end": tea.KeyEnd, "home": tea.KeyHome, "space": tea.KeySpace}

// press types keys: a name from special, or else each letter of the word.
func (r *rig) press(keys ...string) *rig {
	r.t.Helper()
	for _, key := range keys {
		if code, ok := special[key]; ok {
			r.do(tea.KeyPressMsg{Code: code})
			continue
		}
		for _, letter := range key {
			r.do(tea.KeyPressMsg{Code: letter, Text: string(letter)})
		}
	}
	return r
}

var codes = regexp.MustCompile(`\x1b\[[0-9;:]*m`)

// text is the screen without colors. It holds the screen to its size: no line is wider, and the keys are on the last one.
func (r *rig) text() string {
	r.t.Helper()
	text := codes.ReplaceAllString(r.View().Content, "")
	lines := strings.Split(text, "\n")
	if len(lines) != r.height {
		r.t.Errorf("%d lines on a screen of %d:\n%s", len(lines), r.height, text)
	}
	for i, line := range lines {
		if n := lipgloss.Width(line); n > r.width {
			r.t.Errorf("line %d is %d cells wide on a screen of %d: %q", i+1, n, r.width, line)
		}
		lines[i] = strings.TrimRight(line, " ")
	}
	return strings.Join(lines, "\n") + "\n"
}

// same compares the screen with the one in testdata.
func (r *rig) same(name string) {
	r.t.Helper()
	got, file := r.text(), filepath.Join("testdata", name+".txt")
	if *update {
		if err := os.WriteFile(file, []byte(got), 0o600); err != nil {
			r.t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(file)
	if err != nil {
		r.t.Fatal(err)
	}
	if got != string(want) {
		r.t.Errorf("%s is another screen now. To take it: go test ./internal/tui -update\n%s", name, got)
	}
}

func (r *rig) wants(parts ...string) *rig {
	r.t.Helper()
	text := r.text()
	for _, part := range parts {
		if !strings.Contains(text, part) {
			r.t.Errorf("the screen does not say %q:\n%s", part, text)
		}
	}
	return r
}

func (r *rig) lacks(parts ...string) {
	r.t.Helper()
	text := r.text()
	for _, part := range parts {
		if strings.Contains(text, part) {
			r.t.Errorf("the screen says %q:\n%s", part, text)
		}
	}
}
