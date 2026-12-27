package discover

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/snmp"
)

const (
	readers = 32 // routers asked for counters at once
	longest = 3  // steps between two readings that still belong together
)

// port is an interface by the number that its router has for it now.
type port struct {
	router int64
	index  uint32
}

type reading struct {
	at time.Time // when the answer came, by the clock of the steps
	snmp.Count
}

// poll reads the counters of each interface with a circuit, and stores what they counted since the last reading. vakr gives
// those of its own routers, and SNMP is off for the others until they have a credential. A reading that could not be stored
// stays the last one, so the next step holds both.
func (s *Service) poll(ctx context.Context, at time.Time) error {
	began := time.Now()
	names, err := s.measured(ctx)
	if err != nil {
		return err
	}
	list, err := s.targets(ctx, "r.id = ANY($1) AND (r.interfaces_from = 'snmp' OR r.interfaces_from <> 'vakr' AND r.snmp_credential_id IS NOT NULL)", slices.Collect(maps.Keys(names)))
	if err != nil {
		return err
	}
	step := s.step()
	asking, stop := context.WithTimeoutCause(ctx, step*3/4, errLate) // the rest is for storing
	defer stop()
	var rows []model.InterfaceCounters
	next, stored := map[port]reading{}, map[port]reading{}
	for a := range each(asking, list, readers, func(ctx context.Context, t target) counted { return s.count(ctx, t, names[t.ID]) }) {
		s.say(&a.target, a.err)
		for index, name := range names[a.ID] {
			p := port{a.ID, index}
			before, had := s.readings[p]
			had = had && at.Sub(before.at) <= longest*step
			now, there := a.counts[index]
			came := at.Add(now.At.Sub(began))
			switch {
			case a.err != nil: // the router is away, and its counters go on
				if had {
					next[p] = before
				}
			case s.other(&a.target, p, name, now, there):
			case !had:
				next[p] = reading{came, now}
			default:
				row, ok := now.After(before.Count, came.Sub(before.at))
				if !ok {
					next[p] = reading{came, now}
					continue
				}
				row.Time, row.Router, row.Index = before.at.Unix(), uint32(p.router), p.index
				rows, next[p], stored[p] = append(rows, row), before, reading{came, now}
			}
		}
	}
	if err := ctx.Err(); err != nil && len(rows) == 0 {
		return err
	}
	if len(rows) > 0 {
		err = s.o.Counters.PutCounters(ctx, rows)
	}
	if err == nil {
		maps.Copy(next, stored)
	}
	s.readings = next
	maps.DeleteFunc(s.strange, func(p port, _ string) bool { return names[p.router][p.index] == "" })
	maps.DeleteFunc(s.trouble, func(router int64, _ string) bool { return names[router] == nil })
	return err
}

var (
	errLate = errors.New("flo had no time left to ask it, because other routers did not answer")
	errCut  = errors.New("it gave no answer in the time that was left before the next reading. Check that SNMP is on, that the router lets this server ask, and the credential. Or make snmp.timeout shorter")
)

// measured gives the interfaces with a circuit: the names by router and number.
func (s *Service) measured(ctx context.Context) (map[int64]map[uint32]string, error) {
	rows, err := s.o.DB.Query(ctx, `SELECT DISTINCT i.router_id, p.index, i.name FROM circuit x JOIN interface i ON i.id = x.interface_id
		JOIN interface_index p ON p.interface_id = i.id AND upper_inf(p.valid) WHERE x.deleted_at IS NULL AND i.deleted_at IS NULL`)
	if err != nil {
		return nil, fmt.Errorf("the circuits cannot be read: %w", err)
	}
	defer rows.Close()
	out := map[int64]map[uint32]string{}
	for rows.Next() {
		var router, index int64
		var name string
		if err := rows.Scan(&router, &index, &name); err != nil {
			return nil, err
		}
		if out[router] == nil {
			out[router] = map[uint32]string{}
		}
		out[router][uint32(index)] = name
	}
	return out, rows.Err()
}

type counted struct {
	target
	counts map[uint32]snmp.Count
	err    error
}

// count asks one router for the counters of its circuits.
func (s *Service) count(ctx context.Context, t target, names map[uint32]string) counted {
	c := counted{target: t}
	if ctx.Err() != nil {
		c.err = context.Cause(ctx)
		return c
	}
	how, err := s.how(&t)
	if err == nil {
		c.counts, err = snmp.Counters(ctx, how, slices.Sorted(maps.Keys(names)))
	}
	if ctx.Err() != nil {
		if err = context.Cause(ctx); errors.Is(err, errLate) {
			err = errCut
		}
	}
	c.err = err
	return c
}

// other says whether the number belongs to another interface than flo thinks, or to none. Then its counters are not those of
// the circuit. When the numbers come from SNMP, flo asks the router for them again. It also does when the router restarted.
func (s *Service) other(t *target, p port, name string, now snmp.Count, there bool) bool {
	if t.Source == "snmp" && there {
		if up := time.Now().Add(-now.Up); up.After(t.Asked) {
			s.learned(t.ID, up)
		}
	}
	if there && (now.Is(name) || name == fmt.Sprintf("ifIndex%d", p.index)) { // only flows named that one yet
		delete(s.strange, p)
		return false
	}
	if last, known := s.strange[p]; known && last == now.Name {
		return true
	}
	s.strange[p] = now.Name
	if t.Source == "snmp" {
		s.learned(t.ID, time.Now())
	}
	s.o.Log.Warn("the counters of a circuit are not read, because its interface has another number now, or none", "router", t.Name, "interface", name, "number", p.index, "the router calls that number", now.Name)
	return true
}

// say writes once that a router does not give its counters, and once that it does again.
func (s *Service) say(t *target, err error) {
	switch last, known := s.trouble[t.ID]; {
	case errors.Is(err, context.Canceled):
	case err != nil && err.Error() != last:
		s.trouble[t.ID] = err.Error()
		s.o.Log.Warn("a router does not give its counters", "router", t.Name, "error", strings.TrimSpace(err.Error()))
	case err == nil && known:
		delete(s.trouble, t.ID)
		s.o.Log.Info("a router gives its counters again", "router", t.Name)
	}
}
