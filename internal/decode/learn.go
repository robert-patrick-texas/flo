package decode

import (
	"bytes"
	"math"

	nf "github.com/netsampler/goflow2/v2/decoders/netflow"

	"github.com/robert-patrick-texas/flo/internal/safetext"
)

// maxApps is the most names of applications for one router. maxName is the longest name that flo keeps.
const (
	maxApps    = 16384
	maxDomains = 256 // with a start time of their own
	maxName    = 200
)

// Names is what option data said and flow records need. It is saved with the templates.
type Names struct {
	Apps  map[uint64]string `json:"apps"` // by the number in the record
	Boot  map[uint32]int64  `json:"boot"` // by domain: when the router started, in ms
	Dirty bool              `json:"-"`    // something is new since the last save
}

// The kinds of option data that flo uses, as RouterState.Options names them.
const (
	OptionInterfaces   = "interfaces"
	OptionApplications = "applications"
	OptionSampling     = "sampling"
)

// Learned is what the option data of one packet said.
type Learned struct {
	Kinds      []string // without doubles
	Interfaces []Interface
	Samplers   []Sampler
}

// Interface is one row of the interface table of a router.
type Interface struct {
	Index             uint32
	Name, Description string
}

// Sampler takes one packet in Rate.
type Sampler struct {
	Interface uint32 // 0: the router did not say one
	ID        uint64
	Rate      uint32
}

func (l *Learned) kind(k string) {
	for _, have := range l.Kinds {
		if have == k {
			return
		}
	}
	l.Kinds = append(l.Kinds, k)
}

// value gives the bytes of a field. GoFlow2 leaves the value out when the data is cut.
func value(f *nf.DataField) []byte {
	b, _ := f.Value.([]byte)
	return b
}

// text reads a name. Routers fill it up with zeros.
func text(b []byte) string {
	b, _, _ = bytes.Cut(b, []byte{0})
	b = bytes.TrimSpace(b[:min(len(b), maxName)])
	return safetext.Terminal(string(bytes.ToValidUTF8(b, []byte("?"))))
}

// option is one record of option data, with the fields that flo uses.
type option struct {
	iface, app, sampler uint64
	name, desc, appName string
	sampling            sampling
	hasIface, hasApp    bool
}

func (d *Decoder) learn(p *Packet, rec *nf.OptionsDataRecord) {
	var o option
	for i := range rec.ScopesValues {
		f := &rec.ScopesValues[i]
		if f.Pen == 0 && p.Version == V9 {
			if f.Type == 2 { // NetFlow v9 numbers its scopes in its own way: 2 is an interface
				o.iface, o.hasIface = num(value(f)), true
			}
			continue
		}
		d.optionField(p, &o, f)
	}
	for i := range rec.OptionsValues {
		d.optionField(p, &o, &rec.OptionsValues[i])
	}
	if o.hasIface && o.iface > 0 && (o.name != "" || o.desc != "") {
		p.Learned.kind(OptionInterfaces)
		p.Learned.Interfaces = append(p.Learned.Interfaces, Interface{Index: uint32(o.iface), Name: o.name, Description: o.desc})
	}
	if o.hasApp && o.appName != "" {
		p.Learned.kind(OptionApplications)
		d.Names.app(o.app, o.appName)
	}
	if rate := o.sampling.rate(); rate > 0 {
		p.Learned.kind(OptionSampling)
		p.Learned.Samplers = append(p.Learned.Samplers, Sampler{Interface: uint32(o.iface), ID: o.sampler, Rate: rate})
	}
}

// sampling is what the fields of a flow record or of option data say of the packets that a router left out.
type sampling struct {
	every                        uint64
	taken, skipped               uint64
	span, gap, size, all, chance float64 // time taken and time left out, packets taken of all, and the chance of one
}

func (s *sampling) field(id uint16, b []byte) {
	n := num(b)
	switch id {
	case 34, 50:
		s.every = max(s.every, n)
	case 305:
		s.taken = n
	case 306:
		s.skipped = n
	case 307:
		s.span = float64(n)
	case 308:
		s.gap = float64(n)
	case 309:
		s.size = float64(n)
	case 310:
		s.all = float64(n)
	case 311:
		if s.chance = math.Float64frombits(n); len(b) == 4 {
			s.chance = float64(math.Float32frombits(uint32(n)))
		}
	}
}

// rate is N for "one packet in N", and 0 when no field says it. A part counts as a whole one: a router that skips
// packets never looks complete. A router that does not say how many it skips means N by the packets that it takes.
func (s *sampling) rate() uint32 {
	const most = 1 << 31
	n := s.taken
	if n > 0 && s.skipped > 0 {
		n = 2 + min((s.skipped-1)/n, most)
	}
	n = max(n, s.every)
	for _, part := range []float64{s.span / (s.span + s.gap), s.size / s.all, s.chance} {
		if part > 0 && part <= 1 { // not when a field is missing: that is no number, or without end
			n = max(n, uint64(math.Ceil(min(1/part, most))))
		}
	}
	return uint32(min(n, most))
}

func (d *Decoder) optionField(p *Packet, o *option, f *nf.DataField) {
	if f.Pen != 0 {
		return
	}
	b := value(f)
	switch f.Type {
	case ifIndex, outIndex:
		o.iface, o.hasIface = num(b), true
	case 82:
		o.name = text(b)
	case 83:
		o.desc = text(b)
	case appID:
		o.app, o.hasApp = num(b), true
	case 96:
		o.appName = text(b)
	case 48, 302:
		o.sampler = num(b)
	case 34, 50, 305, 306, 307, 308, 309, 310, 311:
		o.sampling.field(f.Type, b)
	case bootTime:
		d.Names.boot(p.Domain, int64(num(b)))
		p.Booted = true
	}
}

func (n *Names) app(id uint64, name string) { n.Dirty = keep(&n.Apps, id, name, maxApps) || n.Dirty }

// keep notes a value under its key, unless the map is full. It says whether something changed.
func keep[K, V comparable](m *map[K]V, key K, value V, most int) bool {
	if *m == nil {
		*m = map[K]V{}
	}
	if old, had := (*m)[key]; old == value || (!had && len(*m) >= most) {
		return false
	}
	(*m)[key] = value
	return true
}

// Forget drops the start time of a domain: the router started again.
func (n *Names) Forget(domain uint32) {
	if _, had := n.Boot[domain]; had {
		delete(n.Boot, domain)
		n.Dirty = true
	}
}

func (n *Names) boot(domain uint32, ms int64) {
	n.Dirty = keep(&n.Boot, domain, ms, maxDomains) || n.Dirty
}
