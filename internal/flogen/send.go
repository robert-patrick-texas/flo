package flogen

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"syscall"
	"time"
)

// Sender sends the packets over UDP, each router from its own address.
type Sender struct {
	To   [2]netip.AddrPort // for NetFlow v9 and for IPFIX
	Rate int               // records a second at most. 0: no limit
	Live bool              // a packet waits for its time by the clock of this host

	Packets uint64        // that have left
	Records uint64        // in them, each one once
	Refused uint64        // packets that found nobody at the port. They are lost
	Late    time.Duration // while Live, in the seconds of Judged: the most that a packet left after its second was over
	Judged  [2]int64      // from and to. The first seconds make good for the late start, and all that is open ends in the last one

	conns map[*Router]*net.UDPConn
	free  time.Time // when the next packet may go
}

// maxCatchUp is the pause that the sender makes good at full speed: a late timer, or the time to make the traffic of the
// next second. At 250,000 records a second it is 3,000 packets in a row.
const maxCatchUp = 200 * time.Millisecond

// aheadBy is how many packets wait for their time at most: some 4 seconds at 250,000 records a second.
const aheadBy = 1 << 16

// Ahead sends in the background, so that the traffic of the next seconds is made while the packets of this one leave. One after the other takes
// longer than a second at 250,000 records a second. put gives a packet, and finish waits until all have left.
func (s *Sender) Ahead(ctx context.Context) (put func(Packet) error, finish func() error) {
	queue, ended := make(chan Packet, aheadBy), make(chan error, 1)
	ctx, stop := context.WithCancelCause(ctx)
	go func() {
		var err error
		for p := range queue {
			if err == nil {
				if err = s.Send(ctx, p); err != nil {
					stop(err)
				}
			}
		}
		ended <- err
	}()
	put = func(p Packet) error {
		select {
		case queue <- p:
			return nil
		case <-ctx.Done():
			return context.Cause(ctx)
		}
	}
	return put, func() error {
		close(queue)
		defer stop(nil)
		return <-ended
	}
}

// Send sends one packet, when its time has come.
func (s *Sender) Send(ctx context.Context, p Packet) error {
	c, err := s.conn(p.Router)
	if err != nil {
		return err
	}
	if err := s.wait(ctx, p); err != nil {
		return err
	}
	if late := time.Now().Unix() - p.Seconds; s.Live && late > 0 && !p.Copy {
		p.stamp(late)
	}
	_, err = c.Write(p.Data)
	if errors.Is(err, syscall.ECONNREFUSED) { // the answer to the packet before: this one has not left
		s.Refused++
		_, err = c.Write(p.Data)
	}
	if err != nil && !errors.Is(err, syscall.ECONNREFUSED) {
		return fmt.Errorf("a packet of %s cannot be sent: %w", p.Router.Name, err)
	}
	s.Packets++
	if !p.Copy {
		s.Records += uint64(p.Records)
	}
	return nil
}

// stamp says in the header of a packet that it leaves so many seconds later. A router writes there when it sends, and not when it wanted to:
// else flod takes the delay for a clock that is wrong. All that is open at the end leaves in one flood, which takes many seconds.
func (p Packet) stamp(late int64) {
	add := func(at int, by int64) {
		binary.BigEndian.PutUint32(p.Data[at:], binary.BigEndian.Uint32(p.Data[at:])+uint32(by))
	}
	if p.Router.format == 10 {
		add(4, late)
		return
	}
	add(4, late*1000) // for how long the router runs
	add(8, late)
}

// wait holds the rate. Packets go in small groups, because no timer is good enough for one.
func (s *Sender) wait(ctx context.Context, p Packet) error {
	now := time.Now()
	if at := time.Unix(p.Seconds, 0); s.Live && at.After(now) {
		if err := sleep(ctx, at.Sub(now)); err != nil {
			return err
		}
		now = time.Now()
	}
	if s.Live && p.Seconds >= s.Judged[0] && p.Seconds < s.Judged[1] {
		s.Late = max(s.Late, now.Sub(time.Unix(p.Seconds+1, 0)))
	}
	if s.Rate == 0 {
		return ctx.Err()
	}
	if late := now.Add(-maxCatchUp); s.free.Before(late) {
		s.free = late
	}
	if ahead := s.free.Sub(now); ahead > 2*time.Millisecond {
		if err := sleep(ctx, ahead); err != nil {
			return err
		}
	}
	s.free = s.free.Add(time.Duration(max(1, p.Records)) * time.Second / time.Duration(s.Rate))
	return nil
}

func sleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

func (s *Sender) conn(r *Router) (*net.UDPConn, error) {
	if c := s.conns[r]; c != nil {
		return c, nil
	}
	to := s.To[b2i(r.format == 10)]
	switch at := to.Addr().Unmap(); {
	case !at.Is4():
		return nil, fmt.Errorf("flogen sends over IPv4 only, and %s is no IPv4 address", to)
	case r.Address.IsLoopback() && !at.IsLoopback():
		return nil, fmt.Errorf("with --loopback, packets reach only this host: %s is another one. Leave --loopback out, or send to 127.0.0.1", to)
	}
	c, err := net.DialUDP("udp", net.UDPAddrFromAddrPort(netip.AddrPortFrom(r.Address, 0)), net.UDPAddrFromAddrPort(to))
	if err != nil {
		return nil, fmt.Errorf("this host cannot send as %s, the address of %s: add it to an interface, or use --loopback: %w", r.Address, r.Name, err)
	}
	if s.conns == nil {
		s.conns = map[*Router]*net.UDPConn{}
	}
	s.conns[r] = c
	return c, nil
}

// Close closes the sockets.
func (s *Sender) Close() {
	for _, c := range s.conns {
		_ = c.Close() // everything is sent
	}
}
