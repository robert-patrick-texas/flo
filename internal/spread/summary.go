package spread

import (
	"net/netip"
	"sync"

	"github.com/robert-patrick-texas/flo/internal/model"
)

// Row is one row of a summary: what it is about, and the sum.
type Row[K any] struct {
	Key K
	model.Amount
}

// Each key has the columns of its table in contract/clickhouse/0002_summaries.sql, with the start of the step in
// seconds. The tables by hour have the same keys.
type (
	Interface struct {
		Time              uint32
		Router, Interface uint32
		Direction         model.Direction
		Category          uint16
		DSCP              uint8
	}
	SitePair struct {
		Time             uint32
		SrcSite, DstSite uint32
		Category         uint16
		Initiator        model.Initiator
	}
	RangePair struct {
		Time               uint32
		SrcRange, DstRange uint32
		SrcSite, DstSite   uint32
		SrcScope, DstScope model.Scope
		SrcClass, DstClass model.Class
		Category           uint16
		Initiator          model.Initiator
	}
	Outside struct {
		Time      uint32
		Mark      model.Mark
		Site      uint32
		Direction model.Direction
		Provider  uint32
		AS        uint32
		Category  uint16
	}
	Host struct {
		Time          uint32
		Site, FarSite uint32
		Host          netip.Addr
		Direction     model.Direction
	}
)

// Summaries holds the rows of a batch for every summary. No key stands twice in one of them.
type Summaries struct {
	Interface1m, Interface1h []Row[Interface]
	SitePair1m, SitePair1h   []Row[SitePair]
	RangePair5m, RangePair1h []Row[RangePair]
	Outside5m, Outside1h     []Row[Outside]
	Host5m                   []Row[Host]
}

// Summarize adds up a batch. provider says whether a range number is that of a provider's list. The five summaries are
// made at the same time, each on a core of its own.
func Summarize(flows []model.Flow, provider func(uint32) bool) *Summaries {
	s := new(Summaries)
	var all sync.WaitGroup
	all.Go(func() {
		s.Interface1m = collect(flows, Minute, interfaces)
		s.Interface1h = hours(s.Interface1m, func(k *Interface) *uint32 { return &k.Time })
	})
	all.Go(func() {
		s.SitePair1m = collect(flows, Minute, sitePair)
		s.SitePair1h = hours(s.SitePair1m, func(k *SitePair) *uint32 { return &k.Time })
	})
	all.Go(func() {
		s.RangePair5m = collect(flows, Five, rangePair)
		s.RangePair1h = hours(s.RangePair5m, func(k *RangePair) *uint32 { return &k.Time })
	})
	all.Go(func() {
		s.Outside5m = collect(flows, Five, func(f *model.Flow, at uint32, add func(Outside)) { outside(f, at, provider, add) })
		s.Outside1h = hours(s.Outside5m, func(k *Outside) *uint32 { return &k.Time })
	})
	all.Go(func() { s.Host5m = collect(flows, Five, hosts) })
	all.Wait()
	return s
}

type table[K comparable] struct {
	index map[K]int
	rows  []Row[K]
}

func (t *table[K]) add(k K, a model.Amount) {
	i, ok := t.index[k]
	if !ok {
		i = len(t.rows)
		t.index[k] = i
		t.rows = append(t.rows, Row[K]{Key: k})
	}
	t.rows[i].Add(a)
}

// collect spreads each flow over steps. keys gives the keys that it adds to in one step.
func collect[K comparable](flows []model.Flow, step int64, keys func(f *model.Flow, at uint32, add func(K))) []Row[K] {
	t := table[K]{index: map[K]int{}}
	for i := range flows {
		f := &flows[i]
		from, to := f.Span()
		Over(from, to, model.Amount{Bytes: f.Bytes, Packets: f.Packets, Flows: 1}, step, func(at int64, part model.Amount) {
			keys(f, uint32(at/1000), func(k K) { t.add(k, part) })
		})
	}
	return t.rows
}

// hours adds up the rows of a finer table. The parts of a record are differences of running totals, so this is what
// spreading over hours gives.
func hours[K comparable](fine []Row[K], at func(*K) *uint32) []Row[K] {
	t := table[K]{index: map[K]int{}}
	for _, r := range fine {
		*at(&r.Key) -= *at(&r.Key) % (Hour / 1000)
		t.add(r.Key, r.Amount)
	}
	return t.rows
}

func interfaces(f *model.Flow, at uint32, add func(Interface)) {
	if f.Mark == model.Extra {
		return
	}
	k := Interface{Time: at, Router: f.Router, Interface: f.InIf, Direction: model.In, Category: f.Category, DSCP: f.DSCP}
	add(k)
	k.Interface, k.Direction = f.OutIf, model.Out
	add(k)
}

func sitePair(f *model.Flow, at uint32, add func(SitePair)) {
	if f.Mark == model.Counted {
		add(SitePair{Time: at, SrcSite: f.SrcFacts.Site, DstSite: f.DstFacts.Site, Category: f.Category, Initiator: f.Initiator})
	}
}

func rangePair(f *model.Flow, at uint32, add func(RangePair)) {
	if f.Mark != model.Counted {
		return
	}
	src, dst := &f.SrcFacts, &f.DstFacts
	add(RangePair{Time: at, SrcRange: src.Range, DstRange: dst.Range, SrcSite: src.Site, DstSite: dst.Site, SrcScope: src.Scope, DstScope: dst.Scope,
		SrcClass: src.Class, DstClass: dst.Class, Category: f.Category, Initiator: f.Initiator})
}

// outside gives a record one row at most, seen from its enterprise end. See 0002_summaries.sql.
func outside(f *model.Flow, at uint32, provider func(uint32) bool, add func(Outside)) {
	near, far, direction := &f.SrcFacts, &f.DstFacts, model.Out
	if !far.Scope.Outside() && near.Scope.Outside() {
		near, far, direction = far, near, model.In
	}
	if f.Mark != model.Outside && (f.Mark != model.Counted || !far.Scope.Outside()) {
		return
	}
	list := far.Range
	if !provider(list) {
		list = model.RangeInternet
	}
	add(Outside{Time: at, Mark: f.Mark, Site: near.Site, Direction: direction, Provider: list, AS: far.AS, Category: f.Category})
}

// hosts gives a flow between two enterprise hosts two rows. The site of the other end tells the query layer which one
// is the near end.
func hosts(f *model.Flow, at uint32, add func(Host)) {
	if f.Mark != model.Counted {
		return
	}
	src, dst := &f.SrcFacts, &f.DstFacts
	if src.Scope.Enterprise() {
		add(Host{Time: at, Site: src.Site, FarSite: dst.Site, Host: f.Src, Direction: model.Out})
	}
	if dst.Scope.Enterprise() {
		add(Host{Time: at, Site: dst.Site, FarSite: src.Site, Host: f.Dst, Direction: model.In})
	}
}
