package api

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/audit"
	"github.com/robert-patrick-texas/flo/internal/counting"
	"github.com/robert-patrick-texas/flo/internal/counting/madeup"
	"github.com/robert-patrick-texas/flo/internal/enrich"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/query"
	"github.com/robert-patrick-texas/flo/internal/spool"
)

var onceHour = time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)

// talked is one conversation of a made-up network, one way: each packet of it goes the way of x.
func talked(w *madeup.World, rules *counting.Rules, x madeup.Packet, number int, packets, bytes uint64) (out []model.Flow) {
	at := onceHour.Add(time.Duration(5+number*7%50) * time.Minute)
	for _, r := range x.Records(number, at.UnixMilli()) {
		r.SrcPort, r.DstPort, r.Packets, r.Bytes = uint16(1024+number%60_000), uint16(number/60_000), packets, bytes
		in, role := rules.Input(&r)
		to := x.To(&r)
		out = append(out, model.Flow{Record: r, SrcFacts: x.Src, DstFacts: to, InRole: role, Mark: rules.Mark(&r, in, role, x.Src, to)})
	}
	return out
}

func plainRef(kind string, id uint32) apitypes.Ref {
	return apitypes.Ref{Kind: kind, Id: strconv.Itoa(int(id)), Name: fmt.Sprintf("%s-%d", kind, id)}
}

// lookAt gives the findings of one hour of a made-up network.
func lookAt(w *madeup.World, flows []model.Flow) []apitypes.CountedOnceFinding {
	whole := map[uint32]bool{}
	for _, x := range w.Settings.Sites {
		whole[x.ID] = true
	}
	f := newFinder(&w.Settings, onceHour.Add(time.Hour).UnixMilli(), nil, whole)
	for _, g := range groupsOf(flows) {
		f.take(&g)
	}
	return f.findings(plainRef)
}

func number(t *testing.T, r apitypes.Ref) uint32 {
	t.Helper()
	n, err := strconv.ParseUint(r.Id, 10, 32)
	if err != nil {
		t.Fatal(err)
	}
	return uint32(n)
}

// settingOf gives the list that a mend changes.
func settingOf(t *testing.T, s *model.Settings, x apitypes.CountedOnceFinding) *[]uint32 {
	t.Helper()
	if x.Mend.Field == "only_sites" {
		id := number(t, x.Interface)
		return &s.Interfaces[slices.IndexFunc(s.Interfaces, func(p model.Interface) bool { return p.ID == id })].Only
	}
	id := number(t, x.Mend.Site)
	return &s.Sites[slices.IndexFunc(s.Sites, func(p model.Site) bool { return p.ID == id })].Gateways
}

// confirm does what an admin does with a mend.
func confirm(t *testing.T, s *model.Settings, x apitypes.CountedOnceFinding) {
	t.Helper()
	var sites []uint32
	for _, r := range x.Mend.Sites {
		sites = append(sites, number(t, r))
	}
	*settingOf(t, s, x) = sites
}

// untold is a network with several ways in, and settings that do not say so. For one in two, somebody knew of the server network and named too few sites.
func untold(seed uint64, r *rand.Rand) *madeup.World {
	w := madeup.Several(r)
	own := map[uint32]uint32{} // of the interfaces to the server network, the site of the router
	for _, x := range w.Settings.Interfaces {
		if len(x.Only) > 1 {
			own[x.ID] = w.Settings.Routers[x.Router-1].Site
		}
	}
	w.Plain()
	for i := range w.Settings.Interfaces {
		if site := own[w.Settings.Interfaces[i].ID]; seed%2 == 1 && site != 0 {
			w.Settings.Interfaces[i].Only = []uint32{site}
		}
	}
	return w
}

// anHour are the conversations of one hour in a made-up network, large and small.
func anHour(w *madeup.World, r *rand.Rand) (flows []model.Flow) {
	rules := counting.New(&w.Settings)
	for i := range 1500 {
		p := uint64(20 + r.IntN(3000))
		flows = append(flows, talked(w, rules, w.Trip(), i, p, p*uint64(60+r.IntN(1300)))...)
	}
	return flows
}

// confirmAll does what flo proposes, one hour after the other, until it proposes nothing more.
func confirmAll(t *testing.T, w *madeup.World, r *rand.Rand, proposed map[string]int) {
	t.Helper()
	for range 7 {
		var confirmed []apitypes.CountedOnceFinding
		for _, x := range lookAt(w, anHour(w, r)) {
			if x.Text == "" || x.Next == "" || x.Share <= 0 || x.Share > 1 || x.Bytes <= 0 || len(x.Sources) == 0 {
				t.Errorf("%+v", x)
			}
			if x.Mend.Field != "" {
				confirm(t, &w.Settings, x)
				confirmed = append(confirmed, x)
				proposed[string(x.Kind)+" "+string(x.Mend.Field)]++
			}
		}
		if len(confirmed) == 0 {
			return
		}
		for _, x := range confirmed {
			if now, want := settingOf(t, &w.Settings, x), x.Mend.Sites; len(*now) != len(want) {
				t.Errorf("an admin confirmed all, and then one took away what another one had set: %d, want %v", *now, want)
			}
		}
	}
	t.Error("flo goes on to propose")
}

// TestTheFindingsMendTheNetwork: a network has several ways in, and nobody said so to flo. An admin confirms what flo proposes, one hour after the other. After a few
// hours flo proposes nothing more, and each packet counts once, but for the kind that no setting mends.
func TestTheFindingsMendTheNetwork(t *testing.T) {
	proposed, left := map[string]int{}, 0
	for seed := range uint64(60) {
		r := rand.New(rand.NewPCG(seed, 87))
		w := untold(seed, r)
		confirmAll(t, w, r, proposed)
		rules := counting.New(&w.Settings)
		for i := range 2000 {
			x, n := w.Trip(), 0
			for _, f := range talked(w, rules, x, i, 20, 2000) {
				if f.Mark == model.Counted {
					n++
				}
			}
			if n != x.Often {
				t.Fatalf("network %d: after all that flo proposed, a packet of %s counts %d times, want %d", seed, x.About, n, x.Often)
			}
			if n > 1 {
				left++
			}
		}
	}
	if proposed["twice only_sites"] == 0 || proposed["nowhere behind_ids"] == 0 || proposed["nowhere only_sites"] == 0 || left == 0 {
		t.Errorf("the networks lack a case: proposed %v, and %d packets count twice", proposed, left)
	}
}

// TestARightNetworkHasNoFinding: where the settings say all ways, only what no setting mends is a finding, and it says so.
func TestARightNetworkHasNoFinding(t *testing.T) {
	for seed := range uint64(60) {
		r := rand.New(rand.NewPCG(seed, 88))
		w := madeup.Several(r)
		for _, x := range lookAt(w, anHour(w, r)) {
			if x.Kind != "twice" || x.Mend.Field != "" || x.Role != "hosts" {
				t.Errorf("network %d: %+v", seed, x)
			}
		}
	}
}

// Two gateways share the load of the answers of the Internet, by packet: each one counts its own part, nearly half of them. That is no finding, whatever
// the size of the conversations, and also where no router sees the two parts together.
func TestSharedLoadIsNoFinding(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 89))
	for seed := range uint64(40) {
		w := madeup.Several(rand.New(rand.NewPCG(seed, 90)))
		rules, flows := counting.New(&w.Settings), []model.Flow{}
		var one, two madeup.Packet
		for range 100_000 { // two ways of the same conversation that count at two gateways
			if one = w.Trip(); one.Src.Site != model.SiteOutside {
				continue
			}
			if two = w.Trip(); two.Src.Site == model.SiteOutside && two.About[:20] == one.About[:20] && two.About != one.About {
				break
			}
		}
		for i := range 2000 {
			packets, size := uint64(2+r.IntN(1<<r.IntN(20))), uint64(60+r.IntN(1300))
			half := uint64(0)
			for range min(packets, 5000) {
				half += uint64(r.IntN(2))
			}
			half = max(1, min(packets-1, half*packets/min(packets, 5000)))
			flows = append(flows, talked(w, rules, one, i, half, half*size)...)
			flows = append(flows, talked(w, rules, two, i, packets-half, (packets-half)*size)...)
		}
		if got := lookAt(w, flows); len(got) > 0 {
			t.Errorf("network %d: %+v", seed, got[0])
		}
	}
}

// severalHours are conversations in some random networks at one hour, with and without settings that fit.
func severalHours(hour time.Time) (all []model.Flow) {
	for seed := range uint64(6) {
		r := rand.New(rand.NewPCG(seed, 91))
		n := madeup.Several(r)
		if seed%2 == 1 {
			n.Plain()
		}
		rules := counting.New(&n.Settings)
		for i := range 500 {
			p := uint64(1 + r.IntN(300))
			x := n.Trip()
			flows := talked(n, rules, x, int(seed)*500+i, p, p*uint64(60+r.IntN(1300)))
			if port := uint16(440 + r.IntN(10)); r.IntN(3) == 0 { // the answer of a server: it has the same port for everybody
				for j := range flows {
					flows[j].DstPort, flows[j].SrcPort = flows[j].SrcPort, port
				}
			}
			if r.IntN(4) == 0 { // a second record of each, and a router that lost one packet
				flows = append(flows, flows...)
				flows[0].Packets--
			}
			all = append(all, flows...)
		}
	}
	for i := range all {
		f, by := &all[i], hour.Sub(onceHour).Milliseconds()
		f.Start, f.End, f.Exported, f.Received = f.Start+by, f.End+by, f.Exported+by, f.Received+by
	}
	return all
}

// groups asks for one in some conversations of an hour.
func (w *world) groups(hour time.Time, of uint32) []onceGroup {
	w.t.Helper()
	return w.groupsBy(&model.Settings{}, hour, of)
}

func (w *world) groupsBy(s *model.Settings, hour time.Time, of uint32) []onceGroup {
	w.t.Helper()
	a := &query.Args{}
	out, err := query.Rows[onceGroup](w.t.Context(), w.s.Questions, audit.System.Viewer, onceSQL(a, s, hour, hour.Add(time.Hour), of), a)
	must(w.t, err)
	return out
}

// TestTheSampleInSQL: the question gives for random networks what the same rule gives in Go. What was at the edge of the hour is no proof of anything.
func TestTheSampleInSQL(t *testing.T) {
	w := &world{bench: newBench(t)}
	hour := w.clock.Now().UTC().Truncate(time.Hour).Add(-2 * time.Hour)
	batch := &spool.Batch{Number: 1, Collector: 1, Flows: severalHours(hour)}
	w.put(batch)
	want, got := map[string]float64{}, map[string]float64{}
	sum := func(into map[string]float64, list []onceGroup) (n int64) {
		for _, g := range list {
			key := g
			key.Number, key.Bytes, key.Largest = 0, 0, 0
			into[fmt.Sprintf("%+v", key)] += g.Bytes + float64(g.Number)/1e6
			largest := fmt.Sprintf("the largest source of %+v", key)
			into[largest] = max(into[largest], g.Largest)
			n += g.Number
		}
		return n
	}
	all := sum(want, groupsOf(batch.Flows))
	if n := sum(got, w.groups(hour, 1)); n != all {
		t.Errorf("%d conversations, want %d", n, all)
	}
	for key, x := range want {
		if y := got[key]; max(x-y, y-x) > 0.1 {
			t.Errorf("%s: %f, want %f", key, y, x)
		}
		delete(got, key)
	}
	for key := range got {
		t.Errorf("%s is too much", key)
	}
	if n := sum(map[string]float64{}, w.groups(hour, oneIn)); n < all/oneIn/3 || n > all*3/oneIn {
		t.Errorf("the sample has %d of %d conversations", n, all)
	}
}

// TestTheHourlyLook: traffic of S01 counts at S01, and once more where it comes in on the network of servers of DC1. flo looks when the hour is over, once, and
// says so to everybody.
func TestTheHourlyLook(t *testing.T) {
	w := newWorld(t)
	hour := w.clock.Now().UTC().Truncate(time.Hour).Add(-time.Hour)
	w.clock.Set(hour.Add(65 * time.Minute))
	page := func() apitypes.CountedOnce {
		t.Helper()
		return made[apitypes.CountedOnce](w.bench, w.reader, "GET", "/quality/counted-once", nil)
	}
	must(t, w.s.lookOnce(t.Context()))
	if x := page(); x.From != nil || x.OneIn != 64 || x.Total != 0 || len(x.Items) != 0 {
		t.Errorf("before the first flow: %+v", x)
	}
	e, err := enrich.New(w.store.Current(), w.s.Log)
	must(t, err)
	batch := &spool.Batch{Number: 1, Collector: 1}
	send := func(router string, in uint32, src, dst string, port uint16, at time.Time, packets uint64) {
		var f model.Flow
		e.Enrich(&model.Record{Router: uint32(w.router[router]), InIf: in, OutIf: 3 - in, Start: at.UnixMilli(), End: at.Add(time.Second).UnixMilli(), Exported: at.Add(time.Minute).UnixMilli(), Received: at.Add(time.Minute).UnixMilli(),
			Src: ip(src), Dst: ip(dst), SrcPort: port, DstPort: 443, Protocol: 6, Bytes: packets * 1000, Packets: packets}, &f)
		batch.Flows = append(batch.Flows, f)
	}
	for i := range uint16(3000) {
		at := hour.Add(time.Duration(5*60+int(i)) * time.Second)
		send("S01", 1, "198.18.1.9", "198.18.3.9", 1024+i, at, 100)
		send("DC1", 1, "198.18.1.9", "198.18.3.9", 1024+i, at, 100)
		send("DC1", 1, "198.18.3.9", "198.18.2.9", 1024+i, at, 100)
		send("S02", 2, "198.18.3.9", "198.18.2.9", 1024+i, at, 100)
	}
	w.put(batch)
	must(t, w.s.lookOnce(t.Context()))
	if x := page(); x.From != nil {
		t.Errorf("five minutes after the hour its last flows are still on the way: %+v", x)
	}
	w.clock.Set(hour.Add(75 * time.Minute))
	must(t, w.s.lookOnce(t.Context()))
	x := page()
	if x.From == nil || !x.From.Equal(hour) || !x.To.Equal(hour.Add(time.Hour)) || x.Conversations < 50 || x.Conversations > 200 || x.Total != 1 || len(x.Items) != 1 {
		t.Fatalf("%+v", x)
	}
	f := x.Items[0]
	if f.Kind != "twice" || f.Router.Name != "DC1-r01" || f.Interface.Id != text(w.ports["DC1 hosts"]) || f.Site.Name != "DC1" || f.Role != "hosts" || f.Share < 0.3 || f.Share > 0.7 || f.Bytes < 1e8 || f.Bytes > 1e9 ||
		len(f.Sources) != 1 || f.Sources[0].Name != "S01" || f.Mend.Field != "only_sites" || len(f.Mend.Sites) != 1 || f.Mend.Sites[0].Name != "DC1" {
		t.Errorf("%+v", f)
	}
	if want := "It crosses a server network after it has counted. Let this interface count only sources at DC1."; f.Next != want {
		t.Errorf("it says %q", f.Next)
	}
	must(t, w.s.lookOnce(t.Context())) // the same hour: once is enough
	if y := page(); !y.To.Equal(*x.To) {
		t.Errorf("a second look: %+v", y)
	}
}
