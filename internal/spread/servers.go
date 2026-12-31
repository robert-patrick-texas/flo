package spread

import (
	"math"
	"sync"

	"github.com/robert-patrick-texas/flo/internal/model"
)

// Server is the key of a row by server, with the columns of contract/clickhouse/0505_servers.sql. flo-worker counts these, and not flod: so they
// are not in Summaries.
type Server struct {
	Time                     uint32
	Server                   uint32
	Direction                model.Direction
	Site, FarServer, FarSite uint32
	Category                 uint16
	Initiator                model.Initiator
}

// Ends is what the rows by server need of a counted record beside its time and its amounts. The server is 0 for an end that belongs to none.
type Ends struct {
	SrcServer, DstServer uint32
	SrcSite, DstSite     uint32
	Category             uint16
	Initiator            model.Initiator
}

// Servers adds up counted records by server, in steps of 5 minutes. It has some tables, and each server is in one of them: so several goroutines can
// put together what several others have counted.
type Servers struct {
	from, to int64
	parts    [serverParts]table[Server]
}

const serverParts = 8

// NewServers begins without a row. Only what lies in a time counts, in ms and with to not included: the parts of a record outside of it are left
// out. 0 and 0: all.
func NewServers(from, to int64) *Servers {
	if to == 0 {
		to = math.MaxInt64
	}
	s := &Servers{from: from, to: to}
	for i := range s.parts {
		s.parts[i].index = map[Server]int{}
	}
	return s
}

func (s *Servers) add(k Server, a model.Amount) { s.parts[k.Server%serverParts].add(k, a) }

// Add spreads a record over time, as Over does. It gives one row for each end that has a server, and none for a record without one.
func (s *Servers) Add(from, to int64, total model.Amount, e Ends) {
	if e.SrcServer == 0 && e.DstServer == 0 {
		return
	}
	Over(from, to, total, Five, func(at int64, part model.Amount) {
		if at < s.from || at >= s.to {
			return
		}
		k := Server{Time: uint32(at / 1000), Server: e.SrcServer, Direction: model.Out, Site: e.SrcSite, FarServer: e.DstServer, FarSite: e.DstSite, Category: e.Category, Initiator: e.Initiator}
		if k.Server != 0 {
			s.add(k, part)
		}
		if e.DstServer != 0 {
			k.Server, k.Direction, k.Site, k.FarServer, k.FarSite = e.DstServer, model.In, e.DstSite, e.SrcServer, e.SrcSite
			s.add(k, part)
		}
	})
}

// Len is the number of rows by 5 minutes.
func (s *Servers) Len() (n int) {
	for i := range s.parts {
		n += len(s.parts[i].rows)
	}
	return n
}

// Rows gives the rows by 5 minutes.
func (s *Servers) Rows() (fine []Row[Server]) {
	for i := range s.parts {
		fine = append(fine, s.parts[i].rows...)
	}
	return fine
}

// ServerRows puts together what several have counted: the rows by 5 minutes and those by the hour. No key stands twice in one of them.
func ServerRows(all ...*Servers) (fine, byHour []Row[Server]) {
	var parts [serverParts]struct{ fine, byHour []Row[Server] }
	var work sync.WaitGroup
	for i := range parts {
		work.Go(func() {
			sum := &all[0].parts[i]
			for _, s := range all[1:] {
				for _, r := range s.parts[i].rows {
					sum.add(r.Key, r.Amount)
				}
			}
			parts[i].fine, parts[i].byHour = sum.rows, hours(sum.rows, func(k *Server) *uint32 { return &k.Time })
		})
	}
	work.Wait()
	for _, p := range parts {
		fine, byHour = append(fine, p.fine...), append(byHour, p.byHour...)
	}
	return fine, byHour
}
