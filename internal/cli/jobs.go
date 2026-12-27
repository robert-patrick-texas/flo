package cli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/safetext"
)

// work is what flo-worker does while a command waits for it.
type work struct {
	name  string // such as "import 42"
	path  string // where flo-api says how it goes
	later string // where a person sees it later
}

// step is how far a work is.
type step int

const (
	waiting step = iota // or nobody can say whether it has begun
	running
	ended
)

// Limits of a wait. Nothing begins while flo-worker is stopped, and a person hears of it soon.
const (
	quiet        = 4 * time.Second
	longestStart = 30 * time.Minute
	longestWork  = 24 * time.Hour
)

// await asks again and again how a work goes, until it has ended. A wait that ends before says that the work goes on.
func await[T any](ctx context.Context, a *App, w work, of func(T) step) (T, error) {
	begin := time.Now()
	idle, told := begin, false
	for {
		x, err := do[T](ctx, a, http.MethodGet, w.path, nil)
		switch {
		case ctx.Err() != nil:
			return x, fmt.Errorf("you stopped waiting, and %s goes on. %s", w.name, w.later)
		case err != nil:
			return x, fmt.Errorf("nobody knows how %s goes: %w", w.name, err)
		}
		switch of(x) {
		case ended:
			return x, nil
		case running:
			idle = time.Now()
		case waiting:
			if !told && time.Since(idle) >= quiet {
				told = true
				fmt.Fprintf(a.Err, "flo waits for flo-worker: %s\n", w.name)
			}
		}
		if time.Since(idle) >= longestStart || time.Since(begin) >= longestWork {
			return x, fmt.Errorf("flo-worker is not done with %s, and flo waits no longer. Does it run? See systemctl status flo-worker on the server. %s", w.name, w.later)
		}
		pause := time.Second
		if time.Since(begin) > time.Minute {
			pause = 10 * time.Second // a work of hours needs no more
		}
		select {
		case <-ctx.Done(): // the next question says so
		case <-time.After(pause):
		}
	}
}

// job waits for a job, and tells on standard error how far it is. A job that does not end well is an error.
func (a *App) job(ctx context.Context, id int64) (apitypes.Job, error) {
	told := -1
	w := work{fmt.Sprintf("job %d", id), fmt.Sprintf("/jobs/%d", id), "The page Admin shows how far it is."}
	job, err := await(ctx, a, w, func(j apitypes.Job) step {
		switch j.State {
		case apitypes.JobStateWaiting:
			return waiting
		case apitypes.JobStateRunning:
			if tenth := int(j.Progress * 10); tenth > told {
				told = tenth
				fmt.Fprintf(a.Err, "Job %d: %d%% done\n", id, tenth*10)
			}
			return running
		}
		return ended
	})
	if err == nil && job.State != apitypes.JobStateDone {
		err = fmt.Errorf("job %d ended as %s. %s", id, job.State, job.Error)
	}
	return job, err
}

// finish waits for a job and prints how it ended.
func (a *App) finish(ctx context.Context, ref apitypes.JobRef) error {
	job, err := a.job(ctx, ref.JobId)
	if err != nil {
		return err
	}
	return a.Print(job, Table{Columns: []Column{{Name: "job"}, {Name: "state"}, {Name: "summary"}}, Rows: [][]any{{job.Id, string(job.State), job.Summary}}})
}

// yesFlag is --yes, and -y, of each command that asks.
func yesFlag(c *cobra.Command, to *bool) { c.Flags().BoolVarP(to, "yes", "y", false, "do not ask") }

// canAsk refuses a question that nobody would see: with --output for a program. look is what shows the change alone, such as
// "--plan or ".
func (a *App) canAsk(yes bool, look string) error {
	if a.people() || yes {
		return nil
	}
	return usage("give %s--yes with --output %s: nobody would see the question", look, a.format)
}

// agree asks before a change. Without a person at the other end nothing is read, and that is a no.
func (a *App) agree(ctx context.Context, yes bool, question string) error {
	if yes {
		return nil
	}
	fmt.Fprintf(a.Err, "%s [y/N] ", safetext.Line(question))
	typed := make(chan string, 1)
	go func() { // a read of a terminal does not end with ctx
		answer, _ := bufio.NewReader(io.LimitReader(a.In, 100)).ReadString('\n')
		typed <- answer
	}()
	var answer string
	select {
	case <-ctx.Done():
		fmt.Fprintln(a.Err)
		return errors.New("stopped at the question, and nothing is changed")
	case answer = <-typed:
	}
	switch strings.ToLower(strings.TrimSpace(answer)) {
	case "y", "yes":
		return nil
	}
	if !strings.HasSuffix(answer, "\n") {
		fmt.Fprintln(a.Err)
	}
	return errors.New("nothing is changed. To go on without a question, give --yes")
}
