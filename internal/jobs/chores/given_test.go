package chores

import (
	"context"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/audit"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// asking has a range of the enterprise and a name server that knows every host. It gives the addresses that it was asked for since the last call.
func asking(t *testing.T, during func(netip.Addr)) (*bench, func() string) {
	b := newBench(t)
	_, _, err := b.store.Entries.Create(t.Context(), audit.System, apitypes.RangeEntryInput{Prefix: "198.18.0.0/16", Site: "S01", Scope: "private"}, false)
	must(t, err)
	var mu sync.Mutex
	var asked []string
	b.o.lookup = func(_ context.Context, a netip.Addr) ([]string, error) {
		mu.Lock()
		defer mu.Unlock()
		if asked = append(asked, a.String()); during != nil {
			during(a)
		}
		return []string{"dns.example.com."}, nil
	}
	return b, func() string {
		t.Helper()
		asked = nil
		_, err := b.names(t.Context(), nil, func(float64) {})
		must(t, err)
		slices.Sort(asked)
		return strings.Join(asked, " ")
	}
}

func (b *bench) give(address string) int64 {
	b.t.Helper()
	x, _, err := b.store.GivenNames.Create(b.t.Context(), audit.System, apitypes.HostNameInput{Address: address, Name: "given.example.com"}, false)
	must(b.t, err)
	return x.Id
}

// flo asks no name server about a host whose name somebody gave, and asks when that name is gone.
func TestAGivenNameIsNotAskedFor(t *testing.T) {
	t.Parallel()
	b, run := asking(t, nil)
	b.flow(ten.Add(-time.Minute), "198.18.0.1", "203.0.113.9", model.ScopePrivate, 1)
	b.flow(ten.Add(-time.Minute), "198.18.0.2", "203.0.113.9", model.ScopePrivate, 1)
	id := b.give("198.18.0.1")
	if got := run(); got != "198.18.0.2" {
		t.Errorf("asked for %q", got)
	}
	must(t, b.store.GivenNames.Delete(t.Context(), audit.System, id, 1))
	if got := run(); got != "198.18.0.1" {
		t.Errorf("without the given name, asked for %q", got)
	}
}

// The names of 60 hosts are given while the job asks about the first 20 of them.
func TestANameThatIsGivenWhileTheJobRuns(t *testing.T) {
	t.Parallel()
	var b *bench
	var once sync.Once
	b, run := asking(t, func(netip.Addr) {
		once.Do(func() {
			_, err := b.db.Exec(t.Context(), "INSERT INTO given_name (address, name) SELECT '198.18.0.0'::inet + i, 'given.example.com' FROM generate_series(1, 60) i")
			must(t, err)
		})
	})
	b.hosts(ten.Add(-time.Minute), "198.18", 60)
	if got := len(strings.Fields(run())); got != askAtOnce {
		t.Errorf("flo asked about %d hosts, want %d", got, askAtOnce)
	}
}

// An admin clears the names while the job looks them up. Both end, and what the job finds later is there.
func TestClearingWhileTheJobRuns(t *testing.T) {
	t.Parallel()
	var b *bench
	asked, cleared := 0, 0
	b, run := asking(t, func(netip.Addr) {
		if asked++; asked%askAtOnce == 5 {
			out, err := b.store.ClearHostNames(t.Context(), audit.System, apitypes.HostNameClearing{}, false)
			must(t, err)
			cleared += int(out.Names)
		}
	})
	b.hosts(ten.Add(-time.Minute), "198.18", 5*askAtOnce)
	run()
	if left := b.pg("SELECT count(*) FROM host_name"); left != "20" || cleared != 4*askAtOnce {
		t.Errorf("%d names were cleared, and %s are left", cleared, left)
	}
	if got := len(strings.Fields(run())); got != 4*askAtOnce {
		t.Errorf("the next run asks about %d hosts, want %d", got, 4*askAtOnce)
	}
}

// worker.names_kept says when flo asks again. A host without a name waits for a day, or for that time when it is shorter.
func TestHowLongANameIsGood(t *testing.T) {
	t.Parallel()
	const hour = time.Hour
	for _, x := range []struct {
		kept, after time.Duration
		want        string
	}{
		{7 * 24 * hour, 23 * hour, ""}, {7 * 24 * hour, 25 * hour, "198.18.0.2"}, {7 * 24 * hour, 7*24*hour + hour, "198.18.0.1 198.18.0.2"},
		{2 * hour, hour, ""}, {2 * hour, 3 * hour, "198.18.0.1 198.18.0.2"}, {90 * 24 * hour, 89 * 24 * hour, "198.18.0.2"}, {90 * 24 * hour, 91 * 24 * hour, "198.18.0.1 198.18.0.2"},
	} {
		t.Run(x.kept.String()+" "+x.after.String(), func(t *testing.T) {
			b, run := asking(t, nil)
			b.o.Kept = func() time.Duration { return x.kept }
			_, err := b.db.Exec(t.Context(), "INSERT INTO host_name (address, name, looked_up_at) VALUES ('198.18.0.1', 'a.example.com', $1), ('198.18.0.2', NULL, $1)", ten.Add(-x.after))
			must(t, err)
			b.flow(ten.Add(-time.Minute), "198.18.0.1", "203.0.113.9", model.ScopePrivate, 1)
			b.flow(ten.Add(-time.Minute), "198.18.0.2", "203.0.113.9", model.ScopePrivate, 1)
			if got := run(); got != x.want {
				t.Errorf("asked for %q, want %q", got, x.want)
			}
		})
	}
}

// More hosts are due than one run asks for. Each gets its turn, however little traffic it has: first those that flo never asked about, and then
// those that wait the longest.
func TestEachHostGetsItsTurn(t *testing.T) {
	t.Parallel()
	b, run := asking(t, nil)
	b.o.Kept = func() time.Duration { return time.Hour }
	at := ten.Add(-10 * time.Minute)
	b.hosts(at, "198.18", mostNames+2) // of the same traffic, so 198.18.20.1 and 198.18.20.2 come last
	b.hosts(at, "198.18", mostNames)
	_, err := b.db.Exec(t.Context(), `INSERT INTO host_name (address, name, looked_up_at)
		SELECT '198.18.0.0'::inet + i / 250 * 256 + i % 250 + 1, 'dns.example.com', $1::timestamptz - interval '2 hours' FROM generate_series(0, $2::int - 1) i`, ten, mostNames)
	must(t, err)
	last := func() string {
		asked := strings.Fields(run())
		if len(asked) != mostNames {
			t.Errorf("flo asked about %d hosts", len(asked))
		}
		return strings.Join(slices.DeleteFunc(asked, func(a string) bool { return !strings.HasPrefix(a, "198.18.20.") }), " ")
	}
	if got := last(); got != "198.18.20.1 198.18.20.2" {
		t.Errorf("of the new hosts flo asked about %q", got)
	}
	_, err = b.db.Exec(t.Context(), "UPDATE host_name SET looked_up_at = $1::timestamptz - CASE WHEN address <<= '198.18.20.0/24' THEN interval '5 hours' ELSE interval '2 hours' END", ten)
	must(t, err)
	if got := last(); got != "198.18.20.1 198.18.20.2" {
		t.Errorf("of the hosts that wait the longest flo asked about %q", got)
	}
}

// The job writes the names of several hosts at once, in any order, while an admin clears all of them. Neither waits for a row of the other.
func TestClearingWhileNamesAreWritten(t *testing.T) {
	t.Parallel()
	b := newBench(t)
	found := map[netip.Addr]string{}
	for a := netip.MustParseAddr("198.18.0.1"); len(found) < 200; a = a.Next() {
		found[a] = "dns.example.com"
	}
	const times = 40
	written := make(chan error, times)
	go func() {
		for range times {
			written <- b.Chores.keep(t.Context(), found)
		}
	}()
	for range times {
		_, err := b.store.ClearHostNames(t.Context(), audit.System, apitypes.HostNameClearing{}, false)
		must(t, err)
		must(t, <-written)
	}
}
