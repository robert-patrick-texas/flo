package discover

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/audit"
	"github.com/robert-patrick-texas/flo/internal/settings"
	"github.com/robert-patrick-texas/flo/internal/snmp"
)

const (
	askers = 16 // routers asked at once

	// How much goes into one change of the settings. Few changes keep the list of versions short, and a small one does not keep
	// people waiting who save something.
	batchRouters    = 50
	batchInterfaces = 1000

	maxFailed = 100 // in a Result
)

// Result is what a job tells. Summary is for people.
type Result struct {
	Summary  string   `json:"summary"`
	Asked    int      `json:"asked"`
	Answered int      `json:"answered"`
	Found    int      `json:"interfaces"`
	Added    int      `json:"added"`
	Changed  int      `json:"changed"`
	Gone     int      `json:"gone"`      // flo had them, and the router has them no more
	LeftOut  int      `json:"left_out"`  // they have no name of their own
	Failed   []Failed `json:"failed"`    // the first 100
	NotAsked int      `json:"not_asked"` // of the failed ones: something was in the way, or they have another source
}

// Failed is a router without a good answer.
type Failed struct {
	Router  string `json:"router"`
	Problem string `json:"problem"` // and what to do
}

type answer struct {
	target
	at      time.Time
	said    *snmp.Answer // nil: see problem
	problem string
	asked   bool // else something was in the way, and no packet was sent
}

// discover asks the routers of a job, and stores what they say. It is safe to repeat.
func (s *Service) discover(ctx context.Context, input []byte, progress func(float64)) (any, error) {
	var in apitypes.Discover
	if err := json.Unmarshal(input, &in); err != nil {
		return nil, fmt.Errorf("the job does not say which routers to ask: %w", err)
	}
	if n := len(in.Routers); n == 0 || n > atOnce {
		return nil, fmt.Errorf("the job names %d routers, and flo asks 1 to %d in one job", n, atOnce)
	}
	list, err := s.targets(ctx, "r.id = ANY($1)", in.Routers)
	if err != nil {
		return nil, err
	}
	r := &Result{Failed: []Failed{}}
	var batch []answer
	done := 0
	for a := range each(ctx, list, askers, s.ask) {
		done++
		if batch = append(batch, a); enough(batch) {
			if err := s.save(ctx, batch, r); err != nil {
				return nil, err
			}
			batch = nil
		}
		progress(float64(done) / float64(len(list)))
	}
	if err := ctx.Err(); err != nil {
		return nil, err // an answer that did not come because flo stops is no fault of the router
	}
	if len(batch) > 0 {
		if err := s.save(ctx, batch, r); err != nil {
			return nil, err
		}
	}
	r.sum(list, len(in.Routers))
	return r, nil
}

func enough(batch []answer) bool {
	found := 0
	for _, a := range batch {
		if a.said != nil {
			found += len(a.said.Interfaces)
		}
	}
	return len(batch) >= batchRouters || found >= batchInterfaces
}

func (s *Service) ask(ctx context.Context, t target) answer {
	a := answer{target: t, at: time.Now().Truncate(time.Microsecond)} // as PostgreSQL keeps it
	if t.Source != "snmp" {
		a.problem = fmt.Sprintf("its interfaces come from the source %s, so flo does not ask it. Choose SNMP as the source first", t.Source)
		return a
	}
	how, err := s.how(&t)
	if err != nil {
		a.problem = err.Error()
		return a
	}
	a.asked = true
	if a.said, err = snmp.Interfaces(ctx, how); err != nil {
		a.problem = err.Error()
	}
	return a
}

// save stores a batch in one change. When it fails, each router goes by itself, so that one bad answer spoils no other.
func (s *Service) save(ctx context.Context, batch []answer, r *Result) error {
	part := &Result{}
	_, err := s.o.Settings.Change(ctx, audit.System, false, func(ctx context.Context, tx *settings.Tx) error {
		for i := range batch {
			if err := store(ctx, tx, &batch[i], part); err != nil {
				return err
			}
		}
		if part.Added+part.Changed+part.Gone > 0 {
			tx.Say("flo asked %s over SNMP: %d interfaces are new, %d changed, and %d are gone.", count(part.Answered, "router"), part.Added, part.Changed, part.Gone)
		}
		return nil
	})
	switch {
	case err == nil:
		r.add(part)
		return nil
	case ctx.Err() != nil:
		return ctx.Err()
	case len(batch) > 1:
		for i := range batch {
			if err := s.save(ctx, batch[i:i+1], r); err != nil {
				return err
			}
		}
		return nil
	case batch[0].said == nil: // even the failure cannot be stored: the database is away
		return fmt.Errorf("what flo learned of the routers cannot be stored: %w", err)
	}
	batch[0].said, batch[0].problem = nil, "the answer of the router cannot be stored: "+err.Error()
	return s.save(ctx, batch, r)
}

func count(n int, what string) string {
	if n == 1 {
		return "1 " + what
	}
	return fmt.Sprintf("%d %ss", n, what)
}

func (r *Result) add(part *Result) {
	r.Asked, r.Answered, r.NotAsked = r.Asked+part.Asked, r.Answered+part.Answered, r.NotAsked+part.NotAsked
	r.Found, r.Added, r.Changed, r.Gone, r.LeftOut = r.Found+part.Found, r.Added+part.Added, r.Changed+part.Changed, r.Gone+part.Gone, r.LeftOut+part.LeftOut
	r.Failed = append(r.Failed, part.Failed...)
}

// sum says in words what the job did with the routers that it was given.
func (r *Result) sum(list []target, given int) {
	what := count(r.Answered, "router")
	if len(list) == 1 {
		what = list[0].Name
	}
	var words []string
	say := func(format string, args ...any) { words = append(words, fmt.Sprintf(format, args...)) }
	if r.Answered > 0 {
		say("%s found on %s: %d new, %d changed.", count(r.Found, "interface"), what, r.Added, r.Changed)
	}
	if r.Gone > 0 {
		say("No longer there: %s.", count(r.Gone, "interface"))
	}
	if r.LeftOut > 0 {
		say("Left out: %s without a name of their own.", count(r.LeftOut, "interface"))
	}
	silent := len(r.Failed) - r.NotAsked
	switch {
	case len(r.Failed) == 1:
		say("%s: %s.", r.Failed[0].Router, r.Failed[0].Problem)
	case silent > 0:
		say("%s gave no answer that flo can use.", count(silent, "router"))
	}
	if r.NotAsked > 0 && len(r.Failed) > 1 {
		say("Not asked: %s. The list of failures says why.", count(r.NotAsked, "router"))
	}
	if gone := given - len(list); gone > 0 {
		say("Not asked, because disabled or deleted: %s.", count(gone, "router"))
	}
	r.Failed = r.Failed[:min(len(r.Failed), maxFailed)]
	r.Summary = strings.Join(words, " ")
}
