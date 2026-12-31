// Package alerts judges the alert rules, and tells people. flo-worker runs Check each minute: a rule opens one alert for one
// cause, says why, and closes it when the cause has ended. Webhook and syslog are off until an admin turns them on.
//
// Three things hold everywhere here:
//   - what is not known opens nothing and closes nothing. A router that is silent has not less traffic;
//   - a rule that everyone sees is judged as a read-only account, so its alerts cannot tell what is watched (D-26, D-32);
//   - a message that leaves the server about any other alert says only that there is one.
package alerts

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robert-patrick-texas/flo/internal/alerts/words"
	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/format"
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
	limits
}

// limits are how long the parts of a run may take. Together they are less than Every, so that the next run begins on time.
type limits struct {
	judging time.Duration // all rules together
	sending time.Duration // the time in which a message may still begin
	oneSend time.Duration
}

var usualLimits = limits{judging: 35 * time.Second, sending: 10 * time.Second, oneSend: 10 * time.Second}

// New makes an engine.
func New(o Options) *Engine {
	if o.Clock == nil {
		o.Clock = model.SystemClock{}
	}
	if o.Zone == nil {
		o.Zone = func() *time.Location { return time.UTC }
	}
	return &Engine{o: o, usual: map[usualKey]*float64{}, limits: usualLimits}
}

// Kinds gives the work of this package for the runner of jobs.
func (e *Engine) Kinds() map[string]model.JobFunc {
	return map[string]model.JobFunc{TestJob: func(ctx context.Context, _ []byte, _ func(float64)) (any, error) { return nil, e.sendTest(ctx) }}
}

// wouldTime is how long a person waits to hear what his rule finds.
const wouldTime = 10 * time.Second

// Would says how many alerts there are by a rule now, for the person who writes it, or why some of it is not known. It keeps nothing. The
// caller has checked that he may write one, so it asks as an operator.
func (e *Engine) Would(ctx context.Context, in apitypes.AlertRuleInput) (alerts int, problem string) {
	run, stop := context.WithTimeout(ctx, wouldTime)
	defer stop()
	r := &rule{kind: string(in.Kind), restricted: true, c: in.Content}
	f, err := e.judge(run, r, e.o.Clock.Now())
	if err != nil && run.Err() != nil {
		return 0, "It takes longer than " + format.Length(wouldTime) + " to find out."
	}
	if err != nil {
		return 0, problemWords(err)
	}
	return len(e.room(r, f)), f.problem
}

// Result says what one run did, for the log and the tests.
type Result struct {
	Rules, Opened, Closed, Sent int
	Problems                    int // rules that could not be judged. Each one says why on the page of the rules
}

// Check judges every rule once, and sends what waits.
func (e *Engine) Check(ctx context.Context) (*Result, error) {
	now := e.o.Clock.Now()
	res := &Result{}
	run, stop := context.WithTimeout(ctx, e.judging)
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

// What a rule says when the time of a run was over. Without a turn it keeps its place in the line. A rule that had most of the
// time goes to the end: otherwise it would come first again, and no other rule would ever be judged.
const (
	noTurn  = "There was no time left for this rule in the last minute. flo tries it first in the next one."
	tooSlow = "This rule takes longer than flo has for it in a minute, so nobody knows whether its cause is there. Choose less traffic for it."
)

// one judges a rule and keeps what it found. run ends before ctx: then the rule stays as it is until a later minute. An
// error is one of the settings database, and ends the run: any other one is the problem of the rule alone.
func (e *Engine) one(run, ctx context.Context, r *rule, now time.Time) (opened, closed int, problem string, err error) {
	if now.Sub(r.checked).Abs() < rest(r.kind) { // a check that lies far ahead is from a time when the clock was
		return 0, 0, "", nil
	}
	began := time.Now()
	f, err := e.judge(run, r, now)
	switch {
	case ctx.Err() != nil:
		return 0, 0, "", ctx.Err()
	case err != nil && run.Err() != nil && time.Since(began) >= e.judging/2:
		return 0, 0, tooSlow, e.note(ctx, r, now, time.Time{}, tooSlow)
	case err != nil && run.Err() != nil:
		return 0, 0, noTurn, e.note(ctx, r, model.Later(r.checked, time.Unix(0, 0)), time.Time{}, noTurn)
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
	key          string    // names it within the rule
	since        time.Time // when it began, as far as its rule can tell
	title, why   string
	more         func(context.Context) (string, error) // a further sentence that costs a question: asked once, when it opens
	outdated     func(more string) bool                // whether that sentence is no longer true, and is asked again. nil: never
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

// cannot adds why some of a rule is not known. Each reason stands there once.
func (f *found) cannot(why string) {
	if !strings.Contains(f.problem, why) {
		f.problem = sentences(f.problem, why)
	}
}

// judge gives what is wrong by one rule.
func (e *Engine) judge(ctx context.Context, r *rule, now time.Time) (*found, error) {
	f := &found{to: model.Known(now), hold: map[string]bool{}}
	if e.o.Settings.Current().Version == 0 { // without them no router is there, and every alert would seem to have ended
		return nil, apitypes.NotPossible("flo has no settings yet.", "Add a router first.")
	}
	if (r.kind == "traffic" || r.kind == "unusual") && !words.Judges(words.MeasureOf(&r.c)) {
		return nil, apitypes.NotPossible("flo judges a rate, or flows a minute, and this rule measures "+string(r.c.Measure)+".", "Give it a limit in another measure.")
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
	case "reached":
		err = e.reached(ctx, r, f)
	default:
		err = apitypes.NotPossible("This version of flo does not know rules of the kind "+r.kind+".", "Update flo.")
	}
	if err != nil {
		return nil, err
	}
	return f, nil
}

func sentences(parts ...string) string {
	return strings.Join(slices.DeleteFunc(parts, func(s string) bool { return s == "" }), " ")
}
