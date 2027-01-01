package alerts

import (
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
)

// listener is a syslog server that counts what it gets.
type listener struct {
	address string
	got     atomic.Int64
}

func newListener(t *testing.T) *listener {
	c, err := net.ListenPacket("udp", "127.0.0.1:0")
	must(t, err)
	must(t, c.(*net.UDPConn).SetReadBuffer(1<<20))
	t.Cleanup(func() { _ = c.Close() })
	l := &listener{address: "udp://" + c.LocalAddr().String()}
	go func() {
		buf := make([]byte, maxSyslog)
		for {
			if _, _, err := c.ReadFrom(buf); err != nil {
				return
			}
			l.got.Add(1)
		}
	}()
	return l
}

// waitFor gives what came, as soon as it is as much as wanted.
func (l *listener) waitFor(n int64) int64 {
	for end := time.Now().Add(2 * time.Minute); l.got.Load() < n && time.Now().Before(end); {
		time.Sleep(5 * time.Millisecond)
	}
	return l.got.Load()
}

// staysAt gives what came after a moment in which nothing more should come. A message leaves within milliseconds.
func (l *listener) staysAt() int64 {
	time.Sleep(time.Second)
	return l.got.Load()
}

// newHanging is a webhook that takes a message and does not answer.
func newHanging(t *testing.T) (address string, got *atomic.Int64) {
	got = new(atomic.Int64)
	stop := make(chan struct{})
	s := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		got.Add(1)
		select {
		case <-stop:
		case <-r.Context().Done():
		}
	}))
	t.Cleanup(func() { close(stop); s.Close() })
	return s.URL, got
}

func many(n int) (out []cause) {
	for i := range n {
		out = append(out, cause{key: fmt.Sprint(i), title: fmt.Sprint("alert ", i)})
	}
	return out
}

func (b *bench) lastError() string {
	b.t.Helper()
	c, err := b.store.Channels(b.t.Context())
	must(b.t, err)
	return c.LastError
}

// TestAWebhookThatHangs costs syslog nothing, and is asked once in a run.
func TestAWebhookThatHangs(t *testing.T) {
	b, l := newBench(t), newListener(t)
	b.oneSend, b.sending = 200*time.Millisecond, 5*time.Second
	address, got := newHanging(t)
	b.ways(apitypes.AlertChannels{WebhookEnabled: true, WebhookUrl: address, SyslogEnabled: true, SyslogAddress: l.address, PerHour: 500})
	b.open(b.rule("router", apitypes.RuleContent{SilentMinutes: 5}), noon, many(60)...)
	if n := b.deliverAt(noon); n != 60 || l.waitFor(60) != 60 {
		t.Errorf("syslog got %d of 60 messages in the first run", l.got.Load())
	}
	if n := got.Load(); n != 1 {
		t.Errorf("a webhook that does not answer was asked %d times in one run", n)
	}
	b.deliverAt(minutes(1))
	if n := l.staysAt(); n != 60 {
		t.Errorf("syslog got %d messages", n)
	}
}

// TestTheLimitCountsTries: a webhook that refuses, or answers too late, may have shown the message all the same.
func TestTheLimitCountsTries(t *testing.T) {
	b, h, l := newBench(t), newHook(t), newListener(t)
	h.say(500)
	b.ways(apitypes.AlertChannels{WebhookEnabled: true, WebhookUrl: h.URL, SyslogEnabled: true, SyslogAddress: l.address, PerHour: 2})
	b.open(b.rule("router", apitypes.RuleContent{SilentMinutes: 5}), noon, many(40)...)
	for m := range 59 {
		b.deliverAt(minutes(m))
	}
	if n := len(h.got()); n != 2 {
		t.Errorf("a webhook with 2 messages an hour got %d", n)
	}
	if n := l.waitFor(2); n != 2 {
		t.Errorf("syslog with 2 messages an hour got %d", n)
	}
	b.open(b.rule("router", apitypes.RuleContent{SilentMinutes: 5}), minutes(61), many(1)...)
	h.say(200)
	b.deliverAt(minutes(61))
	if n := len(h.got()); n != 3 {
		t.Errorf("an hour later the webhook has %d messages, want one more", n)
	}
}

// TestABrokenWayStaysInSight: that syslog works says nothing about the webhook.
func TestABrokenWayStaysInSight(t *testing.T) {
	b, h, l := newBench(t), newHook(t), newListener(t)
	h.say(500)
	b.ways(apitypes.AlertChannels{WebhookEnabled: true, WebhookUrl: h.URL, SyslogEnabled: true, SyslogAddress: l.address})
	b.open(b.rule("router", apitypes.RuleContent{SilentMinutes: 5}), noon, many(3)...)
	for m := range 3 {
		b.deliverAt(minutes(m))
		if e := b.lastError(); e != "the webhook answered 500 and not 200" {
			t.Errorf("minute %d: an admin sees %q", m, e)
		}
	}
	h.say(200)
	b.deliverAt(minutes(9))
	if e := b.lastError(); e != "" {
		t.Errorf("the webhook works again, and an admin sees %q", e)
	}
}

// TestTheTestTriesEachWay, also when the first one fails.
func TestTheTestTriesEachWay(t *testing.T) {
	b, h, l := newBench(t), newHook(t), newListener(t)
	h.say(500)
	b.ways(apitypes.AlertChannels{WebhookEnabled: true, WebhookUrl: h.URL, SyslogEnabled: true, SyslogAddress: l.address})
	err := b.sendTest(t.Context())
	if err == nil || !strings.HasPrefix(err.Error(), "the webhook answered 500 and not 200") || !strings.Contains(err.Error(), "By syslog it left flo") {
		t.Errorf("the test says %v", err)
	}
	if l.waitFor(1) != 1 {
		t.Error("syslog got no test")
	}
	if e := b.lastError(); e != "the webhook answered 500 and not 200" {
		t.Errorf("an admin sees %q", e)
	}
	h.say(200)
	must(t, b.sendTest(t.Context()))
	if e := b.lastError(); e != "" {
		t.Errorf("both work, and an admin sees %q", e)
	}
}

// TestNoEndWithoutABeginning: nobody was told that it opened, so nobody is told that it closed.
func TestNoEndWithoutABeginning(t *testing.T) {
	b, h := newBench(t), newHook(t)
	h.say(500)
	b.ways(apitypes.AlertChannels{WebhookEnabled: true, WebhookUrl: h.URL})
	id := b.rule("router", apitypes.RuleContent{SilentMinutes: 5})
	b.open(id, noon, many(1)...)
	for m := range 40 {
		b.deliverAt(minutes(m))
	}
	h.say(200)
	b.open(id, minutes(50))
	b.deliverAt(minutes(50))
	if got := h.got(); len(got) != maxTries || strings.Contains(strings.Join(got, ""), "Ended") {
		t.Errorf("it got %v", got)
	}
}

// TestARefusedMessageCounts: a chat that refuses because of too many messages gets no more of them.
func TestARefusedMessageCounts(t *testing.T) {
	b, h := newBench(t), newHook(t)
	h.say(429)
	b.ways(apitypes.AlertChannels{WebhookEnabled: true, WebhookUrl: h.URL, PerHour: 1})
	b.open(b.rule("router", apitypes.RuleContent{SilentMinutes: 5}), noon, many(40)...)
	for m := range 59 {
		b.deliverAt(minutes(m))
	}
	if n := len(h.got()); n != 1 {
		t.Errorf("a webhook with 1 message an hour got %d", n)
	}
}
