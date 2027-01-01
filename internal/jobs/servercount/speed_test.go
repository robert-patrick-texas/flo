package servercount

import (
	"fmt"
	"net/netip"
	"os"
	"runtime/debug"
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/chdb"
	"github.com/robert-patrick-texas/flo/internal/servers"
	"github.com/robert-patrick-texas/flo/internal/testdb"
)

// load stores a minute of full load, in 20 batches as flod makes them. Of 8 records one was kept, one was seen outside the firewall, with half of those
// at a gateway, and six count: half of them between a client and one of 10,000 servers, and half between one of 200,000 hosts inside and one of a million
// outside. So nearly each record gives a row of its own to the servers or to Host pairs, or to both.
func (w *world) load(at time.Time, batch, records int) {
	w.t.Helper()
	const inside, outside = "if(h1 % 200000 < 131072, toIPv6(IPv4NumToString(toUInt32(3323068416 + h1 % 200000))), toIPv6(concat('2001:db8:1::', lower(hex(h1 % 65536)))))", "toIPv6(concat('2001:db8:ff::', lower(hex(intDiv(h2 % 1000000, 65536))), ':', lower(hex(h2 % 65536))))"
	must(w.t, chdb.Exec(w.t.Context(), w.db, fmt.Sprintf(`INSERT INTO flow (time, router, collector, batch, start, end, exported, received, stored, src_addr, dst_addr, src_port, dst_port, src_site, dst_site, src_range, dst_range, src_scope, dst_scope, src_class, dst_class, ip_version, protocol, bytes, packets, category, initiator, mark)
		SELECT toDateTime(intDiv(s, 1000)), 101, 1, %d + number %% 20, fromUnixTimestamp64Milli(s), fromUnixTimestamp64Milli(s + 60000), fromUnixTimestamp64Milli(s + 60000), fromUnixTimestamp64Milli(s + 60000), toDateTime(%d), if(way = 0, client, server), if(way = 0, server, client),
			if(way = 0, 50000, 443), if(way = 0, 443, 50000), if(way = 0, site, 1), if(way = 0, 1, site), 2000, 1, 1, 6, 1, 2, 4, if(kind = 1, 17, 6), 1000 + number %% 100000, 10, 100 + number %% 15, 1 + way, multiIf(kind = 0, 2, kind = 1, 3, 1)
		FROM (SELECT number, number %% 8 AS kind, intDiv(number, 8) %% 2 AS way, cityHash64(number, 2) AS h1, cityHash64(number, 3) AS h2, toInt64(%d) + number %% 60000 AS s, 100 + h1 %% 250 AS site, if(kind = 1, %s, %s) AS client,
			multiIf(kind = 1, toIPv6(concat('198.51.100.', toString(h1 %% 6))), kind %% 2 = 1, %s, toIPv6(IPv4NumToString(toUInt32(3323068416 + h2 %% 10000)))) AS server FROM numbers(%d))
		SETTINGS max_insert_threads = 8`, batch, at.Unix(), at.UnixMilli(), outside, inside, outside, records)))
	w.flod.status.Spool.Databases[0].Stored = uint64(batch + 19)
}

// TestTheSpeedOfTheCount counts one minute of full load, 100,000 records a second, for 5,000 servers, Host pairs and three tunnels, and then the hour
// around it again. It needs the host for itself, so it runs only with FLO_LOAD_COUNT=1. docs/development/testing.md has the command.
func TestTheSpeedOfTheCount(t *testing.T) {
	t.Parallel()
	if os.Getenv("FLO_LOAD_COUNT") == "" {
		t.Skip("set FLO_LOAD_COUNT=1, on a quiet host")
	}
	const aMinute, before, longest = 6_000_000, 9, 15 * time.Second
	w := newWorld(t)
	var list []servers.Entry
	for i := range uint32(5000) {
		e := servers.Entry{Server: 1000 + i, Range: netip.PrefixFrom(netip.AddrFrom4([4]byte{198, 18, byte(i >> 8), byte(i)}), 32), Own: true}
		if i%2 == 0 {
			e.Protocol, e.Ports = tcp, []servers.PortRange{{From: 443, To: 443}}
		}
		list = append(list, e)
	}
	var err error
	w.servers.table, err = servers.New(list)
	must(t, err)
	at := newYear.Add(-30 * time.Minute)
	must(t, chdb.Exec(t.Context(), w.db, fmt.Sprintf("INSERT INTO collector_1m (time, collector) SELECT toDateTime(%d), 1", at.Unix())))
	for minute := range before {
		w.load(at.Add(time.Duration(minute)*time.Minute), 1+20*minute, aMinute)
	}
	w.tick()
	w.load(at.Add(before*time.Minute), 1+20*before, aMinute)
	begin, memory := time.Now(), highest(t)
	w.tick()
	took := time.Since(begin)
	t.Logf("%d records in %.1f s, with %s of memory at most. Rows and bytes of the servers: %s, of the pairs: %s, of the tunnels: %s", aMinute, took.Seconds(), memory(),
		testdb.Text(t, w.db, "SELECT toString((count(), sum(bytes))) AS n FROM server_5m"), testdb.Text(t, w.db, "SELECT toString((count(), sum(sent + received))) AS n FROM host_pair_1h"),
		testdb.Text(t, w.db, "SELECT toString((count(), sum(bytes))) AS n FROM tunnel_5m"))
	if took > longest {
		t.Errorf("a minute of full load takes %s, and may take %s", took, longest)
	}
	for _, k := range w.c.kinds {
		begin, memory = time.Now(), highest(t)
		all := w.c.kinds
		w.c.kinds = []*kind{k}
		must(t, w.c.Again(t.Context(), at.Truncate(time.Hour), at.Truncate(time.Hour).Add(time.Hour)))
		w.c.kinds = all
		t.Logf("The %s of the hour with %d records again: %.1f s, with %s of memory at most", k.words, aMinute*(before+1), time.Since(begin).Seconds(), memory())
	}
	w.besideAMonth(at)
}

// highest measures the most memory that this program has from now on, until the function that it gives is called.
func highest(t *testing.T) func() string {
	t.Helper()
	debug.FreeOSMemory()
	must(t, os.WriteFile("/proc/self/clear_refs", []byte("5"), 0))
	return func() string {
		text, err := os.ReadFile("/proc/self/status")
		must(t, err)
		_, after, _ := strings.Cut(string(text), "VmHWM:")
		line, _, _ := strings.Cut(after, "\n")
		return strings.TrimSpace(line)
	}
}

// besideAMonth makes an hour again when its month has many other rows by the hour, and measures how long no new batch could count.
func (w *world) besideAMonth(at time.Time) {
	w.t.Helper()
	const many = 60_000_000
	must(w.t, chdb.Exec(w.t.Context(), w.db, fmt.Sprintf(`INSERT INTO server_1h (time, server, direction, site, far_site, category, initiator, collector, bytes, packets, flows, batch)
		SELECT toDateTime(%d) + 3600 * intDiv(number, 90000), 1000 + number %% 5000, 1 + number %% 2, 100, 100 + cityHash64(number) %% 250, 100 + cityHash64(number, 1) %% 15, 1, 1, cityHash64(number, 2) %% 1000000000, 10, 5, 3 FROM numbers(%d) SETTINGS max_insert_threads = 8`,
		time.Date(at.Year(), at.Month(), 1, 0, 0, 0, 0, time.UTC).Unix(), many)))
	done, held := make(chan struct{}), make(chan time.Duration)
	go func() {
		var since time.Time
		var longest time.Duration
		for {
			select {
			case <-done:
				held <- longest
				return
			case <-time.After(5 * time.Millisecond):
			}
			switch taken := len(w.c.batches.taken) > 0; {
			case !taken:
				since = time.Time{}
			case since.IsZero():
				since = time.Now()
			default:
				longest = max(longest, time.Since(since))
			}
		}
	}()
	begin := time.Now()
	w.c.kinds = w.c.kinds[:1]
	must(w.t, w.c.Again(w.t.Context(), at.Truncate(time.Hour), at.Truncate(time.Hour).Add(time.Hour)))
	close(done)
	w.t.Logf("The same hour beside %d rows of its month: %.1f s, and new batches waited %.1f s at most", many, time.Since(begin).Seconds(), (<-held).Seconds())
}
