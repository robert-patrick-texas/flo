package decode

import (
	"cmp"
	"net/netip"
	"slices"

	"github.com/robert-patrick-texas/flo/internal/model"
)

// latest is in the year 2109, in ms.
const latest = 1 << 42

// reverse is the vendor number of the fields that hold the way back of a conversation (RFC 5103).
const reverse = 29305

// num reads a number of any length, as both formats allow shorter forms.
func num(b []byte) (n uint64) {
	for _, c := range b {
		n = n<<8 | uint64(c)
	}
	return n
}

// longLength reads the length that stands before a value of variable length. n is -1 when it is cut.
func longLength(b []byte) (n int, rest []byte) {
	if len(b) < 1 {
		return -1, nil
	}
	if b[0] < 255 {
		return int(b[0]), b[1:]
	}
	if len(b) < 3 {
		return -1, nil
	}
	return int(be.Uint16(b[1:])), b[3:]
}

// records reads the flow records of one set. What is left at its end is padding when it is short, and zeros. fits is false when it
// is not, or when a record says what cannot be: then the set may have another template.
func (d *Decoder) records(p *Packet, t *Template, b []byte) (fits bool) {
	fits = true
	base := p.Exported - int64(p.Uptime)
	if p.Version == IPFIX {
		base = d.Names.Boot[p.Domain]
	}
	for len(b) >= t.least {
		p.Flows = append(p.Flows, model.Record{Domain: p.Domain, Exported: p.Exported, Leaving: t.leaving})
		w := work{r: &p.Flows[len(p.Flows)-1], names: &d.Names}
		whole := b
		for i := range t.Fields {
			f := &t.Fields[i]
			n := int(f.Length)
			if n == variable {
				n, b = longLength(b)
			}
			if n < 0 || n > len(b) {
				p.Flows = p.Flows[:len(p.Flows)-1]
				p.Broken += len(whole)
				return false
			}
			if f.Pen == 0 {
				w.field(f.Type, b[:n])
			} else if f.Pen == reverse && (f.Type == inBytes || f.Type == outBytes) && num(b[:n]) > 0 {
				w.back = true
			}
			b = b[n:]
		}
		p.Records++
		if !t.flow {
			switch {
			case !t.bytes:
			case w.r.Leaving:
				p.NoneLeft++
			default:
				p.NoAddress++
			}
			p.Flows = p.Flows[:len(p.Flows)-1] // such as a table of NAT events: no flow between two addresses
			continue
		}
		dated := w.hasStart
		w.finish(p, base)
		p.Notes = append(p.Notes, Note{Start: cmp.Or(w.sent, uint64(w.start)), Dated: dated, Ended: w.ended, Lack: w.lack(t), Undirected: !t.directed})
		fits = fits && !w.odd
	}
	if len(b) >= minRecord {
		p.Broken += len(b) // too long for padding: a record that is cut
	}
	return fits && len(b) < minRecord && num(b) == 0
}

// work is a record that is being read, with what does not stand in a model.Record.
type work struct {
	r     *model.Record
	names *Names

	sent             uint64 // the start, as it stands in the record
	start, end       int64  // ms, absolute
	upStart, upEnd   int64  // ms after the router started
	hasStart, hasEnd bool
	hasUpStart       bool
	hasUpEnd         bool
	boot, lasted     int64
	sampling         sampling
	icmp             uint16
	after            uint64 // bytes as counted after the router worked on the packets
	sampler          uint64 // the number of a sampler
	back             bool   // it has bytes of the way back
	odd              bool   // no router can have seen this
	ended            uint8  // why the router sent it
}

func (w *work) field(id uint16, b []byte) {
	r := w.r
	switch id {
	case srcV4, srcV6:
		address(&r.Src, b)
	case dstV4, dstV6:
		address(&r.Dst, b)
	case 15, 62:
		nextHop(&r.NextHop, b)
	case inBytes:
		r.Bytes = num(b)
	case 2:
		r.Packets = num(b)
	case ifIndex:
		r.InIf = uint32(num(b))
	case outIndex:
		r.OutIf = uint32(num(b))
	case 7:
		r.SrcPort = uint16(num(b))
	case 11:
		r.DstPort = uint16(num(b))
	case 4:
		r.Protocol = uint8(num(b))
	case 5:
		r.DSCP = uint8(num(b)) >> 2
	case 6:
		r.TCPFlags = uint16(num(b))
	case direction:
		r.Leaving = r.Leaving || num(b) == 1
	case appID:
		r.App = w.names.Apps[num(b)]
	case 16:
		r.SrcAS = uint32(num(b))
	case 17:
		r.DstAS = uint32(num(b))
	case 195:
		r.DSCP = uint8(num(b)) & 63
	case 234:
		r.VRF = uint32(num(b))
	default:
		w.rare(id, b)
	}
}

// rare are the times, and fields that few routers send.
func (w *work) rare(id uint16, b []byte) {
	n := int64(num(b))
	switch id {
	case 22:
		w.upStart, w.hasUpStart = n, true
		if !w.hasStart {
			w.sent = uint64(n)
		}
	case 21:
		w.upEnd, w.hasUpEnd = n, true
	case 152:
		w.sent, w.start, w.hasStart = uint64(n), n, true
	case 153:
		w.end, w.hasEnd = n, true
	case 150:
		w.sent, w.start, w.hasStart = uint64(n), n*1000, true
	case 151:
		w.end, w.hasEnd = n*1000, true
	case 154, 156:
		w.sent, w.start, w.hasStart = uint64(n), ntp(uint64(n)), true
	case 155, 157:
		w.end, w.hasEnd = ntp(uint64(n)), true
	case 158:
		w.start, w.hasStart = w.r.Exported-n/1000, true
	case 159:
		w.end, w.hasEnd = w.r.Exported-n/1000, true
	case bootTime:
		w.boot = n
	case 161:
		w.lasted = n
	case endReason:
		w.ended = uint8(n)
	case outBytes:
		w.after = uint64(n)
	case 24:
		if w.r.Packets == 0 {
			w.r.Packets = uint64(n)
		}
	case 32, 139:
		w.icmp |= uint16(n)
	case 176, 178:
		w.icmp |= uint16(n) << 8
	case 177, 179:
		w.icmp |= uint16(n) & 0xff
	case 48, 302:
		w.sampler = uint64(n)
	case 34, 50, 305, 306, 307, 308, 309, 310, 311:
		w.sampling.field(id, b)
	}
}

// address keeps an address. A record can have a field for IPv4 and one for IPv6, and the one that it does not use is empty.
// So an empty address stays only when no other comes: a host that asks for an address sends from 0.0.0.0.
func address(to *netip.Addr, b []byte) {
	if a, ok := netip.AddrFromSlice(b); ok && (!to.IsValid() || !a.IsUnspecified()) {
		*to = a.Unmap()
	}
}

// nextHop leaves out the empty address: it says that there is no next hop.
func nextHop(to *netip.Addr, b []byte) {
	if a, ok := netip.AddrFromSlice(b); ok && !a.IsUnspecified() {
		*to = a.Unmap()
	}
}

// sameFamily gives an empty source address the family of the destination. Both fields of the source can be empty.
func sameFamily(r *model.Record) {
	if r.Src.IsUnspecified() && r.Dst.IsValid() && r.Src.Is4() != r.Dst.Is4() {
		if r.Src = netip.IPv6Unspecified(); r.Dst.Is4() {
			r.Src = netip.IPv4Unspecified()
		}
	}
}

// ntp turns a time of NTP into ms: seconds since 1900, and a fraction of 32 bits.
func ntp(v uint64) int64 {
	const from1900 = 2_208_988_800
	return (int64(v>>32)-from1900)*1000 + int64((v&0xffffffff)*1000>>32)
}

// finish settles the times, and what depends on the protocol. base is when the router started, 0: not known.
func (w *work) finish(p *Packet, base int64) {
	r := w.r
	if r.Bytes == 0 {
		r.Bytes = w.after
	}
	sameFamily(r)
	if w.boot != 0 {
		base = w.boot
	} else if p.Version == IPFIX && base != 0 && (w.hasUpStart || w.hasUpEnd) {
		p.ByBoot = true
	}
	if base != 0 {
		if w.hasUpStart && !w.hasStart {
			w.start, w.hasStart = p.since(base, w.upStart), true
		}
		if w.hasUpEnd && !w.hasEnd {
			w.end, w.hasEnd = p.since(base, w.upEnd), true
		}
	}
	switch {
	case w.hasStart && w.hasEnd:
	case w.hasStart:
		w.end = w.start + w.lasted
	case w.hasEnd:
		w.start = w.end - w.lasted
	}
	if min(w.start, w.end) < 0 || max(w.start, w.end) > latest {
		w.start, w.end, w.odd = 0, 0, true // no clock says so. Such numbers would also run over in a sum
	}
	w.odd = w.odd || r.Impossible()
	r.Start, r.End = w.start, w.end // 0 and 0 when the record has no time: ShiftFor reports it
	if (r.Protocol == 1 || r.Protocol == 58) && w.icmp != 0 {
		r.DstPort = w.icmp
	}
	rate := w.sampling.rate()
	p.Rate = max(p.Rate, rate)
	if w.sampler > 0 && rate == 0 && len(p.Unrated) < maxSamplers && !slices.Contains(p.Unrated, w.sampler) {
		p.Unrated = append(p.Unrated, w.sampler)
	}
}

// since turns ms after the start of the router into a time. That count begins again every 49 days, so it is read against
// the count at the export: NetFlow v9 has it in the header, and in IPFIX it follows from the start of the router.
func (p *Packet) since(base, up int64) int64 {
	now := p.Uptime
	if p.Version == IPFIX {
		now = uint32(p.Exported - base)
	}
	return p.Exported + int64(int32(uint32(up)-now))
}
