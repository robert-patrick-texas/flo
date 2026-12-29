// Package decode turns an export packet of NetFlow v9 or IPFIX into flow records.
//
// GoFlow2 reads the templates and the option data. flo reads the headers, the sets and the flow records itself: that is
// five times as fast, and it sees a record that is cut short. Every packet is hostile until it is read: nothing here
// panics, and what one packet can make flo remember has a limit.
package decode

import (
	"bytes"
	"encoding/binary"
	"errors"

	nf "github.com/netsampler/goflow2/v2/decoders/netflow"

	"github.com/robert-patrick-texas/flo/internal/model"
)

// The two formats, as their headers number them.
const (
	V9    uint16 = 9
	IPFIX uint16 = 10
)

const firstData = 256 // a set with a lower number holds templates

var be = binary.BigEndian

// Header is what the header of an export packet says.
type Header struct {
	Version  uint16
	Domain   uint32
	Sequence uint32
	Uptime   uint32 // ms since the router started. NetFlow v9 only
	Exported int64  // ms
}

// ErrFormat says that a packet is neither NetFlow v9 nor IPFIX, or ends inside its header.
var ErrFormat = errors.New("not a packet of NetFlow v9 or IPFIX")

// ReadHeader reads the header alone, and gives the sets that follow it.
func ReadHeader(b []byte) (h Header, sets []byte, err error) {
	if len(b) < 16 {
		return h, nil, ErrFormat
	}
	switch h.Version = be.Uint16(b); h.Version {
	case V9:
		if len(b) < 20 {
			return h, nil, ErrFormat
		}
		h.Uptime, h.Exported = be.Uint32(b[4:]), int64(be.Uint32(b[8:]))*1000
		h.Sequence, h.Domain = be.Uint32(b[12:]), be.Uint32(b[16:])
		return h, b[20:], nil
	case IPFIX:
		n := int(be.Uint16(b[2:]))
		if n < 16 {
			return h, nil, ErrFormat
		}
		h.Exported, h.Sequence, h.Domain = int64(be.Uint32(b[4:]))*1000, be.Uint32(b[8:]), be.Uint32(b[12:])
		return h, b[16:min(n, len(b))], nil
	}
	return h, nil, ErrFormat
}

// Reads says whether flo reads a version of the format.
func Reads(version uint16) bool { return version == V9 || version == IPFIX }

// FormatName is the word for a format in lists and in stored rows.
func FormatName(version uint16) string {
	switch version {
	case V9:
		return "netflow-v9"
	case IPFIX:
		return "ipfix"
	case 5:
		return "netflow-v5"
	}
	return "other"
}

// Refusal is a template that flo does not take.
type Refusal struct {
	ID     uint16
	Fields int
}

// Set is a data set as it came.
type Set struct {
	ID   uint16
	Body []byte // part of the packet: copy it to keep it
	Cut  bool   // the packet ended before the set did
}

// Packet is what one export packet held. Decode uses its lists again.
type Packet struct {
	Header
	Flows     []model.Record
	Notes     []Note // one for each of Flows
	Records   int    // data records of every kind that could be read: what the sequence of IPFIX counts
	Missing   []Set
	Broken    int // bytes that could not be read
	News      bool
	Changes   []Change
	Learned   Learned
	Rate      uint32   // the highest sampling rate that a flow record named. 0: none did
	Unrated   []uint64 // the numbers of samplers that flow records named without a rate
	Refused   []Refusal
	NoAddress int  // records with bytes that are not in Flows, for they do not have both full addresses: LackAddress
	NoneLeft  int  // the same of traffic that left the router. That is a lack only where the settings ask for such records
	Booted    bool // option data said when the router started
	ByBoot    bool // IPFIX: times of flow records rest on what option data said of that
}

// Note is what a flow record says beside what flo stores of it.
type Note struct {
	Start uint64 // the start of the flow as it stands in the record. It tells two flows apart, or says that they are one, without any arithmetic
	Dated bool   // the start is a time by the clock of the router. Else it is one after the router started
	Ended uint8  // why the router sent the record: ActiveTimeout, another number of the standard, or 0 when it does not say so
	Lack  Lack
	// Undirected says that the template has no direction. Then nobody knows whether the record is of an arrival, and it looks like one.
	Undirected bool
}

// Decoder reads the packets of one router. It is not safe for use by several goroutines.
type Decoder struct {
	Templates     Store
	Names         Names
	TemplatesOnly bool // leave the data alone: for a sender that nobody has accepted
}

// Decode reads one packet that came at a time in ms. It returns an error only when nothing of it could be read.
func (d *Decoder) Decode(b []byte, at int64, p *Packet) error {
	h, sets, err := ReadHeader(b)
	d.begin(h, p)
	if err != nil {
		return err
	}
	for len(sets) >= 4 {
		s, n := Set{ID: be.Uint16(sets)}, int(be.Uint16(sets[2:]))
		if s.ID == 0 && n == 0 {
			break // zeros at the end of the packet
		}
		if n < 4 {
			p.Broken += len(sets)
			break
		}
		if n > len(sets) { // the packet is cut: read what is whole
			p.Broken += n - len(sets)
			n, s.Cut = len(sets), true
		}
		s.Body = sets[4:n]
		d.set(p, s, at)
		sets = sets[n:]
	}
	return nil
}

// Read reads data sets that came at a time in ms, and waited for a template. What still has none is in p.Missing.
func (d *Decoder) Read(h Header, sets []Set, at int64, p *Packet) {
	d.begin(h, p)
	for _, s := range sets {
		d.newest(p, s, at)
	}
}

// newest reads a set with the template that holds now, or lets it wait.
func (d *Decoder) newest(p *Packet, s Set, at int64) {
	if t := d.Templates.get(p.key(s.ID)); t == nil || !d.data(p, s, at, t) {
		p.Missing = append(p.Missing, s)
	}
}

func (h *Header) key(id uint16) Key { return Key{Version: h.Version, Domain: h.Domain, ID: id} }

func (d *Decoder) begin(h Header, p *Packet) {
	*p = Packet{Header: h, Flows: p.Flows[:0], Notes: p.Notes[:0], Unrated: p.Unrated[:0], Missing: p.Missing[:0], Changes: p.Changes[:0], Refused: p.Refused[:0]}
}

func (d *Decoder) set(p *Packet, s Set, at int64) {
	switch v9 := p.Version == V9; {
	case s.ID >= firstData && d.TemplatesOnly:
	case s.ID >= firstData:
		if x := d.Templates.past[p.key(s.ID)]; !x.holds(&p.Header) || !d.data(p, s, at, x.Template) {
			d.newest(p, s, at)
		}
	case v9 && s.ID == 0, !v9 && s.ID == 2:
		d.templates(p, s.Body, false, at)
	case v9 && s.ID == 1, !v9 && s.ID == 3:
		d.templates(p, s.Body, true, at)
	default:
		p.Broken += len(s.Body) // a number that both formats keep for later
	}
}

// extent gives the length of the template at the start of b and its number of fields. GoFlow2 makes room for as many
// fields as a template claims, so this runs first. ok is false when the template is longer than what is there.
func extent(version uint16, options bool, b []byte) (n, fields int, ok bool) {
	n = 4
	if options {
		n = 6
	}
	if len(b) < n {
		return 0, 0, false
	}
	fields = int(be.Uint16(b[2:]))
	if version == V9 {
		if options {
			fields = int(be.Uint16(b[2:]))/4 + int(be.Uint16(b[4:]))/4
		}
		n += 4 * fields
		return n, fields, n <= len(b)
	}
	if options && be.Uint16(b[4:]) > be.Uint16(b[2:]) {
		return 0, 0, false // more scope fields than fields
	}
	for range fields {
		if len(b) < n+4 {
			return 0, 0, false
		}
		if b[n]&0x80 != 0 {
			n += 4 // the number of the vendor
		}
		n += 4
	}
	return n, fields, n <= len(b)
}

func (d *Decoder) templates(p *Packet, b []byte, options bool, at int64) {
	for len(b) >= 4 {
		k := p.key(be.Uint16(b))
		count := be.Uint16(b[2:])
		if k.ID == 0 {
			return // zeros at the end of the set
		}
		if p.Version == IPFIX && count == 0 {
			d.Templates.remove(k, options, &p.Header)
			b = b[4:]
			continue
		}
		n, fields, ok := extent(p.Version, options, b)
		if !ok {
			p.Broken += len(b)
			return
		}
		t := &Template{Key: k, Options: options}
		if fields <= MaxFields { // else it stays empty, and the store refuses it
			t.Scopes, t.Fields, ok = fieldsOf(p.Version, options, b[:n])
			if !ok {
				p.Broken += n
			}
		}
		change, isNew := d.Templates.add(t, &p.Header, at)
		if t.refused {
			p.Refused = append(p.Refused, Refusal{k.ID, fields})
		}
		p.News = p.News || isNew
		if change != nil {
			p.Changes = append(p.Changes, *change)
		}
		b = b[n:]
	}
}

// fieldsOf has GoFlow2 read one template.
func fieldsOf(version uint16, options bool, b []byte) (scopes, fields []nf.Field, ok bool) {
	in := bytes.NewBuffer(b)
	switch {
	case !options:
		if list, err := nf.DecodeTemplateSet(version, in); err == nil && len(list) == 1 {
			return nil, list[0].Fields, true
		}
	case version == V9:
		if list, err := nf.DecodeNFv9OptionsTemplateSet(in); err == nil && len(list) == 1 {
			return list[0].Scopes, list[0].Options, true
		}
	default:
		if list, err := nf.DecodeIPFIXOptionsTemplateSet(in); err == nil && len(list) == 1 {
			return plain(list[0].Scopes), plain(list[0].Options), true
		}
	}
	return nil, nil, false
}

// plain takes the vendor bit out of the field numbers: GoFlow2 leaves it in for the templates of option data.
func plain(fields []nf.Field) []nf.Field {
	for i := range fields {
		if fields[i].PenProvided {
			fields[i].Type &^= 0x8000
		}
	}
	return fields
}

// data reads a set that came at a time in ms, and says whether it could. A router can change a template while nothing
// arrives, or while flod is down: with the old one, 1,000 bytes became exabytes. So data that does not fit waits, until the
// router sends the template again.
func (d *Decoder) data(p *Packet, s Set, at int64, t *Template) bool {
	switch before := *p; {
	case t.Options:
		list, err := nf.DecodeOptionsDataSet(p.Version, bytes.NewBuffer(s.Body), t.Scopes, t.Fields)
		if err != nil {
			p.Broken += t.least // the records before the fault are in the list
		}
		p.Records += len(list)
		for i := range list {
			d.learn(p, &list[i])
		}
	case !d.records(p, t, s.Body) && t.Last < at && !s.Cut:
		t.doubted = true
		*p = before
		return false
	}
	return true
}
