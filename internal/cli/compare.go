package cli

import (
	"time"

	"github.com/spf13/cobra"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
)

func init() { register(groupAsk, newCompare) }

func newCompare(a *App) *cobra.Command {
	r := &ranking{against: usual}
	c := &cobra.Command{
		Use:   "compare WHAT",
		Short: "Show what changed between two periods",
		Long:  "Compare a period with another one of the same length, and rank by the largest change.\n\n" + thingsHelp,
		Example: "  flo compare apps --site S01 --last 1h --with yesterday\n  flo compare hosts --circuit \"S01 main\" --from 10:00 --to 11:00 --with previous\n" +
			"  flo compare sites --from 2026-12-14 --to 2026-12-15 --with-from 2026-12-07 --with-to 2026-12-08",
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: cobra.FixedCompletions(thingWords(), cobra.ShellCompDirectiveNoFileComp),
	}
	r.flags(a, c, "change")
	c.RunE = func(c *cobra.Command, args []string) error { return r.run(c, a, args[0]) }
	return c
}

// others are the periods to compare with, in the words that people use.
var others = map[string]apitypes.CompareWith{"previous": apitypes.CompareWithPrevious, "yesterday": apitypes.CompareWithDayBefore, "last-week": apitypes.CompareWithWeekBefore}

// usual is the other period when nobody names one. The page Explore has the same rule (wayFor in compare.ts): two periods that share
// hours hide what grew.
const usual = "usual"

func usualFor(in asked) apitypes.CompareWith {
	from, to := in.ends[0].In(in.zone), in.ends[1]
	switch {
	case !to.After(from.AddDate(0, 0, 1)):
		return apitypes.CompareWithDayBefore
	case !to.After(from.AddDate(0, 0, 7)):
		return apitypes.CompareWithWeekBefore
	}
	return apitypes.CompareWithPrevious
}

// other gives the period to compare with. It must be as long as the first one: else the change is only that of the length.
func (r *ranking) other(c *cobra.Command, a *App, in asked) (apitypes.Compare, error) {
	switch {
	case r.withFrom == "" && r.against == usual:
		return apitypes.Compare{With: usualFor(in)}, nil
	case r.withFrom == "":
		return apitypes.Compare{With: others[r.against]}, nil
	}
	p := period{from: r.withFrom, to: r.withTo}
	t, from, to, err := p.read(c.Context(), a)
	if err != nil {
		return apitypes.Compare{}, err
	}
	if !sameLength(in.ends, [2]time.Time{from, to}, in.zone) {
		long := in.ends[1].Sub(in.ends[0])
		return apitypes.Compare{}, usage("the two periods must have the same length. The first has %s, and the other one %s. To compare with as much: --with-to %s",
			span(long.Round(time.Second)), span(to.Sub(from).Round(time.Second)), from.Add(long).In(in.zone).Format("2006-01-02T15:04:05"))
	}
	return apitypes.Compare{With: apitypes.CompareWithPeriod, Period: t}, nil
}
