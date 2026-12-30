package cli

import (
	"net/http"
	"time"

	"github.com/spf13/cobra"

	"github.com/robert-patrick-texas/flo/internal/model"
)

// older holds the options of a command that removes for good what is older than a time.
type older struct {
	before, reason string
	dry, yes       bool
}

// flags adds the options. goes says what --before takes away.
func (o *older) flags(c *cobra.Command, goes string) {
	c.Flags().StringVar(&o.before, "before", "", "`time`, such as "+timeForm+". "+goes)
	c.Flags().StringVar(&o.reason, "reason", "", "`text` for the audit: why you do it")
	c.Flags().BoolVar(&o.dry, "dry-run", false, "only show what would go")
	yesFlag(c, &o.yes)
}

// removal is what such a command removes. T is the answer of flo-api, to the dry run and to the real one.
type removal[T any] struct {
	path, goes string
	body       func(before time.Time) any
	table      func(T) Table
	parts      func(T) string // what goes, for the question. Empty: nothing
	end        func(T) error  // tells what went
}

// removeOlder shows what would go, asks, and removes it.
func removeOlder[T any](c *cobra.Command, a *App, o older, r removal[T]) error {
	switch {
	case o.before == "":
		return usage("give --before: %s", r.goes)
	case o.reason == "" && !o.dry:
		return usage("give --reason: the audit keeps it. To look first, give --dry-run")
	}
	if err := a.canAsk(o.yes || o.dry, "--dry-run or "); err != nil {
		return err
	}
	zone, err := a.zone(c.Context())
	if err != nil {
		return err
	}
	before, ok := model.ReadMoment(o.before, a.clock(), zone)
	if !ok {
		return noTime(o.before)
	}
	ask := func(path string) (T, error) { return do[T](c.Context(), a, http.MethodPost, path, r.body(before)) }
	would, err := ask(r.path + "?dry_run=true")
	if err != nil {
		return err
	}
	t, parts := r.table(would), r.parts(would)
	if o.dry || parts == "" {
		t.Notes = append(t.Notes, "Nothing is changed.")
		return a.Print(would, t)
	}
	if a.people() {
		if err := a.show(t); err != nil {
			return err
		}
	}
	if err := a.agree(c.Context(), o.yes, "Remove "+parts+" for good?"); err != nil {
		return err
	}
	done, err := ask(r.path)
	if err != nil {
		return err
	}
	return r.end(done)
}
