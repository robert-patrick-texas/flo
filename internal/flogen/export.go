package flogen

import (
	"math/rand/v2"
	"slices"

	"github.com/robert-patrick-texas/flo/internal/decode/wire"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// Packet is one export packet on its way to flo.
type Packet struct {
	Router  *Router
	Seconds int64 // when it leaves, Unix time by a right clock
	Data    []byte
	Records int  // flow records in it
	Copy    bool // it comes one more time
}

// exporter is the part of a router that sends its flows.
type exporter struct {
	r        *Router
	from     int64 // start of the scenario, in s
	faults   []Fault
	streams  []*stream
	sampling uint32
	behind   int64 // ms that its clock is behind
	boot     int64 // ms, by a right clock
	renumber uint32
	form
	starts  map[passage]int64 // of the flows that go on, by the clock of the router. nil: each record has a start of its own
	second  int64
	same    map[record]bool    // of this second
	begun   [2]map[record]bool // the starts of long flows, of this time and the one before
	turned  int64
	twice   bool // a second monitor sends each packet again, with a number of its own
	rng     *rand.Rand
	give    func(Packet) error
	minutes map[int64]*[2]uint64 // records sent and dropped, for the coverage. nil: the router has no fault "drop"
}

// passage is a flow at one interface of the router.
type passage struct {
	leg *Leg
	hop *Hop
}

// stream is one observation domain with a sequence of its own.
type stream struct {
	domain, sequence uint32
	body             [2][]byte // records that wait for a packet: IPv4 and IPv6
	count            [2]int
	amount, counted  [2]model.Amount // of these records
	flowPackets      int
	sent             model.SentBy
	held             *Packet // late, with the number of packets that must go first
	heldFor          int
}

const payload = 1400

func newExporter(r *Router, s *Scenario, give func(Packet) error) *exporter {
	x := &exporter{r: r, from: s.From.Unix(), form: form{format: r.format}, sampling: 1, give: give, rng: rand.New(rand.NewPCG(s.Seed, uint64(r.ID)))}
	x.boot = (x.from - 3600 - 97*int64(r.ID%100)) * 1000
	domains := 1
	for _, set := range s.Routers {
		if set.Name == r.Name && set.Domains > 0 {
			domains = set.Domains
		}
	}
	for d := range domains {
		x.streams = append(x.streams, &stream{domain: uint32(256 + d), sent: model.SentBy{Router: r.Name, Domain: uint32(256 + d)}})
	}
	for _, f := range s.Faults {
		if f.Router != r.Name {
			continue
		}
		x.faults = append(x.faults, f)
		switch f.Kind {
		case "sampled":
			x.sampling = uint32(f.Value)
		case "unrated":
			x.sampling, x.sampler = uint32(f.Value), true
		case "same-start":
			x.starts, x.ends = map[passage]int64{}, r.format == 10
		case "sent-twice":
			x.twice = true
		case "clock":
			x.behind = f.Value
		case "vendor-fields":
			x.vendor = true
		case "drop":
			x.minutes = map[int64]*[2]uint64{}
		}
	}
	return x
}

func (x *exporter) fault(kind string, sec int64) *Fault {
	for i := range x.faults {
		if x.faults[i].Kind == kind && x.faults[i].at(sec-x.from) {
			return &x.faults[i]
		}
	}
	return nil
}

// stream is the domain of an interface: each line card has its own.
func (x *exporter) stream(h *Hop) *stream { return x.streams[int(h.In.index)%len(x.streams)] }

// lack notes that the total will miss an amount.
func (s *stream) lack(a model.Amount) { s.sent.Missing.Add(a) }

// add sends what the router saw of one leg in one piece of time. more says that the flow goes on.
func (x *exporter) add(sec int64, l *Leg, h *Hop, a model.Amount, start, end int64, more bool) error {
	s := x.stream(h)
	counted := h.Mark == model.Counted
	if x.sampling > 1 {
		all := a
		a = model.Amount{Packets: (a.Packets + x.rng.Uint64N(uint64(x.sampling))) / uint64(x.sampling)}
		if a.Packets > 0 {
			a.Bytes, a.Flows = all.Bytes/all.Packets*a.Packets, 1
		}
		if counted {
			s.lack(model.Amount{Bytes: all.Bytes - a.Bytes, Packets: all.Packets - a.Packets, Flows: all.Flows - a.Flows})
		}
		if a.Packets == 0 {
			return nil
		}
	}
	srcPort, dstPort := l.ports(h)
	r := record{src: h.Src.Address, dst: h.Dst.Address, next: h.Next, srcPort: srcPort, dstPort: dstPort, protocol: l.Protocol, tos: l.DSCP << 2,
		flags: uint8(l.Flags), in: h.In.index + x.renumber, bytes: a.Bytes, packets: a.Packets, start: start - x.behind, end: end - x.behind, srcAS: h.Src.AS, dstAS: h.Dst.AS}
	if h.Outer {
		r.protocol, r.flags = h.header.protocol, 0
	}
	if r.reason = 1; more { // it waited for the inactive timeout, or the active one is over
		r.reason = 2
	}
	if h.Out != nil {
		r.out = h.Out.index + x.renumber
	}
	if x.starts != nil {
		if first, goesOn := x.starts[passage{l, h}]; goesOn {
			r.start = first
		} else {
			x.starts[passage{l, h}] = r.start
		}
	}
	x.apart(sec, &r)
	for _, f := range x.faults {
		if counted && takes(f.Kind) && f.at(sec-x.from) {
			s.lack(a)
			counted = false
		}
	}
	return x.both(sec, s, h, r, a, counted)
}

// both sends the records of the two ends of the router that have a monitor. Of these two, the input interface says which one the network of the
// scenario counts.
func (x *exporter) both(sec int64, s *stream, h *Hop, r record, a model.Amount, counted bool) error {
	arrives, leaves := h.In.meters.arriving || x.fault("line-too", sec) != nil, h.Out != nil && h.Out.meters.leaving
	if leaves && x.fault("no-output", sec) != nil {
		if leaves = false; counted && h.In.Leaving() {
			s.lack(a)
		}
	}
	if arrives && x.fault("egress-only", sec) == nil {
		came := r
		if h.Before != nil {
			came.dst = h.Before.Address
		}
		if err := x.put(sec, s, &came, a, counted && !h.In.Leaving()); err != nil {
			return err
		}
	}
	if leaves || h.Out != nil && (x.fault("egress", sec) != nil || x.fault("egress-only", sec) != nil) {
		r.leaving = 1
		return x.put(sec, s, &r, a, counted && h.In.Leaving())
	}
	return nil
}

// apart moves the start of a record by a ms while it looks like another one. Two flows that look the same to a router are one in its cache, with the
// amount of both, such as all those in one tunnel. Here they are two. And a long one with the start of another would be the same flow, which goes on.
func (x *exporter) apart(sec int64, r *record) {
	if x.second != sec {
		x.second, x.same = sec, map[record]bool{}
	}
	if sec-x.turned >= longKept || x.begun[0] == nil {
		x.turned, x.begun = sec, [2]map[record]bool{{}, x.begun[0]}
	}
	long := x.starts == nil && r.end-r.start >= longFlow
	flow := func() record {
		return record{src: r.src, dst: r.dst, srcPort: r.srcPort, dstPort: r.dstPort, protocol: r.protocol, tos: r.tos, in: r.in, out: r.out, start: r.start}
	}
	for x.same[*r] || long && (x.begun[0][flow()] || x.begun[1][flow()]) {
		if r.start--; long {
			r.start += 2 // later, or it would last longer than the active timeout
		}
	}
	x.same[*r] = true
	if long {
		x.begun[0][flow()] = true
	}
}

// As in internal/exporter: from which length on flod looks for the record before, in ms, and for how many seconds at most.
const (
	longFlow = 30_000
	longKept = 2400
)

func (x *exporter) put(sec int64, s *stream, r *record, a model.Amount, counted bool) error {
	f := b2i(r.src.Is6())
	before := len(s.body[f])
	s.body[f] = r.put(s.body[f], x.form, x.boot-x.behind)
	s.count[f]++
	s.amount[f].Add(a)
	if counted {
		s.counted[f].Add(a)
	}
	if size := len(s.body[f]) - before; headerSize(x.format)+4+len(s.body[f])+size+3 > payload {
		return x.flush(sec, s, f)
	}
	return nil
}

// flush sends the records that wait in one family.
func (x *exporter) flush(sec int64, s *stream, f int) error {
	if s.count[f] == 0 {
		return nil
	}
	n, amount, counted := s.count[f], s.amount[f], s.counted[f]
	data := append(make([]byte, headerSize(x.format), payload), wire.Set(uint16(setFlow4+f), s.body[f])...)
	s.body[f], s.count[f], s.amount[f], s.counted[f] = s.body[f][:0], 0, model.Amount{}, model.Amount{}
	p := x.packet(sec, s, data, n, n)
	s.flowPackets++
	p.Records = n
	drop := x.fault("drop", sec)
	silent := x.fault("silent", sec) != nil
	lost := silent || (drop != nil && s.flowPackets%drop.Every == 0)
	if x.minutes != nil && !silent {
		m := x.minutes[sec/60]
		if m == nil {
			m = new([2]uint64)
			x.minutes[sec/60] = m
		}
		m[b2i(lost)] += uint64(n)
	}
	if lost {
		s.sent.Dropped++
		s.lack(counted)
		return nil
	}
	s.sent.Amount.Add(amount)
	if late := x.fault("late", sec); late != nil && s.flowPackets%late.Every == 0 && s.held == nil {
		s.held, s.heldFor = &p, 2
		return nil
	}
	if c := x.fault("copy", sec); c != nil && s.flowPackets%c.Every == 0 {
		s.sent.Copied++
		again := p
		again.Copy = true
		if err := x.give(again); err != nil {
			return err
		}
	}
	if x.twice {
		again := x.packet(sec, s, slices.Clone(data), n, n)
		if err := x.send(sec, s, p); err != nil {
			return err
		}
		p = again
	}
	return x.send(sec, s, p)
}

// longestDelay is how many seconds a late packet waits for a second one to overtake it. The first always does.
const longestDelay = 5

func (x *exporter) send(sec int64, s *stream, p Packet) error {
	s.sent.Packets++
	if err := x.give(p); err != nil || s.held == nil {
		return err
	}
	if s.heldFor--; s.heldFor == 0 || sec-s.held.Seconds >= longestDelay {
		return x.release(sec, s)
	}
	return nil
}

// release sends the late packet. Its header has the time when the router made it.
func (x *exporter) release(sec int64, s *stream) error {
	if s.held == nil {
		return nil
	}
	p := *s.held
	s.held, p.Seconds = nil, sec
	s.sent.Packets++
	return x.give(p)
}

// packet fills the header and moves the sequence on: NetFlow v9 counts packets, and IPFIX the data records in them.
func (x *exporter) packet(sec int64, s *stream, data []byte, count, dataRecords int) Packet {
	header(data, x.format, sec*1000-x.behind, x.boot-x.behind, s.sequence, s.domain, count)
	if x.format == 9 {
		s.sequence++
	} else {
		s.sequence += uint32(dataRecords)
	}
	return Packet{Router: x.r, Seconds: sec, Data: data}
}

// templates sends what flo needs to read the flows, and the two tables.
func (x *exporter) templates(sec int64, tables bool) error {
	for _, s := range x.streams {
		data := append(make([]byte, headerSize(x.format), payload), x.templateSet()...)
		p := x.packet(sec, s, data, 2, 0)
		if tables {
			head := append(make([]byte, headerSize(x.format), payload), optionTemplates(x.format)...)
			said := x.sampling
			if x.sampler {
				said = 0
			}
			rows, n := optionData(x.r, x.format, s.domain, x.renumber, said)
			q := x.packet(sec, s, append(head, rows...), n+2, n)
			if x.fault("silent", sec) != nil {
				s.sent.Dropped += 2
				continue
			}
			if err := x.send(sec, s, p); err != nil {
				return err
			}
			p = q
		}
		if err := x.send(sec, s, p); err != nil {
			return err
		}
	}
	return nil
}

// restart loses the sequence and the uptime. The next templates come at once.
func (x *exporter) restart(sec int64, renumber bool) {
	x.boot = sec * 1000
	if renumber {
		x.renumber = renumbered
	}
	for _, s := range x.streams {
		s.sequence = 0
	}
	if x.starts != nil { // a flow that goes on is a new one
		x.starts = map[passage]int64{}
	}
}

// covers is the part of what the router counts in one second that reaches the total.
func (x *exporter) covers(sec int64) float64 {
	share := 1.0
	for i := range x.faults {
		f := &x.faults[i]
		switch {
		case !f.at(sec - x.from):
		case f.Kind == "silent", f.Kind == "unrated", f.Kind == "no-output", takes(f.Kind):
			return 0
		case f.Kind == "sampled":
			share /= float64(f.Value)
		case f.Kind == "drop":
			if c := x.minutes[sec/60]; c != nil {
				share *= float64(c[0]) / float64(c[0]+c[1])
			}
		}
	}
	return share
}
