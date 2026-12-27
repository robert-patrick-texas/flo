package api

import (
	"context"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"syscall"
)

type peerKey struct{}

// peer notes who is at the other end of the socket: the kernel says it, so nobody can claim to be root.
func (s *Server) peer(ctx context.Context, conn net.Conn) context.Context {
	unix, ok := conn.(*net.UnixConn)
	if !ok {
		return ctx
	}
	raw, err := unix.SyscallConn()
	if err != nil {
		return ctx
	}
	id := uint32(1<<32 - 1) // nobody
	_ = raw.Control(func(fd uintptr) {
		if c, err := syscall.GetsockoptUcred(int(fd), syscall.SOL_SOCKET, syscall.SO_PEERCRED); err == nil {
			id = c.Uid
		}
	})
	return context.WithValue(ctx, peerKey{}, id)
}

// originOf says where a request came from. X-Forwarded-For and X-Forwarded-Proto count only from a proxy that flo
// trusts: anybody else could write there what he likes. The last address that is no proxy is that of the person.
func (s *Server) originOf(r *http.Request) origin {
	if id, socket := r.Context().Value(peerKey{}).(uint32); socket {
		return origin{root: id == s.RootID}
	}
	o := origin{secure: r.TLS != nil}
	if at, err := netip.ParseAddrPort(r.RemoteAddr); err == nil {
		o.address = at.Addr().Unmap()
	}
	if !s.proxy(o.address) {
		return o
	}
	protos := strings.Split(r.Header.Get("X-Forwarded-Proto"), ",")
	o.secure = o.secure || strings.EqualFold(strings.TrimSpace(protos[len(protos)-1]), "https")
	for _, text := range slices.Backward(strings.Split(strings.Join(r.Header.Values("X-Forwarded-For"), ","), ",")) {
		a, err := netip.ParseAddr(strings.Trim(strings.TrimSpace(text), "[]"))
		if err != nil {
			break
		}
		if o.address = a.Unmap().WithZone(""); !s.proxy(o.address) {
			break
		}
	}
	return o
}

func (s *Server) proxy(a netip.Addr) bool {
	return slices.ContainsFunc(s.proxies, func(p netip.Prefix) bool { return p.Contains(a) })
}
