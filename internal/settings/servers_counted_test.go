package settings

import (
	"fmt"
	"net/netip"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
)

// TestCountedServers: the moment stands at the servers that were counted, and the number says that it is new. Another program sees each change.
func TestCountedServers(t *testing.T) {
	b := newBench(t)
	other := New(b.db, Options{Directory: t.TempDir()})
	b.server(apitypes.EnterpriseServerInput{Name: "Payroll", Entries: []apitypes.ServerEntryInput{inside("192.0.2.1", 0)}})
	b.server(apitypes.EnterpriseServerInput{Name: "Empty"})
	table, number, err := other.Servers(b.ctx)
	must(t, err)
	late := b.server(apitypes.EnterpriseServerInput{Name: "Late", Entries: []apitypes.ServerEntryInput{inside("192.0.2.2", 0)}})
	since := time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC)
	must(t, b.ServersCounted(b.ctx, table, since))
	counted, next, err := other.Servers(b.ctx)
	must(t, err)
	must(t, b.ServersCounted(b.ctx, table, since.AddDate(0, 0, 1))) // the first moment stays
	b.unchanged(other, next)
	table = counted
	if next <= number || table.Find(netip.MustParseAddr("192.0.2.2"), 6, 1, 1) != uint32(late.Id) {
		t.Errorf("another program has the number %d after %d", next, number)
	}
	names, err := other.ServerNames(b.ctx)
	must(t, err)
	got := ""
	for _, x := range names {
		got += fmt.Sprintf("%s %v\n", x.Name, x.CountedSince.Equal(since))
	}
	if got != "Empty true\nLate false\nPayroll true\n" {
		t.Errorf("counted: %q", got)
	}
	hole := since.AddDate(0, 0, 3) // some traffic before it was never counted
	must(t, b.ServersCountedFrom(b.ctx, hole))
	_, next, err = other.Servers(b.ctx)
	must(t, err)
	must(t, b.ServersCountedFrom(b.ctx, since)) // it never goes back
	b.unchanged(other, next)
	names, err = other.ServerNames(b.ctx)
	if err != nil || !names[0].CountedSince.Equal(hole) || !names[1].CountedSince.IsZero() || !names[2].CountedSince.Equal(hole) {
		t.Errorf("counted: %+v, want since %s, and nothing for Late (%v)", names, hole, err)
	}
}

// unchanged: what touches no server is no change. Else every program reads all servers again, and flo-api works out their figures again.
func (b *bench) unchanged(s *Store, number uint64) {
	b.t.Helper()
	if _, now, err := s.Servers(b.ctx); err != nil || now != number {
		b.t.Errorf("the number went from %d to %d, and no server changed (%v)", number, now, err)
	}
}
