package servercount

import (
	"fmt"
	"net/netip"
	"os"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/chdb"
	"github.com/robert-patrick-texas/flo/internal/servers"
	"github.com/robert-patrick-texas/flo/internal/testdb"
)

// TestTheSpeedOfTheCount counts one minute of full load, 100,000 records a second, by 5,000 servers, and then the hour around it again. It needs the
// host for itself, so it runs only with FLO_LOAD_COUNT=1. docs/development/testing.md has the command.
func TestTheSpeedOfTheCount(t *testing.T) {
	if os.Getenv("FLO_LOAD_COUNT") == "" {
		t.Skip("set FLO_LOAD_COUNT=1, on a quiet host")
	}
	const aMinute, before, longest = 6_000_000, 9, 10 * time.Second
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
	load := func(minute, batch int) { // 20 batches, as flod makes them: a client of 250 sites and a server, or two clients
		t.Helper()
		must(t, chdb.Exec(t.Context(), w.db, fmt.Sprintf(`INSERT INTO flow (time, router, collector, batch, start, end, exported, received, stored, src_addr, dst_addr, src_port, dst_port, src_site, dst_site, ip_version, protocol, bytes, packets, category, initiator, mark)
			SELECT toDateTime(intDiv(s, 1000)), 101, 1, %d + number %% 20, fromUnixTimestamp64Milli(s), fromUnixTimestamp64Milli(s + 60000), fromUnixTimestamp64Milli(s + 60000), fromUnixTimestamp64Milli(s + 60000), toDateTime(%d), if(number %% 2 = 0, client, server), if(number %% 2 = 0, server, client),
				if(number %% 2 = 0, 50000, 443), if(number %% 2 = 0, 443, 50000), if(number %% 2 = 0, site, 1), if(number %% 2 = 0, 1, site), 4, 6, 1000 + number %% 100000, 10, 100 + number %% 15, 1 + number %% 2, if(number %% 8 = 0, 2, 1)
			FROM (SELECT number, toInt64(%d) + number %% 60000 AS s, 100 + cityHash64(number, 1) %% 250 AS site, toIPv6(IPv4NumToString(toUInt32(3323068416 + cityHash64(number, 2) %% 65536 + 65536))) AS client, toIPv6(IPv4NumToString(toUInt32(3323068416 + cityHash64(number, 3) %% 10000))) AS server FROM numbers(%d))
			SETTINGS max_insert_threads = 8`, batch, at.Unix(), at.Add(time.Duration(minute)*time.Minute).UnixMilli(), aMinute)))
	}
	must(t, chdb.Exec(t.Context(), w.db, fmt.Sprintf("INSERT INTO collector_1m (time, collector) SELECT toDateTime(%d), 1", at.Unix())))
	for minute := range before {
		load(minute, 1+20*minute)
	}
	w.flod.status.Spool.Databases[0].Stored = 20 * before
	w.tick()
	load(before, 1+20*before)
	w.flod.status.Spool.Databases[0].Stored = 20 * (before + 1)
	begin := time.Now()
	w.tick()
	took := time.Since(begin)
	rows := testdb.Text(t, w.db, "SELECT toString((count(), sum(bytes))) AS n FROM server_5m")
	begin = time.Now()
	must(t, w.c.Again(t.Context(), at.Truncate(time.Hour), at.Truncate(time.Hour).Add(time.Hour)))
	t.Logf("%d records in %.1f s, as %s (rows, bytes) by 5 minutes. The hour with %d records again: %.1f s", aMinute, took.Seconds(), rows, aMinute*(before+1), time.Since(begin).Seconds())
	w.besideAMonth(at)
	if took > longest {
		t.Errorf("a minute of full load takes %s, and may take %s", took, longest)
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
	must(w.t, w.c.Again(w.t.Context(), at.Truncate(time.Hour), at.Truncate(time.Hour).Add(time.Hour)))
	close(done)
	w.t.Logf("The same hour beside %d rows of its month: %.1f s, and new batches waited %.1f s at most", many, time.Since(begin).Seconds(), (<-held).Seconds())
}
