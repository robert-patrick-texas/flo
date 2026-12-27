package api

import (
	"context"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/robert-patrick-texas/flo/internal/alerts"
	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

func init() {
	add(func(s *Server) handlers { return handlers{"getLive": s.live.serve} })
}

const (
	liveEvery    = 5 * time.Second
	streamsOfOne = 10   // x-limits of the contract
	maxStreams   = 2000 // of everybody
	liveWrite    = 30 * time.Second
	eventsWait   = 128 // for a reader that is slow: all the jobs of one look, and more. What comes on top is dropped
)

// event is one line of the stream. for whom: everybody, those who may see restricted alerts or not, or one person.
type event struct {
	kind string
	data string
	may  func(model.Viewer) bool
}

// live tells the open pages what is new. One loop looks for all of them.
type live struct {
	s       *Server
	mu      sync.Mutex
	streams map[chan event]model.Viewer // to its reader
	ended   chan struct{}
	stop    sync.Once
	check   time.Duration // between two looks whether the person may still read

	newest  time.Time
	version uint32
	alerts  [2]int64 // open ones: for a reader, and for the others. -1: not known yet
	jobs    time.Time
}

func newLive(s *Server) *live {
	return &live{s: s, streams: map[chan event]model.Viewer{}, ended: make(chan struct{}), check: time.Minute, alerts: [2]int64{-1, -1}, jobs: s.Now()}
}

func (l *live) end() { l.stop.Do(func() { close(l.ended) }) }

func (l *live) join(who model.Viewer) (chan event, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	mine := 0
	for _, x := range l.streams {
		if x.Key == who.Key {
			mine++
		}
	}
	if mine >= streamsOfOne || len(l.streams) >= maxStreams {
		return nil, apitypes.Problem{Code: "too_many", Status: http.StatusTooManyRequests, Title: "You have too many open pages with live updates.", Next: "Close some of them. The others go on."}
	}
	to := make(chan event, eventsWait)
	l.streams[to] = who
	return to, nil
}

func (l *live) leave(to chan event) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.streams, to)
}

// know takes the rights that a reader has now.
func (l *live) know(to chan event, who model.Viewer) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.streams[to] = who
}

// tell gives an event to those who may see it. What is not for a reader takes no place in his queue.
func (l *live) tell(e event) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for to, who := range l.streams {
		if e.may != nil && !e.may(who) {
			continue
		}
		select {
		case to <- e:
		default:
		}
	}
}

// serve streams until the reader leaves, flo-api stops, or the session ends.
func (l *live) serve(c *call) (any, error) {
	to, err := l.join(c.who.Viewer)
	if err != nil {
		return nil, err
	}
	defer l.leave(to)
	out := http.NewResponseController(c.w)
	h := c.w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("X-Accel-Buffering", "no") // nginx passes each event on at once
	c.w.WriteHeader(http.StatusOK)
	write := func(text string) error {
		_ = out.SetWriteDeadline(time.Now().Add(liveWrite)) // a test has no connection
		if _, err := fmt.Fprint(c.w, text); err != nil {
			return err
		}
		return out.Flush()
	}
	if write(": flo\n\n") != nil {
		return sent{}, nil
	}
	check := time.NewTicker(l.check)
	defer check.Stop()
	for {
		select {
		case <-c.ctx().Done():
			return sent{}, nil
		case <-l.ended:
			return sent{}, nil
		case e := <-to:
			if write("event: "+e.kind+"\ndata: "+e.data+"\n\n") != nil {
				return sent{}, nil
			}
		case <-check.C:
			if l.s.admit(c) != nil || write(": \n\n") != nil { // it also keeps a proxy from closing a quiet stream
				return sent{}, nil
			}
			l.know(to, c.who.Viewer)
		}
	}
}

func (l *live) run(ctx context.Context) {
	tick := time.NewTicker(liveEvery)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		l.mu.Lock()
		readers := len(l.streams)
		l.mu.Unlock()
		if readers > 0 {
			l.look(ctx)
		}
	}
}

// look compares what there is with what the pages know. What does not answer says nothing new.
func (l *live) look(ctx context.Context) {
	ctx, stop := context.WithTimeout(ctx, liveEvery)
	defer stop()
	if at, err := l.s.Questions.Newest(ctx); err == nil && !at.IsZero() && !at.Equal(l.newest) { // it can go back too, when the clock was ahead
		l.newest = at
		l.tell(event{kind: "newest", data: fmt.Sprintf("{\"newest\":%q}", at.Format(time.RFC3339))})
	}
	if v := l.s.Settings.Current().Version; v != l.version {
		l.version = v
		l.tell(event{kind: "settings", data: fmt.Sprintf("{\"version\":%d}", v)})
	}
	if all, err := alerts.CountOpen(ctx, l.s.DB); err == nil {
		for i, n := range all {
			if n != l.alerts[i] {
				l.alerts[i] = n
				l.tell(event{kind: "alerts", data: fmt.Sprintf("{\"open\":%d}", n), may: func(v model.Viewer) bool { return v.Role.Allows(model.Operator) == (i == 1) }})
			}
		}
	}
	l.lookAtJobs(ctx)
}

// lookAtJobs tells an admin, and the person who began it, how a job goes.
func (l *live) lookAtJobs(ctx context.Context) {
	now := l.s.Now()
	rows, err := l.s.DB.Query(ctx, "SELECT id, state, progress, coalesce(created_by, 0) FROM job WHERE greatest(created_at, started_at, beat_at, ended_at) >= $1 ORDER BY id DESC LIMIT 100", l.jobs)
	if err != nil {
		return
	}
	defer rows.Close()
	for rows.Next() {
		var id, by int64
		var state string
		var progress float32
		if rows.Scan(&id, &state, &progress, &by) != nil {
			return
		}
		l.tell(event{kind: "job", data: fmt.Sprintf("{\"id\":%d,\"state\":%q,\"progress\":%.3f}", id, state, progress), may: func(v model.Viewer) bool {
			return v.Role == model.Admin || by != 0 && v.Account == by
		}})
	}
	if rows.Err() == nil {
		l.jobs = now.Add(-liveEvery) // a job can be written while this looked
	}
}
