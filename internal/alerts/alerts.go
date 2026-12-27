// Package alerts judges the alert rules, and tells people. flo-worker runs Check each minute: a rule opens one alert for one
// cause, says why, and closes it when the cause has ended. Webhook and syslog are off until an admin turns them on.
//
// Three things hold everywhere here:
//   - what is not known opens nothing and closes nothing. A router that is silent has not less traffic;
//   - a rule that everyone sees is judged as a read-only account, so its alerts cannot tell what is watched (D-26, P-17);
//   - a message that leaves the server about any other alert says only that there is one.
package alerts

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/ClickHouse/ch-go/chpool"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/query"
	"github.com/robert-patrick-texas/flo/internal/secret"
	"github.com/robert-patrick-texas/flo/internal/settings"
)

const (
	// Every is how often flo-worker runs Check. It is too often for a row in the table of jobs each time.
	Every = time.Minute
	// TestJob is the kind of the job that RequestTest adds.
	TestJob = "alerts-test"
)

// Options is what an Engine works with.
type Options struct {
	DB       *pgxpool.Pool // the settings database
	Flows    *chpool.Pool
	Query    *query.Querier
	Settings model.SettingsSource
	Channels func(context.Context) (*settings.Channels, error) // settings.Store has it
	Opener   *secret.Opener
	HTTP     *http.Client // with the proxy and the company certificate of the options network.*. nil: neither
	Address  string       // where people open flo, such as https://flo.example.com. "": a message has no link
	Clock    model.Clock
	Zone     func() *time.Location
}

// Engine judges the rules. One runs at a time.
type Engine struct {
	o     Options
	usual map[usualKey]*float64 // what was usual, for the rules of the kind unusual
}

// New makes an engine.
func New(o Options) *Engine {
	if o.Clock == nil {
		o.Clock = model.SystemClock{}
	}
	if o.Zone == nil {
		o.Zone = func() *time.Location { return time.UTC }
	}
	return &Engine{o: o, usual: map[usualKey]*float64{}}
}

// Jobs gives the work of this package for the runner of jobs.
func (e *Engine) Jobs() map[string]model.JobFunc {
	return map[string]model.JobFunc{TestJob: func(ctx context.Context, _ []byte, _ func(float64)) (any, error) { return nil, e.sendTest(ctx) }}
}

// Result says what one run did, for the log and the tests.
type Result struct {
	Rules, Opened, Closed, Sent int
	Problems                    int // rules that could not be judged. Each one says why on the page of the rules
}

// longest is how long one run may take, so that the next one begins on time. A rule that got no turn comes first then.
const longest = 50 * time.Second

// Check judges every rule once, and sends what waits.
func (e *Engine) Check(ctx context.Context) (*Result, error) {
	now := e.o.Clock.Now()
	res := &Result{}
	run, stop := context.WithTimeout(ctx, longest)
	defer stop()
	closed, err := e.closeUnwatched(ctx, now)
	if err != nil {
		return nil, err
	}
	res.Closed = closed
	rules, err := e.rules(ctx)
	if err != nil {
		return nil, err
	}
	res.Rules = len(rules)
	for _, r := range rules {
		opened, closed, problem, err := e.one(run, ctx, r, now)
		if err != nil {
			return res, err
		}
		res.Opened, res.Closed = res.Opened+opened, res.Closed+closed
		if problem != "" {
			res.Problems++
		}
	}
	res.Sent, err = e.deliver(ctx, now)
	return res, err
}

// one judges a rule and keeps what it found. run ends before ctx: then the rule stays as it is until the next minute. An
// error is one of the settings database, and ends the run: any other one is the problem of the rule alone.
func (e *Engine) one(run, ctx context.Context, r *rule, now time.Time) (opened, closed int, problem string, err error) {
	if r.kind == "fan-out" && now.Sub(r.checked) < fanEvery {
		return 0, 0, "", nil
	}
	f, err := e.judge(run, r, now)
	switch {
	case ctx.Err() != nil:
		return 0, 0, "", ctx.Err()
	case run.Err() != nil:
		problem = "There was no time left for this rule in the last minute. flo tries it first in the next one."
		return 0, 0, problem, e.note(ctx, r, later(r.checked, time.Unix(0, 0)), time.Time{}, problem) // it keeps its place in the line
	case err != nil:
		problem = problemWords(err)
		return 0, 0, problem, e.note(ctx, r, now, time.Time{}, problem)
	}
	if opened, closed, err = e.keep(run, ctx, r, f, now); err != nil {
		return 0, 0, "", err
	}
	return opened, closed, f.problem, e.note(ctx, r, now, f.to, f.problem)
}

// problemWords puts an error into words for the page. A text that is not a Problem goes to nobody: it can hold SQL.
func problemWords(err error) string {
	if p, ok := errors.AsType[apitypes.Problem](err); ok {
		return p.Text()
	}
	return "flo could not judge this rule. Look at journalctl -u flo-worker."
}

// cause is one thing that is wrong now.
type cause struct {
	key          string // names it within the rule
	title, why   string
	more         func(context.Context) (string, error) // a further sentence that costs a question: asked once, when it opens
	about        []apitypes.Ref
	page         string
	focus        apitypes.Focus // without a time
	value, limit float64
}

// found is what a rule gave. A cause that is open, and stands in neither list, has ended.
type found struct {
	to      time.Time // the end of the flows that were read
	causes  []cause   // the worst first
	hold    map[string]bool
	problem string // why some of it is not known, or ""
}

// judge gives what is wrong by one rule.
func (e *Engine) judge(ctx context.Context, r *rule, now time.Time) (*found, error) {
	f := &found{to: model.Settled(now), hold: map[string]bool{}}
	if e.o.Settings.Current().Version == 0 { // without them no router is there, and every alert would seem to have ended
		return nil, apitypes.NotPossible("flo has no settings yet.", "Add a router first.")
	}
	var err error
	switch r.kind {
	case "traffic":
		err = e.traffic(ctx, r, f)
	case "unusual":
		err = e.unusual(ctx, r, f)
	case "circuit":
		err = e.circuits(ctx, r, f)
	case "router":
		err = e.routers(ctx, r, f)
	case "contact":
		err = e.contacts(ctx, r, f)
	case "fan-out":
		err = e.fanOut(ctx, r, f)
	default:
		err = apitypes.NotPossible("This version of flo does not know rules of the kind "+r.kind+".", "Update flo.")
	}
	if err != nil {
		return nil, err
	}
	return f, nil
}

func later(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

func sentences(parts ...string) string {
	return strings.Join(slices.DeleteFunc(parts, func(s string) bool { return s == "" }), " ")
}
