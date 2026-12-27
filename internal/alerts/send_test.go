package alerts

import (
	"bufio"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/audit"
	"github.com/robert-patrick-texas/flo/internal/model"
)

var admin = audit.Actor{Viewer: model.Viewer{Key: "root", Name: "root", Role: model.Admin}}

// hook is a webhook that keeps what it gets.
type hook struct {
	*httptest.Server
	mu     sync.Mutex
	bodies []string
	signed []string
	answer int
}

func newHook(t *testing.T) *hook {
	h := &hook{answer: 200}
	h.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		h.mu.Lock()
		defer h.mu.Unlock()
		if r.URL.Path == "/elsewhere" {
			h.bodies = append(h.bodies, "it followed")
			return
		}
		if h.answer == 302 {
			w.Header().Set("Location", "/elsewhere")
		} else {
			h.bodies, h.signed = append(h.bodies, string(body)), append(h.signed, r.Header.Get("X-Flo-Signature"))
		}
		w.WriteHeader(h.answer)
	}))
	t.Cleanup(h.Close)
	return h
}

func (h *hook) say(status int) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.answer = status
}

func (h *hook) got() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.bodies
}

func limited(t *testing.T) context.Context {
	ctx, stop := context.WithTimeout(t.Context(), 10*time.Second)
	t.Cleanup(stop)
	return ctx
}

func (b *bench) ways(in apitypes.AlertChannels) {
	b.t.Helper()
	has, err := b.store.Channels(b.t.Context())
	must(b.t, err)
	in.Revision = has.Revision
	if in.PerHour == 0 {
		in.PerHour = 60
	}
	_, err = b.store.SetChannels(b.t.Context(), admin, in)
	must(b.t, err)
}

func (b *bench) deliverAt(at time.Time) int {
	b.t.Helper()
	n, err := b.deliver(b.t.Context(), at)
	must(b.t, err)
	return n
}

func TestNothingLeavesUnlessAnAdminSaysSo(t *testing.T) {
	b, h := newBench(t), newHook(t)
	id := b.rule("router", apitypes.RuleContent{SilentMinutes: 5})
	b.open(id, noon, cause{key: "a", title: "x"})
	b.deliverAt(noon)
	b.ways(apitypes.AlertChannels{WebhookEnabled: true, WebhookUrl: h.URL + "/made-up-token"})
	if n := b.deliverAt(minutes(1)); n != 0 || len(h.got()) != 0 {
		t.Errorf("an alert from before the webhook was on left the server: %d %v", n, h.got())
	}
}

func TestAWebhook(t *testing.T) {
	b, h := newBench(t), newHook(t)
	b.o.Address = "https://flo.example.com/"
	b.ways(apitypes.AlertChannels{WebhookEnabled: true, WebhookUrl: h.URL + "/made-up-token", WebhookSecret: "made-up-key"})
	id := b.rule("circuit", apitypes.RuleContent{Percent: 90})
	b.open(id, noon, cause{key: "a", title: "S01 main is 96% full, inbound", why: "963 Mbps of 1 Gbps for 5 minutes."})
	b.deliverAt(noon)
	b.open(id, minutes(9))
	b.deliverAt(minutes(9))
	b.deliverAt(minutes(10))
	got := h.got()
	if len(got) != 2 {
		t.Fatalf("it got %d messages: %v", len(got), got)
	}
	for i, body := range got {
		mac := hmac.New(sha256.New, []byte("made-up-key"))
		mac.Write([]byte(body))
		if want := "sha256=" + hex.EncodeToString(mac.Sum(nil)); h.signed[i] != want {
			t.Errorf("the signature is %q, want %q", h.signed[i], want)
		}
	}
	var opened, closed message
	must(t, json.Unmarshal([]byte(got[0]), &opened))
	must(t, json.Unmarshal([]byte(got[1]), &closed))
	if !strings.HasPrefix(opened.Text, "Critical: S01 main is 96% full, inbound. 963 Mbps of 1 Gbps for 5 minutes. https://flo.example.com/alerts?alert=") || opened.Event != "opened" || opened.Kind != "circuit" {
		t.Errorf("%+v", opened)
	}
	if closed.Event != "closed" || closed.ClosedAt == nil || !closed.ClosedAt.Equal(minutes(9)) || !strings.HasPrefix(closed.Text, "Ended: S01 main") {
		t.Errorf("%+v", closed)
	}
}

// TestAMessageNeverNamesAWatchedRange is the second half of D-26: neither the range, nor the rule, nor its kind.
func TestAMessageNeverNamesAWatchedRange(t *testing.T) {
	b, h := newBench(t), newHook(t)
	b.ways(apitypes.AlertChannels{WebhookEnabled: true, WebhookUrl: h.URL})
	watch := b.rule("contact", apitypes.RuleContent{})
	b.open(watch, noon, cause{key: "a", title: "Contact with the threat range 203.0.113.200/32", why: "15 MB went to it. ticket-1234"})
	b.deliverAt(noon)
	b.open(watch, minutes(1))
	b.deliverAt(minutes(1))
	// A rule that everyone saw, about a range that became watched before its message left.
	plain := b.rule("traffic", apitypes.RuleContent{Over: 1})
	b.open(plain, minutes(2), cause{key: "b", title: "Example 203.0.113.200/32: 5 Mbps"})
	_, err := b.pg.Exec(t.Context(), "UPDATE alert_rule SET restricted = true WHERE id = $1", plain)
	must(t, err)
	b.deliverAt(minutes(2))
	got := h.got()
	if len(got) != 3 {
		t.Fatalf("it got %v", got)
	}
	for _, body := range got {
		for _, word := range []string{"203.0.113", "ontact", "threat", "ticket", "watched", "traffic", "Example"} {
			if strings.Contains(body, word) {
				t.Errorf("a message says %q: %s", word, body)
			}
		}
	}
}

// TestAWebhookThatFails is tried 5 times, longer apart each time. No error names the address: it holds a token.
func TestAWebhookThatFails(t *testing.T) {
	b, h := newBench(t), newHook(t)
	h.say(500)
	b.ways(apitypes.AlertChannels{WebhookEnabled: true, WebhookUrl: h.URL + "/made-up-token"})
	b.open(b.rule("router", apitypes.RuleContent{SilentMinutes: 5}), noon, cause{key: "a", title: "x"})
	for m := range 59 {
		b.deliverAt(minutes(m))
	}
	if n := len(h.got()); n != maxTries {
		t.Errorf("it was tried %d times", n)
	}
	c, err := b.store.Channels(t.Context())
	must(t, err)
	if c.LastError != "the webhook answered 500 and not 200" || c.Revision != 1 {
		t.Errorf("an admin sees %q, revision %d", c.LastError, c.Revision)
	}
	h.Close()
	b.open(b.rule("router", apitypes.RuleContent{SilentMinutes: 5}), minutes(60), cause{key: "a", title: "x"})
	b.deliverAt(minutes(60))
	c, err = b.store.Channels(t.Context())
	must(t, err)
	if !strings.Contains(c.LastError, "does not answer") || strings.Contains(c.LastError, "made-up-token") {
		t.Errorf("an admin sees %q", c.LastError)
	}
}

func TestARedirectIsNotFollowed(t *testing.T) {
	h := newHook(t)
	h.say(302)
	err := sendWebhook(t.Context(), nil, h.URL, "", message{Text: "x"})
	if err == nil || !strings.Contains(err.Error(), "302") || len(h.got()) != 0 {
		t.Errorf("%v, %v", err, h.got())
	}
}

// TestTheLimitOfAnHour: a flood of alerts sends as many messages as the admin allows. The last one says that more wait.
func TestTheLimitOfAnHour(t *testing.T) {
	b, h := newBench(t), newHook(t)
	b.ways(apitypes.AlertChannels{WebhookEnabled: true, WebhookUrl: h.URL, PerHour: 3})
	var many []cause
	for i := range 10 {
		many = append(many, cause{key: fmt.Sprint(i), title: fmt.Sprint("alert ", i)})
	}
	b.open(b.rule("router", apitypes.RuleContent{SilentMinutes: 5}), noon, many...)
	for m := range 60 {
		b.deliverAt(minutes(m))
	}
	if got := h.got(); len(got) != 3 || !strings.Contains(got[2], "More messages wait: flo sends 3 in an hour") || strings.Contains(got[1], "More messages") {
		t.Errorf("%d messages: %v", len(got), got)
	}
	for m := 60; m < 130; m++ {
		b.deliverAt(minutes(m))
	}
	if got := h.got(); len(got) != 3 {
		t.Errorf("messages older than an hour left the server: %v", got[3:])
	}
	var given int
	must(t, b.pg.QueryRow(t.Context(), "SELECT count(*) FROM alert_message WHERE sent_at IS NULL AND error LIKE 'It waited for an hour%'").Scan(&given))
	if given != 7 {
		t.Errorf("%d messages say why they did not leave", given)
	}
}

func TestSyslog(t *testing.T) {
	m := message{Event: "opened", Severity: "critical", At: noon, Text: "Critical: one\ntwo\x07 " + strings.Repeat("é", 3000)}
	line := string(syslogLine(m, "flo-host"))
	if !strings.HasPrefix(line, "<26>1 2026-12-26T12:00:00.000Z flo-host flo - opened - Critical: one two") || strings.ContainsAny(line, "\n\x07") || len(line) > maxSyslog || strings.Contains(line, "\uFFFD\uFFFD") {
		t.Errorf("%q", line[:80])
	}
	m.Text = "Critical: one"
	udp, err := net.ListenPacket("udp", "127.0.0.1:0")
	must(t, err)
	defer udp.Close()
	must(t, sendSyslog(limited(t), "udp://"+udp.LocalAddr().String(), m))
	must(t, udp.SetReadDeadline(time.Now().Add(10*time.Second)))
	buf := make([]byte, 4096)
	n, _, err := udp.ReadFrom(buf)
	if err != nil || !strings.HasSuffix(string(buf[:n]), " flo - opened - Critical: one") {
		t.Errorf("%q %v", buf[:n], err)
	}
	tcp, err := net.Listen("tcp", "127.0.0.1:0")
	must(t, err)
	defer tcp.Close()
	must(t, sendSyslog(limited(t), "tcp://"+tcp.Addr().String(), m))
	c, err := tcp.Accept()
	must(t, err)
	defer c.Close()
	must(t, c.SetReadDeadline(time.Now().Add(10*time.Second)))
	var size int
	r := bufio.NewReader(c)
	if _, err = fmt.Fscanf(r, "%d ", &size); err != nil {
		t.Fatal(err)
	}
	rest, err := io.ReadAll(r)
	if err != nil || len(rest) != size {
		t.Errorf("the length says %d, and %d bytes came: %v", size, len(rest), err)
	}
}

// TestTheTest runs the button of the page to its end, with a worker that takes the job.
func TestTheTest(t *testing.T) {
	b, h := newBench(t), newHook(t)
	if err := RequestTest(t.Context(), b.pg, b.store, admin); err == nil || !strings.Contains(err.Error(), "No way for messages is on") {
		t.Errorf("with every way off: %v", err)
	}
	b.ways(apitypes.AlertChannels{WebhookEnabled: true, WebhookUrl: h.URL})
	worker := func() {
		for t.Context().Err() == nil {
			var id int64
			err := b.pg.QueryRow(t.Context(), "UPDATE job SET state = 'running' WHERE kind = $1 AND state = 'waiting' RETURNING id", TestJob).Scan(&id)
			if err != nil {
				time.Sleep(10 * time.Millisecond)
				continue
			}
			state, problem := "done", ""
			if _, err = b.Kinds()[TestJob](t.Context(), nil, nil); err != nil {
				state, problem = "failed", err.Error()
			}
			_, _ = b.pg.Exec(t.Context(), "UPDATE job SET state = $2, error = $3 WHERE id = $1", id, state, problem)
		}
	}
	go worker()
	must(t, RequestTest(t.Context(), b.pg, b.store, admin))
	if got := h.got(); len(got) != 1 || !strings.Contains(got[0], "This is a test message from flo") {
		t.Errorf("%v", got)
	}
	h.say(403)
	if err := RequestTest(t.Context(), b.pg, b.store, admin); err == nil || err.Error() != "The test message did not arrive: the webhook answered 403 and not 200. Look at the address, save it, and test again." {
		t.Errorf("a webhook that refuses: %v", err)
	}
	if err := RequestTest(t.Context(), b.pg, b.store, audit.Actor{Viewer: operator}); err == nil {
		t.Error("an operator sent a test")
	}
}
