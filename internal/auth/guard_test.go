package auth

import (
	"errors"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/config"
	"github.com/robert-patrick-texas/flo/internal/model"
)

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
		if want == 1 && !strings.Contains(err.Error(), "in 1 second.") {
			t.Error(err)
		}
		if _, _, err := b.try("example-operator", password, other); word(err) != "too_many" {
			t.Fatalf("another address gets more tries: %v", err)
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

// Failures from a time when the clock was ahead do not lock a name until that date, and never for longer than the longest wait.
func TestFailuresOfAClockThatWasAhead(t *testing.T) {
	for ahead, code := range map[time.Duration]string{30 * 24 * time.Hour: "", 10 * time.Second: "too_many"} {
		t.Run(ahead.String(), func(t *testing.T) {
			b := newBench(t)
			b.clock.Add(ahead)
			for range 12 {
				_, _, _ = b.try("example-operator", "wrong", desk)
				b.clock.Add(b.limits().LongestWait)
			}
			b.clock.Add(-ahead - b.limits().LongestWait)
			_, _, err := b.try("example-operator", password, other)
			if w, _ := errors.AsType[Waiting](err); word(err) != code || w.After > b.limits().LongestWait {
				t.Errorf("got %v after %v", err, w.After)
			}
		})
	}
}

// Failures in a row count for a name wherever they come from, until its right password. A quiet hour does not end them.
func TestManyAddressesTryOneName(t *testing.T) {
	b := newBench(t)
	for i, from := range []string{"192.0.2.1", "198.51.100.1", "2001:db8:1::1", "2001:db8:2::1", "203.0.113.9"} { // the last one is trusted, and counts
		if _, _, err := b.try("example-operator", "wrong", netip.MustParseAddr(from)); word(err) != "wrong_sign_in" {
			t.Fatalf("try %d: %v", i, err)
		}
	}
	if _, _, err := b.try("example-operator", password, netip.MustParseAddr("2001:db8:3::1")); word(err) != "too_many" {
		t.Errorf("a new address gets new tries: %v", err)
	}
	b.account("example-second", model.ReadOnly)
	if _, _, err := b.try("example-second", password, desk); err != nil {
		t.Errorf("another name waits too: %v", err)
	}
	b.clock.Add(time.Hour)
	if _, _, err := b.try("example-operator", "wrong", desk); word(err) != "wrong_sign_in" {
		t.Errorf("after an hour: %v", err)
	}
	if _, _, err := b.try("example-operator", password, other); word(err) != "too_many" {
		t.Errorf("an hour without a try ended the count: %v", err)
	}
	b.clock.Add(time.Minute)
	b.signedIn()
	for range 5 { // from the start again
		if _, _, err := b.try("example-operator", "wrong", desk); word(err) != "wrong_sign_in" {
			t.Fatalf("after the right password: %v", err)
		}
	}
}

func TestATrustedSourceNeverWaits(t *testing.T) {
	b := newBench(t)
	inside := []netip.Addr{netip.MustParseAddr("203.0.113.7"), netip.MustParseAddr("::ffff:203.0.113.7"), netip.MustParseAddr("2001:db8:42:9::1")}
	for i := range 60 { // more than one name and one address may fail
		if _, _, err := b.try("example-operator", "wrong", inside[i%3]); word(err) != "wrong_sign_in" {
			t.Fatalf("try %d: %v", i, err)
		}
	}
	if _, _, err := b.try("example-operator", password, desk); word(err) != "too_many" {
		t.Errorf("the failures of a trusted source do not count: %v", err)
	}
	if n := b.count("SELECT count(*) FROM audit WHERE action = 'sign-in-failed'"); n != 60 {
		t.Errorf("the audit has %d of 60 failed tries", n)
	}
	for _, from := range inside {
		if _, _, err := b.try("example-operator", password, from); err != nil {
			t.Errorf("%s: %v", from, err)
		}
		_, _, _ = b.try("example-operator", "wrong", desk)
	}
	for _, near := range []string{"203.0.112.255", "203.0.114.0", "2001:db8:43::1"} { // beside the ranges
		for range 6 {
			_, _, _ = b.try("example-operator", "wrong", netip.MustParseAddr(near))
		}
		if _, _, err := b.try("example-operator", password, netip.MustParseAddr(near)); word(err) != "too_many" {
			t.Errorf("%s is not in the list, and does not wait: %v", near, err)
		}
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

// Whoever tries many names cannot fill the settings database: the oldest failures go.
func TestTheFailuresHaveALimit(t *testing.T) {
	b := newBench(t)
	_, err := b.db.Exec(t.Context(), "INSERT INTO sign_in_failure (sign_in, address, last_at) SELECT 'name-' || n, '::', $1::timestamptz - n * interval '1 ms' FROM generate_series(1, 100010) n", b.clock.Now())
	must(t, err)
	b.tries.Store(99) // it looks at each hundredth try
	if _, _, err := b.try("example-operator", "wrong", desk); word(err) != "wrong_sign_in" {
		t.Error(err)
	}
	if n := b.count("SELECT count(*) FROM sign_in_failure"); n != 100_000 {
		t.Errorf("%d failures are kept", n)
	}
	if n := b.count("SELECT count(*) FROM sign_in_failure WHERE sign_in IN ('name-1', 'name-100010')"); n != 1 {
		t.Error("the oldest ones stay")
	}
}

func TestOnlyFourChecksAtOnce(t *testing.T) {
	b := newBench(t)
	_, who := b.signedIn()
	b.passwords.wait = time.Millisecond
	for range checksAtOnce {
		done, err := b.passwords.turn(t.Context())
		must(t, err)
		defer done()
	}
	if _, _, err := b.try("example-operator", password, desk); word(err) != "too_many" {
		t.Errorf("a fifth check: %v", err)
	}
	if err := b.ChangePassword(t.Context(), who, desk, apitypes.PasswordChange{Old: password, New: "five other words of mine"}); word(err) != "too_many" {
		t.Errorf("a fifth check, for a new password: %v", err)
	}
}

// What stands in auth.trusted_sources reaches the check, and a text that is no network is refused when the file is read.
func TestTrustedSourcesFromTheOptions(t *testing.T) {
	read := func(list string) (Limits, error) {
		dir := t.TempDir()
		must(t, os.WriteFile(filepath.Join(dir, "config.toml"), []byte("[auth]\ntrusted_sources = "+list+"\n"), 0o600))
		c, err := config.Load(dir)
		if err != nil {
			return Limits{}, err
		}
		return LimitsFrom(c), nil
	}
	l, err := read(`["203.0.113.0/24", "2001:db8:42::/48", "192.0.2.25/32"]`)
	must(t, err)
	for address, want := range map[string]bool{"203.0.113.200": true, "::ffff:203.0.113.200": true, "2001:db8:42:ffff::1": true, "192.0.2.25": true, "192.0.2.26": false, "2001:db8:41::1": false} {
		if l.trusts(netip.MustParseAddr(address)) != want {
			t.Errorf("%s: trusted is not %v", address, want)
		}
	}
	if l, err := read("[]"); err != nil || l.trusts(desk) || l.trusts(netip.Addr{}) {
		t.Errorf("an empty list trusts somebody: %v", err)
	}
	for _, bad := range []string{`[""]`, `["192.0.2.25"]`, `["office"]`, `["::ffff:203.0.113.0/120"]`} {
		if _, err := read(bad); err == nil {
			t.Errorf("%s is taken", bad)
		}
	}
}
