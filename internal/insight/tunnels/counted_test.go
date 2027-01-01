package tunnels

import (
	"fmt"
	"net/netip"
	"slices"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/spool"
)

// ago gives the traffic of the scenario so many days before.
func (w *world) ago(days int) (out []*spool.Batch) {
	back := time.Duration(days) * day
	for _, b := range w.base {
		x := *b
		x.Flows, x.Health = slices.Clone(b.Flows), nil
		for i := range x.Flows {
			f := &x.Flows[i]
			f.Start, f.End, f.Exported, f.Received = f.Start-back.Milliseconds(), f.End-back.Milliseconds(), f.Exported-back.Milliseconds(), f.Received-back.Milliseconds()
		}
		out = append(out, &x)
	}
	return out
}

// measured says that every router sent all the time since so many days before, and until well after the traffic. The page then asks an hour later.
func (w *world) measured(days int) {
	from, minutes := w.truth.From.AddDate(0, 0, -days-1).Unix(), (days+1)*1440+90
	w.run(fmt.Sprintf("INSERT INTO router_1m (time, router, domain, collector, site, reporting, packets, records) SELECT toDateTime(%d + 60 * number, 'UTC'), router, domain, collector, site, true, 10, 10 FROM numbers(%d) AS n "+
		"CROSS JOIN (SELECT DISTINCT router, domain, collector, site FROM router_1m WHERE records + packets > 0) AS x", from, minutes))
	w.Page, w.until = w.asked(80*time.Minute), w.truth.To.Add(80*time.Minute)
}

// last asks for so many days, up to the hour of the newest traffic.
func (w *world) last(days int) map[string]string {
	w.t.Helper()
	w.period = model.TimeRange{From: w.truth.From.AddDate(0, 0, -days), To: w.truth.From.Add(time.Hour)}
	_, by := w.compare(w.t.Context())
	out := map[string]string{}
	for name, x := range by {
		out[name] = string(x.Fit)
		if x.Fit == "not-measured" {
			out[name] = x.Text
		}
	}
	return out
}

func (w *world) want(what string, got map[string]string, east, west, access, partner string) {
	w.t.Helper()
	for name, want := range map[string]string{"VPN East": east, "VPN West": west, "Cloud access": access, "Example supplier": partner} {
		if got[name] != want {
			w.t.Errorf("%s: %s: %q, want %q", what, name, got[name], want)
		}
	}
}

// TestAPeriodThatBeginsBeforeTheCount: a part of the one side never stands beside the whole of the other. The same traffic comes on 21 days, and the flow records
// of the last 10 are kept.
func TestAPeriodThatBeginsBeforeTheCount(t *testing.T) {
	const fits, since, inside = "fits", "flo counts the outside only since Dec 5.", "flo does not know the inside of this time. It is kept only since Dec 5."
	w := newWorld(t, nil)
	for ago := 20; ago > 0; ago-- {
		w.stored(w.ago(ago))
	}
	w.measured(20)
	w.count()
	w.want("20 days, all typed long ago", w.last(20), fits, fits, fits, fits)
	w.newestHour()
	kept := w.truth.From.AddDate(0, 0, -9).Truncate(day)
	for ago := 20; ago > 9; ago-- {
		w.run("ALTER TABLE flow DROP PARTITION " + w.truth.From.AddDate(0, 0, -ago).Format("20060102"))
	}
	w.want("without the older records", w.last(20), fits, fits, fits, inside) // only the records know one address of a range
	w.addresses()

	w.began = map[uint32]time.Time{}
	for _, name := range []string{"VPN West", "Cloud access"} {
		for _, x := range w.connection(name).Tunnels {
			w.began[x.ID] = kept
		}
	}
	w.count()
	w.want("two of them typed today", w.last(20), fits, since, since, inside)
	w.want("9 days, two of them typed today", w.last(9), fits, fits, fits, fits)
	w.run("INSERT INTO removed_part VALUES ('tunnel_1h', 202612, " + fmt.Sprint(kept.Unix()) + ", now(), 'limit')")
	w.want("the table by the hour lost what is older", w.last(20), since, since, since, since)
	w.want("9 days of it", w.last(9), fits, fits, fits, fits)
}

// TestABackupThatCarriesItsFirstPacket: the backup of a connection carried nothing for weeks, and flo counted that. Its first packet takes no answer away. When
// somebody changed the connection since, nobody knows what the days before were counted by.
func TestABackupThatCarriesItsFirstPacket(t *testing.T) {
	const fits, since = "fits", "flo counts the outside only since Dec 11."
	w := newWorld(t, func(s *model.Settings) {
		for i := range s.Connections {
			if c := &s.Connections[i]; c.Name == "VPN West" {
				c.Tunnels = append(c.Tunnels, model.Tunnel{ID: 9999, Outside: c.Tunnels[0].Outside, Other: []netip.Prefix{netip.MustParsePrefix("203.0.113.250/32")}, Use: model.TunnelBackup})
			}
		}
	})
	for ago := 20; ago > 0; ago-- {
		w.stored(w.ago(ago))
	}
	w.measured(20)
	w.count()
	for ago := 20; ago > 2; ago-- {
		w.run("ALTER TABLE flow DROP PARTITION " + w.truth.From.AddDate(0, 0, -ago).Format("20060102"))
	}
	first := w.truth.From.AddDate(0, 0, -3)
	for _, table := range []string{"tunnel_5m", "tunnel_1h"} {
		w.run(fmt.Sprintf("INSERT INTO %s (time, tunnel, direction, wrap, ip_version, collector, bytes, packets, flows, batch) VALUES (%d, 9999, 1, 1, 4, 1, 120, 1, 1, 1)", table, first.Truncate(time.Hour).Unix()))
	}
	c := w.connection("VPN West")
	for _, x := range []struct {
		what    string
		changed time.Time
		want    string
	}{
		{"nobody knows when it was changed", time.Time{}, since},
		{"changed a month ago", first.AddDate(0, 0, -30), fits},
		{"changed a week ago", first.AddDate(0, 0, -7), "flo counts the outside only since Dec 4."},
		{"changed after that packet", first.AddDate(0, 0, 1), since},
	} {
		c.Changed = x.changed
		if got := w.last(20)["VPN West"]; got != x.want {
			t.Errorf("%s: %q, want %q", x.what, got, x.want)
		}
	}
}

// newestHour: a chart of a long period has steps of hours, and none may begin in the last hour. flo sees all the same what happens now.
func (w *world) newestHour() {
	w.period.From = w.period.From.Add(time.Hour)
	c := w.connection("Cloud access")
	c.Tunnels[0].Use, c.Tunnels[1].Use = model.TunnelBackup, model.TunnelMain
	_, by := w.compare(w.t.Context())
	if x := by["Cloud access"]; len(x.Findings) != 1 || x.Findings[0].Kind != "backup-carries" || x.Findings[0].Since != nil {
		w.t.Errorf("the backup carries all the time: %+v. It has %v and %v of %v and %v", x.Findings, *x.Tunnels[0].Outside.In, *x.Tunnels[0].Outside.Out, *x.Outside.In, *x.Outside.Out)
	}
	c.Tunnels[0].Use, c.Tunnels[1].Use = model.TunnelAny, model.TunnelAny
}

// addresses: the pool is typed as ranges. The table by range has its bytes of all days, and only the records name its addresses.
func (w *world) addresses() {
	c := w.connection("VPN East")
	site := c.Site
	for _, x := range w.settings.Ranges {
		if x.Site == site {
			c.Ranges = append(c.Ranges, x.Prefix)
		}
	}
	c.Site = 0
	for days, known := range map[int]bool{20: false, 9: true} {
		w.last(days)
		_, by := w.compare(w.t.Context())
		if x := by["VPN East"]; x.Fit != "fits" || (x.Addresses != nil) != known {
			w.t.Errorf("%d days of a pool that is typed as ranges: %s, %v addresses", days, x.Fit, x.Addresses)
		}
	}
	c.Site, c.Ranges = site, nil
}

// TestFlowsThatComeLate: a collector was cut off, and sends what it has from yesterday. flod adds it to the inside at once.
func TestFlowsThatComeLate(t *testing.T) {
	w := newWorld(t, nil)
	w.stored(w.ago(2))
	w.measured(2)
	w.count()
	yesterday := func(what, want string) {
		t.Helper()
		w.period = model.TimeRange{From: w.truth.From.Add(-day), To: w.truth.To.Add(-day)}
		_, by := w.compare(t.Context())
		for name, x := range by {
			if string(x.Fit) != want || want == "fits" && *x.Outside.In == 0 && *x.Outside.Out == 0 {
				t.Errorf("%s: %s: %s, %s", what, name, x.Fit, x.Text)
			}
		}
	}
	w.stored(w.ago(1))
	yesterday("before flo-worker counts them", "not-counted")
	w.want("the days before them", w.last(2), "fits", "fits", "fits", "fits")
	if got, _ := w.compare(t.Context()); !got.Info.To.Equal(w.truth.From.Add(-day)) {
		t.Errorf("the period ends at %v", got.Info.To)
	}
	w.count()
	yesterday("counted", "fits")

	second := w.ago(1)
	for _, b := range second {
		b.Collector = 2
	}
	w.stored(second)
	w.run(fmt.Sprintf("INSERT INTO collector_1m (time, collector, name) VALUES (%d, 2, 'second')", w.truth.To.Unix()))
	yesterday("from a collector that was never counted", "not-counted")
}
