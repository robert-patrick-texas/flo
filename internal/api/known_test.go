package api

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/chdb"
)

// Tests that nothing is 0 when nobody knows it.

// sql changes the flow database past flo, and waits until it is done.
func (w *world) sql(text string, args ...any) {
	w.t.Helper()
	must(w.t, chdb.Exec(w.t.Context(), w.flows, fmt.Sprintf(text, args...)+" SETTINGS mutations_sync = 2"))
	w.s.figures.forget()
}

// later moves the clock on, and what flo-api remembers is too old then.
func (w *world) later(by time.Duration) {
	w.clock.Add(by)
	w.s.figures.forget()
	w.s.state.forget()
}

// nothingKnown looks at each amount of the past day that stands beside a thing.
func (w *world) nothingKnown(when string) {
	w.t.Helper()
	null := func(what string, n *float64) {
		w.t.Helper()
		if n != nil {
			w.t.Errorf("%s: %s is %g, and nobody knows it", when, what, *n)
		}
	}
	for _, x := range made[listOf[apitypes.Organization]](w.bench, w.reader, "GET", "/organizations", nil).Items {
		null(x.Name, x.BytesDay)
	}
	for _, x := range made[listOf[apitypes.Range]](w.bench, w.reader, "GET", "/ranges", nil).Items {
		null(x.Prefix, x.BytesDay)
	}
	for _, x := range made[listOf[apitypes.Interface]](w.bench, w.reader, "GET", "/interfaces", nil).Items {
		null(x.Name, x.BytesDay)
	}
	for _, x := range made[listOf[apitypes.Tag]](w.bench, w.reader, "GET", "/tags", nil).Items {
		if x.FlowsDay != nil {
			w.t.Errorf("%s: the tag %s has %d flows, and nobody knows it", when, x.Name, *x.FlowsDay)
		}
	}
	null("the label", made[apitypes.Label](w.bench, w.reader, "GET", "/labels/"+text(w.label), nil).BytesDay)
	e := made[apitypes.Effect](w.bench, w.operator, "PUT", "/labels/"+text(w.label)+"?revision=1&dry_run=true", apitypes.LabelInput{Name: "Contractors", Ranges: []string{}, Enabled: true})
	if null("the dry run", e.BytesDay); len(e.Warnings) != 1 {
		w.t.Errorf("%s: the dry run warns of %v", when, e.Warnings)
	}
	q := made[apitypes.Quality](w.bench, w.reader, "GET", "/quality", nil)
	null("the coverage", q.Coverage)
	null("the part without an application", q.Unclassified)
	null("the part without an organization", q.NoOrganization)
	null("the part without a range", q.UnknownEnterprise)
	b := made[apitypes.Balance](w.bench, w.reader, "GET", "/quality/balance", nil)
	null("what entered", b.Entered)
	null("what left", b.Left)
	null("the gap", b.Gap)
}

func TestWhatNobodyMeasured(t *testing.T) {
	w := newWorld(t)
	w.old()
	made[apitypes.Tag](w.bench, w.operator, "POST", "/tags", map[string]any{"name": "Backup", "enabled": true, "rules": []any{}})
	w.nothingKnown("before the first flow")
	if quiet := made[listOf[apitypes.Range]](w.bench, w.reader, "GET", "/ranges?quiet=true", nil); quiet.Total != 0 {
		t.Errorf("before the first flow, %d ranges are listed as without traffic", quiet.Total)
	}
	w.carry(usual...)
	if x := made[apitypes.Label](w.bench, w.reader, "GET", "/labels/"+text(w.label), nil); x.BytesDay == nil {
		t.Error("the amounts are not known while the collector runs")
	}
	w.later(26 * time.Hour)
	w.nothingKnown("a day after the last minute")
}

// TestTheAmountsAfterARemoval: a person removed all up to today, the summaries too. What is left of the past day does not pass for all of it.
func TestTheAmountsAfterARemoval(t *testing.T) {
	w := newWorld(t)
	w.old()
	made[apitypes.Tag](w.bench, w.operator, "POST", "/tags", map[string]any{"name": "Backup", "enabled": true, "rules": []any{}})
	w.carry(usual...)
	dryRuns := func(known bool) {
		t.Helper()
		for what, e := range map[string]apitypes.Effect{ // the first is about a range of now, and the other one about addresses
			"takes the range of a label": made[apitypes.Effect](w.bench, w.operator, "PUT", "/labels/"+text(w.label)+"?revision=1&dry_run=true", apitypes.LabelInput{Name: "Contractors", Ranges: []string{}, Enabled: true}),
			"adds a range":               made[apitypes.Effect](w.bench, w.admin, "POST", "/range-entries?dry_run=true", apitypes.RangeEntryInput{Prefix: "198.18.1.0/25", Site: "S01"}),
		} {
			if (e.BytesDay != nil) != known || strings.Contains(strings.Join(e.Warnings, " "), "not known now") == known || known && *e.BytesDay == 0 {
				t.Errorf("a dry run that %s: %v bytes, want them known: %v. It warns of %q", what, e.BytesDay, known, e.Warnings)
			}
		}
	}
	for _, table := range []string{"range_pair_5m", "flow"} { // it went while the clock was ahead, and says nothing of now
		w.sql("INSERT INTO removed_part SELECT '%s', toYYYYMMDD(today() + 700), toDateTime(today() + 701, 'UTC'), now() + INTERVAL 702 DAY, 'limit'", table)
	}
	dryRuns(true)
	for _, table := range []string{"range_pair_5m", "flow"} {
		w.sql("INSERT INTO removed_part SELECT '%s', toYYYYMMDD(max(time)), toStartOfDay(max(time)) + INTERVAL 1 DAY, now(), 'person' FROM %[1]s", table)
		w.sql("TRUNCATE TABLE %s", table)
	}
	dryRuns(false)
	for _, x := range made[listOf[apitypes.Range]](w.bench, w.reader, "GET", "/ranges", nil).Items {
		if x.BytesDay != nil {
			t.Errorf("the range %s has %g bytes, and nobody knows it", x.Prefix, *x.BytesDay)
		}
	}
	if x := made[apitypes.Label](w.bench, w.reader, "GET", "/labels/"+text(w.label), nil); x.BytesDay != nil {
		t.Errorf("the label has %g bytes, and nobody knows it", *x.BytesDay)
	}
	for _, x := range made[listOf[apitypes.Tag]](w.bench, w.reader, "GET", "/tags", nil).Items {
		if x.FlowsDay != nil {
			t.Errorf("the tag %s has %d flows, and nobody knows it", x.Name, *x.FlowsDay)
		}
	}
	for _, path := range []string{"/quality/balance", "/quality/unknown"} {
		w.wants(w.reader, "GET", path+"?last=24h", nil, 422, "not_possible")
	}
}

// TestTheRouterThatIsSilent: one router that reports says nothing about the interfaces and the ranges of another one.
func TestTheRouterThatIsSilent(t *testing.T) {
	w := newWorld(t)
	w.old()
	w.carry(usual...)
	w.sql("ALTER TABLE router_1m UPDATE reporting = false, packets = 0, records = 0, lost_records = 0 WHERE router = %d", w.router["S02"])
	w.sql("ALTER TABLE coverage_1m UPDATE share = 0, reporting = 0 WHERE site = %d", w.site["S02"])
	for _, path := range []string{"/interfaces", "/interfaces?order=traffic"} {
		for _, x := range made[listOf[apitypes.Interface]](w.bench, w.reader, "GET", path, nil).Items {
			if (x.BytesDay == nil) != (x.Site.Name == "S02") {
				t.Errorf("%s: %s of %s: %v", path, x.Name, x.Site.Name, x.BytesDay)
			}
		}
	}
	for _, x := range made[listOf[apitypes.Range]](w.bench, w.reader, "GET", "/ranges", nil).Items {
		if (x.BytesDay == nil) != (x.Prefix == "198.18.2.0/24") {
			t.Errorf("the range %s: %v", x.Prefix, x.BytesDay)
		}
	}
}

// TestAFlowDatabaseThatHangs takes the connection and never answers. The lists of settings must go on, for each of many readers.
func TestAFlowDatabaseThatHangs(t *testing.T) {
	w := newWorld(t)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	must(t, err)
	t.Cleanup(func() { _ = l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() { _, _ = io.Copy(io.Discard, c) }()
		}
	}()
	dead, err := chdb.Open(t.Context(), chdb.Options{Address: l.Addr().String(), Database: "flo", User: "default", Read: true})
	must(t, err)
	t.Cleanup(dead.Close)
	w.s = w.server(dead)
	server := httptest.NewServer(w.s)
	t.Cleanup(server.Close)
	w.url = server.URL
	for path, want := range map[string]int{"/labels": 200, "/ranges": 200, "/interfaces": 200, "/routers": 200, "/groups": 200, "/status": 503} {
		began := time.Now()
		var all sync.WaitGroup
		for range 6 {
			all.Go(func() {
				if r := w.send(w.reader, "GET", path, nil); r.status != want {
					t.Errorf("%s: %d %s", path, r.status, r.body)
				}
			})
		}
		all.Wait()
		if took := time.Since(began); took > 15*time.Second { // one look at the database takes 5 seconds
			t.Errorf("%s took %s for six readers", path, took)
		}
	}
}

// TestAReaderWhoLeaves does not wait for the read that another one began, and a fault stands for a while.
func TestAReaderWhoLeaves(t *testing.T) {
	k, now, begun, end := &kept[int]{keep: time.Minute}, time.Now(), make(chan struct{}), make(chan struct{})
	first := make(chan error)
	go func() {
		_, err := k.try(t.Context(), now, func(context.Context) (int, error) { close(begun); <-end; return 0, io.ErrUnexpectedEOF })
		first <- err
	}()
	<-begun
	gone, leave := context.WithCancel(t.Context())
	leave()
	if _, err := k.try(gone, now, nil); !errors.Is(err, context.Canceled) {
		t.Errorf("a reader who left gets %v", err)
	}
	close(end)
	if err := <-first; !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Errorf("the first reader gets %v", err)
	}
	if _, err := k.try(t.Context(), now.Add(faultKept-1), nil); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Errorf("a moment later: %v", err)
	}
	good := func(context.Context) (int, error) { return 7, nil }
	if n, err := k.try(t.Context(), now.Add(faultKept), good); n != 7 || err != nil {
		t.Errorf("after a while: %d %v", n, err)
	}
	if n, err := k.try(t.Context(), now.Add(faultKept+time.Minute-1), nil); n != 7 || err != nil {
		t.Errorf("the good answer is kept: %d %v", n, err)
	}
}

// TestTheUnknownTrafficOfAWatchedAddress: a watched range says nothing about whose an address is. So the traffic stays unknown, and
// no reader learns from this list that somebody watches it (D-32).
func TestTheUnknownTrafficOfAWatchedAddress(t *testing.T) {
	w := newWorld(t)
	_, _, err := w.store.Watched.Create(t.Context(), w.actor(w.operator), apitypes.WatchRangeInput{Prefix: "198.18.200.9/32", Class: "threat", Owner: "Example", Reason: "Ticket 1234", Confirm: true, Enabled: true}, false)
	must(t, err)
	w.old()
	w.carry(append([]flow{{"198.18.200.9", "198.18.3.5", "S01 hosts", 53, 40}}, usual...)...)
	for name, who := range map[string]person{"a reader": w.reader, "an admin": w.admin} {
		list := made[listOf[apitypes.UnknownTraffic]](w.bench, who, "GET", "/quality/unknown?last=2h", nil)
		if len(list.Items) != 1 || list.Items[0].Prefix != "198.18.200.0/24" || list.Items[0].Kind != "no-range" || list.Items[0].Bytes != 40 {
			t.Errorf("%s sees %+v", name, list.Items)
		}
		is(t, name+": the part without a range", made[apitypes.Quality](w.bench, who, "GET", "/quality?last=2h", nil).UnknownEnterprise, 40/1740.0)
	}
}

// TestANewRangeIsNotQuiet: its older flows carry the number of the range around it.
func TestANewRangeIsNotQuiet(t *testing.T) {
	w := newWorld(t)
	w.carry(usual...)
	made[apitypes.RangeEntry](w.bench, w.admin, "POST", "/range-entries", apitypes.RangeEntryInput{Prefix: "198.18.1.0/28", Function: "Printers"})
	made[apitypes.RangeEntry](w.bench, w.admin, "POST", "/range-entries", apitypes.RangeEntryInput{Prefix: "198.18.2.0/28", Function: "Printers"})
	got := []string{}
	for _, x := range made[listOf[apitypes.Range]](w.bench, w.reader, "GET", "/ranges?quiet=true", nil).Items {
		got = append(got, x.Prefix)
	}
	if strings.Join(got, " ") != "198.18.2.0/24 198.18.2.0/28" { // nothing of 198.18.2.0/24 had traffic, so its new part had none
		t.Errorf("without traffic: %v", got)
	}
}

// TestManyGroups: the first look works out the shares of some groups, and the next one those of the others.
func TestManyGroups(t *testing.T) {
	w := newWorld(t)
	w.carry(usual...)
	for i := range maxGroups + 1 {
		r := w.send(w.operator, "POST", "/groups", map[string]any{"name": fmt.Sprintf("G%02d", i), "enabled": true, "includes": map[string]any{"prefixes": []string{"203.0.113.0/24"}}, "excludes": map[string]any{}})
		if r.status != http.StatusCreated {
			t.Fatalf("%d %s", r.status, r.body)
		}
	}
	w.s.figures.forget() // the answer to each new group showed its share
	shown := func() (known, all int) {
		for _, x := range made[listOf[apitypes.Group]](w.bench, w.reader, "GET", "/groups", nil).Items {
			if x.Enabled {
				all++
			}
			if x.ShareDay != nil {
				known++
			}
		}
		return known, all
	}
	if known, all := shown(); known != maxGroups || all <= maxGroups {
		t.Errorf("the first look shows %d shares of %d groups", known, all)
	}
	if known, all := shown(); known != all {
		t.Errorf("the second look shows %d shares of %d groups", known, all)
	}
}
