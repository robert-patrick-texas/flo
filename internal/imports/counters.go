package imports

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"math"
	"net/url"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/robert-patrick-texas/flo/internal/model"
)

const (
	// CounterStep is the time of one value (R-10).
	CounterStep  = 5 * time.Minute
	counterDelay = 2 * time.Minute // vakr polls each minute, so a step is whole a little later
	CounterSteps = 2               // the last ones, so that a run that failed leaves no hole
	volumeAtOnce = 12              // interfaces in one question: the most that vakr takes
)

// Counters gives the work that reads the byte counters of each interface with a circuit from vakr. flo-worker does it each CounterStep. A
// step that is read twice replaces itself.
func (i *Imports) Counters(sink model.CounterSink, clock model.Clock) func(context.Context) error {
	return func(ctx context.Context) error { return i.counters(ctx, sink, clock.Now()) }
}

type metered struct {
	Router int64
	Device string
	Name   string
	Index  int64
	id     string // of the interface in vakr
}

func (i *Imports) counters(ctx context.Context, sink model.CounterSink, now time.Time) error {
	rows, err := i.o.DB.Query(ctx, `SELECT DISTINCT r.id, r.vakr_id, x.name, p.index FROM circuit c JOIN interface x ON x.id = c.interface_id JOIN router r ON r.id = x.router_id
		JOIN interface_index p ON p.interface_id = x.id AND upper_inf(p.valid)
		WHERE c.deleted_at IS NULL AND c.disabled_at IS NULL AND x.deleted_at IS NULL AND r.deleted_at IS NULL AND r.state = 'accepted' AND r.interfaces_from = 'vakr' AND r.vakr_id IS NOT NULL ORDER BY r.vakr_id, x.name`)
	if err != nil {
		return err
	}
	all, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (m metered, err error) {
		return m, row.Scan(&m.Router, &m.Device, &m.Name, &m.Index)
	})
	if err != nil || len(all) == 0 {
		return err // no interface with a circuit takes its counters from vakr
	}
	var id int64
	err = i.o.DB.QueryRow(ctx, "SELECT id FROM source WHERE kind = 'vakr' AND address <> '' AND deleted_at IS NULL AND disabled_at IS NULL ORDER BY id LIMIT 1").Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil // no such source is on
	}
	if err != nil {
		return err
	}
	s, err := i.source(ctx, id)
	if err != nil {
		return err
	}
	from, err := i.caller(*s)
	if err != nil {
		return err
	}
	known, err := nameInVakr(ctx, from, all)
	if err != nil {
		return err
	}
	last := now.Add(-counterDelay).Truncate(CounterStep)
	for step := range CounterSteps {
		begin := last.Add(-time.Duration(step+1) * CounterStep)
		for some := range slices.Chunk(known, volumeAtOnce) {
			out, err := volumes(ctx, from, some, begin)
			if err != nil {
				return err
			}
			if err := sink.PutCounters(ctx, out); err != nil {
				return fmt.Errorf("the counters cannot be stored: %w", err)
			}
		}
	}
	return nil
}

// nameInVakr finds the ID that each interface has in vakr. One that vakr does not know is left out.
func nameInVakr(ctx context.Context, from *caller, all []metered) (known []metered, err error) {
	ids, device := map[string]string{}, ""
	for _, m := range all {
		if m.Device != device {
			ports, err := vakrPorts(ctx, from, m.Device)
			if err != nil {
				return nil, err
			}
			device = m.Device
			clear(ids)
			for _, p := range ports {
				ids[nameKey(p.Ref.Name)] = p.Ref.ID
			}
		}
		if m.id = ids[nameKey(m.Name)]; m.id != "" {
			known = append(known, m)
		}
	}
	return known, nil
}

type volumeSide struct {
	Octets  *uint64 `json:"octets"`
	Minutes float64 `json:"measured_minutes"`
}

// volumes asks what some interfaces carried in one step. Each position of vakr polls by itself, and flo takes the one that measured
// for the longest time: they are never added up. An interface that nobody measured has no row.
func volumes(ctx context.Context, from *caller, some []metered, begin time.Time) (out []model.InterfaceCounters, err error) {
	query := url.Values{"start": {begin.UTC().Format(time.RFC3339)}, "end": {begin.Add(CounterStep).UTC().Format(time.RFC3339)}}
	byID := map[string]metered{}
	for _, m := range some {
		query.Add("interface", m.id)
		byID[m.id] = m
	}
	body, err := from.get(ctx, "/api/v1/interfaces/history/volume", query)
	if err != nil {
		return nil, err
	}
	var answer struct {
		Interfaces []struct {
			ID        string `json:"interface_id"`
			Positions []struct {
				In  volumeSide `json:"inbound"`
				Out volumeSide `json:"outbound"`
			} `json:"positions"`
		} `json:"interfaces"`
	}
	if err := json.Unmarshal(body, &answer); err != nil {
		return nil, fmt.Errorf("the answer of vakr about volumes is not what flo knows: %w", err)
	}
	for _, x := range answer.Interfaces {
		m, asked := byID[x.ID]
		c := model.InterfaceCounters{Time: begin.Unix(), Router: uint32(m.Router), Index: uint32(m.Index), Source: "vakr"}
		best := 0.0
		for _, p := range x.Positions {
			// Both directions come from one poll. Where they differ, the shorter time is the one that is true of both.
			if minutes := min(p.In.Minutes, p.Out.Minutes); minutes > best && p.In.Octets != nil && p.Out.Octets != nil {
				best, c.InBytes, c.OutBytes = minutes, p.In.Octets, p.Out.Octets
			}
		}
		if asked && best > 0 {
			c.Seconds = uint32(math.Round(best * 60))
			out = append(out, c)
		}
	}
	return out, nil
}
