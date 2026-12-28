package api

import (
	"context"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// Tests of what flo-api holds and writes for people: exports, the search log, jobs, the audit and the live stream.

// TestTheEndThatWasNotStored: an export never stays running when the settings database did not take its end.
func TestTheEndThatWasNotStored(t *testing.T) {
	w := newWorld(t)
	w.carry(usual...)
	_, err := w.db.Exec(t.Context(), `CREATE FUNCTION refuse() RETURNS trigger LANGUAGE plpgsql AS 'BEGIN RAISE EXCEPTION ''no''; END'`)
	must(t, err)
	_, err = w.db.Exec(t.Context(), `CREATE TRIGGER refuse BEFORE UPDATE ON job FOR EACH ROW WHEN (NEW.state = 'done') EXECUTE FUNCTION refuse()`)
	must(t, err)
	x := made[apitypes.Export](w.bench, w.reader, "POST", "/exports", flowsOfADay)
	if x = ended(w.bench, w.reader, x.Id); x.State != "failed" || !strings.Contains(x.Error, "could not store its end") {
		t.Errorf("%+v", x)
	}
	_, err = w.db.Exec(t.Context(), `DROP TRIGGER refuse ON job`)
	must(t, err)
	x = made[apitypes.Export](w.bench, w.reader, "POST", "/exports", flowsOfADay)
	if x = ended(w.bench, w.reader, x.Id); x.State != "done" || x.Rows != int64(len(usual)) {
		t.Errorf("after that: %+v", x)
	}
}

// TestExportsAtTheSameTime share the space for all files. Each one would take most of it.
func TestExportsAtTheSameTime(t *testing.T) {
	w := newWorld(t, `query.export_total = "10 MB"`)
	w.carry(usual[0])
	w.sql("INSERT INTO flow SELECT * EXCEPT (number) REPLACE (toUInt16(number) AS src_port) FROM flow CROSS JOIN numbers(20000) AS n")
	most := w.s.Config().Size("query.export_total")
	alone := made[apitypes.Export](w.bench, w.reader, "POST", "/exports", flowsOfADay)
	if alone = ended(w.bench, w.reader, alone.Id); alone.State != "done" || alone.Bytes <= most/2 {
		t.Fatalf("an export alone: %+v", alone)
	}
	_, err := w.db.Exec(t.Context(), "UPDATE export SET at = now() - interval '25 hours'")
	must(t, err)
	must(t, w.s.exports.tidy(t.Context()))
	w.s.exports.busy.Store(exportsAtOnce) // until all of them wait
	type one struct {
		who person
		id  int64
	}
	var all []one
	for _, who := range []person{w.reader, w.operator} {
		for range exportsOfOne {
			all = append(all, one{who, made[apitypes.Export](w.bench, who, "POST", "/exports", flowsOfADay).Id})
		}
	}
	w.s.exports.busy.Store(0)
	w.s.exports.look()
	failed := 0
	for _, x := range all {
		if e := ended(w.bench, x.who, x.id); e.State == "failed" {
			if failed++; !strings.Contains(e.Error, "used up") {
				t.Errorf("%+v", e)
			}
		}
	}
	files, err := filepath.Glob(filepath.Join(w.s.Config().Text("query.export_directory"), filePrefix+"*"))
	must(t, err)
	size := int64(0)
	for _, f := range files {
		is, err := os.Stat(f)
		must(t, err)
		size += is.Size()
	}
	if size > most || failed < 3 {
		t.Errorf("%d files take %d bytes, and %d are allowed. %d exports failed", len(files), size, most, failed)
	}
	// What they took is free again: there is room for a small one.
	must(t, w.s.exports.count(t.Context()))
	if left := most - size; !w.s.exports.take(0, left) || w.s.exports.take(0, 1) {
		t.Errorf("flo counts another size than %d bytes", size)
	}
}

// TestALongSearch: the log takes a line of a few thousand bytes, and nothing of a question that flo refused.
func TestALongSearch(t *testing.T) {
	b := newBench(t)
	ask := func(values ...string) reply {
		return b.send(b.reader, "POST", "/query", model.Query{View: "counted", Kind: "total", Time: yesterday, Selection: []model.Term{{Field: "host", Values: values}}})
	}
	if r := ask("nonsense/" + strings.Repeat("x", 150)); r.status != http.StatusBadRequest {
		t.Fatalf("%d %s", r.status, r.body)
	}
	if n := b.count("SELECT count(*) FROM search_log"); n != 0 {
		t.Errorf("the log has %d lines of a question that flo refused", n)
	}
	var many []string
	for i := range 500 {
		many = append(many, "2001:db8:"+text(int64(1000+i))+"::7")
	}
	if r := ask(many...); r.status != http.StatusOK {
		t.Fatalf("%d %s", r.status, r.body)
	}
	if n := b.count("SELECT max(length(text)) FROM search_log WHERE text LIKE 'host:2001:db8:1000::7,%'"); n < maxSearch/2 || n > maxSearch+20 {
		t.Errorf("the line has %d letters", n)
	}
}

// TestASearchThatWasNotLogged is logged when the same person tries again.
func TestASearchThatWasNotLogged(t *testing.T) {
	b := newBench(t)
	for _, names := range [][2]string{{"search_log", "away"}, {"away", "search_log"}} {
		_, err := b.db.Exec(t.Context(), "ALTER TABLE "+names[0]+" RENAME TO "+names[1])
		must(t, err)
		made[model.Parsed](b, b.reader, "POST", "/search/parse", apitypes.SearchText{Text: "192.0.2.77"})
	}
	if n := b.count("SELECT count(*) FROM search_log"); n != 1 {
		t.Errorf("the log has %d lines", n)
	}
}

// overSocket is a client on the server itself: in a test it is root.
func (b *bench) overSocket() *http.Client {
	return &http.Client{Transport: &http.Transport{DisableKeepAlives: true, DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", b.socket)
	}}}
}

// TestOneRebuildAtATime holds for root and for a token too, and the page Jobs names them.
func TestOneRebuildAtATime(t *testing.T) {
	b := newBench(t)
	to := b.clock.Now().UTC().Truncate(time.Hour)
	in := apitypes.Rebuild{Kind: "category", From: to.Add(-time.Hour), To: to, Reason: "A test"}
	token := made[apitypes.NewToken](b, b.admin, "POST", "/tokens", apitypes.TokenInput{Name: "night", Role: "admin", Kind: "service", Days: 1})
	program := person{secret: token.Secret}
	for name, begin := range map[string]func() reply{
		"root":        func() reply { return b.do(b.overSocket(), b.request(b.nobody, "POST", "/rebuilds", in)) },
		"token night": func() reply { return b.send(program, "POST", "/rebuilds", in) },
	} {
		if r := begin(); r.status != http.StatusCreated {
			t.Fatalf("%s: %d %s", name, r.status, r.body)
		}
		if r := begin(); r.status != http.StatusConflict {
			t.Errorf("%s begins a second one: %d %s", name, r.status, r.body)
		}
		b.wants(b.admin, "POST", "/rebuilds", in, http.StatusConflict, "busy")
		job := made[listOf[apitypes.Job]](b, b.admin, "GET", "/jobs?kind=rebuild", nil).Items[0]
		if job.By != name {
			t.Errorf("the job of %s is by %q", name, job.By)
		}
		if r := b.send(b.admin, "POST", "/jobs/"+text(job.Id)+"/cancel", nil); r.status != http.StatusNoContent {
			t.Errorf("%d %s", r.status, r.body)
		}
	}
	// What flo does by itself keeps nobody from it.
	_, err := b.db.Exec(t.Context(), "INSERT INTO job (kind) VALUES ('rebuild')")
	must(t, err)
	made[apitypes.JobRef](b, b.admin, "POST", "/rebuilds", in)
}

// TestWhoSawTheWatchedRanges: the list of ranges shows them to an operator, so the audit says who looked.
func TestWhoSawTheWatchedRanges(t *testing.T) {
	w := newWorld(t)
	views := func() int { return w.count("SELECT count(*) FROM audit WHERE action = 'viewed' AND kind = 'watch'") }
	made[listOf[apitypes.Range]](w.bench, w.operator, "GET", "/ranges", nil)
	if n := views(); n != 0 {
		t.Errorf("%d views of a list without any", n)
	}
	_, _, err := w.store.Watched.Create(t.Context(), w.actor(w.operator), apitypes.WatchRangeInput{Prefix: "203.0.113.0/24", Class: "threat", Owner: "Example", Reason: "Ticket 1234", Confirm: true, Enabled: true}, false)
	must(t, err)
	made[listOf[apitypes.Range]](w.bench, w.reader, "GET", "/ranges", nil)
	if n := views(); n != 0 {
		t.Errorf("%d views by a reader, who sees none", n)
	}
	made[listOf[apitypes.Range]](w.bench, w.operator, "GET", "/ranges?within=203.0.113.0/24", nil)
	if n := views(); n != 1 {
		t.Errorf("%d views after an operator looked", n)
	}
}

// TestAnErrorOfASource can hold its address and the name of an account. A read-only account hears only that it failed.
func TestAnErrorOfASource(t *testing.T) {
	b := newBench(t)
	_, err := b.db.Exec(t.Context(), `INSERT INTO source (kind, name, address, last_error, last_run_at) VALUES ('infoblox', 'Infoblox', 'https://ipam.example.net', 'https://ipam.example.net answered 401: the user flo-reader is refused', now())`)
	must(t, err)
	r := b.send(b.reader, "GET", "/quality/imports", nil)
	if x := into[listOf[apitypes.ImportHealth]](t, r).Items; len(x) != 1 || x[0].State != "failed" || strings.Contains(string(r.body), "example.net") || strings.Contains(string(r.body), "flo-reader") {
		t.Errorf("%s", r.body)
	}
}

// TestTheQueueOfAReader holds only what he may see: jobs of others never push his own out.
func TestTheQueueOfAReader(t *testing.T) {
	l := newLive(&Server{Options: Options{Now: time.Now}})
	to, err := l.join(model.Viewer{Key: "account:7", Account: 7, Role: model.ReadOnly})
	must(t, err)
	for range 3 * eventsWait {
		l.tell(event{kind: "job", data: "another", may: func(v model.Viewer) bool { return v.Role == model.Admin }})
	}
	l.tell(event{kind: "job", data: "mine", may: func(v model.Viewer) bool { return v.Account == 7 }})
	select {
	case e := <-to:
		if e.data != "mine" {
			t.Errorf("the first event is %+v", e)
		}
	default:
		t.Error("his own job did not reach him")
	}
}

// TestTheMetricsBehindAProxy: this server may read them without a token. A proxy on it must not give them to everybody.
func TestTheMetricsBehindAProxy(t *testing.T) {
	b := newBench(t)
	for from, want := range map[string]int{"": 200, "203.0.113.9": 401, "203.0.113.9:4711": 401, "[2001:db8::9]:4711": 401, "unknown": 401, "127.0.0.1, 203.0.113.9": 401} {
		r := b.request(b.nobody, "GET", "/metrics", nil)
		if from != "" {
			r.Header.Set("X-Forwarded-For", from)
		}
		if got := b.do(http.DefaultClient, r); got.status != want {
			t.Errorf("from %q: %d, want %d", from, got.status, want)
		}
	}
}

// TestTheWordsOfAMistake: they are for a person, and never those of a library.
func TestTheWordsOfAMistake(t *testing.T) {
	b := newBench(t)
	bare := b.request(b.admin, "POST", "/labels", map[string]any{"name": "x", "ranges": []string{}, "enabled": true})
	bare.Header.Del("Content-Type")
	label := map[string]any{"name": "x", "ranges": []string{}, "enabled": true, "colour": "red"}
	for name, x := range map[string]struct {
		got         reply
		field, want string
	}{
		"a field too many":    {b.send(b.admin, "POST", "/labels", label), "colour", "is no field of this request. Look at how it is written, or leave it out"},
		"a date without time": {b.send(b.admin, "GET", "/quality?from=2026-12-01", nil), "from", "is not a time such as 2026-12-26T15:00:00Z"},
		"a word as a period":  {b.send(b.admin, "GET", "/quality?last=yesterday", nil), "last", "is longer than 8 characters"},
		"no content type":     {b.do(http.DefaultClient, bare), "body", "is not sent as JSON: set the header Content-Type to application/json"},
		"no body":             {b.send(b.admin, "POST", "/labels", nil), "body", "is missing"},
		"no revision":         {b.send(b.admin, "PUT", "/labels/100", map[string]any{"name": "a", "ranges": []string{}, "enabled": true}), "revision", "is missing"},
		"a field too few":     {b.send(b.admin, "POST", "/labels", map[string]any{"ranges": []string{}, "enabled": true}), "name", "is missing"},
		"text for a switch":   {b.send(b.admin, "POST", "/labels", map[string]any{"name": "x", "ranges": []string{}, "enabled": "yes"}), "enabled", "is not true or false"},
	} {
		p := into[apitypes.Problem](t, x.got)
		if x.got.status != http.StatusBadRequest || len(p.Fields) == 0 || p.Fields[0].Field != x.field || p.Fields[0].Message != x.want || strings.Contains(p.Next, "json") {
			t.Errorf("%s: %d %s", name, x.got.status, x.got.body)
		}
	}
}
