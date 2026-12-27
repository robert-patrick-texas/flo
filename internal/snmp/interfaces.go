package snmp

import (
	"bytes"
	"context"
	"fmt"
	"maps"
	"math"
	"net/netip"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/gosnmp/gosnmp"
	"golang.org/x/text/unicode/norm"

	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/settings"
)

// The columns that flo reads. IF-MIB (RFC 2863) and IP-MIB (RFC 4293, and the older table of RFC 1213).
const (
	upTime         = ".1.3.6.1.2.1.1.3.0"
	ifDescr        = ".1.3.6.1.2.1.2.2.1.2"
	ifSpeed        = ".1.3.6.1.2.1.2.2.1.5"
	ifName         = ".1.3.6.1.2.1.31.1.1.1.1"
	ifHighSpeed    = ".1.3.6.1.2.1.31.1.1.1.15"
	ifAlias        = ".1.3.6.1.2.1.31.1.1.1.18"
	ipAdEntIfIndex = ".1.3.6.1.2.1.4.20.1.2"
	ipAddressIndex = ".1.3.6.1.2.1.4.34.1.3"

	// The addresses that two routers share: HSRP (CISCO-HSRP-MIB), VRRP (RFC 2787) and VRRP 3 (RFC 6527).
	hsrpAddress  = ".1.3.6.1.4.1.9.9.106.1.2.1.1.11"
	vrrpAddress  = ".1.3.6.1.2.1.68.1.4.1.2"
	vrrp3Address = ".1.3.6.1.2.1.207.1.1.2.1.2"
)

const (
	maxInterfaces = 5000 // of one router, as package settings keeps
	maxAddresses  = 20000
)

// Answer is what a router says of its interfaces: all of them, or there is no Answer.
type Answer struct {
	At         time.Time     // when it said how long it has been up
	Up         time.Duration // since its restart. It begins at 0 again after 497 days
	Interfaces []Interface
	// Unclear are the interfaces without a name, or with one that another interface has too. A role would go to the wrong one.
	Unclear []Interface
	// Addressed says that the router told addresses. Without it nobody knows whether it has none, or does not show them.
	Addressed bool
}

// Interface is one of them. Its texts are as package settings stores them.
type Interface struct {
	model.ImportedInterface
	Descr         string // ifDescr. Often the long form of the name, and another source may know it by that
	NoDescription bool   // the router says that it has none
}

type row struct {
	name, descr, alias string
	aliased            bool // the router has the column ifAlias
	speed              uint64
	addresses          []netip.Addr
}

type table map[uint32]*row

// Interfaces asks a router for all its interfaces.
func Interfaces(ctx context.Context, r Router) (*Answer, error) {
	ctx, stop := r.limited(ctx)
	defer stop()
	s, err := connect(ctx, r)
	if err != nil {
		return nil, err
	}
	defer s.close()
	up, err := s.up()
	if err != nil {
		return nil, err
	}
	a := &Answer{At: time.Now(), Up: up}
	t := table{}
	if err := s.names(t); err != nil {
		return nil, err
	}
	if len(t) == 0 {
		return nil, fmt.Errorf("%s answers, and shows no interface. Let the credential read the tables ifTable, ifXTable and ipAddressTable", r.Address)
	}
	if a.Addressed, err = s.addresses(t); err != nil {
		return nil, err
	}
	if again, err := s.up(); err != nil {
		return nil, err
	} else if again < up {
		return nil, fmt.Errorf("%s restarted while flo asked it. flo asks again soon", r.Address)
	}
	a.Interfaces, a.Unclear = t.list(a.Addressed)
	return a, nil
}

func (s *session) up() (time.Duration, error) {
	got, err := s.get(upTime)
	if err != nil {
		return 0, err
	}
	return s.since(got)
}

// since reads how long the router has been up from an answer.
func (s *session) since(got map[string]gosnmp.SnmpPDU) (time.Duration, error) {
	ticks, ok := number(got[upTime])
	if !ok {
		return 0, fmt.Errorf("%s does not say how long it has been up. Let the credential read the group system", s.router.Address)
	}
	return time.Duration(ticks) * tick, nil
}

const tick = 10 * time.Millisecond // of sysUpTime

func number(v gosnmp.SnmpPDU) (uint64, bool) {
	switch v.Value.(type) {
	case nil, string, []byte:
		return 0, false
	}
	n := gosnmp.ToBigInt(v.Value)
	return n.Uint64(), n.IsUint64()
}

const (
	maxName = 200 // bytes, and the next one too: as package settings keeps them
	maxText = 500
)

// text gives a text as package settings stores it. So a name from the counters is equal to the stored one, and a router cannot
// fill the memory with its texts.
func text(v gosnmp.SnmpPDU, most int) string {
	b, _ := v.Value.([]byte)
	b, _, _ = bytes.Cut(b, []byte{0}) // some routers fill up with it
	s := strings.ToValidUTF8(string(b[:min(len(b), most)]), string(unicode.ReplacementChar))
	return norm.NFC.String(strings.TrimSpace(strings.Map(func(r rune) rune {
		if settings.OneLine(string(r)) {
			return r
		}
		return unicode.ReplacementChar
	}, s)))
}

func (s *session) names(t table) error {
	// Only ifTable adds rows. The other columns fill them.
	err := s.walk(ifDescr, maxInterfaces, func(index []uint32, v gosnmp.SnmpPDU) {
		if len(index) == 1 && index[0] > 0 {
			t[index[0]] = &row{descr: text(v, maxName)}
		}
	})
	if err != nil {
		return err
	}
	for _, c := range []struct {
		column string
		put    func(*row, gosnmp.SnmpPDU)
	}{
		{ifName, func(r *row, v gosnmp.SnmpPDU) { r.name = text(v, maxName) }},
		{ifAlias, func(r *row, v gosnmp.SnmpPDU) { r.alias, r.aliased = text(v, maxText), true }},
		{ifSpeed, func(r *row, v gosnmp.SnmpPDU) {
			if n, ok := number(v); ok && n < math.MaxUint32 { // the highest number stands for all that are higher
				r.speed = n
			}
		}},
		{ifHighSpeed, func(r *row, v gosnmp.SnmpPDU) { // in Mbit/s, rounded: only for what ifSpeed cannot say
			if n, ok := number(v); ok && n < 1e9 && (r.speed == 0 || n*1e6 > math.MaxUint32) {
				r.speed = n * 1e6
			}
		}},
	} {
		err := s.walk(c.column, maxInterfaces, func(index []uint32, v gosnmp.SnmpPDU) {
			if r := t[index[0]]; r != nil && len(index) == 1 {
				c.put(r, v)
			}
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// addresses fills the addresses, and says whether the router told any. Each table may be missing: no router has them all.
func (s *session) addresses(t table) (any bool, err error) {
	add := func(index uint32, a netip.Addr) {
		if r := t[index]; r != nil && a.IsValid() && !a.IsUnspecified() {
			any = true
			if a = a.Unmap(); !slices.Contains(r.addresses, a) {
				r.addresses = append(r.addresses, a)
			}
		}
	}
	for _, c := range []struct {
		column string
		read   func(index []uint32, v gosnmp.SnmpPDU)
	}{
		{ipAdEntIfIndex, func(index []uint32, v gosnmp.SnmpPDU) {
			n, _ := number(v)
			add(uint32(n), address(index))
		}},
		{ipAddressIndex, func(index []uint32, v gosnmp.SnmpPDU) { // kind, length, address
			n, _ := number(v)
			add(uint32(n), counted(index, 1))
		}},
		{hsrpAddress, func(index []uint32, v gosnmp.SnmpPDU) { // interface, group
			if a, err := netip.ParseAddr(fmt.Sprint(v.Value)); err == nil {
				add(index[0], a)
			}
		}},
		{vrrpAddress, func(index []uint32, _ gosnmp.SnmpPDU) { // interface, group, address
			if len(index) == 6 {
				add(index[0], address(index[2:]))
			}
		}},
		{vrrp3Address, func(index []uint32, _ gosnmp.SnmpPDU) { // interface, group, kind, length, address
			add(index[0], counted(index, 3))
		}},
	} {
		if err := s.walk(c.column, maxAddresses, c.read); err != nil {
			return false, err
		}
	}
	return any, nil
}

// counted reads an address that has its length before it, at the place at. A link-local one can have its zone behind it: 4 more.
func counted(index []uint32, at int) netip.Addr {
	if len(index) <= at || int(index[at]) != len(index)-at-1 {
		return netip.Addr{}
	}
	bytes := index[at+1:]
	if n := len(bytes); n == 8 || n == 20 {
		bytes = bytes[:n-4]
	}
	return address(bytes)
}

func address(numbers []uint32) netip.Addr {
	raw := make([]byte, len(numbers))
	for i, n := range numbers {
		if n > 255 {
			return netip.Addr{}
		}
		raw[i] = byte(n)
	}
	a, _ := netip.AddrFromSlice(raw)
	return a
}

// list gives the interfaces with a name of their own, by index, and those without. Without addressed, nothing is said of
// addresses: the ones that flo has stay.
func (t table) list(addressed bool) (clear, unclear []Interface) {
	name, descr := map[string]int{}, map[string]int{}
	for _, r := range t {
		name[r.name]++
		descr[r.descr]++
	}
	for _, index := range slices.Sorted(maps.Keys(t)) {
		r := t[index]
		i := Interface{ImportedInterface: model.ImportedInterface{Index: index, Name: r.name, Description: r.alias, Speed: r.speed},
			Descr: r.descr, NoDescription: r.aliased && r.alias == ""}
		if addressed {
			i.Addresses = append([]netip.Addr{}, r.addresses...)
			slices.SortFunc(i.Addresses, netip.Addr.Compare)
		}
		if r.name == "" || name[r.name] > 1 {
			if r.descr == "" || descr[r.descr] > 1 || name[r.descr] > 0 {
				unclear = append(unclear, i)
				continue
			}
			i.Name = r.descr
		}
		clear = append(clear, i)
	}
	return clear, unclear
}
