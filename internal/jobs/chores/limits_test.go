package chores

import (
	"context"
	"fmt"
	"net"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/audit"
	"github.com/robert-patrick-texas/flo/internal/chdb"
)

// One run looks at so many hosts, and asks for fewer. The others wait for the next one.
func TestNamesOfTooManyHosts(t *testing.T) {
	t.Parallel()
	b := newBench(t)
	_, _, err := b.store.Entries.Create(t.Context(), audit.System, apitypes.RangeEntryInput{Prefix: "2001:db8::/32", Site: "S01", Scope: "private"}, false)
	must(t, err)
	must(t, chdb.Exec(t.Context(), b.flows, fmt.Sprintf(`INSERT INTO host_5m (time, site, far_site, host, direction, collector, bytes, packets, flows, batch)
		SELECT toDateTime(%d), 101, 0, toIPv6(format('2001:db8::{}:{}', hex(intDiv(number, 65536)), hex(number %% 65536))), 1, 1, 100, 1, 1, 1 FROM numbers(%d)`, ten.Add(-10*time.Minute).Unix(), mostHosts+1)))
	hosts, err := b.active(t.Context())
	must(t, err)
	if len(hosts) != mostHosts {
		t.Errorf("one run looks at %d hosts", len(hosts))
	}
	var asked atomic.Int64
	b.o.lookup = func(context.Context, netip.Addr) ([]string, error) {
		asked.Add(1)
		return nil, &net.DNSError{IsNotFound: true}
	}
	got, err := b.names(t.Context(), nil, func(float64) {})
	must(t, err)
	if want := fmt.Sprintf("%d more wait for the next run", mostHosts-mostNames); asked.Load() != mostNames || !strings.Contains(fmt.Sprint(got), want) {
		t.Errorf("flo asks for %d hosts, and says %v", asked.Load(), got)
	}
}
