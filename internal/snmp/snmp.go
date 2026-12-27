// Package snmp asks one router over SNMP: for its interfaces with their addresses, and for their counters. It speaks v2c
// and v3, over IPv4 and IPv6, and only reads. Package discover says when to ask, and stores the answers.
//
// Half an answer is never given as a whole one: a table that stops with an error gives the error. Each error says what a
// person can do, and never holds a secret.
package snmp

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/gosnmp/gosnmp"
)

// Router says whom to ask, and how.
type Router struct {
	Address netip.Addr
	Port    uint16 // 0: 161
	Credential
	Timeout time.Duration // for one answer. flo asks twice more
}

// Credential has the words of the API: v2c with a community, or v3 with a user.
type Credential struct {
	Version, User, Level, AuthProtocol, PrivProtocol string
	Community, AuthSecret, PrivSecret                string
}

const (
	retries       = 2
	repetitions   = 25  // rows in one answer. A router sends fewer when they don't fit
	longCommunity = 127 // bytes: gosnmp writes the length into one byte
)

type session struct {
	client *gosnmp.GoSNMP
	router Router
	ear    *ear
}

// ear keeps the last packet that came. A router says without a signature that the signature of flo is wrong, and gosnmp then
// says only that the packet is not authentic. The packet itself has the reason.
type ear struct {
	net.Conn
	last []byte
}

func (e *ear) Read(b []byte) (int, error) {
	n, err := e.Conn.Read(b)
	e.last = append(e.last[:0], b[:n]...)
	return n, err
}

var usmStats = []byte{0x06, 0x0a, 0x2b, 6, 1, 6, 3, 15, 1, 1} // the front of usmStats, then the number of the counter

// reason is the number of the counter that the router reports: 1 level, 2 time, 3 user, 4 engine, 5 signature, 6 encryption.
func (e *ear) reason() byte {
	if at := bytes.Index(e.last, usmStats); at >= 0 && at+len(usmStats) < len(e.last) {
		return e.last[at+len(usmStats)]
	}
	return 0
}

// connect opens a socket of its own for each talk, so a router that restarted is met as new: v3 counts its restarts.
func connect(ctx context.Context, r Router) (*session, error) {
	if r.Port == 0 {
		r.Port = 161
	}
	c := &gosnmp.GoSNMP{Target: r.Address.String(), Port: r.Port, Context: ctx, Timeout: r.Timeout, Retries: retries, MaxOids: gosnmp.MaxOids}
	if err := r.apply(c); err != nil {
		return nil, err
	}
	if err := c.Connect(); errors.As(err, new(*net.OpError)) {
		return nil, (&session{c, r, &ear{}}).check(nil, err)
	} else if err != nil {
		return nil, fmt.Errorf("flo cannot use the credential of %s. Save it again, with its secrets", r.Address)
	}
	e := &ear{Conn: c.Conn}
	c.Conn = e
	return &session{c, r, e}, nil
}

func (s *session) close() { _ = s.client.Close() } // nothing is left to send

var authProtocols = map[string]gosnmp.SnmpV3AuthProtocol{"SHA": gosnmp.SHA, "SHA-256": gosnmp.SHA256, "SHA-512": gosnmp.SHA512}

// With SHA the key is too short for AES-256, and there are two ways to make it longer. This is the one of Cisco. With SHA-256
// and SHA-512 both ways give the same key.
var privProtocols = map[string]gosnmp.SnmpV3PrivProtocol{"AES": gosnmp.AES, "AES-256": gosnmp.AES256C}

func (c Credential) apply(g *gosnmp.GoSNMP) error {
	if c.Version == "v2c" {
		if len(c.Community) > longCommunity {
			return fmt.Errorf("the community is longer than %d characters, and flo cannot send it. Use a shorter one, or v3", longCommunity)
		}
		g.Version, g.Community = gosnmp.Version2c, c.Community
		return nil
	}
	p := &gosnmp.UsmSecurityParameters{UserName: c.User}
	g.Version, g.SecurityModel, g.SecurityParameters, g.MsgFlags = gosnmp.Version3, gosnmp.UserSecurityModel, p, gosnmp.NoAuthNoPriv
	if c.Version != "v3" {
		return fmt.Errorf("flo does not know the SNMP version %q", c.Version)
	}
	if c.Level == "noAuthNoPriv" {
		return nil
	}
	var known bool
	if p.AuthenticationProtocol, known = authProtocols[c.AuthProtocol]; !known {
		return fmt.Errorf("flo does not know the authentication protocol %q", c.AuthProtocol)
	}
	g.MsgFlags, p.AuthenticationPassphrase = gosnmp.AuthNoPriv, c.AuthSecret
	if c.Level == "authNoPriv" {
		return nil
	}
	if p.PrivacyProtocol, known = privProtocols[c.PrivProtocol]; !known {
		return fmt.Errorf("flo does not know the encryption protocol %q", c.PrivProtocol)
	}
	g.MsgFlags, p.PrivacyPassphrase = gosnmp.AuthPriv, c.PrivSecret
	return nil
}

// get asks for single values. One that the router does not have is missing from the map.
func (s *session) get(oids ...string) (map[string]gosnmp.SnmpPDU, error) {
	p, err := s.client.Get(oids)
	if err := s.check(p, err); err != nil {
		return nil, err
	}
	out := map[string]gosnmp.SnmpPDU{}
	for _, v := range p.Variables {
		if !missing(v) {
			out[v.Name] = v
		}
	}
	return out, nil
}

func missing(v gosnmp.SnmpPDU) bool {
	return v.Type == gosnmp.EndOfMibView || v.Type == gosnmp.NoSuchObject || v.Type == gosnmp.NoSuchInstance || v.Type == gosnmp.Null
}

// walk gives each row of one column: the numbers after root, and the value. The walk of gosnmp ends without a word when the
// router reports an error, and half a list of addresses would then stand for all of them.
func (s *session) walk(root string, most int, row func(index []uint32, v gosnmp.SnmpPDU)) error {
	last, before, rows := root, []uint32(nil), 0
	for {
		p, err := s.client.GetBulk([]string{last}, 0, repetitions)
		if err := s.check(p, err); err != nil {
			return err
		}
		for _, v := range p.Variables {
			rest, inside := strings.CutPrefix(v.Name, root+".")
			if missing(v) || !inside {
				return nil
			}
			index, err := numbers(rest)
			if err != nil || slices.Compare(index, before) <= 0 {
				return fmt.Errorf("%s gives its table %s in a wrong order, so flo cannot read it whole. Look for a newer software version of the router", s.router.Address, root)
			}
			if rows++; rows > most {
				return fmt.Errorf("%s has more than %d rows in the table %s, and flo reads no more", s.router.Address, most, root)
			}
			row(index, v)
			last, before = v.Name, index
		}
	}
}

func numbers(text string) ([]uint32, error) {
	parts := strings.Split(text, ".")
	out := make([]uint32, len(parts))
	for i, p := range parts {
		n, err := strconv.ParseUint(p, 10, 32)
		if err != nil {
			return nil, err
		}
		out[i] = uint32(n)
	}
	return out, nil
}

var errTooBig = errors.New("raise the largest size of an SNMP packet on the router")

// check says in plain words why there is no answer to use.
func (s *session) check(p *gosnmp.SnmpPacket, err error) error {
	who, ctx := s.router.Address, s.client.Context
	if errors.Is(err, context.DeadlineExceeded) {
		<-ctx.Done() // gosnmp says so a moment before
	}
	switch {
	case ctx.Err() != nil && errors.Is(context.Cause(ctx), errSlow):
		return fmt.Errorf("%s answers too slowly: flo stopped after %v", who, s.router.longest())
	case ctx.Err() != nil:
		return ctx.Err()
	case errors.Is(err, syscall.ECONNREFUSED):
		return fmt.Errorf("%s says that nothing listens for SNMP there. Turn SNMP on, or give flo another address to ask", who)
	case err != nil || p.PDUType != gosnmp.GetResponse:
		return s.router.refused(s.ear.reason(), err)
	case p.Error == gosnmp.NoAccess || p.Error == gosnmp.AuthorizationError:
		return fmt.Errorf("%s does not let this credential read its interfaces. Check its level, and give it a view with the tables ifTable, ifXTable and ipAddressTable", who)
	case p.Error == gosnmp.TooBig:
		return fmt.Errorf("%s has no room for its answer in one packet: %w", who, errTooBig)
	case p.Error != gosnmp.NoError:
		return fmt.Errorf("%s answers with the error %s", who, p.Error)
	case len(p.Variables) == 0:
		return fmt.Errorf("%s gives an empty answer", who)
	}
	return nil
}

// refused says why a router gave no answer, by the counter that it reported. Every account can read this, and only an admin the
// credential: so it names no user. Nor does it pass on what gosnmp says of a packet, because that holds the packet, with the
// community in it.
func (r Router) refused(reason byte, err error) error {
	var network *net.OpError
	switch {
	case reason == 1:
		return fmt.Errorf("%s does not allow the level of its credential for the user in it. Choose the level that the router has for that user", r.Address)
	case reason == 3:
		return fmt.Errorf("%s does not know the SNMP user of its credential. Add the user on the router, or correct the credential", r.Address)
	case reason == 5:
		return fmt.Errorf("%s refuses the authentication secret, or its protocol. Correct the credential", r.Address)
	case reason == 6:
		return fmt.Errorf("%s cannot decrypt what flo sends. Correct the encryption secret, or its protocol, in the credential", r.Address)
	case errors.Is(err, gosnmp.ErrMaxRetriesExceeded):
		return fmt.Errorf("%s did not answer: flo asked %d times and waited %v each time. Check that SNMP is on, that the router lets this server ask, and %s", r.Address, retries+1, r.Timeout, r.suspect())
	case err == nil || reason == 2 || reason == 4:
		return fmt.Errorf("%s does not take the time or the name that it gave for itself. Restart SNMP on the router", r.Address)
	case errors.As(err, &network):
		return fmt.Errorf("flo cannot send to %s. Look at the network of this server: %w", r.Address, network)
	default:
		return fmt.Errorf("%s sends an answer that flo cannot read. Check that SNMP itself answers at this address, or look for a newer software version of the router", r.Address)
	}
}

func (c Credential) suspect() string {
	if c.Version == "v2c" {
		return "the community: a router is silent when it is wrong"
	}
	return "the secrets of the credential: a router can be silent when one is wrong"
}

var errSlow = errors.New("too slow")

// longest is how long the talk with one router may take. A silent router must have the time for all questions: only then flo knows
// that it is silent.
func (r Router) longest() time.Duration { return max(2*time.Minute, (retries+2)*r.Timeout) }

func (r Router) limited(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeoutCause(ctx, r.longest(), errSlow)
}
