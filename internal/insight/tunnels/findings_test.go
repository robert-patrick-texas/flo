package tunnels

import (
	"net/netip"
	"strconv"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/model/fake"
	"github.com/robert-patrick-texas/flo/internal/query"
)

const (
	mb    = 1e6
	east  = 101 // the site DC1
	west  = 102
	third = 103
)

// day has a connection over the past day, in steps of 5 minutes. carried gives what each tunnel has in and out in a step.
func aDay(uses []string, carried func(step int) [][2]float64) (*report, *model.Connection) {
	s := &model.Settings{Sites: []model.Site{{ID: east, Code: "DC1"}, {ID: west, Code: "DC2"}, {ID: third, Code: "DC4"}}}
	c := model.Connection{ID: 100, Name: "Example partner", Kind: model.ConnectionPartner}
	for i, use := range uses {
		site := uint32(east + i)
		s.Routers = append(s.Routers, model.Router{ID: 300 + site, Name: "inet", Site: site})
		s.Interfaces = append(s.Interfaces, model.Interface{ID: 1000 + site, Router: 300 + site, Role: model.RoleOutside})
		c.Tunnels = append(c.Tunnels, model.Tunnel{ID: uint32(100 + i), Use: use, EndsAt: site, Outside: []netip.Addr{netip.AddrFrom4([4]byte{203, 0, 113, byte(90 + i)})}})
	}
	s.Connections = []model.Connection{c}
	to := time.Date(2026, 12, 20, 15, 0, 0, 0, time.UTC)
	clock := new(model.TestClock)
	clock.Set(to)
	r := &report{Page: &Page{Questions: query.New(query.Options{Settings: fake.Settings{S: s}, Clock: clock})}, now: s, list: s.Connections, period: period{from: to.Add(-day), to: to, table: "tunnel_5m", of: short},
		steps: map[uint32][]stepOf{}, last: map[uint32]time.Time{}, dayOf: map[uint32]float64{}}
	for _, x := range s.Routers {
		r.dayOf[x.ID] = 1
	}
	for step := range int(day / short) {
		at := r.period.from.Add(time.Duration(step) * short)
		for i, b := range carried(step) {
			if b[0]+b[1] > 0 {
				id := c.Tunnels[i].ID
				r.steps[id] = append(r.steps[id], stepOf{at, [3]float64{model.In: b[0], model.Out: b[1]}})
				r.last[id] = at
			}
		}
	}
	return r, &s.Connections[0]
}

// finding is a day of a connection, and what flo must say of its tunnels.
type finding struct {
	name    string
	uses    []string
	carried func(step int) [][2]float64
	want    []string
}

// failedAt is a step of a main tunnel that is down from one step to another, and of its backup.
func failedAt(step, from, to int) [][2]float64 {
	if step >= from && step < to {
		return [][2]float64{{0, 0}, {9 * mb, mb}}
	}
	return [][2]float64{{9 * mb, mb}, {200, 200}}
}

func days() []finding {
	mainBackup, shared := []string{"main", "backup"}, []string{"any", "any"}
	return []finding{
		{"the main one carries it", mainBackup, func(int) [][2]float64 { return [][2]float64{{9 * mb, mb}, {200, 200}} }, nil},
		{"the main one failed", mainBackup, func(step int) [][2]float64 { return failedAt(step, 134, 288) }, []string{"backup-carries: The backup carries the traffic, since 02:10. (101)"}},
		{"it failed the evening before", mainBackup, func(step int) [][2]float64 {
			if step < 60 {
				return [][2]float64{{9 * mb, mb}, {200, 200}}
			}
			return [][2]float64{{100, 100}, {9 * mb, mb}}
		}, []string{"backup-carries: The backup carries the traffic, since Dec 19, 20:00. (101)"}},
		{"it failed long ago", mainBackup, func(int) [][2]float64 { return [][2]float64{{0, 0}, {9 * mb, mb}} },
			[]string{"backup-carries: The backup carries the traffic. (101)", "silent: DC1: flo never saw a packet of this tunnel. Would it work? (100)"}},
		{"it failed, and works again", mainBackup, func(step int) [][2]float64 { return failedAt(step, 101, 200) }, nil},
		{"it failed 35 minutes ago", mainBackup, func(step int) [][2]float64 { return failedAt(step, 281, 288) }, []string{"backup-carries: The backup carries the traffic, since 14:25. (101)"}},
		{"it failed 55 minutes ago", mainBackup, func(step int) [][2]float64 { return failedAt(step, 277, 288) }, []string{"backup-carries: The backup carries the traffic, since 14:05. (101)"}},
		{"it failed all day, and works again for 5 minutes", mainBackup, func(step int) [][2]float64 { return failedAt(step, 20, 287) }, nil},
		{"it failed all day, and works again for 30 minutes", mainBackup, func(step int) [][2]float64 { return failedAt(step, 20, 282) }, nil},
		{"both at rest since the day ended", mainBackup, func(step int) [][2]float64 {
			if step < 200 {
				return [][2]float64{{9 * mb, mb}, {200, 200}}
			}
			return [][2]float64{{100, 100}, {200, 200}}
		}, nil},
		{"one odd step", mainBackup, func(step int) [][2]float64 {
			if step == 280 {
				return [][2]float64{{100, 100}, {9 * mb, mb}}
			}
			return [][2]float64{{9 * mb, mb}, {200, 200}}
		}, nil},
		{"the backup says nothing", mainBackup, func(int) [][2]float64 { return [][2]float64{{9 * mb, mb}, {0, 0}} }, []string{"silent: DC2: flo never saw a packet of this tunnel. Would it work? (101)"}},
		{"in by one, out by the other", shared, func(int) [][2]float64 { return [][2]float64{{9 * mb, 0}, {0, 3 * mb}} }, []string{"two-ways: In by DC1, out by DC2. (0)"}},
		{"since noon", shared, func(step int) [][2]float64 {
			if step < 252 {
				return [][2]float64{{9 * mb, 3 * mb}, {200, 200}}
			}
			return [][2]float64{{9 * mb, 100}, {200, 3 * mb}}
		}, []string{"two-ways: In by DC1, out by DC2, since 12:00. (0)"}},
		{"since 45 minutes", shared, func(step int) [][2]float64 {
			if step < 279 {
				return [][2]float64{{9 * mb, 3 * mb}, {200, 200}}
			}
			return [][2]float64{{9 * mb, 100}, {200, 9 * mb}}
		}, []string{"two-ways: In by DC1, out by DC2, since 14:15. (0)"}},
		{"they share the load", shared, func(step int) [][2]float64 {
			return [][2]float64{{float64(4+step%3) * mb, 2 * mb}, {5 * mb, float64(1+step%3) * mb}}
		}, nil},
		{"three at three sites, and one is silent", []string{"any", "any", "any"}, func(step int) [][2]float64 { return [][2]float64{{6 * mb, 6 * mb}, {3 * mb, 3 * mb}, {0, 0}} },
			[]string{"silent: DC4: flo never saw a packet of this tunnel. Would it work? (102)"}},
	}
}

func TestFindings(t *testing.T) {
	for _, x := range days() {
		r, c := aDay(x.uses, x.carried)
		var got []string
		for _, f := range r.findings(c) {
			got = append(got, string(f.Kind)+": "+f.Text+" ("+itoa(f.Tunnel)+")")
			if f.Next == "" {
				t.Errorf("%s: %s has no next step", x.name, f.Text)
			}
		}
		if len(got) != len(x.want) {
			t.Errorf("%s: %q, want %q", x.name, got, x.want)
			continue
		}
		for i := range got {
			if got[i] != x.want[i] {
				t.Errorf("%s: %q, want %q", x.name, got[i], x.want[i])
			}
		}
	}
}

// TestSinceWhichDay: a time alone is one of today. A person who looks at yesterday, or at a whole week, gets the day too.
func TestSinceWhichDay(t *testing.T) {
	r, c := aDay([]string{"main", "backup"}, func(step int) [][2]float64 { return failedAt(step, 134, 288) })
	said := func(now time.Time) string {
		clock := new(model.TestClock)
		clock.Set(now)
		r.Questions = query.New(query.Options{Settings: fake.Settings{S: r.now}, Clock: clock})
		return r.findings(c)[0].Text + " " + r.begin(r.period.to.Add(-time.Hour)) + " " + r.begin(r.period.to.AddDate(0, 0, -1))
	}
	if got, want := said(r.period.to), "The backup carries the traffic, since 02:10. 14:00 Dec 19"; got != want {
		t.Errorf("today: %q, want %q", got, want)
	}
	const dated = "The backup carries the traffic, since Dec 20, 02:10. Dec 20, 14:00 Dec 19"
	if got := said(r.period.to.Add(day)); got != dated {
		t.Errorf("a day later: %q, want %q", got, dated)
	}
	r.period.from = r.period.to.Add(-7 * day)
	if got := said(r.period.to); got != dated {
		t.Errorf("in a period of a week: %q, want %q", got, dated)
	}
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

// TestSilentSince: a tunnel that carried something once has the day of its last packet, and a router that did not send all day says nothing of a tunnel.
func TestSilentSince(t *testing.T) {
	r, c := aDay([]string{"main", "backup"}, func(int) [][2]float64 { return [][2]float64{{9 * mb, mb}, {0, 0}} })
	last := r.period.to.Add(-30 * time.Hour)
	r.last[101] = last
	got := r.findings(c)
	if len(got) != 1 || got[0].Text != "DC2: silent since Dec 19. Would it work?" || !got[0].Since.Equal(last) {
		t.Errorf("%+v", got)
	}
	r.last[101] = r.period.to.Add(-23 * time.Hour)
	if got := r.findings(c); len(got) != 0 {
		t.Errorf("a packet 23 hours ago: %+v", got)
	}
	delete(r.last, 101)
	r.dayOf[300+west] = .9
	if got := r.findings(c); len(got) != 0 {
		t.Errorf("the router outside DC2 was silent itself: %+v", got)
	}
}
