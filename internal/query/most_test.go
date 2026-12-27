package query

import (
	"bytes"
	"fmt"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/chdb"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/model/fake"
)

// TestTheMostRowsOfAnExport: an admin may allow more rows than flo sorts in memory. The file ends at the limit of flo then, and says so.
func TestTheMostRowsOfAnExport(t *testing.T) {
	p, s := database(t), settings()
	store(t, p, counted([]talk{between(s, "198.18.1.10", "198.18.200.5", at(14, 0), 1000)}))
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	// So many conversations, of a quarter as many hosts: each host has four ports.
	must(chdb.Exec(t.Context(), p, fmt.Sprintf("INSERT INTO flow SELECT flow.* REPLACE (toIPv6(concat('2001:db8:1::', hex(intDiv(number, 262144)), ':', hex(intDiv(number, 4) %% 65536))) AS src_addr, toUInt16(1024 + number %% 4) AS src_port) FROM flow CROSS JOIN numbers(%d) AS n", maxTalkRows+100)))
	q := querier(p, s, func(o *Options) {
		wide := o.Limits()
		wide.ExportRows, wide.ExportSize, wide.Memory, wide.ReadRecords = 5_000_000, 10<<30, 16<<30, 1e9
		o.Limits = func() Limits { return wide }
	})
	when := model.TimeRange{From: at(13, 0), To: at(15, 0)}
	for name, c := range map[string]struct {
		in   apitypes.ExportRequest
		most int64
	}{
		"hosts":         {apitypes.ExportRequest{Format: "csv", Query: model.Query{View: "counted", Kind: "ranking", GroupBy: []string{"src.host"}, Time: when}}, 250_000},
		"conversations": {apitypes.ExportRequest{Format: "csv", Conversations: apitypes.ConversationQuery{Time: when}}, 1_000_000},
	} {
		var out bytes.Buffer
		begin := time.Now()
		rows, _, err := q.Export(t.Context(), operator, c.in, &out)
		if tail := out.String()[max(0, out.Len()-300):]; err != nil || rows != c.most || !strings.Contains(tail, "The export stopped at its limit after") {
			t.Errorf("%s: %d rows, want %d. The end is %q (%v)", name, rows, c.most, tail, err)
		}
		t.Logf("%s: %s", name, time.Since(begin))
	}
}

// TestANameOfManyHosts: a search takes 100 addresses of a name at most.
func TestANameOfManyHosts(t *testing.T) {
	hosts := map[netip.Addr]string{}
	for i := range 150 {
		hosts[netip.AddrFrom4([4]byte{198, 18, 1, byte(i)})] = fmt.Sprintf("lab-%03d.example.com", i)
	}
	q := querier(nil, settings(), func(o *Options) { o.Directory = fake.Directory{Hosts: hosts} })
	if p, err := q.Parse(t.Context(), operator, "lab-"); err != nil || len(p.Terms) != 1 || len(p.Terms[0].Values) != 100 {
		t.Errorf("%+v (%v)", p, err)
	}
}
