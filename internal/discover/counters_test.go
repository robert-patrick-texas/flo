package discover

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/settings"
	"github.com/robert-patrick-texas/flo/internal/snmp/snmptest"
)

// full stops taking rows while full is set.
type full struct {
	model.CounterSink
	full bool
}

func (f *full) PutCounters(ctx context.Context, rows []model.InterfaceCounters) error {
	if f.full {
		return errors.New("the flow database is away")
	}
	return f.CounterSink.PutCounters(ctx, rows)
}

func (b *bench) circuit(name string, i apitypes.Interface) {
	b.t.Helper()
	_, _, err := b.store.Circuits.Create(b.ctx, root, apitypes.CircuitInput{Name: name, InterfaceId: &i.Id, RateIn: 1e9, RateOut: 1e9, Enabled: true}, false)
	must(b.t, err)
}

// meter is a router with a circuit on Te0/0/0, and a clock that goes on by full steps.
type meter struct {
	*bench
	sink  *full
	agent *snmptest.Agent
	id    int64
	wan   snmptest.Interface
	at    time.Time
}

func newMeter(t *testing.T, before ...func(*snmptest.Agent, int)) *meter {
	b := newBench(t)
	b.v2c()
	m := &meter{bench: b, sink: &full{CounterSink: b.sink}, wan: snmptest.Interface{Index: 7, Name: "Te0/0/0", In: 1 << 40, Out: 100}, at: time.Date(2026, 12, 26, 15, 0, 0, 0, time.UTC)}
	b.o.Counters = m.sink
	o := snmptest.Options{Community: community}
	if len(before) > 0 {
		o.Before = before[0]
	}
	m.agent = snmptest.Start(t, o, m.wan)
	m.id = b.router("s01-wan-r01", "snmp", m.agent)
	b.ask(m.id)
	b.circuit("S01 main", b.interfaces(m.id)["Te0/0/0"])
	return m
}

// step lets 5 minutes and some bytes pass, and reads the counters.
func (m *meter) step(in, out uint64) error {
	m.wan.In, m.wan.Out = m.wan.In+in, m.wan.Out+out
	m.agent.Set(m.wan)
	m.agent.Pass(5 * time.Minute)
	m.at = m.at.Add(5 * time.Minute)
	return m.poll(m.ctx, m.at)
}

// last wants n rows, and the last one with these bytes.
func (m *meter) last(n int, start time.Time, seconds uint32, in, out uint64) {
	m.t.Helper()
	rows := m.bench.sink.Counters()
	if len(rows) != n {
		m.t.Fatalf("%d rows, want %d: %+v", len(rows), n, rows)
	}
	if n == 0 {
		return
	}
	r := rows[n-1]
	if r.Router != uint32(m.id) || r.Index != m.wan.Index || r.Time < start.Unix() || r.Time > start.Unix()+60 || // a busy host answers late
		r.Seconds != seconds || r.InBytes == nil || *r.InBytes != in || *r.OutBytes != out || r.Source != "snmp" {
		m.t.Errorf("got %+v, in %d, out %d; want %d and %d in %d seconds from %v", r, *r.InBytes, *r.OutBytes, in, out, seconds, start)
	}
}

func TestPoll(t *testing.T) {
	m := newMeter(t)
	other := snmptest.Start(t, snmptest.Options{Community: community, Address: "127.0.0.2"}, m.wan)
	vakr := m.router("s01-wan-r02", "snmp", other)
	m.ask(vakr)
	m.circuit("S01 backup", m.interfaces(vakr)["Te0/0/0"])
	m.exec("UPDATE router SET interfaces_from = 'vakr' WHERE id = $1", vakr)
	asked := other.Asked()
	must(t, m.step(1000, 0))
	m.last(0, m.at, 0, 0, 0) // the first reading says nothing yet
	first := m.at
	must(t, m.step(700, 70))
	m.last(1, first, 300, 700, 70)
	if other.Asked() != asked {
		t.Error("flo asked a router whose interfaces come from vakr")
	}
}

// A router whose interfaces come from a CSV gives its counters when it has a credential of its own. Its names stay those of the CSV.
func TestPollARouterOfACSV(t *testing.T) {
	b := newBench(t)
	c := b.v2c()
	a := snmptest.Start(t, snmptest.Options{Community: community}, snmptest.Interface{Index: 7, Name: "Te0/0/0", Descr: "TenGigabitEthernet0/0/0"}, snmptest.Interface{Index: 8, Name: "Gi0/1"})
	id := b.router("s01-wan-r01", "csv", a)
	_, err := b.store.Change(b.ctx, root, false, func(ctx context.Context, tx *settings.Tx) error {
		_, err := tx.Observe(ctx, id, "csv", []model.ImportedInterface{{Name: "TenGigabitEthernet0/0/0", Index: 7}, {Name: "Vlan8", Index: 8}})
		return err
	})
	must(t, err)
	for name, i := range b.interfaces(id) {
		b.circuit("S01 "+name, i)
	}
	at := time.Date(2026, 12, 26, 15, 0, 0, 0, time.UTC)
	steps := func() {
		t.Helper()
		for range 2 {
			a.Pass(5 * time.Minute)
			at = at.Add(5 * time.Minute)
			must(t, b.poll(b.ctx, at))
		}
	}
	steps()
	if a.Asked() != 0 || b.log.String() != "" { // SNMP is off for it, and nothing is wrong
		t.Errorf("the log says %q", b.log)
		t.Error("the default credential is for routers whose source is SNMP, and flo asked another one with it")
	}
	b.exec("UPDATE router SET snmp_credential_id = $1 WHERE id = $2", c.Id, id)
	steps()
	if rows := b.sink.Counters(); len(rows) != 1 || rows[0].Index != 7 {
		t.Errorf("got %+v, want the one interface whose name is right", rows)
	}
	if due := b.due(time.Now().Add(20 * time.Minute)); due != nil {
		t.Errorf("due is %v, and its interfaces do not come from SNMP", due)
	}
}

// The flow database is away for a step, and then the router is. Nothing is lost, and nothing counts twice.
func TestPollOverAGap(t *testing.T) {
	m := newMeter(t)
	must(t, m.step(1000, 0))
	first := m.at
	m.sink.full = true
	if err := m.step(10, 1); err == nil {
		t.Error("the rows were not stored, and flo says nothing")
	}
	m.sink.full = false
	m.agent.Silence(true)
	must(t, m.step(10, 1))
	has(t, m.log.String(), "a router does not give its counters")
	m.agent.Silence(false)
	must(t, m.step(10, 1))
	m.last(1, first, 900, 30, 3)
	has(t, m.log.String(), "a router gives its counters again")

	// After three steps without an answer, the readings do not belong together any more.
	m.at = m.at.Add(time.Hour)
	must(t, m.step(5, 5))
	m.last(1, first, 900, 30, 3)
	again := m.at
	must(t, m.step(6, 6))
	m.last(2, again, 300, 6, 6)
}

// Another interface has the number of the circuit now. Its bytes are not those of the circuit, and flo asks the router again.
func TestPollAfterNewNumbers(t *testing.T) {
	b := newBench(t)
	b.v2c()
	wan, lan := snmptest.Interface{Index: 7, Name: "Te0/0/0"}, snmptest.Interface{Index: 8, Name: "Gi0/1"}
	a := snmptest.Start(t, snmptest.Options{Community: community}, wan, lan)
	id := b.router("s01-wan-r01", "snmp", a)
	b.ask(id)
	b.circuit("S01 main", b.interfaces(id)["Te0/0/0"])
	at := time.Date(2026, 12, 26, 15, 0, 0, 0, time.UTC)
	step := func() {
		t.Helper()
		a.Pass(5 * time.Minute)
		at = at.Add(5 * time.Minute)
		must(t, b.poll(b.ctx, at))
	}
	step()
	later := time.Now().Add(20 * time.Minute) // after the pause
	if due := b.due(later); due != nil {
		t.Fatalf("nothing happened, and due is %v", due)
	}
	wan.Index, lan.Index = 8, 7
	a.Set(wan, lan)
	step()
	step()
	if rows := b.sink.Counters(); len(rows) != 0 {
		t.Errorf("flo gives the bytes of another interface to the circuit: %+v", rows)
	}
	if n := strings.Count(b.log.String(), "another number now"); n != 1 {
		t.Errorf("the log says it %d times: %s", n, b.log)
	}
	if due := b.due(later); len(due) != 1 {
		t.Fatalf("the numbers changed, and due is %v", due)
	}
	b.ask(id)
	if names, err := b.measured(b.ctx); err != nil || len(names[id]) != 1 || names[id][8] != "Te0/0/0" {
		t.Errorf("flo reads the counters of %v, %v; want only the new number", names, err)
	}
	step()
	step()
	if rows := b.sink.Counters(); len(rows) != 1 || rows[0].Index != 8 {
		t.Errorf("got %+v", rows)
	}

	// A restart alone is a reason to ask again too.
	if due := b.due(later); due != nil {
		t.Fatalf("nothing happened, and due is %v", due)
	}
	a.Restart(0, wan, lan)
	at = at.Add(5 * time.Minute)
	must(t, b.poll(b.ctx, at))
	if due := b.due(later); len(due) != 1 {
		t.Errorf("the router restarted, and due is %v", due)
	}
	if rows := b.sink.Counters(); len(rows) != 1 {
		t.Errorf("counters over a restart: %+v", rows)
	}
}

// The router restarts twice, or another one answers at its address: its clock went on by another time than that of flo.
func TestPollWithAnotherClock(t *testing.T) {
	for name, up := range map[string][2]time.Duration{"two restarts": {2 * time.Minute, 4 * time.Minute}, "another router": {time.Hour, 300 * 24 * time.Hour}} {
		t.Run(name, func(t *testing.T) {
			m := newMeter(t)
			for n, d := range up {
				m.wan.In, m.wan.Out = uint64(n+1)*1000, uint64(n+1)*1000
				m.agent.Restart(d, m.wan)
				m.at = m.at.Add(5 * time.Minute)
				must(t, m.poll(m.ctx, m.at))
			}
			m.last(0, m.at, 0, 0, 0)
			last := m.at
			must(t, m.step(10, 20))
			m.last(1, last, 300, 10, 20)
		})
	}
}

// A row begins when the router gave the reading before, and not at the step: others can hold flo up for minutes.
func TestTheTimeOfARow(t *testing.T) {
	var lose atomic.Bool
	m := newMeter(t, func(a *snmptest.Agent, _ int) { a.Silence(lose.CompareAndSwap(true, false)) })
	lose.Store(true) // the first question is lost, and flo asks again after the timeout of 1 second
	must(t, m.step(1, 1))
	p := port{m.id, m.wan.Index}
	if late := m.readings[p].at.Sub(m.at); late < time.Second || late > time.Minute {
		t.Errorf("the answer came a second after the step, and flo says %v", late)
	}
	first := m.at.Add(3 * time.Minute)
	m.readings[p] = reading{first, m.readings[p].Count}
	m.agent.Pass(-3 * time.Minute) // 2 minutes between the two
	must(t, m.step(7, 8))
	m.last(1, first, 120, 7, 8)
}

// Package settings stores a name in a clean form. The router still says it as it is.
func TestPollANameThatWasCleaned(t *testing.T) {
	for _, name := range []string{"a\tb", "u\u0308plink", "Gi0/1 " + strings.Repeat("x", 210), "B\xfcro"} {
		t.Run(strings.ToValidUTF8(name[:3], ""), func(t *testing.T) {
			m := newMeter(t)
			m.wan.Name = name
			m.agent.Set(m.wan)
			m.ask(m.id)
			for stored, i := range m.interfaces(m.id) {
				if stored != "Te0/0/0" { // the one that is gone now
					m.circuit("S01 other", i)
				}
			}
			must(t, m.step(1, 1))
			first := m.at
			must(t, m.step(3, 4))
			m.last(1, first, 300, 3, 4)
		})
	}
}

// A circuit that is deleted costs no question.
func TestPollWithoutCircuits(t *testing.T) {
	m := newMeter(t)
	m.exec("UPDATE circuit SET deleted_at = now()")
	asked := m.agent.Asked()
	must(t, m.step(1, 1))
	if m.agent.Asked() != asked {
		t.Error("flo asked for the counters of a circuit that is gone")
	}
}

// Each of the two reasons for no answer in time is true: one router was asked, and the other one was not.
func TestPollOutOfTime(t *testing.T) {
	m := newMeter(t)
	m.agent.Silence(true)
	list, err := m.targets(m.ctx, "r.id = $1", m.id)
	must(t, err)
	ctx, stop := context.WithTimeoutCause(m.ctx, 100*time.Millisecond, errLate)
	defer stop()
	for _, want := range []error{errCut, errLate} {
		if got := m.Service.count(ctx, list[0], map[uint32]string{7: "Te0/0/0"}); !errors.Is(got.err, want) {
			t.Errorf("got %v, want %v", got.err, want)
		}
	}
}
