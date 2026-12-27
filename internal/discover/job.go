package discover

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"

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
	Failed   []Failed `json:"failed"` // the first 100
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
	found, done := 0, 0
	for a := range s.answers(ctx, list) {
		done++
		if a.said != nil {
			found += len(a.said.Interfaces)
		}
		if batch = append(batch, a); len(batch) == batchRouters || found >= batchInterfaces {
			if err := s.save(ctx, batch, r); err != nil {
				return nil, err
			}
			batch, found = nil, 0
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

// answers asks several routers at once. Its reader takes every answer, or ends ctx.
func (s *Service) answers(ctx context.Context, list []target) func(yield func(answer) bool) {
	return func(yield func(answer) bool) {
		ctx, stop := context.WithCancel(ctx)
		todo, out := make(chan target), make(chan answer)
		var all sync.WaitGroup
		for range min(askers, len(list)) {
			all.Go(func() {
				for t := range todo {
					a := s.ask(ctx, t)
					select {
					case out <- a:
					case <-ctx.Done():
					}
				}
			})
		}
		go func() {
			defer close(todo)
			for _, t := range list {
				select {
				case todo <- t:
				case <-ctx.Done():
					return
				}
			}
		}()
		go func() { all.Wait(); close(out) }()
		defer all.Wait()
		defer stop()
		for a := range out {
			if ctx.Err() != nil || !yield(a) {
				return
			}
		}
	}
}

func (s *Service) ask(ctx context.Context, t target) answer {
	a := answer{target: t, at: time.Now()}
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
		if part.Added+part.Changed > 0 {
			tx.Say("flo asked %s over SNMP: %d interfaces are new, and %d changed.", count(part.Answered, "router"), part.Added, part.Changed)
		}
		return nil
	})
	switch {
	case err == nil:
		r.Asked, r.Answered, r.Found, r.Added, r.Changed = r.Asked+part.Asked, r.Answered+part.Answered, r.Found+part.Found, r.Added+part.Added, r.Changed+part.Changed
		r.Failed = append(r.Failed, part.Failed...)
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

// store writes one answer, and starts the rebuild that a new number of an interface needs.
func store(ctx context.Context, tx *settings.Tx, a *answer, r *Result) error {
	var still bool
	err := tx.QueryRow(ctx, "SELECT interfaces_from = $2 FROM router WHERE id = $1 AND deleted_at IS NULL AND state = 'accepted'", a.ID, a.Source).Scan(&still)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && !still {
		return nil // it was changed or removed while flo asked it
	}
	if err != nil {
		return err
	}
	if a.asked {
		r.Asked++
		_, err := tx.Exec(ctx, `INSERT INTO router_asked AS a (router_id, at, failures) VALUES ($1, $2, $3)
			ON CONFLICT (router_id) DO UPDATE SET at = greatest(a.at, $2), failures = CASE WHEN $3 = 0 THEN 0 ELSE a.failures + 1 END`, a.ID, a.at, map[bool]int{true: 0, false: 1}[a.said != nil])
		if err != nil {
			return err
		}
	}
	if a.said == nil {
		r.Failed = append(r.Failed, Failed{a.Name, a.problem})
		if a.Source != "snmp" {
			return nil // whoever reads its source writes what is wrong there
		}
		return tx.Discovered(ctx, a.ID, a.problem)
	}
	r.Answered++
	r.Found += len(a.said.Interfaces)
	seen, since := a.said.Interfaces, a.since()
	for i := range seen {
		seen[i].Since = since
	}
	found, err := tx.Observe(ctx, a.ID, "snmp", seen)
	if err != nil {
		return err
	}
	r.Added, r.Changed = r.Added+found.Added, r.Changed+found.Changed
	if !found.RebuildFrom.IsZero() {
		if err := rebuild(ctx, tx, a, found.RebuildFrom); err != nil {
			return err
		}
	}
	return tx.Discovered(ctx, a.ID, "")
}

// since is the restart of the router when flo has not asked it since then: new numbers began there. Zero: it did not restart,
// so nobody knows when a number changed.
func (a *answer) since() time.Time {
	known := a.Good
	switch {
	case known.IsZero():
		known = a.Created
	case a.Failures == 0 && !a.Asked.IsZero():
		known = a.Asked // before the answer, and Good is after it
	}
	if up := a.said.At.Add(-a.said.Up); up.After(known) {
		return up
	}
	return time.Time{}
}

// late is when flod has the new settings for sure. Flows until then may carry the old marks.
const late = time.Minute

// rebuild counts the flows since a moment again: they came in under the old numbers.
func rebuild(ctx context.Context, tx *settings.Tx, a *answer, from time.Time) error {
	rows, err := tx.Query(ctx, "SELECT DISTINCT interface_id::bigint FROM interface_index WHERE router_id = $1 AND (upper_inf(valid) OR upper(valid) >= $2) ORDER BY 1", a.ID, from)
	if err != nil {
		return err
	}
	interfaces, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return err
	}
	to := time.Now().UTC().Add(late)
	id, err := tx.Enqueue(ctx, "rebuild", settings.RoleRebuild{Interfaces: interfaces,
		Rebuild: apitypes.Rebuild{Kind: apitypes.RebuildKindRole, From: from.UTC(), To: to, Reason: "New interface numbers on " + a.Name}}, "")
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, "UPDATE job SET run_at = $2 WHERE id = $1", id, to)
	return err
}

func count(n int, what string) string {
	if n == 1 {
		return "1 " + what
	}
	return fmt.Sprintf("%d %ss", n, what)
}

// sum says in words what the job did with the routers that it was given.
func (r *Result) sum(list []target, given int) {
	what := count(r.Answered, "router")
	if len(list) == 1 {
		what = list[0].Name
	}
	var words []string
	if r.Answered > 0 {
		words = append(words, fmt.Sprintf("%s found on %s: %d new, %d changed.", count(r.Found, "interface"), what, r.Added, r.Changed))
	}
	if len(r.Failed) == 1 {
		words = append(words, r.Failed[0].Router+": "+r.Failed[0].Problem+".")
	} else if len(r.Failed) > 1 {
		words = append(words, fmt.Sprintf("%d routers gave no answer that flo can use.", len(r.Failed)))
	}
	if gone := given - len(list); gone > 0 {
		words = append(words, fmt.Sprintf("Not asked, because disabled or deleted: %s.", count(gone, "router")))
	}
	r.Failed = r.Failed[:min(len(r.Failed), maxFailed)]
	r.Summary = strings.Join(words, " ")
}
