package spool

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"slices"
	"sort"
	"time"

	"github.com/robert-patrick-texas/flo/internal/control"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// hold stops the delivery between two batches.
type hold struct {
	control.Hold
	granted bool
}

// allows says whether a feed may go on. A hold that is not granted yet lets a feed finish a batch that failed half way:
// a rebuild must never see half a batch.
func (h *hold) allows(f *feed) bool { return h == nil || (!h.granted && !f.sure) }

// Hold stops the delivery, so that a rebuild can replace a partition. See control.Collector. It waits for the batch that
// is on its way, until ctx ends.
func (s *Spool) Hold(ctx context.Context, limit time.Duration) (*control.Hold, error) {
	if limit <= 0 || limit > control.MaxHold {
		return nil, fmt.Errorf("a hold lasts %.0f minutes at most", control.MaxHold.Minutes())
	}
	s.mu.Lock()
	if s.hold != nil {
		defer s.mu.Unlock()
		return nil, fmt.Errorf("another job holds the delivery until %s: try again then", s.hold.Ends.UTC().Format(time.TimeOnly))
	}
	h := &hold{Hold: control.Hold{ID: rand.Text(), Ends: time.Now().Add(limit)}}
	s.hold = h
	s.mu.Unlock()
	err := s.until(ctx, func() bool {
		h.granted = !slices.ContainsFunc(s.feeds, func(f *feed) bool {
			_, waits := s.after(f.stored)
			return f.busy || (waits && !f.sure)
		})
		return h.granted
	})
	if err != nil || ctx.Err() != nil { // nobody would release it
		s.drop(h)
		return nil, errors.New("the flow database does not take flows now, and may have the last batch only in part: look at flo spool status, and try again later")
	}
	time.AfterFunc(time.Until(h.Ends), func() { s.drop(h) })
	out := h.Hold
	return &out, nil
}

func (s *Spool) drop(h *hold) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.hold == h {
		s.hold = nil
		s.tell()
	}
}

// Held says whether a hold is in force still.
func (s *Spool) Held(_ context.Context, id string) (*control.Hold, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.hold == nil || !s.hold.granted || s.hold.ID != id || !time.Now().Before(s.hold.Ends) {
		return nil, errors.New("this hold is over: change nothing more, and begin again with a new one")
	}
	out := s.hold.Hold
	return &out, nil
}

// Release ends a hold.
func (s *Spool) Release(ctx context.Context, id string) error {
	if _, err := s.Held(ctx, id); err != nil {
		return err
	}
	s.mu.Lock()
	h := s.hold
	s.mu.Unlock()
	if h != nil && h.ID == id {
		s.drop(h)
	}
	return nil
}

// Drain stores all that waits, and returns when nothing does. flod stops listening first. When ctx ends before, the
// error has the number of flows that still wait.
func (s *Spool) Drain(ctx context.Context) error {
	err := s.until(ctx, func() bool {
		if s.filling != nil && s.filling.frames > 0 {
			s.seal()
		}
		n := len(s.sealed)
		return (s.filling == nil || s.filling.frames == 0) && (n == 0 || s.everywhere() >= s.sealed[n-1].number)
	})
	if err == nil {
		return nil
	}
	what := "only measures of the routers"
	if n := s.Status().Records; n > 0 {
		what = fmt.Sprintf("%d flows", n)
	}
	return fmt.Errorf("%s still wait in the spool. They are safe there, and flod stores them after its next start", what)
}

// Replay moves every cursor back to the batch that was filled at a time. A batch that a table has is not stored in it
// again. So a replay fills only what is missing at the end of a table: it does not repair a hole in the middle.
func (s *Spool) Replay(_ context.Context, from time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.sealed) == 0 {
		return errors.New("the spool holds no batch")
	}
	if oldest := s.sealed[0].first; from.Before(oldest) {
		return fmt.Errorf("the oldest batch in the spool is from %s: ask for the last %s at most", oldest.UTC().Format(time.RFC3339), s.o.Clock.Now().Sub(oldest).Truncate(time.Second))
	}
	i := sort.Search(len(s.sealed), func(i int) bool { return !s.sealed[i].first.Before(from) })
	if i == len(s.sealed) || s.sealed[i].first.After(from) {
		i-- // it was filled at that time
	}
	for _, f := range s.feeds {
		if back := s.sealed[i].number - 1; back < f.stored {
			f.stored = back
			f.turn++
		}
	}
	s.tell()
	return nil
}

// waiting counts what a database has never had. What a replay sends again does not wait: it is searchable.
func (s *Spool) waiting() (out control.SpoolStatus) {
	all := s.next
	for _, f := range s.feeds {
		all = min(all, f.had)
	}
	entries := s.sealed[sort.Search(len(s.sealed), func(i int) bool { return s.sealed[i].number > all }):]
	if s.filling != nil {
		entries = append(slices.Clip(entries), s.filling.entry)
	}
	for _, e := range entries {
		if out.Records == 0 && e.records > 0 {
			out.Oldest = e.first
		}
		out.Bytes += uint64(e.bytes)
		out.Records += uint64(e.records)
	}
	return out
}

// Status is the state now, for flo spool status and for the measures of the collector.
func (s *Spool) Status() control.SpoolStatus {
	limit := s.o.Limits().Bytes
	s.mu.Lock()
	defer s.mu.Unlock()
	out := s.waiting()
	out.Limit, out.Batch, out.Again = uint64(limit), s.next-1, s.again
	if s.hold != nil && s.hold.granted {
		h := s.hold.Hold
		out.Hold = &h
	}
	for _, f := range s.feeds {
		out.Databases = append(out.Databases, control.Feed{Name: f.db.Name(), Stored: f.stored, Error: f.fault})
	}
	return out
}

// fault is something that a person should know, for a day.
type fault struct {
	text string
	at   time.Time
}

const (
	faultsStay = 24 * time.Hour
	maxFaults  = 20
)

// note writes a fault down, and logs it when it is new. blame does the same with an error.
func (s *Spool) note(text string) {
	known := false
	s.faults = slices.DeleteFunc(s.faults, func(f fault) bool {
		old := time.Since(f.at) > faultsStay
		known = known || (f.text == text && !old)
		return f.text == text || old
	})
	s.faults = append(s.faults, fault{text, time.Now()})
	s.faults = s.faults[max(0, len(s.faults)-maxFaults):]
	if !known {
		s.o.Log.Warn(text)
	}
}

func (s *Spool) blame(what string, err error) { s.note(fmt.Sprintf("%s: %v", what, err)) }

// Faults gives what is wrong now, and then what went wrong in the past day, for control.Status.
func (s *Spool) Faults() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	if s.refused != nil {
		out = append(out, s.refused.Error()+". New flows are given up and counted.")
	}
	for _, f := range s.feeds {
		if f.fault != "" {
			out = append(out, fmt.Sprintf("Flows wait in the spool for the flow database %s: %s", f.db.Name(), f.fault))
		}
		if f.untidy != "" {
			out = append(out, f.untidy)
		}
	}
	for _, f := range slices.Backward(s.faults) {
		if time.Since(f.at) <= faultsStay {
			out = append(out, f.text)
		}
	}
	return out
}

// measure adds up what the batches of the past minute took.
type measure struct {
	batches int
	write   time.Duration
	flows   int
	waited  float64 // from arrival to searchable, in ms, over all flows
	disk    Disk
}

func (m *measure) add(l *load, took time.Duration, now time.Time) {
	m.batches++
	m.write += took
	m.flows += l.flows
	m.waited += float64(l.flows)*float64(now.UnixMilli()) - l.arrival
}

// Measure fills in what the spool knows of a minute: what waits, the times of writing, and the disk of the flow database. The
// means are over the time since the last call.
func (s *Spool) Measure(m *model.CollectorMinute) {
	status := s.Status()
	s.mu.Lock()
	defer s.mu.Unlock()
	m.SpoolBytes, m.SpoolLimit, m.SpoolRecords = status.Bytes, status.Limit, status.Records
	if !status.Oldest.IsZero() {
		m.OldestMs = uint64(max(0, s.o.Clock.Now().Sub(status.Oldest).Milliseconds()))
	}
	if s.measure.batches > 0 {
		m.WriteMs = uint32(s.measure.write.Milliseconds() / int64(s.measure.batches))
	}
	if s.measure.flows > 0 {
		m.SearchableMs = uint32(max(0, s.measure.waited/float64(s.measure.flows)))
	}
	d := &s.measure.disk
	m.DiskUsed, m.DiskAll, m.LimitBy, m.LimitBytes, m.LimitUsed = d.Used, d.All, d.LimitBy, d.LimitBytes, d.LimitUsed
	m.RecordBytes, m.SummaryBytes, m.RecordDays = d.Records, d.Summaries, d.Days
	s.measure = measure{disk: s.measure.disk}
}
