// Package servers says which enterprise server an end of a flow belongs to. The rule stands here once: flo-worker counts by it, and
// the query layer asks the flow records by it. A server is a name for addresses and ports inside the enterprise, such as "Payroll".
//
// Each end of a flow belongs to one server at most. The rule is that of a routing table: the smallest range that holds the address comes
// first. In it an entry with the port of the flow wins over one without ports, and that one over one without a protocol. When none of them
// fits, the next larger range is asked in the same way.
package servers

import (
	"cmp"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/gaissmai/bart"
)

// PortRange is some ports in a row, both ends included. It stands here and not in package model, because model.Directory gives a Table.
// model.PortRange is the same type.
type PortRange struct {
	From uint16 `json:"from"`
	To   uint16 `json:"to"`
}

// Entry is one condition of a server. Every part that it has must fit.
type Entry struct {
	Server   uint32       // its number, from model.FirstNumber on
	Range    netip.Prefix // one address or a range, in its normal form: masked, and IPv4 as IPv4
	Protocol uint8        // 0: any
	Ports    []PortRange  // of the server's own end. Empty: all. Ports need a protocol
	Public   bool         // the Internet may reach it, at this address or at another one
	Own      bool         // flo held it against the entries of the other servers, or it lies in such an entry of the same server. false: only an import publishes it, so another server can have the same
	From, To int64        // it holds for flows that begin in this time, in ms. To is not included. 0: open
}

// Fits says whether an entry holds an end of a flow, whatever other entries say. at is when the flow begins: from of model.Record.Span,
// and from_ms in the table flow.
func (e *Entry) Fits(a netip.Addr, protocol uint8, port uint16, at int64) bool {
	return e.Range.Contains(a.Unmap()) && e.answers(protocol, port, at)
}

// answers is Fits for an address that is in the range.
func (e *Entry) answers(protocol uint8, port uint16, at int64) bool {
	return e.now(at) && (e.Protocol == 0 || e.Protocol == protocol) &&
		(len(e.Ports) == 0 || slices.ContainsFunc(e.Ports, func(p PortRange) bool { return p.From <= port && port <= p.To }))
}

func (e *Entry) now(at int64) bool { return (e.From == 0 || at >= e.From) && (e.To == 0 || at < e.To) }

// Server is what a question needs to know of a server beside its entries: its name for a row, for the search and beside a host, and since when
// it is counted.
type Server struct {
	Number       uint32
	Name, Slug   string
	CountedSince time.Time // its traffic from before is not known, and that is not zero. The zero time: nothing is counted yet
}

// Table answers for all servers. Nobody changes one: other servers are another table. The zero value has no server.
type Table struct {
	entries []Entry             // the first one that fits wins
	ranges  *bart.Table[*level] // nil: there is no entry
}

// level is what one range has: its own entries, in the order of the rule, and behind them the next larger range around it. So one lookup finds
// all that can fit an address.
type level struct {
	entries []Entry
	around  *level // nil: there is none
}

// New makes a table. An entry that is no condition is an error: whoever saves entries refuses it before.
func New(entries []Entry) (*Table, error) {
	for i := range entries {
		if err := entries[i].check(); err != nil {
			return nil, fmt.Errorf("the entry %s of the server %d %w", entries[i].Range, entries[i].Server, err)
		}
	}
	t := &Table{entries: slices.Clone(entries), ranges: new(bart.Table[*level])}
	slices.SortStableFunc(t.entries, inOrder)
	for end := len(t.entries); end > 0; { // the larger ranges first
		in, begin := t.entries[end-1].Range, end-1
		for begin > 0 && t.entries[begin-1].Range == in {
			begin--
		}
		around, _ := t.ranges.LookupPrefix(in)
		t.ranges.Insert(in, &level{t.entries[begin:end:end], around})
		end = begin
	}
	return t, nil
}

func (e *Entry) check() error {
	switch {
	case e.Server == 0:
		return fmt.Errorf("has no server")
	case !e.Range.IsValid() || e.Range != e.Range.Masked() || e.Range.Addr().Is4In6():
		return fmt.Errorf("is no range in its normal form")
	case len(e.Ports) > 0 && e.Protocol == 0:
		return fmt.Errorf("has ports and no protocol")
	case slices.ContainsFunc(e.Ports, func(p PortRange) bool { return p.From > p.To }):
		return fmt.Errorf("has a range of ports that ends before it begins")
	case e.From != 0 && e.To != 0 && e.From >= e.To:
		return fmt.Errorf("ends before it begins")
	}
	return nil
}

// inOrder sorts the entries so that the first one that fits an end of a flow is the one that wins. Ranges that hold one address lie inside
// one another, so the longer prefix is the smaller range. The entries of one range stand together: two ranges of one length have no address in
// common, so any order of them is right. In one range the entry with the most conditions is first. After that only two
// servers with the same condition are left: the one that flo checked wins, and then the older server, which has the lower number.
func inOrder(a, b Entry) int {
	return cmp.Or(b.Range.Bits()-a.Range.Bits(), a.Range.Addr().Compare(b.Range.Addr()), b.conditions()-a.conditions(), yes(b.Own)-yes(a.Own), cmp.Compare(a.Server, b.Server), yes(b.Public)-yes(a.Public))
}

func (e *Entry) conditions() int { return yes(e.Protocol != 0) + yes(len(e.Ports) > 0) }

func yes(is bool) int {
	if is {
		return 1
	}
	return 0
}

// Find gives the number of the server that an end of a flow belongs to. 0: none. It is called for both ends of each flow.
func (t *Table) Find(a netip.Addr, protocol uint8, port uint16, at int64) uint32 {
	if e := t.Entry(a, protocol, port, at); e != nil {
		return e.Server
	}
	return 0
}

// Entry gives the entry that wins, for those who ask whether it is public. nil: none.
func (t *Table) Entry(a netip.Addr, protocol uint8, port uint16, at int64) *Entry {
	for l := t.at(a); l != nil; l = l.around {
		for i := range l.entries {
			if e := &l.entries[i]; e.answers(protocol, port, at) {
				return e
			}
		}
	}
	return nil
}

// at gives the smallest range that holds an address. nil: none.
func (t *Table) at(a netip.Addr) *level {
	if t.ranges == nil {
		return nil
	}
	l, _ := t.ranges.Lookup(a.Unmap())
	return l
}

// Holding gives the server that has an address at a time, whatever the port: the first one in the order of the rule. 0: none. It is for
// a page that names the server beside an address.
func (t *Table) Holding(a netip.Addr, at int64) uint32 {
	for l := t.at(a); l != nil; l = l.around {
		for i := range l.entries {
			if e := &l.entries[i]; e.now(at) {
				return e.Server
			}
		}
	}
	return 0
}

// Servers gives the numbers of the servers that have an entry, the lowest first.
func (t *Table) Servers() []uint32 {
	var out []uint32
	for i := range t.entries {
		out = append(out, t.entries[i].Server)
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// Mark stands for the rule of a table: the same one in every program, and after a restart. Two tables with one mark give each flow to the
// same server. So a new name, or another word about the Internet, does not change it.
func (t *Table) Mark() uint64 {
	lines := make([]string, len(t.entries))
	for i := range t.entries {
		e := &t.entries[i]
		lines[i] = fmt.Sprintln(e.Server, e.Range, e.Protocol, e.Ports, e.Own, e.From, e.To)
	}
	slices.Sort(lines) // two entries that never meet can stand in any order
	h := sha256.Sum256([]byte(strings.Join(lines, "")))
	return binary.LittleEndian.Uint64(h[:])
}
