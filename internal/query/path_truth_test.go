package query

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/flogen"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// TestPathAgainstTheTruth follows every pair of sites of a made-up network with random traffic: load sharing, second routers, tunnels
// and two Internet edges. What entered the network by a way is what the truth file says of the two sites, to the byte. And the list of the
// pairs that differ, which the database makes, has the same pairs as the paths one by one.
func TestPathAgainstTheTruth(t *testing.T) {
	p := database(t)
	from := time.Date(2026, 12, 26, 10, 0, 0, 0, time.UTC)
	// One large transfer leaves S01 by its second router and is answered by the first. Other traffic passes both routers both ways, and most of
	// the traffic still takes one way out and the other one back. An hour later the transfer is alone.
	odd := flogen.Spec{From: "S01 users 3", To: "DC2 servers 1", Start: 10, Length: 200, Bytes: 6_000_000_000, Packets: 5_000_000, Via: []string{"second"}, ReplyBytes: 900_000_000, ReplyPackets: 700_000}
	run := &flogen.Run{Scenario: &flogen.Scenario{Flows: []flogen.Spec{odd}, Name: "path", Seed: 7, From: from, Minutes: 6, Network: flogen.Plan{Centers: 2, Gateways: 1, Sites: 6}, Traffic: flogen.Traffic{RecordsPerSecond: 60, IPv6: 0.25}}}
	if err := run.Prepare(); err != nil {
		t.Fatal(err)
	}
	var flows []model.Flow
	run.OnFlow = func(f *model.Flow) error { flows = append(flows, *f); return nil }
	truth, err := run.Play(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	store(t, p, append(flows, anHourLater(run, flows)...))
	s := run.Network.Settings
	q := querier(p, s)
	codes, when := map[string]string{"outside": "1"}, model.TimeRange{From: from, To: from.Add(6 * time.Minute)}
	for _, x := range s.Sites {
		codes[x.Code] = itoa(x.ID)
	}
	var differ []string
	asked := 0
	for pair, want := range truth.SitePairs {
		a, b, _ := strings.Cut(pair, ">")
		if a == b || codes[a] == "" || codes[b] == "" {
			continue
		}
		asked++
		x := trace(t, q, apitypes.PathQuery{Near: "site/" + codes[a], Far: "site/" + codes[b], Time: when})
		if got := entered(s, x.Out, a == "outside"); got != want.Bytes {
			t.Errorf("%s: %d bytes entered, want %d\n%q\n%s", pair, got, want.Bytes, hops(x.Out), x.Out.Inferred)
		}
		if x.Differ != nil && *x.Differ {
			differ = append(differ, pairOf(a, b))
		}
	}
	slices.Sort(differ)
	differ = slices.Compact(differ)
	d, err := q.PathDifferences(t.Context(), reader, model.Focus{Time: when})
	if err != nil {
		t.Fatal(err)
	}
	var listed []string
	for _, x := range d.Items {
		a, b := x.Near.Name, strings.Replace(x.Far.Name, "Outside", "outside", 1)
		listed = append(listed, pairOf(a, b))
		if want := truth.SitePairs[a+">"+b].Bytes + truth.SitePairs[b+">"+a].Bytes; uint64(x.Bytes) != want {
			t.Errorf("%s and %s: %.0f bytes, want %d", a, b, x.Bytes, want)
		}
	}
	slices.Sort(listed)
	if !slices.Equal(differ, listed) || !slices.Contains(differ, "DC2 S01") || asked < 25 || len(differ)*2 >= asked {
		t.Errorf("of %d ways, these pairs differ one by one:\n%q\nand in the list:\n%q", asked, differ, listed)
	}
	alone(t, q, codes, model.TimeRange{From: from.Add(time.Hour), To: from.Add(66 * time.Minute)})
}

// alone asks about the time in which the odd transfer is all that there is.
func alone(t *testing.T, q *Querier, codes map[string]string, when model.TimeRange) {
	t.Helper()
	x := trace(t, q, apitypes.PathQuery{Near: "site/" + codes["S01"], Far: "site/" + codes["DC2"], Time: when})
	d, err := q.PathDifferences(t.Context(), reader, model.Focus{Time: when})
	if err != nil || len(d.Items) != 1 || d.Items[0].Near.Name != "S01" || x.Differ == nil || !*x.Differ {
		t.Errorf("the transfer alone: %v, and the list has %+v, %v", x.Differ, d, err)
	}
}

// anHourLater gives the records of the odd transfer, an hour later.
func anHourLater(run *flogen.Run, flows []model.Flow) (out []model.Flow) {
	for _, f := range flows {
		if ends := []uint32{f.SrcFacts.Site, f.DstFacts.Site}; f.Bytes > 100_000_000 && slices.Contains(ends, siteOf(run, "S01")) && slices.Contains(ends, siteOf(run, "DC2")) {
			f.Start, f.End, f.Exported, f.Received = f.Start+hour, f.End+hour, f.Exported+hour, f.Received+hour
			out = append(out, f)
		}
	}
	return out
}

func siteOf(run *flogen.Run, code string) uint32 {
	all := run.Network.Settings.Sites
	return all[slices.IndexFunc(all, func(s model.Site) bool { return s.Code == code })].ID
}

func pairOf(a, b string) string { return min(a, b) + " " + max(a, b) }

// entered adds up what the hops got where traffic enters the network. A router that passes it on over the LAN of the hosts does not count.
func entered(s *model.Settings, w apitypes.PathWay, outside bool) (sum uint64) {
	role := func(r apitypes.Ref) model.Role {
		for i := range s.Interfaces {
			if itoa(s.Interfaces[i].ID) == r.Id {
				return s.Interfaces[i].Role
			}
		}
		return 0
	}
	for _, h := range w.Hops {
		in, out := role(h.InInterface), role(h.OutInterface)
		if outside && in == model.RoleFirewall || !outside && (in == model.RoleHosts && out != model.RoleHosts || in == model.RoleCloud) {
			sum += uint64(h.Bytes)
		}
	}
	return sum
}
