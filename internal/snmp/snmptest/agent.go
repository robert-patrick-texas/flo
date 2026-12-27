// Package snmptest is a small router for tests: it answers SNMP v2c and v3 on a port of its own, renumbers its interfaces and
// restarts. It shares no code with the library that flo asks with.
package snmptest

import (
	"bytes"
	"encoding/binary"
	"net"
	"net/netip"
	"slices"
	"sync"
	"testing"
	"time"
)

// Interface is one of its interfaces.
type Interface struct {
	Index                                  uint32
	Name, Descr, Alias                     string // Descr "": like Name
	Mbps                                   uint32
	Bps                                    uint32 // ifSpeed, where Mbps is a rounded one
	Addresses                              []netip.Addr
	HSRP, VRRP, VRRP3                      []netip.Addr
	In, Out                                uint64
	InErrors, OutErrors, InDrops, OutDrops uint32
	BrokenAt                               uint32
	Only32                                 bool // it has no 64-bit counters
	NoAlias                                bool // it has no ifAlias
}

// Options of an agent.
type Options struct {
	Address   string // 127.0.0.1 without it
	Community string // "": it does not answer v2c
	User      User
	Largest   int                        // bytes of an answer: 1472 without it
	Broken    string                     // the column whose rows end in an error
	Circle    string                     // the column that begins again after its last row
	Spoil     bool                       // the length of the community in an answer is wrong
	Before    func(a *Agent, packet int) // runs before the answer to each packet, counted from 1
}

// Agent is a router. Its clock is one that the test moves.
type Agent struct {
	o      Options
	conn   *net.UDPConn
	engine []byte

	mu         sync.Mutex
	interfaces []Interface
	mib        []entry
	up         time.Duration
	since      time.Time // the clock of v3 is a real one
	boots      int
	silent     bool
	asked      int
}

// Start starts an agent, and stops it with the test.
func Start(t testing.TB, o Options, interfaces ...Interface) *Agent {
	t.Helper()
	if o.Address == "" {
		o.Address = "127.0.0.1"
	}
	if o.Largest == 0 {
		o.Largest = 1472
	}
	conn, err := net.ListenUDP("udp", net.UDPAddrFromAddrPort(netip.AddrPortFrom(netip.MustParseAddr(o.Address), 0)))
	if err != nil {
		t.Fatal(err)
	}
	a := &Agent{o: o, conn: conn, engine: []byte("\x80\x00\x1f\x88\x04example"), up: time.Hour, since: time.Now(), boots: 3}
	a.o.User.localize(a.engine)
	a.Set(interfaces...)
	done := make(chan struct{})
	go func() {
		defer close(done)
		a.serve()
	}()
	t.Cleanup(func() {
		_ = conn.Close() // it ends serve
		<-done
	})
	return a
}

// Address says where it listens.
func (a *Agent) Address() netip.AddrPort { return a.conn.LocalAddr().(*net.UDPAddr).AddrPort() }

// Set gives it other interfaces.
func (a *Agent) Set(interfaces ...Interface) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.interfaces = slices.Clone(interfaces)
	a.build()
}

// Pass moves its clock.
func (a *Agent) Pass(d time.Duration) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.up += d
	a.build()
}

// Restart starts it again, up for a while already, with other interfaces.
func (a *Agent) Restart(up time.Duration, interfaces ...Interface) {
	a.mu.Lock()
	a.up, a.since = up, time.Now()
	a.boots++
	a.mu.Unlock()
	a.Set(interfaces...)
}

// Silence makes it answer nothing, or answer again.
func (a *Agent) Silence(yes bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.silent = yes
}

// Asked is how many packets came.
func (a *Agent) Asked() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.asked
}

func (a *Agent) serve() {
	buffer := make([]byte, 65535)
	for {
		n, from, err := a.conn.ReadFromUDPAddrPort(buffer)
		if err != nil {
			return
		}
		a.mu.Lock()
		a.asked++
		packet := a.asked
		a.mu.Unlock()
		if a.o.Before != nil {
			a.o.Before(a, packet)
		}
		a.mu.Lock()
		var out []byte
		if !a.silent {
			out = a.answer(slices.Clone(buffer[:n]))
		}
		a.mu.Unlock()
		if out != nil {
			_, _ = a.conn.WriteToUDPAddrPort(out, from) // whoever asked asks again
		}
	}
}

func (a *Agent) answer(packet []byte) []byte {
	whole := reader{b: packet}
	m := whole.inside(tSequence)
	switch m.number() {
	case 1:
		community := string(m.want(tString))
		if m.err != nil || a.o.Community == "" || community != a.o.Community {
			return nil
		}
		room := a.o.Largest - 20 - len(community)
		out := tlv(tSequence, integer(tInteger, 1), tlv(tString, []byte(community)), a.pdu(m, room))
		if a.o.Spoil {
			out[bytes.Index(out, []byte(community))-1] = 0x7f
		}
		return out
	case 3:
		return a.v3(packet, m)
	}
	return nil
}

type v3 struct {
	id, boots, seconds int
	flags              byte
	digest, salt       []byte
	user               string
}

// v3 checks a message in the order of RFC 3414, 3.2.
func (a *Agent) v3(packet []byte, m *reader) []byte {
	var h v3
	head := m.inside(tSequence)
	h.id = head.number()
	head.number()
	if flags := head.want(tString); len(flags) == 1 {
		h.flags = flags[0]
	}
	security := reader{b: m.want(tString)}
	s := security.inside(tSequence)
	engine := s.want(tString)
	h.boots, h.seconds = s.number(), s.number()
	h.user, h.digest, h.salt = string(s.want(tString)), slices.Clone(s.want(tString)), slices.Clone(s.want(tString))
	if m.err != nil || head.err != nil || s.err != nil {
		return nil
	}
	u := &a.o.User
	level := byte(0)
	if u.Auth != "" {
		level = 1
	}
	if u.Priv != "" {
		level = 3
	}
	switch {
	case string(engine) != string(a.engine):
		return a.report(h, 4, 0)
	case h.user != u.Name || u.Name == "":
		return a.report(h, 3, 0)
	case h.flags&3 != level:
		return a.report(h, 1, 0)
	}
	if level > 0 {
		zeroed := slices.Clone(packet)
		at := bytes.Index(packet, h.digest)
		clear(zeroed[at : at+len(h.digest)])
		if !u.signed(zeroed, h.digest) {
			return a.report(h, 5, 0)
		}
		if now := int(time.Since(a.since).Seconds()); h.boots != a.boots || h.seconds < now-150 || h.seconds > now+150 {
			return a.report(h, 2, 1)
		}
	}
	scoped := m.b
	if level == 3 {
		scoped = u.crypt(m.want(tString), h.salt, h.boots, h.seconds, false)
	}
	r := reader{b: scoped}
	pdu := r.inside(tSequence)
	pdu.want(tString)
	pdu.want(tString)
	if pdu.err != nil {
		return a.report(h, 6, 1)
	}
	return a.message(h, level, a.pdu(pdu, a.o.Largest-160))
}

// report says what is wrong with a message: a counter of usmStats.
func (a *Agent) report(h v3, counter uint32, level byte) []byte {
	name := oid([]uint32{1, 3, 6, 1, 6, 3, 15, 1, 1, counter, 0})
	return a.message(h, level, tlv(tReport, integer(tInteger, 0), integer(tInteger, 0), integer(tInteger, 0),
		tlv(tSequence, tlv(tSequence, name, integer(tCounter32, 1)))))
}

func (a *Agent) message(h v3, level byte, pdu []byte) []byte {
	u, seconds := &a.o.User, int(time.Since(a.since).Seconds())
	scoped := tlv(tSequence, tlv(tString, a.engine), tlv(tString), pdu)
	var salt []byte
	if level == 3 {
		salt = binary.BigEndian.AppendUint64(nil, uint64(time.Now().UnixNano()))
		scoped = tlv(tString, u.crypt(scoped, salt, a.boots, seconds, true))
	}
	build := func(digest []byte) []byte {
		security := tlv(tSequence, tlv(tString, a.engine), integer(tInteger, uint64(a.boots)), integer(tInteger, uint64(seconds)),
			tlv(tString, []byte(h.user)), tlv(tString, digest), tlv(tString, salt))
		return tlv(tSequence, integer(tInteger, 3), tlv(tSequence, integer(tInteger, uint64(h.id)), integer(tInteger, 65507), tlv(tString, []byte{level}), integer(tInteger, 3)),
			tlv(tString, security), scoped)
	}
	if level == 0 {
		return build(nil)
	}
	return build(u.sign(build(make([]byte, u.digestLength))))
}
