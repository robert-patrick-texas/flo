package spread

import (
	"bytes"
	"encoding/binary"
	"math"
	"math/bits"
	"slices"
	"sync"

	"github.com/robert-patrick-texas/flo/internal/model"
)

// The keys of the rows that flo-worker counts, and not flod: so they are not in Summaries. Each has the columns of its table, with the start of
// the step in seconds.
type (
	// Server is a row by server: contract/clickhouse/0505_servers.sql.
	Server struct {
		Time                     uint32
		Server                   uint32
		Direction                model.Direction
		Site, FarServer, FarSite uint32
		Category                 uint16
		Initiator                model.Initiator
	}
	// Pair is a row of who talked to whom: contract/clickhouse/0506_pairs.sql. Out is what the client sent, and In what it received. The table has
	// both in one row: a second row with the same key adds its columns there.
	Pair struct {
		Time           uint32
		Client, Server PairEnd
		Category       uint16
		Known          bool
		Direction      model.Direction
	}
	// PairEnd is one of the two hosts.
	PairEnd struct {
		Host            [16]byte // as flow stores it. A netip.Addr is larger, and millions of these are in the memory
		Site, Range, AS uint32
		Scope           model.Scope
		Class           model.Class
	}
	// Tunnel is a row of the outside of a VPN or a partner, in the same file.
	Tunnel struct {
		Time      uint32
		Tunnel    uint32
		Direction model.Direction
		Wrap      uint8
		IPVersion uint8
	}
)

// Ends is what the rows by server need of a counted record beside its time and its amounts. The server is 0 for an end that belongs to none.
type Ends struct {
	SrcServer, DstServer uint32
	SrcSite, DstSite     uint32
	Category             uint16
	Initiator            model.Initiator
}

// Sum adds up the rows of one such table. It has some parts, and each key is in one of them: so several goroutines can put together what several
// others have counted.
type Sum[K comparable] struct {
	from, to int64
	part     func(*K) uint64 // the same for the same key
	at       func(*K) *uint32
	parts    [sumParts]table[K]
}

const sumParts = 8

// newSum begins without a row. Only what lies in a time counts, in ms and with to not included: the parts of a record outside of it are left
// out. 0 and 0: all.
func newSum[K comparable](from, to int64, at func(*K) *uint32, part func(*K) uint64) *Sum[K] {
	if to == 0 {
		to = math.MaxInt64
	}
	s := &Sum[K]{from: from, to: to, at: at, part: part}
	for i := range s.parts {
		s.parts[i].index = map[K]int{}
	}
	return s
}

func (s *Sum[K]) add(k K, a model.Amount) { s.parts[s.part(&k)%sumParts].add(k, a) }

// over is Over for the time of the sum.
func (s *Sum[K]) over(from, to int64, total model.Amount, step int64, add func(at uint32, part model.Amount)) {
	Over(from, to, total, step, func(at int64, part model.Amount) {
		if at >= s.from && at < s.to {
			add(uint32(at/1000), part)
		}
	})
}

// Len is the number of rows.
func (s *Sum[K]) Len() (n int) {
	for i := range s.parts {
		n += len(s.parts[i].rows)
	}
	return n
}

// Rows gives the rows.
func (s *Sum[K]) Rows() (out []Row[K]) {
	out = make([]Row[K], 0, s.Len())
	for i := range s.parts {
		out = append(out, s.parts[i].rows...)
	}
	return out
}

// Together adds up what several have counted: the rows by their own steps, and with hours also those by the hour. No key stands twice in one of
// them. The sums are empty after that: they can be large.
func Together[K comparable](hourly bool, all ...*Sum[K]) (fine, byHour []Row[K]) {
	var parts [sumParts]struct{ fine, byHour []Row[K] }
	var work sync.WaitGroup
	for i := range parts {
		work.Go(func() {
			sum := &all[0].parts[i]
			for _, s := range all[1:] {
				for _, r := range s.parts[i].rows {
					sum.add(r.Key, r.Amount)
				}
				s.parts[i] = table[K]{}
			}
			if parts[i].fine = sum.rows; hourly {
				parts[i].byHour = hours(sum.rows, all[0].at)
			}
			*sum = table[K]{}
		})
	}
	work.Wait()
	var both [2][][]Row[K]
	for i := range parts {
		both[0], both[1] = append(both[0], parts[i].fine), append(both[1], parts[i].byHour)
	}
	return slices.Concat(both[0]...), slices.Concat(both[1]...)
}

// Servers adds up counted records by server, in steps of 5 minutes.
type Servers struct{ *Sum[Server] }

// NewServers begins without a row. See newSum.
func NewServers(from, to int64) Servers {
	return Servers{newSum(from, to, func(k *Server) *uint32 { return &k.Time }, func(k *Server) uint64 { return uint64(k.Server) })}
}

// Add spreads a record over time, as Over does. It gives one row for each end that has a server, and none for a record without one.
func (s Servers) Add(from, to int64, total model.Amount, e Ends) {
	if e.SrcServer == 0 && e.DstServer == 0 {
		return
	}
	s.over(from, to, total, Five, func(at uint32, part model.Amount) {
		k := Server{Time: at, Server: e.SrcServer, Direction: model.Out, Site: e.SrcSite, FarServer: e.DstServer, FarSite: e.DstSite, Category: e.Category, Initiator: e.Initiator}
		if k.Server != 0 {
			s.add(k, part)
		}
		if e.DstServer != 0 {
			k.Server, k.Direction, k.Site, k.FarServer, k.FarSite = e.DstServer, model.In, e.DstSite, e.SrcServer, e.SrcSite
			s.add(k, part)
		}
	})
}

// Pairs adds up counted records by their two hosts, in steps of an hour. Flows of a row is the number of records that have a part in it, also a part of
// 0 bytes: so the hosts of a row have met.
type Pairs struct{ *Sum[Pair] }

// NewPairs begins without a row. See newSum.
func NewPairs(from, to int64) Pairs {
	return Pairs{newSum(from, to, func(k *Pair) *uint32 { return &k.Time }, func(k *Pair) uint64 {
		h := uint64(0)
		for _, host := range []*[16]byte{&k.Client.Host, &k.Server.Host} {
			h = (h ^ binary.LittleEndian.Uint64(host[:8]) ^ bits.RotateLeft64(binary.LittleEndian.Uint64(host[8:]), 17)) * 0x9e3779b97f4a7c15
		}
		return h >> 40
	})}
}

// Add spreads a record over the hours. The client is the end that began. When nobody knows who did, it is the end with the lower address.
func (s Pairs) Add(from, to int64, total model.Amount, src, dst PairEnd, category uint16, began model.Initiator) {
	k := Pair{Client: src, Server: dst, Category: category, Known: began == model.BySource || began == model.ByDestination, Direction: model.Out}
	if began == model.ByDestination || !k.Known && bytes.Compare(dst.Host[:], src.Host[:]) < 0 {
		k.Client, k.Server, k.Direction = dst, src, model.In
	}
	s.over(from, to, total, Hour, func(at uint32, part model.Amount) {
		k.Time, part.Flows = at, 1
		s.add(k, part)
	})
}

// Tunnels adds up records seen outside the firewall by their tunnel, in steps of 5 minutes.
type Tunnels struct{ *Sum[Tunnel] }

// NewTunnels begins without a row. See newSum.
func NewTunnels(from, to int64) Tunnels {
	return Tunnels{newSum(from, to, func(k *Tunnel) *uint32 { return &k.Time }, func(k *Tunnel) uint64 { return uint64(k.Tunnel) })}
}

// Add spreads a record of a tunnel over time. The time of the key does not matter.
func (s Tunnels) Add(from, to int64, total model.Amount, k Tunnel) {
	s.over(from, to, total, Five, func(at uint32, part model.Amount) {
		k.Time = at
		s.add(k, part)
	})
}
