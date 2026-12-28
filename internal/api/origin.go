package api

import (
	"context"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"syscall"

	"github.com/robert-patrick-texas/flo/internal/front"
	"github.com/robert-patrick-texas/flo/internal/model"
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

// originOf says where a request came from. X-Forwarded-For, -Proto and -Prefix count only from a proxy that flo
// trusts: anybody else could write there what he likes. The last address that is no proxy is that of the person. One that flo
// cannot read is not known: it is never that of the proxy, which may do more.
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
	o.below = front.Path(r.Header.Get(front.Header))
	protos := strings.Split(r.Header.Get("X-Forwarded-Proto"), ",")
	o.secure = o.secure || strings.EqualFold(strings.TrimSpace(protos[len(protos)-1]), "https")
	for _, text := range slices.Backward(strings.Split(strings.Join(r.Header.Values("X-Forwarded-For"), ","), ",")) {
		if text = strings.TrimSpace(text); text == "" {
			break // the proxy sends none: it asks for itself
		}
		if o.address = addressIn(text); !s.proxy(o.address) {
			break
		}
	}
	return o
}

// addressIn reads an address, as some proxies write it too: with a port, or in brackets. The zero address: it is none.
func addressIn(text string) netip.Addr {
	if at, err := netip.ParseAddrPort(text); err == nil {
		return model.PlainAddress(at.Addr())
	}
	a, _ := netip.ParseAddr(strings.Trim(text, "[]"))
	return model.PlainAddress(a)
}

func (s *Server) proxy(a netip.Addr) bool {
	return slices.ContainsFunc(s.proxies, func(p netip.Prefix) bool { return p.Contains(a) })
}
