// Package listen receives the packets of the routers. systemd holds the sockets, so that the kernel keeps what comes
// while flod restarts. Without systemd it opens its own.
package listen

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"strconv"
	"sync"
	"syscall"
	"time"

	"github.com/robert-patrick-texas/flo/internal/capture"
)

// firstSocket is the number of the first file that systemd hands over.
const firstSocket = 3

// Sockets are the sockets that flows arrive on.
type Sockets struct {
	conns  []*net.UDPConn
	asked  int
	before map[uint64]uint32 // drops that were counted already, by socket
	mu     sync.Mutex
}

// Open takes the sockets of systemd, or opens the addresses itself. buffer is what the kernel may hold for each one.
func Open(addresses []string, buffer int) (*Sockets, error) {
	s := &Sockets{asked: buffer, before: map[uint64]uint32{}}
	conns, err := fromSystemd()
	if err == nil && len(conns) == 0 {
		conns, err = open(addresses)
	}
	if err != nil {
		return nil, err
	}
	s.conns = conns
	for _, c := range conns {
		if err := s.prepare(c); err != nil {
			s.Close()
			return nil, err
		}
	}
	return s, nil
}

// fromSystemd takes over the sockets of flo-listen.socket. The variables are for this process only.
func fromSystemd() ([]*net.UDPConn, error) {
	if os.Getenv("LISTEN_PID") != strconv.Itoa(os.Getpid()) {
		return nil, nil
	}
	n, err := strconv.Atoi(os.Getenv("LISTEN_FDS"))
	if err != nil || n < 1 {
		return nil, nil
	}
	_, _ = os.Unsetenv("LISTEN_PID"), os.Unsetenv("LISTEN_FDS")
	var conns []*net.UDPConn
	for i := range n {
		f := os.NewFile(uintptr(firstSocket+i), "flows")
		c, err := net.FilePacketConn(f)
		_ = f.Close() // FilePacketConn has a copy
		if err != nil {
			return nil, fmt.Errorf("systemd gave a socket that flod cannot use: look at flo-listen.socket: %w", err)
		}
		udp, ok := c.(*net.UDPConn)
		if !ok {
			return nil, errors.New("systemd gave a socket that is not UDP: look at flo-listen.socket")
		}
		conns = append(conns, udp)
	}
	return conns, nil
}

func open(addresses []string) ([]*net.UDPConn, error) {
	var conns []*net.UDPConn
	for _, a := range addresses {
		c, err := net.ListenPacket("udp", a)
		if err != nil {
			for _, c := range conns {
				_ = c.Close()
			}
			return nil, fmt.Errorf("flo cannot listen on %s (collector.listen): %w", a, err)
		}
		conns = append(conns, c.(*net.UDPConn))
	}
	return conns, nil
}

// prepare asks for arrival times and for the buffer. A buffer that is too small is no error: the status shows it.
func (s *Sockets) prepare(c *net.UDPConn) error {
	raw, err := c.SyscallConn()
	if err != nil {
		return err
	}
	var failed error
	err = raw.Control(func(fd uintptr) {
		failed = syscall.SetsockoptInt(int(fd), syscall.SOL_SOCKET, syscall.SO_TIMESTAMPNS, 1)
	})
	if err = errors.Join(err, failed); err != nil {
		return fmt.Errorf("the kernel gives no arrival times: %w", err)
	}
	if memory(c).granted < uint32(2*s.asked) {
		_ = c.SetReadBuffer(s.asked)
	}
	return nil
}

// Addresses are where flows arrive now.
func (s *Sockets) Addresses() []string {
	var out []string
	for _, c := range s.conns {
		out = append(out, c.LocalAddr().String())
	}
	return out
}

// Buffer gives what was asked for each socket, and what the kernel granted: it doubles the number that it accepts, for
// its own needs. With several sockets it is the smallest one.
func (s *Sockets) Buffer() (asked, got uint64) {
	for i, c := range s.conns {
		if g := uint64(memory(c).granted); i == 0 || g < got {
			got = g
		}
	}
	return uint64(s.asked), got
}

// Read gives every packet to f, until the context ends. Each socket has one reader, and f runs on all of them at once.
// What the kernel still holds stays there for the next flod.
func (s *Sockets) Read(ctx context.Context, f func(capture.Datagram)) error {
	var wait sync.WaitGroup
	errs := make([]error, len(s.conns))
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	told := make(chan struct{})
	context.AfterFunc(ctx, func() {
		defer close(told)
		for _, c := range s.conns {
			_ = c.SetReadDeadline(time.Unix(1, 0)) // now
		}
	})
	for i, c := range s.conns {
		wait.Go(func() {
			errs[i] = read(c, func() bool { return ctx.Err() == nil }, f)
			cancel() // a socket that broke ends flod, and systemd starts it again
		})
	}
	wait.Wait()
	cancel()
	<-told // nobody sets a deadline after this
	return errors.Join(errs...)
}

// Empty gives f what the kernel still holds from before a time. Call it after Read has ended.
func (s *Sockets) Empty(before time.Time, f func(capture.Datagram)) error {
	for _, c := range s.conns {
		// No deadline: on a busy host it is over before the read begins, and the socket then looks empty.
		_ = c.SetReadDeadline(time.Time{})
		late := false // routers never stop, so the socket may never be empty
		err := read(c, func() bool { return !late && waits(c) }, func(d capture.Datagram) {
			f(d)
			late = d.At.After(before)
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// read gives f one packet after another while more says so, or until a deadline.
func read(c *net.UDPConn, more func() bool, f func(capture.Datagram)) error {
	to, _ := netip.ParseAddrPort(c.LocalAddr().String())
	data, control := make([]byte, 1<<16), make([]byte, 128)
	for more() {
		n, extra, _, from, err := c.ReadMsgUDPAddrPort(data, control)
		if errors.Is(err, os.ErrDeadlineExceeded) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("reading from %s: %w", to, err)
		}
		f(capture.Datagram{At: arrival(control[:extra]), From: from, To: to, Data: data[:n]})
	}
	return nil
}

// Close closes the sockets. Those of systemd stay open there.
func (s *Sockets) Close() {
	for _, c := range s.conns {
		_ = c.Close()
	}
}
