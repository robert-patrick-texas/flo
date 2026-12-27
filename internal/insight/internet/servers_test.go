package internet

import (
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/flogen"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// visits adds up what the plan of the network sent between a published server and the Internet, on one side of the firewall.
func (w *world) visits(address string, port int64, mark model.Mark) (bytes float64, clients int64) {
	at, found := netip.MustParseAddr(address), map[netip.Addr]bool{}
	for i := range w.flows {
		f := &w.flows[i]
		to := f.Dst == at && int64(f.DstPort) == port && f.SrcFacts.Scope.Outside()
		from := f.Src == at && int64(f.SrcPort) == port && f.DstFacts.Scope.Outside()
		if f.Mark != mark || f.Protocol != 6 || !to && !from {
			continue
		}
		bytes += float64(f.Bytes)
		if found[f.Src] = true; from {
			found[f.Dst] = true
		}
	}
	delete(found, at)
	return bytes, int64(len(found))
}

func TestServers(t *testing.T) {
	w := newWorld(t, 20, 60)
	got, err := w.Servers(t.Context(), reader, w.focus(), w.servers)
	must(t, err)
	if len(got.Items) != len(w.servers) || got.Total != int64(len(w.servers)) || got.Info.Coverage.Status != apitypes.CoverageStatusComplete {
		t.Fatalf("%d of %d servers, %+v", len(got.Items), len(w.servers), got.Info.Coverage)
	}
	busy := 0
	for _, x := range got.Items {
		s := x.Server
		outside, came := w.visits(s.PublicAddress, s.PublicPort, model.Outside)
		inside, reached := w.visits(s.ServerAddress, s.ServerPort, model.Counted)
		if *x.OutsideBytes != outside || *x.InsideBytes != inside || *x.OutsideClients != came || *x.InsideClients != reached {
			t.Errorf("%s at %s: %v by %v outside and %v by %v inside, and not %v, %v, %v, %v", s.Name, s.PublicAddress, *x.OutsideBytes, *x.OutsideClients, *x.InsideBytes, *x.InsideClients, outside, came, inside, reached)
		}
		if want := map[bool]string{true: "both", false: "none"}[outside > 0]; string(x.State) != want {
			t.Errorf("%s is %s, and not %s: %s", s.Name, x.State, want, x.Detail)
		}
		if outside > 0 {
			busy++
		}
		if s.Site.Name != "DC1" {
			t.Errorf("%s stands at %+v", s.Name, s.Site)
		}
	}
	if busy < 2 || *got.Items[0].OutsideBytes < *got.Items[1].OutsideBytes {
		t.Errorf("%d servers had traffic, and the first ones have %v and %v", busy, *got.Items[0].OutsideBytes, *got.Items[1].OutsideBytes)
	}
	w.wrongEntries(got.Items[0].Server)
	w.chosen(got.Items[0].Server)
}

// wrongEntries: one side of each entry leads to nothing, and one is of another time.
func (w *world) wrongEntries(s apitypes.PublishedServer) {
	noServer, noPublic, later, off := s, s, s, s
	noServer.Name, noServer.ServerPort = "no server", 4444
	noPublic.Name, noPublic.PublicPort = "no public port", 4444
	later.Name, later.From = "later", w.truth.To
	off.Name, off.DisabledAt = "disabled", w.truth.From
	got, err := w.Servers(w.t.Context(), reader, w.focus(), []apitypes.PublishedServer{noServer, noPublic, later, off})
	must(w.t, err)
	states := map[string]apitypes.ServerJoinedState{}
	for _, x := range got.Items {
		states[x.Server.Name] = x.State
	}
	if len(states) != 2 || states["no server"] != "outside-only" || states["no public port"] != "inside-only" {
		w.t.Errorf("the states are %v", states)
	}
}

func (w *world) chosen(s apitypes.PublishedServer) {
	count := func(terms ...model.Term) int {
		got, err := w.Servers(w.t.Context(), reader, w.focus(terms...), w.servers)
		must(w.t, err)
		return len(got.Items)
	}
	not := term("site", w.site("DC1"))
	not.Op = apitypes.TermOpNot
	for _, x := range []struct {
		what string
		got  int
		want int
	}{{"DC1", count(term("site", w.site("DC1"))), len(w.servers)}, {"S01", count(term("site", w.site("S01"))), 0}, {"not DC1", count(not), 0}, {"one address", count(term("host", s.PublicAddress)), 1}} {
		if x.got != x.want {
			w.t.Errorf("with %s selected there are %d servers, and not %d", x.what, x.got, x.want)
		}
	}
	for field, list := range map[string][]apitypes.PublishedServer{"app": w.servers, "provider": nil} {
		if _, err := w.Servers(w.t.Context(), reader, w.focus(term(field, "101")), list); err == nil || !strings.Contains(err.Error(), "only a site or an address") {
			w.t.Errorf("with %s in the selection: %v", field, err)
		}
	}
	if _, err := w.Servers(w.t.Context(), reader, w.focus(term("host", "www.example.com")), w.servers); err == nil {
		w.t.Error("a host name is no address, and nobody said so")
	}
}

// TestServersBehindASilentRouter: nothing seen inside is no proof that the firewall stopped it.
func TestServersBehindASilentRouter(t *testing.T) {
	w := newWorld(t, 20, 60, flogen.Fault{Kind: "silent", Router: "dc1-inside-r01", From: 5 * 60, To: 12 * 60})
	list := slices.Clone(w.servers)
	list[0].ServerPort = 4444
	got, err := w.Servers(t.Context(), reader, w.focus(), list)
	must(t, err)
	if got.Info.Coverage.Status != apitypes.CoverageStatusIncomplete || !strings.Contains(strings.Join(got.Info.Coverage.Notes, " "), "DC1") {
		t.Errorf("the coverage is %+v", got.Info.Coverage)
	}
	for _, x := range got.Items {
		if x.State == "outside-only" || x.State == "none" || x.InsideBytes != nil && *x.InsideBytes == 0 || strings.Contains(x.Detail, "stopped") {
			t.Errorf("%s: a verdict without the router inside: %s, %s", x.Server.Name, x.State, x.Detail)
		}
	}
}

func TestSides(t *testing.T) {
	w := newWorld(t, 20, 60)
	got, err := w.Sides(t.Context(), reader, w.focus())
	must(t, err)
	inside := 0.0
	for pair, n := range w.truth.SitePairs {
		if src, dst, _ := strings.Cut(pair, ">"); src == "outside" || dst == "outside" {
			inside += float64(n.Bytes)
		}
	}
	seconds := w.truth.To.Sub(w.truth.From).Seconds()
	for _, x := range []struct {
		side string
		a    model.Answer
		want float64
	}{{"inside", got.Inside, inside}, {"outside", got.Outside, float64(w.truth.Outside.Bytes)}} {
		bytes := (*x.a.Total.In + *x.a.Total.Out) * seconds / 8
		if d := bytes - x.want; d > 1 || d < -1 || x.want == 0 {
			t.Errorf("%s: %.0f bytes, and not %.0f", x.side, bytes, x.want)
		}
		if len(x.a.Rows) < 3 || x.a.Points != 4 {
			t.Errorf("%s has %d providers and %d points", x.side, len(x.a.Rows), x.a.Points)
		}
	}
	if !got.Inside.Info.From.Equal(got.Outside.Info.From) || !got.Inside.Info.To.Equal(got.Outside.Info.To) {
		t.Error("the two sides are about different times")
	}
	server := w.servers[0]
	for _, x := range []struct {
		what            string
		terms           []model.Term
		inside, outside bool
	}{
		{"a site", []model.Term{term("site", w.site("S01"))}, true, false},
		{"an application", []model.Term{term("app", "101")}, true, true},
		{"a provider", []model.Term{term("far.provider", "9001")}, true, true},
		{"an Internet host", []model.Term{term("host", "203.0.113.7")}, true, true},
		{"an address of the firewall", []model.Term{term("host", server.PublicAddress)}, false, true},
		{"a server", []model.Term{term("host", server.ServerAddress)}, true, false},
		{"all private addresses", []model.Term{term("address", "0.0.0.0/0")}, true, false},
	} {
		got, err := w.Sides(t.Context(), reader, w.focus(x.terms...))
		must(t, err)
		if (got.NoInside == "") != x.inside || (got.NoOutside == "") != x.outside || got.Inside.Info.To.IsZero() == x.inside || got.Outside.Info.To.IsZero() == x.outside {
			t.Errorf("%s: inside %q, outside %q", x.what, got.NoInside, got.NoOutside)
		}
	}
	if _, err := w.Sides(t.Context(), reader, w.focus(term("router", "301"))); err == nil {
		t.Error("a router stands on one side only, and nobody said so")
	}
	if _, err := w.Sides(t.Context(), reader, apitypes.Focus{Time: model.TimeRange{From: w.truth.To, To: w.truth.From}}); err == nil {
		t.Error("a period that ends before it begins")
	}
}

// TestTheCircuitsToTheInternet asks as the page does. Each line must carry what its interface did, by the truth file.
func TestTheCircuitsToTheInternet(t *testing.T) {
	w := newWorld(t, 20, 60)
	names, ids := map[string]string{}, []string{}
	for _, c := range w.settings.Circuits {
		if !c.Internet {
			continue
		}
		i := slices.IndexFunc(w.settings.Interfaces, func(x model.Interface) bool { return x.ID == c.Interface })
		r := slices.IndexFunc(w.settings.Routers, func(x model.Router) bool { return x.ID == w.settings.Interfaces[i].Router })
		id := strconv.Itoa(int(c.ID))
		names[id], ids = w.settings.Routers[r].Name+":"+w.settings.Interfaces[i].Name, append(ids, id)
	}
	if len(ids) < 2 {
		t.Fatalf("the network has %d circuits to the Internet", len(ids))
	}
	a, err := w.Questions.Query(t.Context(), reader, model.Query{View: apitypes.QueryViewInterface, Kind: apitypes.QueryKindSeries, GroupBy: []string{"circuit"}, Limit: 500, Step: 900, Time: w.period, Selection: []model.Term{term("circuit", ids...)}})
	must(t, err)
	busy := 0
	for _, row := range a.Rows {
		want := w.truth.Interfaces[names[row.Key[0].Id]]
		if uint64(*row.In) != want.In.Bytes || uint64(*row.Out) != want.Out.Bytes {
			t.Errorf("%s: %.0f in, %.0f out, and not %d, %d", names[row.Key[0].Id], *row.In, *row.Out, want.In.Bytes, want.Out.Bytes)
		}
		if want.In.Bytes > 0 {
			busy++
		}
	}
	if busy < 2 {
		t.Errorf("%d circuits had traffic", busy)
	}
}
