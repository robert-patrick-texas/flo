// Package truth works out what flo must show for made-up traffic: from the conversations that a generator
// invents, and never from the records that it sends. A test holds it against a second calculation from the
// packets.
package truth

import (
	"cmp"
	"maps"
	"net/netip"
	"slices"
	"time"

	"github.com/robert-patrick-texas/flo/internal/model"
)

// Names that stand for the fixed sites in SitePairs.
const (
	Outside = "outside"
	Unknown = "unknown"
	None    = "none"
)

// End is one end of a flow, with what flo must know of it.
type End struct {
	Address       netip.Addr
	Site          string         // code, or Outside, Unknown or None
	Kind          model.SiteKind // of a real site
	Enterprise    bool           // it can be a host of the enterprise: model.Scope.Enterprise
	Organizations []string       // its own and all those above it. None: the one with the code ""
	Groups        []string       // slugs of all traffic groups that hold it
	Provider      string         // name of the list, or ""
}

// rank orders the two ends when nothing is selected: contract/query.md, "Near, far, in and out".
func (e *End) rank() int {
	switch e.Site {
	case None:
		return 1
	case Outside:
		return 2
	case Unknown:
		return 3
	}
	if e.Kind == model.FieldSite {
		return 5
	}
	return 4
}

// Sighting is one router that a flow crosses. Counts and SeenOutside say what the plan of the network intends.
type Sighting struct {
	In, Out     string // "s01-wan-r01:Te0/0/0". "": the router itself
	Counts      bool   // the one place where the flow counts
	SeenOutside bool   // it adds to the outside totals
	Clock       Clock
	Extra       uint64 // bytes that a tunnel adds to each packet here
}

// Flow is one direction of a conversation. Its bytes and packets pass evenly from Start to End, in ms.
type Flow struct {
	Src, Dst       *End
	Application    string
	Start, End     int64
	Bytes, Packets uint64
	Seen           []Sighting
}

// Book adds up flows. It is not for several goroutines at once.
type Book struct {
	t       model.Truth
	minutes map[int64]*model.Amount
	hosts   map[netip.Addr]*model.InOut
	sites, interfaces,
	organizations, groups, providers map[string]*model.InOut
	pairs map[[2]string]*model.Amount
	apps  map[string]*model.Amount
}

// NewBook begins a truth for one scenario and period.
func NewBook(scenario string, seed uint64, from, to time.Time) *Book {
	return &Book{
		t:       model.Truth{Scenario: scenario, Seed: seed, From: from, To: to},
		minutes: map[int64]*model.Amount{}, hosts: map[netip.Addr]*model.InOut{},
		sites: map[string]*model.InOut{}, interfaces: map[string]*model.InOut{}, organizations: map[string]*model.InOut{},
		groups: map[string]*model.InOut{}, providers: map[string]*model.InOut{},
		pairs: map[[2]string]*model.Amount{}, apps: map[string]*model.Amount{},
	}
}

// Add takes one direction of a conversation into every total that it belongs to.
func (b *Book) Add(f *Flow) {
	for i := range f.Seen {
		s := &f.Seen[i]
		a := model.Amount{Bytes: f.Bytes + s.Extra*f.Packets, Packets: f.Packets, Flows: uint64(s.Clock.Count(f.Start, f.End))}
		if s.In != "" {
			at(b.interfaces, s.In).In.Add(a)
		}
		if s.Out != "" {
			at(b.interfaces, s.Out).Out.Add(a)
		}
		if s.SeenOutside {
			b.t.Outside.Add(a)
		}
		if s.Counts {
			b.count(f, a)
			b.spread(f, s.Clock)
		}
	}
}

func (b *Book) count(f *Flow, a model.Amount) {
	b.t.Total.Add(a)
	at(b.pairs, [2]string{f.Src.Site, f.Dst.Site}).Add(a)
	at(b.apps, f.Application).Add(a)
	if f.Src.rank() > 3 {
		at(b.sites, f.Src.Site).Out.Add(a)
	}
	if f.Dst.rank() > 3 && f.Dst.Site != f.Src.Site {
		at(b.sites, f.Dst.Site).In.Add(a)
	}
	for _, o := range f.Src.Organizations {
		at(b.organizations, o).Out.Add(a)
	}
	for _, o := range f.Dst.Organizations {
		if !slices.Contains(f.Src.Organizations, o) {
			at(b.organizations, o).In.Add(a)
		}
	}
	far, side := f.Dst, func(x *model.InOut) *model.Amount { return &x.Out }
	if f.Dst.rank() > f.Src.rank() {
		far, side = f.Src, func(x *model.InOut) *model.Amount { return &x.In }
	}
	for _, g := range far.Groups {
		side(at(b.groups, g)).Add(a)
	}
	if far.Provider != "" {
		side(at(b.providers, far.Provider)).Add(a)
	}
	if f.Src.Enterprise {
		at(b.hosts, f.Src.Address).Out.Add(a)
	}
	if f.Dst.Enterprise && f.Dst.Address != f.Src.Address {
		at(b.hosts, f.Dst.Address).In.Add(a)
	}
}

// spread gives each minute its share of the flow, as the counting router saw it.
func (b *Book) spread(f *Flow, c Clock) {
	const minute = 60_000
	from, to := f.Start+c.Delay, f.End+c.Delay
	for _, p := range c.Cut(f.Start, f.End) {
		at(b.minutes, p.From/minute).Flows++
	}
	if from == to {
		at(b.minutes, from/minute).Add(model.Amount{Bytes: f.Bytes, Packets: f.Packets})
		return
	}
	for m := from / minute; m*minute < to; m++ {
		x, y := max(from, m*minute)-from, min(to, (m+1)*minute)-from
		at(b.minutes, m).Add(model.Amount{Bytes: Part(f.Bytes, x, y, to-from), Packets: Part(f.Packets, x, y, to-from)})
	}
}

func at[K comparable, V any](m map[K]*V, key K) *V {
	v := m[key]
	if v == nil {
		v = new(V)
		m[key] = v
	}
	return v
}

// Truth gives the totals so far, with as many of the busiest hosts as asked for. The caller adds Sent and Expect.
func (b *Book) Truth(hosts int) *model.Truth {
	t := b.t
	t.Sites, t.Interfaces, t.Applications = values(b.sites), values(b.interfaces), values(b.apps)
	t.Organizations, t.Groups, t.Providers = values(b.organizations), values(b.groups), values(b.providers)
	t.SitePairs = make(map[string]model.Amount, len(b.pairs))
	for k, v := range b.pairs {
		t.SitePairs[k[0]+">"+k[1]] = *v
	}
	busiest := slices.SortedFunc(maps.Keys(b.hosts), func(x, y netip.Addr) int {
		return cmp.Or(cmp.Compare(volume(b.hosts[y]), volume(b.hosts[x])), x.Compare(y))
	})
	t.Hosts = map[string]model.InOut{}
	for _, h := range busiest[:min(hosts, len(busiest))] {
		t.Hosts[h.String()] = *b.hosts[h]
	}
	for _, m := range slices.Sorted(maps.Keys(b.minutes)) {
		t.Minutes = append(t.Minutes, model.MinuteAmount{Time: time.Unix(m*60, 0).UTC(), Amount: *b.minutes[m]})
	}
	return &t
}

func volume(x *model.InOut) uint64 { return x.In.Bytes + x.Out.Bytes }

func values[V any](m map[string]*V) map[string]V {
	out := make(map[string]V, len(m))
	for k, v := range m {
		out[k] = *v
	}
	return out
}
