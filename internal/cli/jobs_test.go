package cli

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/robert-patrick-texas/flo/internal/client"
)

func nowhere(t *testing.T) *client.Client {
	return client.Socket(filepath.Join(t.TempDir(), "none"))
}

// runLong runs flo with a clock that jumps, so a wait of hours takes no time. It ends after most.
func runLong(t *testing.T, most time.Duration, own routes, args ...string) (errOut string, code int, took time.Duration) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		server := httptest.NewTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			path := r.Method + " " + strings.TrimPrefix(r.URL.Path, "/api/v1")
			if path == "GET /version" {
				says(200, `{"time_zone":"UTC"}`)(w, r)
				return
			}
			own[path](w, r)
		}))
		usual := http.DefaultTransport
		defer func() { http.DefaultTransport = usual }()
		http.DefaultTransport = server.Client().Transport
		ctx, stop := context.WithTimeout(t.Context(), most)
		defer stop()
		var o, e bytes.Buffer
		start := time.Now()
		code = Run(ctx, &App{In: strings.NewReader(""), Out: &o, Err: &e, api: client.Server("http://flo.example.com", "")}, args)
		errOut, took = e.String(), time.Since(start)
	})
	return errOut, code, took
}

// flo-worker is stopped: nothing begins. The person hears it soon, learns the number of the import, and the wait has an end.
func TestAWaitForAWorkerThatIsStopped(t *testing.T) {
	still := says(200, `{"id":41,"state":"waiting","progress":0}`)
	own := routes{"POST /imports": says(202, checking), "GET /imports/42": says(200, checking), "GET /jobs/41": still, "POST /routers/discover": says(202, `{"job_id":41}`),
		"GET /routers": says(200, `{"items":[{"id":1,"name":"s01-wan-r01"}],"total":1}`), "POST /exports": says(202, `{"id":7,"state":"waiting"}`), "GET /exports/7": says(200, `{"id":7,"state":"waiting"}`)}
	for _, c := range []struct {
		args []string
		name string
		on   string
	}{{[]string{"import", "ranges", "testdata/ranges.csv"}, "import 42", "flo import show 42"}, {[]string{"routers", "discover", "s01-wan-r01"}, "job 41", "The page Admin"}, {[]string{"flows", "--export", filepath.Join(t.TempDir(), "x.csv")}, "export 7", "your account"}} {
		errOut, code, took := runLong(t, 48*time.Hour, own, c.args...)
		if code != ExitFailed || took < longestStart || took > longestStart+time.Minute || strings.Count(errOut, "flo waits for flo-worker: "+c.name) != 1 {
			t.Errorf("%v ended with %d after %s", c.args, code, took)
		}
		holds(t, "after the limit", errOut, "systemctl status flo-worker", "is not done with "+c.name, c.on)
		errOut, code, _ = runLong(t, 10*time.Second, own, c.args...) // the person stops it
		if code != ExitFailed {
			t.Errorf("%v ended with %d", c.args, code)
		}
		holds(t, "stopped", errOut, "you stopped waiting, and "+c.name+" goes on", c.on)
	}
	own["GET /jobs/41"] = says(200, `{"id":41,"state":"running","progress":0.5}`)
	if errOut, code, took := runLong(t, 48*time.Hour, own, "routers", "discover", "s01-wan-r01"); code != ExitFailed || took < longestWork || took > longestWork+time.Minute || strings.Contains(errOut, "flo waits for flo-worker") {
		t.Errorf("work without an end stopped with %d after %s: %s", code, took, errOut)
	}
}

// Ctrl-C ends a question at once: a read of the terminal alone would go on.
func TestAQuestionEndsWhenAPersonStopsIt(t *testing.T) {
	for _, args := range [][]string{{"import", "rollback", "42"}, {"user", "delete", "example-operator"}, {"disabled", "delete", "--all", "--reason", "x"}, {"audit", "clear", "--before", "2026-06-01", "--reason", "x"}, {"flows", "remove", "--before", "2026-12-20", "--reason", "x"}} {
		api, err := mock()
		if err != nil {
			t.Fatal(err)
		}
		server := httptest.NewServer(api)
		defer server.Close()
		ctx, stop := context.WithCancel(t.Context())
		in, keyboard := io.Pipe() // nobody types
		defer keyboard.Close()
		asked := &seen{word: "[y/N]", then: stop}
		done := make(chan int)
		go func() {
			done <- Run(ctx, &App{In: in, Out: io.Discard, Err: asked, api: client.Server(server.URL, "")}, args)
		}()
		select {
		case code := <-done:
			if code != ExitFailed || !strings.Contains(asked.text.String(), "stopped at the question, and nothing is changed") {
				t.Errorf("%v ended with %d: %s", args, code, &asked.text)
			}
		case <-time.After(2 * time.Minute):
			t.Errorf("%v still waits for an answer", args)
		}
	}
}

// seen calls then when a word is written.
type seen struct {
	text bytes.Buffer
	word string
	then func()
}

func (s *seen) Write(b []byte) (int, error) {
	n, err := s.text.Write(b)
	if strings.Contains(s.text.String(), s.word) {
		s.then()
	}
	return n, err
}

func TestNobodySeesAQuestionOfAProgram(t *testing.T) {
	for _, args := range [][]string{{"import", "rollback", "42"}, {"user", "delete", "example-operator"}, {"disabled", "delete", "--all", "--reason", "x"}, {"audit", "clear", "--before", "2026-06-01", "--reason", "x"}, {"flows", "remove", "--before", "2026-12-20", "--reason", "x"}, {"import", "ranges", "testdata/ranges.csv"}, {"category", "rebuild", "--from", "08:00", "--to", "09:00", "--reason", "x"}} {
		if out, errOut, code := runWith(t, "", "y\n", append(args, "-o", "jsonl")...); code != ExitUsage || out != "" || !strings.Contains(errOut, "nobody would see the question") {
			t.Errorf("%v gave %q, %q and %d", args, out, errOut, code)
		}
	}
}

// A name from outside must not change the screen of the person who answers.
func TestAQuestionShowsANameAsItIs(t *testing.T) {
	own := routes{"GET /accounts": says(200, `{"items":[{"id":1,"sign_in":"example","name":"X\u001b[2K\r\nDelete nothing?","role":"read-only","revision":1}],"total":1}`),
		"GET /tokens": says(200, `{"items":[{"id":7,"name":"x\u001b]0;title\u0007"}]}`), "DELETE /tokens/7": says(204)}
	_, errOut, _ := runOver(t, own, "", "n\n", "user", "delete", "example")
	if strings.ContainsAny(errOut, "\x1b\r") || !strings.Contains(strings.Split(errOut, "\n")[0], "Delete nothing?") {
		t.Errorf("the question is %q", errOut)
	}
	if out, _, code := runOver(t, own, "", "", "user", "token", "end", "7"); code != ExitOK || strings.ContainsAny(out, "\x1b\x07") {
		t.Errorf("it said %q and %d", out, code)
	}
}
