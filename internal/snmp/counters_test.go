package snmp

import (
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/snmp/snmptest"
)

func value(n *uint64) int {
	if n == nil {
		return -1
	}
	return int(*n)
}

func TestCounters(t *testing.T) {
	t.Parallel()
	const high = 1 << 40 // above 32 bits
	list := []snmptest.Interface{
		{Index: 1, Name: "Gi0/1", In: high, Out: 10, InErrors: 1, OutErrors: 2, InDrops: 3, OutDrops: 4},
		{Index: 2, Name: "Gi0/2", In: 5, Out: 5},
		{Index: 3, Name: "Tu3", Only32: true},
		{Index: 4, Name: "Gi0/4", In: 5000, Out: 7},
		{Index: 5, Name: "Gi0/5", In: 5, Out: 5},
	}
	a := snmptest.Start(t, snmptest.Options{User: user(v3)}, list...)
	ask := func() map[uint32]Count {
		t.Helper()
		got, err := Counters(t.Context(), at(a, v3), []uint32{1, 2, 3, 4, 5, 6})
		if err != nil {
			t.Fatal(err)
		}
		if _, there := got[6]; there || len(got) != 5 {
			t.Fatalf("got %d interfaces, want 5 and not the number 6", len(got))
		}
		return got
	}
	before := ask()
	list[0].In, list[0].Out, list[0].InErrors, list[0].OutErrors, list[0].InDrops, list[0].OutDrops = high+700, 80, 2, 4, 6, 8
	list[1].BrokenAt, list[1].In, list[1].Out = 99, 6, 6
	list[3].In, list[3].Out = 10, 9 // went down
	list[4].Name, list[4].In = "Gi0/9", 6
	a.Set(list...)
	a.Pass(301 * time.Second)
	now := ask()

	c, ok := now[1].After(before[1])
	if !ok || c.Seconds != 301 || c.Source != "snmp" || value(c.InBytes) != 700 || value(c.OutBytes) != 70 || value(c.InErrors) != 1 || value(c.OutErrors) != 2 || value(c.InDrops) != 3 || value(c.OutDrops) != 4 {
		t.Errorf("got %+v, %v", c, ok)
	}
	if c, ok = now[4].After(before[4]); !ok || c.InBytes != nil || value(c.OutBytes) != 2 {
		t.Errorf("a counter that went down: got %+v, %v; want in not known and out 2", c, ok)
	}
	for index, why := range map[uint32]string{2: "its counters began again", 3: "it has no 64-bit counters", 5: "another interface has its number"} {
		if c, ok := now[index].After(before[index]); ok {
			t.Errorf("%d: %s, and flo says %+v", index, why, c)
		}
	}
	if c, ok := now[1].After(now[1]); ok {
		t.Errorf("no time went by, and flo says %+v", c)
	}
	a.Restart(time.Minute, list...)
	if c, ok := ask()[1].After(now[1]); ok {
		t.Errorf("the router restarted, and flo says %+v", c)
	}
	if !now[1].Is("gi0/1") || now[1].Is("Gi0/2") {
		t.Error("the name of an interface is not found")
	}
}
