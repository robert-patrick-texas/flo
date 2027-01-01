package chores

import (
	"bytes"
	"net"
	"net/netip"
	"sync/atomic"
	"testing"
	"time"
)

// nameServer answers each question about the name of an address with a code of DNS, and with a name when the code is 0. It counts the
// questions, over UDP and over TCP. silent: it never answers. long: it says that the answer does not fit.
type nameServer struct {
	code         byte
	silent, long bool
	asked        atomic.Int64
}

const servFail = 2

func (n *nameServer) serve(t *testing.T) string {
	t.Helper()
	tcp, err := net.Listen("tcp", "127.0.0.1:0")
	must(t, err)
	udp, err := net.ListenPacket("udp", tcp.Addr().String())
	must(t, err)
	t.Cleanup(func() { _, _ = tcp.Close(), udp.Close() })
	go func() {
		for {
			c, err := tcp.Accept()
			if err != nil {
				return
			}
			n.asked.Add(1)
			_ = c.Close()
		}
	}()
	go func() {
		packet := make([]byte, 1500)
		for {
			size, from, err := udp.ReadFrom(packet)
			if err != nil {
				return
			}
			n.asked.Add(1)
			if !n.silent {
				_, _ = udp.WriteTo(n.answer(packet[:size]), from) // the test sees what is missing
			}
		}
	}()
	return tcp.Addr().String()
}

// answer turns a question into its answer: the header, the question again, and one PTR record.
func (n *nameServer) answer(question []byte) []byte {
	end := 12 + bytes.IndexByte(question[12:], 0) + 5 // the name ends with a 0, and the type and the class follow
	out := append([]byte{}, question[:end]...)
	out[2], out[3] = 0x81, 0x80|n.code
	if n.long {
		out[2] |= 0x02
	}
	copy(out[6:12], make([]byte, 6))
	if n.code == 0 && !n.long {
		out[7] = 1
		out = append(out, 0xC0, 12, 0, 12, 0, 1, 0, 0, 0, 60, 0, 18)
		out = append(out, "\x04ws-1\x07example\x03com\x00"...)
	}
	return out
}

// One host is one question, whatever the server does: package net alone would ask each server twice, and wait for 5 seconds each time.
func TestAHostIsOneQuestion(t *testing.T) {
	t.Parallel()
	host := netip.MustParseAddr("192.0.2.25")
	for name, x := range map[string]struct {
		server *nameServer
		found  bool // with a name, or because there is none
		name   string
		silent int
	}{
		"a name":          {server: new(nameServer), found: true, name: "ws-1.example.com"},
		"no such name":    {server: &nameServer{code: 3}, found: true},
		"no answer":       {server: &nameServer{silent: true}, silent: 1},
		"SERVFAIL":        {server: &nameServer{code: servFail}},
		"a long answer":   {server: &nameServer{long: true}},
		"a refused query": {server: &nameServer{code: 5}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var other nameServer
			servers := []string{x.server.serve(t), other.serve(t)}
			c := New(Options{Servers: func() []string { return servers }})
			began := time.Now()
			found, silent := c.askAll(t.Context(), []netip.Addr{host})
			if took := time.Since(began); took > askTime+2*time.Second {
				t.Errorf("one lookup took %s", took)
			}
			got, there := found[host]
			if there != x.found || got != x.name || silent != x.silent {
				t.Errorf("found %v %q, and %d silent", there, got, silent)
			}
			if x.server.asked.Load() != 1 || other.asked.Load() != 0 {
				t.Errorf("the server got %d questions, and the other one %d", x.server.asked.Load(), other.asked.Load())
			}
			if c.askAll(t.Context(), []netip.Addr{host}); other.asked.Load() != 1 {
				t.Errorf("the next lookup does not go to the other server: it has %d questions", other.asked.Load())
			}
		})
	}
}

// Nobody listens there: that is no answer, and not a server that cannot tell.
func TestAServerThatIsNotThereIsSilent(t *testing.T) {
	t.Parallel()
	closed, err := net.ListenPacket("udp", "127.0.0.1:0")
	must(t, err)
	at := closed.LocalAddr().String()
	must(t, closed.Close())
	c := New(Options{Servers: func() []string { return []string{at} }})
	if found, silent := c.askAll(t.Context(), []netip.Addr{netip.MustParseAddr("192.0.2.25")}); silent != 1 || len(found) != 0 {
		t.Errorf("%d silent, and found %v", silent, found)
	}
	if askTime > time.Second {
		t.Errorf("a lookup may take %s", askTime)
	}
}
