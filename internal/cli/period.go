package cli

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/spf13/cobra"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// period is the time that a command asks about, as typed.
type period struct {
	last, day, from, to string
	usual               string // of --last, when nothing is typed
}

const timeForm = "2026-12-14, 2026-12-14T10:05 or 10:05"

func (p *period) flags(c *cobra.Command, usual string) {
	p.usual = usual
	about := "`time` up to now, such as 15m, 24h or 7d"
	if usual != "" {
		about += " (default " + usual + ")"
	}
	c.Flags().StringVar(&p.last, "last", "", about)
	oneOf(c, &p.day, "period", "a `day` in the time zone of flo", "today", "yesterday", "today-and-yesterday")
	c.Flags().StringVar(&p.from, "from", "", "start `time`, such as "+timeForm)
	c.Flags().StringVar(&p.to, "to", "", "end `time`, not included. A date is the start of that day (default now)")
}

// read gives the period in the form of the API, and its two ends.
func (p *period) read(ctx context.Context, a *App) (t apitypes.TimeRange, from, to time.Time, err error) {
	given := 0
	for _, s := range []string{p.last, p.day, p.from} {
		if s != "" {
			given++
		}
	}
	switch {
	case given > 1:
		return t, from, to, usage("give only one of --last, --period and --from")
	case p.to != "" && p.from == "":
		return t, from, to, usage("give --from with --to")
	case given == 0:
		t.Last = p.usual
	default:
		t.Last, t.Preset = p.last, apitypes.TimeRangePreset(p.day)
	}
	zone, err := a.zone(ctx)
	if err != nil {
		return t, from, to, err
	}
	if p.from != "" {
		if t.From, err = typedTime(p.from, a.clock(), zone); err != nil {
			return t, from, to, err
		}
	}
	if p.to != "" {
		if t.To, err = typedTime(p.to, a.clock(), zone); err != nil {
			return t, from, to, err
		}
	}
	if from, to, err = model.Resolve(t, a.clock(), zone); err != nil {
		return t, from, to, usage("%w", err)
	}
	return t, from.UTC(), to.UTC(), nil
}

// typedTime reads a time in the time zone of flo. A time without a date is the last time that the clock showed it.
func typedTime(s string, now time.Time, zone *time.Location) (time.Time, error) {
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t.UTC(), nil
	}
	for _, form := range []string{"2006-01-02T15:04:05", "2006-01-02T15:04", "2006-01-02 15:04:05", "2006-01-02 15:04"} {
		if t, err := time.ParseInLocation(form, s, zone); err == nil {
			return t.UTC(), nil
		}
	}
	if t, err := time.ParseInLocation(time.DateOnly, s, zone); err == nil {
		if t.Hour() == 23 { // the clocks skip this midnight: the day begins with the change
			_, t = t.ZoneBounds()
		}
		return t.UTC(), nil
	}
	for _, form := range []string{"15:04", "15:04:05"} {
		if t, err := time.Parse(form, s); err == nil {
			n := now.In(zone)
			at := func(day int) time.Time {
				return time.Date(n.Year(), n.Month(), day, t.Hour(), t.Minute(), t.Second(), 0, zone)
			}
			if today := at(n.Day()); !today.After(now) {
				return today.UTC(), nil
			}
			return at(n.Day() - 1).UTC(), nil
		}
	}
	return time.Time{}, usage("%q is not a time that flo reads. Write it such as %s", s, timeForm)
}

// oneOf is a flag that takes one of a few words. about has the name of the value in back quotes. The TAB key offers the words.
func oneOf(c *cobra.Command, to *string, name, about string, words ...string) {
	list := ""
	for i, w := range words {
		switch {
		case i > 0 && i == len(words)-1:
			list += " or "
		case i > 0:
			list += ", "
		}
		list += w
	}
	c.Flags().Func(name, about+": "+list, func(s string) error {
		for _, w := range words {
			if s == w {
				*to = s
				return nil
			}
		}
		return fmt.Errorf("must be %s", list)
	})
	offer(c, name, cobra.FixedCompletions(words, cobra.ShellCompDirectiveNoFileComp))
}

// offer sets what the TAB key offers for a flag. It fails only for a flag that is not there, and each test would show that.
func offer(c *cobra.Command, flag string, words cobra.CompletionFunc) {
	if err := c.RegisterFlagCompletionFunc(flag, words); err != nil {
		panic(err)
	}
}

// atMost is a flag with a number from 1 to a limit.
func atMost(c *cobra.Command, to *int, name, about string, usual, most int) {
	*to = usual
	c.Flags().Func(name, fmt.Sprintf("most `%s`, up to %d (default %d)", about, most, usual), func(s string) error {
		n, err := strconv.Atoi(s)
		if err != nil || n < 1 || n > most {
			return fmt.Errorf("must be a number from 1 to %d", most)
		}
		*to = n
		return nil
	})
}
