package discover

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/ClickHouse/ch-go/chpool"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/chdb"
	"github.com/robert-patrick-texas/flo/internal/snmp/snmptest"
	"github.com/robert-patrick-texas/flo/internal/testdb"
)

func TestDue(t *testing.T) {
	now := time.Date(2026, 12, 26, 15, 0, 0, 0, time.UTC)
	ago := func(d time.Duration) time.Time { return now.Add(-d) }
	slot := ago(8 * time.Hour)
	for name, x := range map[string]struct {
		t    target
		news time.Time
		want bool
	}{
		"new":                       {target{}, time.Time{}, true},
		"asked today":               {target{Asked: ago(7 * time.Hour)}, time.Time{}, false},
		"asked yesterday":           {target{Asked: ago(9 * time.Hour)}, time.Time{}, true},
		"restarted since":           {target{Asked: ago(7 * time.Hour)}, ago(time.Hour), true},
		"restarted before":          {target{Asked: ago(7 * time.Hour)}, ago(7*time.Hour + time.Minute), false},
		"news too soon":             {target{Asked: ago(14 * time.Minute)}, ago(time.Minute), false},
		"news after a pause":        {target{Asked: ago(15 * time.Minute)}, ago(14 * time.Minute), true},
		"failed just now":           {target{Asked: ago(time.Minute), Failures: 1, Problem: "x"}, time.Time{}, false},
		"failed once":               {target{Asked: ago(15 * time.Minute), Failures: 1, Problem: "x"}, time.Time{}, true},
		"failed often":              {target{Asked: ago(7 * time.Hour), Failures: 4, Problem: "x"}, time.Time{}, false},
		"failed often, a new day":   {target{Asked: ago(9 * time.Hour), Failures: 4, Problem: "x"}, time.Time{}, true},
		"failed, and was corrected": {target{Asked: ago(2 * time.Minute), Failures: 4, Problem: "x", Edited: ago(time.Minute)}, time.Time{}, true},
		"edited, and nothing wrong": {target{Asked: ago(2 * time.Minute), Edited: ago(time.Minute)}, time.Time{}, false},
		"some are left out":         {target{Asked: ago(20 * time.Minute), Problem: noteLeftOut(2)}, time.Time{}, false},
		"asked by a clock ahead":    {target{Asked: ago(-30 * 24 * time.Hour)}, time.Time{}, true},
		"asked a second from now":   {target{Asked: ago(-time.Second)}, time.Time{}, false},
		"nothing in the way now":    {target{Asked: ago(2 * time.Minute), Problem: "x"}, time.Time{}, true},
	} {
		if got := x.t.due(now, slot, x.news); got != x.want {
			t.Errorf("%s: due is %v", name, got)
		}
	}
}

func TestTheDailyTurnIsSpread(t *testing.T) {
	s := New(Options{Config: options(t, "[time]\nzone = \"America/New_York\"\n[snmp]\ndiscover_at = \"23:45\"\n")})
	zone := s.o.Config().Zone()
	for _, now := range []time.Time{time.Date(2026, 12, 26, 23, 0, 0, 0, zone), time.Date(2026, 12, 26, 0, 5, 0, 0, zone), time.Date(2026, 3, 8, 12, 0, 0, 0, zone), time.Date(2026, 11, 1, 12, 0, 0, 0, zone)} {
		var parts [6]int
		for id := range int64(500) {
			turn := s.slot(100+id, now)
			start := time.Date(2026, turn.In(zone).Add(-30*time.Minute).Month(), turn.In(zone).Add(-30*time.Minute).Day(), 23, 45, 0, 0, zone)
			after := turn.Sub(start)
			if turn.After(now) || now.Sub(turn) > 25*time.Hour || after < 0 || after >= spread {
				t.Fatalf("at %v the turn of %d is %v, %v after the start", now, id, turn, after)
			}
			parts[after/(5*time.Minute)]++
		}
		if slices.Min(parts[:]) < 60 && now.Hour() != 0 || slices.Max(parts[:]) > 110 {
			t.Errorf("at %v each 5 minutes have %v routers of 500", now, parts)
		}
	}
}

func TestOffUntilACredential(t *testing.T) {
	b := newBench(t)
	a := snmptest.Start(t, snmptest.Options{Community: community}, snmptest.Interface{Index: 1, Name: "Gi0/1"})
	id := b.router("s01-wan-r01", "snmp", a)
	csv := b.router("s01-wan-r02", "csv", snmptest.Start(t, snmptest.Options{Address: "127.0.0.2"}))
	now := time.Now()
	for range 2 {
		if due := b.due(now); due != nil {
			t.Errorf("flo asks %v without a credential", due)
		}
		has(t, b.find(id).DiscoverError, "no SNMP credential yet")
	}
	c := b.v2c()
	if due := b.due(now); !slices.Equal(due, []int64{id}) {
		t.Fatalf("with a credential, due is %v", due)
	}
	b.ask(id)
	if due := b.due(now); due != nil || b.find(id).DiscoverError != "" {
		t.Errorf("after a good answer, due is %v, and the page says %q", due, b.find(id).DiscoverError)
	}
	change := func(enabled bool) {
		var err error
		c, _, err = b.store.Credentials.Update(b.ctx, root, c.Id, c.Revision, apitypes.SnmpCredentialInput{Name: "default", Version: "v2c", Default: true, Enabled: enabled}, false)
		must(t, err)
	}
	change(false)
	if due := b.due(now.Add(48 * time.Hour)); due != nil {
		t.Errorf("flo asks %v with a disabled credential", due)
	}
	has(t, b.find(id).DiscoverError, "is disabled")
	asked := a.Asked()
	has(t, b.ask(id).Summary, "is disabled")
	if a.Asked() != asked {
		t.Error("flo sent a packet with a disabled credential")
	}
	change(true)
	if due := b.due(now); !slices.Equal(due, []int64{id}) {
		t.Errorf("enabled again, due is %v", due)
	}
	if b.find(csv).DiscoverError != "" {
		t.Error("flo says something of a router whose interfaces come from a CSV")
	}
}

// Jobs never pile up: what is due stays due until it is asked.
func TestOneJobAtATime(t *testing.T) {
	b := newBench(t)
	b.v2c()
	b.router("s01-wan-r01", "snmp", snmptest.Start(t, snmptest.Options{}))
	for n := range 5 {
		must(t, b.tick(b.ctx, time.Now().Add(time.Duration(n)*time.Minute)))
	}
	if n := one[int](b, "SELECT count(*) FROM job"); n != 1 {
		t.Errorf("%d jobs", n)
	}
}

func TestFlowsShowNewNumbers(t *testing.T) {
	b := newBench(t)
	flows := testdb.ClickHouse(t)
	away := errors.New("the flow database is away")
	open := func(context.Context) (*chpool.Pool, error) { return flows, away }
	b.o.Events = FlowEvents(func(ctx context.Context) (*chpool.Pool, error) { return open(ctx) })
	b.v2c()
	a := snmptest.Start(t, snmptest.Options{Community: community}, snmptest.Interface{Index: 1, Name: "Gi0/1"})
	id := b.router("s01-wan-r01", "snmp", a)
	if err := b.tick(b.ctx, time.Now()); !errors.Is(err, away) {
		t.Errorf("got %v", err)
	}
	if n := one[int](b, "SELECT count(*) FROM job"); n != 1 {
		t.Error("without the flow database, flo asks no router")
	}
	away = nil
	b.exec("UPDATE job SET state = 'done'")
	b.ask(id)
	now := time.Now().Add(20 * time.Minute)
	event := func(kind string, router int64, at time.Time) {
		must(t, chdb.Exec(b.ctx, flows, "INSERT INTO router_event SELECT toDateTime("+number(at.Unix())+"), "+number(router)+", 0, '"+kind+"', 1, ''"))
	}
	event("silent", id, now.Add(-time.Minute))
	event("restarted", id, time.Now().Add(-time.Hour))   // before the last question
	event("restarted", id+1, now.Add(-time.Minute))      // another router
	event("unknown-interface", id, now.Add(time.Minute)) // later than now: a wrong clock
	if due := b.due(now); due != nil {
		t.Errorf("nothing is new, and due is %v", due)
	}
	now = time.Now().Add(23 * time.Hour) // flo-worker was away for most of a day
	b.o.Config = quick(t, `discover_at = "`+now.UTC().Add(time.Hour).Format("15:04")+`"`)
	b.exec("UPDATE router_asked SET at = $1", now.Add(-22*time.Hour))
	for _, kind := range []string{"restarted", "unknown-interface"} {
		event(kind, id, now.Add(-21*time.Hour))
		if due := b.due(now); !slices.Equal(due, []int64{id}) {
			t.Errorf("after the event %s, due is %v", kind, due)
		}
		must(t, chdb.Exec(b.ctx, flows, "TRUNCATE TABLE router_event"))
	}
}

func TestEveryStep(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		log := &logged{}
		s := New(Options{Log: slog.New(slog.NewTextHandler(log, nil))})
		ctx, stop := context.WithCancel(t.Context())
		var at []time.Time
		done := make(chan struct{})
		time.Sleep(2 * time.Minute)
		go func() {
			defer close(done)
			s.every(ctx, "no luck", func() time.Duration { return 5 * time.Minute }, func(ctx context.Context, now time.Time) error {
				at = append(at, now)
				if len(at) <= 2 {
					<-ctx.Done() // it takes too long
					return errors.New("made up")
				}
				return nil
			})
		}()
		time.Sleep(29 * time.Minute)
		stop()
		<-done
		if len(at) != 4 {
			t.Errorf("the work ran at %v", at)
		}
		for _, a := range at {
			if !a.Equal(a.Truncate(5 * time.Minute)) {
				t.Errorf("the work ran at %v", a)
			}
		}
		if text := log.String(); strings.Count(text, "\n") != 2 {
			t.Errorf("the log is %q, want one line for the trouble and one for its end", text)
		}
	})
}

func number(n int64) string { return strconv.FormatInt(n, 10) }

// A router that is dead is asked again three times, and then once a day: the count of the failures goes on.
func TestADeadRouterIsNotAskedForEver(t *testing.T) {
	b := newBench(t)
	b.v2c()
	var id int64
	t.Run("start", func(t *testing.T) { id = b.router("s01-wan-r01", "snmp", snmptest.Start(t, snmptest.Options{})) }) // it stops here
	asked := 0
	for now := time.Now(); b.due(now) != nil && asked < 10; now = time.Now().Add(pause + time.Second) {
		b.ask(id)
		asked++
	}
	if asked != 1+retries || one[int](b, "SELECT failures FROM router_asked") != asked {
		t.Errorf("flo asked a dead router %d times, want %d", asked, 1+retries)
	}
	again := snmptest.Start(t, snmptest.Options{Community: community}, snmptest.Interface{Index: 1, Name: "Gi0/1"})
	b.ports[again.Address().Addr()] = again.Address().Port()
	b.ask(id)
	if n := one[int](b, "SELECT failures FROM router_asked"); n != 0 {
		t.Errorf("after a good answer, %d failures", n)
	}
}

// The problem of SNMP goes with SNMP.
func TestAnOldProblemGoes(t *testing.T) {
	b := newBench(t)
	id := b.router("s01-wan-r01", "snmp", snmptest.Start(t, snmptest.Options{}))
	must(t, b.tick(b.ctx, time.Now()))
	has(t, b.find(id).DiscoverError, "no SNMP credential yet")
	b.exec("UPDATE router SET interfaces_from = 'router' WHERE id = $1", id)
	must(t, b.tick(b.ctx, time.Now()))
	if text := b.find(id).DiscoverError; text != "" {
		t.Errorf("the source is no longer SNMP, and the page says %q", text)
	}
}
