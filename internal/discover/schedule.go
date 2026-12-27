package discover

import (
	"context"
	"strings"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/audit"
	"github.com/robert-patrick-texas/flo/internal/settings"
)

const (
	spread  = 30 * time.Minute // over which the daily questions are spread
	pause   = 15 * time.Minute // between two questions to one router that nobody asked for
	retries = 3                // after a question without an answer. Then the next day
	atOnce  = 1000             // routers of one job, as in the contract
)

// tick starts one job for all routers that are due. Those of a job that still waits or runs stay due, so the next tick finds
// them again, and jobs never pile up.
func (s *Service) tick(ctx context.Context, now time.Time) error {
	// Nothing but SNMP writes a problem there, so on a router with another source it is an old one.
	if _, err := s.o.DB.Exec(ctx, "UPDATE router SET discover_error = NULL WHERE interfaces_from <> 'snmp' AND discover_error IS NOT NULL"); err != nil {
		return err
	}
	list, err := s.targets(ctx, "r.interfaces_from = 'snmp'")
	if err != nil {
		return err
	}
	news := map[int64]time.Time{}
	var away error // the flow database: the daily questions go on without it
	if s.o.Events != nil && len(list) > 0 {
		if news, away = s.o.Events(ctx, now.Add(-24*time.Hour), now); news == nil {
			news = map[int64]time.Time{}
		}
	}
	s.mu.Lock()
	for id, at := range s.news {
		if at.After(news[id]) && !at.After(now) { // the clock was ahead then
			news[id] = at
		}
	}
	s.mu.Unlock()
	var due []int64
	blocked := map[int64]string{}
	for i := range list {
		t := &list[i]
		if _, err := s.how(t); err != nil {
			if t.Problem != err.Error() {
				blocked[t.ID] = err.Error()
			}
		} else if t.due(now, s.slot(t.ID, now), news[t.ID]) && len(due) < atOnce {
			due = append(due, t.ID)
		}
	}
	if len(due)+len(blocked) == 0 {
		return away
	}
	_, err = s.o.Settings.Change(ctx, audit.System, false, func(ctx context.Context, tx *settings.Tx) error {
		for id, problem := range blocked {
			if err := tx.Discovered(ctx, id, problem); err != nil {
				return err
			}
		}
		if len(due) == 0 {
			return nil
		}
		_, err := tx.Enqueue(ctx, Kind, apitypes.Discover{Routers: due}, "scheduled")
		return err
	})
	if err != nil {
		return err
	}
	return away
}

// due says whether to ask a router now. slot is its last daily turn, and news the last sign of other interface numbers.
func (t *target) due(now, slot, news time.Time) bool {
	switch {
	case t.Asked.IsZero(), t.Asked.After(now.Add(pause)): // the clock was ahead then
		return true
	case t.Problem != "" && !strings.HasPrefix(t.Problem, leftOut) && (t.Failures == 0 || t.Edited.After(t.Asked)): // what was in the way is gone, or someone corrected something
		return true
	case now.Sub(t.Asked) < pause:
		return false
	case t.Failures > 0 && t.Failures <= retries:
		return true
	default:
		return news.After(t.Asked) || slot.After(t.Asked)
	}
}

// slot is the last moment up to now when the router had its daily turn: the time of the option, and up to 30 minutes later.
func (s *Service) slot(router int64, now time.Time) time.Time {
	c := s.o.Config()
	at, _ := time.Parse("15:04", c.Text("snmp.discover_at")) // the catalogue allows only a time
	// Steps of the golden ratio spread neighboring numbers well.
	part := time.Duration(uint64(uint32(router)*2654435769)*uint64(spread/time.Second)>>32) * time.Second
	day := now.In(c.Zone())
	for back := 0; ; back++ {
		turn := time.Date(day.Year(), day.Month(), day.Day()-back, at.Hour(), at.Minute(), 0, 0, c.Zone()).Add(part)
		if !turn.After(now) {
			return turn
		}
	}
}
