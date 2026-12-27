package snmptest

import (
	"net/netip"
	"slices"
	"strconv"
	"strings"
)

type entry struct {
	name  []uint32
	value []byte
}

// parse turns a name such as 1.3.6.1.2.1.1.3.0 into numbers.
func parse(name string) []uint32 {
	var out []uint32
	for part := range strings.SplitSeq(name, ".") {
		n, err := strconv.ParseUint(part, 10, 32)
		if err != nil {
			panic(err) // a mistake of the test
		}
		out = append(out, uint32(n))
	}
	return out
}

// build makes the tables from the interfaces.
func (a *Agent) build() {
	a.mib = nil
	add := func(column string, value []byte, index ...uint32) {
		a.mib = append(a.mib, entry{append(parse(column), index...), value})
	}
	word := func(s string) []byte { return tlv(tString, []byte(s)) }
	add("1.3.6.1.2.1.1.3", integer(tTicks, uint64(uint32(a.up.Milliseconds()/10))), 0)
	for _, i := range a.interfaces {
		n := i.Index
		if i.Descr == "" {
			i.Descr = i.Name
		}
		if i.Bps == 0 {
			i.Bps = uint32(min(uint64(i.Mbps)*1e6, 1<<32-1))
		}
		add("1.3.6.1.2.1.2.2.1.1", integer(tInteger, uint64(n)), n)
		add("1.3.6.1.2.1.2.2.1.2", word(i.Descr), n)
		add("1.3.6.1.2.1.2.2.1.5", integer(tGauge32, uint64(i.Bps)), n)
		add("1.3.6.1.2.1.2.2.1.13", integer(tCounter32, uint64(i.InDrops)), n)
		add("1.3.6.1.2.1.2.2.1.14", integer(tCounter32, uint64(i.InErrors)), n)
		add("1.3.6.1.2.1.2.2.1.19", integer(tCounter32, uint64(i.OutDrops)), n)
		add("1.3.6.1.2.1.2.2.1.20", integer(tCounter32, uint64(i.OutErrors)), n)
		add("1.3.6.1.2.1.31.1.1.1.1", word(i.Name), n)
		if !i.Only32 {
			add("1.3.6.1.2.1.31.1.1.1.6", integer(tCounter64, i.In), n)
			add("1.3.6.1.2.1.31.1.1.1.10", integer(tCounter64, i.Out), n)
		}
		add("1.3.6.1.2.1.31.1.1.1.15", integer(tGauge32, uint64(i.Mbps)), n)
		if !i.NoAlias {
			add("1.3.6.1.2.1.31.1.1.1.18", word(i.Alias), n)
		}
		add("1.3.6.1.2.1.31.1.1.1.19", integer(tTicks, uint64(i.BrokenAt)), n)
		a.shared(i, add)
		for _, x := range i.Addresses {
			kind, zone := uint32(1), []uint32(nil)
			switch {
			case x.Is6() && x.IsLinkLocalUnicast():
				kind, zone = 4, []uint32{0, 0, 0, n}
			case x.Is6():
				kind = 2
			default:
				add("1.3.6.1.2.1.4.20.1.2", integer(tInteger, uint64(n)), octets(x)...)
			}
			at := append(octets(x), zone...)
			add("1.3.6.1.2.1.4.34.1.3", integer(tInteger, uint64(n)), append([]uint32{kind, uint32(len(at))}, at...)...)
		}
	}
	slices.SortFunc(a.mib, func(x, y entry) int { return slices.Compare(x.name, y.name) })
}

// shared adds the addresses that the router shares with another one.
func (a *Agent) shared(i Interface, add func(column string, value []byte, index ...uint32)) {
	n := i.Index
	for group, x := range i.HSRP {
		add("1.3.6.1.4.1.9.9.106.1.2.1.1.11", tlv(tAddress, x.AsSlice()), n, uint32(group))
	}
	for _, x := range i.VRRP {
		add("1.3.6.1.2.1.68.1.4.1.2", integer(tInteger, 1), append([]uint32{n, 7}, octets(x)...)...)
	}
	for _, x := range i.VRRP3 {
		at := octets(x)
		add("1.3.6.1.2.1.207.1.1.2.1.2", integer(tInteger, 1), append([]uint32{n, 8, uint32(len(at)/12 + 1), uint32(len(at))}, at...)...)
	}
}

func octets(a netip.Addr) []uint32 {
	var out []uint32
	for _, b := range a.AsSlice() {
		out = append(out, uint32(b))
	}
	return out
}

// pdu answers a request with as much as fits into room.
func (a *Agent) pdu(r *reader, room int) []byte {
	kind, body := r.next()
	p := reader{b: body, err: r.err}
	id, skip, times := p.number(), p.number(), p.number()
	list := p.inside(tSequence)
	var asked [][]uint32
	for list.err == nil && len(list.b) > 0 {
		one := list.inside(tSequence)
		asked = append(asked, one.oid())
	}
	if p.err != nil || list.err != nil {
		return tlv(tResponse, integer(tInteger, uint64(id)), integer(tInteger, 5), integer(tInteger, 0), tlv(tSequence))
	}
	var out []byte
	fits := true
	add := func(name []uint32, value []byte) {
		row := tlv(tSequence, oid(name), value)
		if fits = fits && len(out)+len(row) <= room; fits {
			out = append(out, row...)
		}
	}
	status := uint64(0)
	switch kind {
	case tGet:
		for _, name := range asked {
			add(name, a.exact(name))
		}
		if !fits {
			out, status = nil, 1 // tooBig
		}
	case tGetBulk:
		for range min(times, 100) {
			for i := skip; i < len(asked) && fits; i++ {
				e := a.after(asked[i])
				if in(asked[i], a.o.Circle) && !in(e.name, a.o.Circle) {
					e = a.after(parse(a.o.Circle))
				}
				if in(asked[i], a.o.Broken) && in(e.name, a.o.Broken) {
					return tlv(tResponse, integer(tInteger, uint64(id)), integer(tInteger, 5), integer(tInteger, 1), tlv(tSequence, tlv(tSequence, oid(asked[i]), tlv(tNull))))
				}
				add(e.name, e.value)
				asked[i] = e.name
			}
		}
	}
	return tlv(tResponse, integer(tInteger, uint64(id)), integer(tInteger, status), integer(tInteger, 0), tlv(tSequence, out))
}

// in says whether a name is a row of a column. No name is in the column "".
func in(name []uint32, column string) bool {
	if column == "" {
		return false
	}
	c := parse(column)
	return len(name) > len(c) && slices.Equal(name[:len(c)], c)
}

func (a *Agent) exact(name []uint32) []byte {
	if i, found := slices.BinarySearchFunc(a.mib, name, func(e entry, n []uint32) int { return slices.Compare(e.name, n) }); found {
		return a.mib[i].value
	}
	return tlv(tNoSuchInstance)
}

func (a *Agent) after(name []uint32) entry {
	i, found := slices.BinarySearchFunc(a.mib, name, func(e entry, n []uint32) int { return slices.Compare(e.name, n) })
	if found {
		i++
	}
	if i == len(a.mib) {
		return entry{name, tlv(tEndOfMib)}
	}
	return a.mib[i]
}
