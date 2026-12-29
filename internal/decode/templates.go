package decode

import (
	"cmp"
	"maps"
	"slices"

	nf "github.com/netsampler/goflow2/v2/decoders/netflow"
)

// Limits on what one router may have flo remember. Without them one packet of 9,000 bytes took 243 MB.
const (
	MaxFields    = 128  // of one template
	MaxTemplates = 1024 // of one router
	minRecord    = 8    // bytes of a flow record: an address and a counter need more
	variable     = 0xffff
)

// Key names a template. Two domains of one router can use the same ID for different things.
type Key struct {
	Version uint16 `json:"version"`
	Domain  uint32 `json:"domain"`
	ID      uint16 `json:"id"`
}

// Template says how the records of one set are laid out.
type Template struct {
	Key
	Options bool       `json:"options,omitempty"` // it describes option data, not flows
	Scopes  []nf.Field `json:"scopes,omitempty"`
	Fields  []nf.Field `json:"fields"`
	Since   int64      `json:"since"` // when it came first in this form, in ms
	Last    int64      `json:"last"`
	Every   int64      `json:"every"` // ms between the last two times it came. 0: it came once

	least    int    // bytes of its shortest record
	flow     bool   // it has both addresses, and is no table of events
	bytes    bool   // it counts bytes. With no flow, it is no other table, but one that flo cannot use
	leaving  bool   // it counts only what leaves the router
	directed bool   // its records say whether they are of arriving or of leaving traffic
	lack     Lack   // what none of its records has, and nothing counts without
	runsOver uint64 // so many large packets make its byte counter run over. 0: none do
	refused  bool
	doubted  bool // data came that does not fit it: the router may have changed it unseen
}

// prepare works out what every record needs. It says whether the template is one that flo accepts.
func (t *Template) prepare() bool {
	n := len(t.Scopes) + len(t.Fields)
	if n == 0 || n > MaxFields {
		return false
	}
	t.least = 0
	for _, f := range slices.Concat(t.Scopes, t.Fields) {
		switch f.Length {
		case 0:
			return false
		case variable:
			t.least++ // its length byte
		default:
			t.least += int(f.Length)
		}
	}
	t.bytes = !t.Options && t.has(inBytes, outBytes)
	events := !t.bytes && !t.has(packets...) && t.has(230, 323) // of NAT, beside the flows
	t.flow = !t.Options && !events && t.address(srcV4, srcV6) && t.address(dstV4, dstV6)
	t.leaving = t.has(outBytes) && !t.has(inBytes)
	t.directed = t.leaving || t.has(direction)
	switch t.lack = None; {
	case !t.has(ifIndex) || !t.bytes:
		t.lack = LackInput
	case !t.has(packets...):
		t.lack = LackPackets
	case !(t.has(starts...) && t.has(ends...) || t.has(161) && t.has(slices.Concat(starts, ends)...)): // 161 is how long it lasted
		t.lack = LackTime
	}
	t.runsOver = 0
	for _, f := range t.Fields {
		if f.Pen == 0 && f.Length <= 4 && (f.Type == inBytes || t.leaving && f.Type == outBytes) {
			t.runsOver = 1 << (8 * f.Length) / largePacket
		}
	}
	return t.Options || t.least >= minRecord
}

// address says whether there is an address in one of two fields. A field with another length holds none: every flow has two.
func (t *Template) address(v4, v6 uint16) bool {
	return slices.ContainsFunc(t.Fields, func(f nf.Field) bool {
		return f.Pen == 0 && (f.Type == v4 && f.Length == 4 || f.Type == v6 && f.Length == 16)
	})
}

func (t *Template) has(numbers ...uint16) bool {
	return slices.ContainsFunc(t.Fields, func(f nf.Field) bool { return f.Pen == 0 && slices.Contains(numbers, f.Type) })
}

// Flow says that the template describes flows between two addresses.
func (t *Template) Flow() bool { return t.flow }

// Store holds the templates of one router. It is not safe for use by several goroutines.
type Store struct {
	Limit   int    // 0: MaxTemplates
	Refused uint64 // over a limit, or with a field of no length
	Dirty   bool   // something is new since the last save

	m    map[Key]*Template
	past map[Key]*past
}

// past is what a template was before the router changed it. A packet from before the change can still be on its way.
type past struct {
	*Template
	end  uint32 // the number of the first packet that it does not hold for
	last int64  // export time of the newest packet that it can hold for, in ms
}

// holds says whether a packet comes from before the change.
func (x *past) holds(h *Header) bool {
	const farBack = 10_000 // numbers
	return x != nil && h.Exported <= x.last && x.end-h.Sequence-1 < farBack
}

// retire takes a template out of use from a number on.
func (s *Store) retire(k Key, end uint32, last int64) {
	t := s.m[k]
	if t == nil {
		return
	}
	if s.past == nil || len(s.past) >= s.limit() {
		s.past = map[Key]*past{}
	}
	s.past[k] = &past{t, end, last}
	delete(s.m, k)
	s.Dirty = true
}

// Restart takes the templates of a domain out of use: the router started again, and can mean something else by them. end is the
// number that the first packet after the restart would have had without it, and h is the header of that packet.
func (s *Store) Restart(h *Header, end uint32) {
	for k := range s.m {
		if k.Domain == h.Domain {
			s.retire(k, end, h.Exported-1)
		}
	}
}

func (s *Store) limit() int { return cmp.Or(s.Limit, MaxTemplates) }

// Change is a template that came with other fields than before.
type Change struct{ Old, New *Template }

// add keeps a template that came with a packet. isNew says that data which waited may be readable now.
func (s *Store) add(t *Template, h *Header, at int64) (change *Change, isNew bool) {
	if s.m == nil {
		s.m = map[Key]*Template{}
	}
	old := s.m[t.Key]
	same := old != nil && old.Options == t.Options && slices.Equal(old.Scopes, t.Scopes) && slices.Equal(old.Fields, t.Fields)
	if x := s.past[t.Key]; x.holds(h) {
		if same {
			x.end = h.Sequence // the change was earlier than it looked
		}
		return nil, false
	}
	if !t.prepare() || (old == nil && len(s.m) >= s.limit()) {
		s.Refused++
		t.refused = true
		s.retire(t.Key, h.Sequence, h.Exported) // the router uses the new form now, so the old one would read its data wrong
		return nil, false
	}
	if same {
		if at > old.Last {
			old.Every, old.Last = at-old.Last, at
		}
		isNew, old.doubted = old.doubted, false
		return nil, isNew
	}
	s.retire(t.Key, h.Sequence, h.Exported)
	t.Since, t.Last = at, at
	s.m[t.Key] = t
	s.Dirty = true
	if old != nil {
		return &Change{Old: old, New: t}, true
	}
	return nil, true
}

// remove takes back one template, or all of a kind when the ID is that of the template sets themselves.
func (s *Store) remove(k Key, options bool, h *Header) {
	if k.ID >= firstData {
		s.retire(k, h.Sequence, h.Exported)
		return
	}
	for key, t := range s.m {
		if key.Version == k.Version && key.Domain == k.Domain && t.Options == options {
			s.retire(key, h.Sequence, h.Exported)
		}
	}
}

// Forget drops the templates of a domain that is gone.
func (s *Store) Forget(domain uint32) {
	maps.DeleteFunc(s.past, func(k Key, _ *past) bool { return k.Domain == domain })
	for k := range s.m {
		if k.Domain == domain {
			delete(s.m, k)
			s.Dirty = true
		}
	}
}

func (s *Store) get(k Key) *Template { return s.m[k] }

// List gives the templates, sorted. Nobody may change them.
func (s *Store) List() []*Template {
	out := make([]*Template, 0, len(s.m))
	for _, t := range s.m {
		out = append(out, t)
	}
	slices.SortFunc(out, func(a, b *Template) int {
		if a.Domain != b.Domain {
			return int(int64(a.Domain) - int64(b.Domain))
		}
		return (int(a.Version)-int(b.Version))*1<<16 + int(a.ID) - int(b.ID)
	})
	return out
}

// Load puts saved templates back. It takes only those that would be accepted from the router.
func (s *Store) Load(list []*Template) {
	for _, t := range list {
		if t == nil {
			continue
		}
		since, last, every := t.Since, t.Last, t.Every
		s.add(t, new(Header), last)
		t.Since, t.Last, t.Every = since, last, every
	}
	s.Dirty = false
}
