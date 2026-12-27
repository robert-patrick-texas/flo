package cli

import (
	"cmp"
	"fmt"
	"math"
	"net/http"
	"slices"
	"time"

	"github.com/spf13/cobra"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/format"
)

func init() {
	register(groupAsk, newCapacity)
	register(groupAsk, newUsual)
}

// placeFlags are the selectors that say where a circuit is. The others say nothing about a line as a whole.
var placeFlags = []string{"site", "region", "router", "interface", "circuit"}

func newCapacity(a *App) *cobra.Command {
	s := &scope{values: make([]string, len(selectors)), direction: "both", view: "interface"}
	limit, order := 0, "full"
	c := &cobra.Command{
		Use:   "capacity",
		Short: "Hold each circuit against its rate",
		Long: "Show how full each circuit is, each way by itself, how it grows, and when it will be full. The numbers come from the counters of the interface, or from flows where\n" +
			"those are not known. A percentage is the 95th percentile of means over 15 minutes, as a share of the rate.",
		Example: "  flo capacity\n  flo capacity --site S01 --last 24h\n  flo capacity --order soonest --limit 10\n  flo capacity --region West --last 30d -o csv",
		Args:    cobra.NoArgs,
		RunE: func(c *cobra.Command, _ []string) error {
			in, err := s.read(c.Context(), a)
			if err != nil {
				return err
			}
			answer, err := do[apitypes.CircuitUses](c.Context(), a, http.MethodPost, "/capacity/circuits", in.Focus)
			if err != nil {
				return err
			}
			return a.Print(answer, capacityTable(answer, in, order, limit))
		},
	}
	for i, x := range selectors {
		if slices.Contains(placeFlags, x.flag) {
			c.Flags().StringVar(&s.values[i], x.flag, "", x.about)
			offer(c, x.flag, suggestions(a, x.word))
		}
	}
	c.Flags().StringVar(&s.search, "search", "", "`text` as in the search box, such as \"role:wan -S01\"")
	s.period.flags(c, "7d")
	atMost(c, &limit, "limit", "circuits", 20, 2000)
	oneOf(c, &order, "order", "the `order` of the circuits (default full): the fullest, the first to be full, or the one that grows fastest", "full", "soonest", "grows")
	return c
}

// showLoad writes a share of the rate, with a mark where the pages have one.
func showLoad(v any) string {
	share := number(v)
	switch shown := math.Round(share*100) / 100; {
	case shown >= 0.95:
		return "▲ " + format.Percent(share)
	case shown >= 0.8:
		return "● " + format.Percent(share)
	}
	return format.Percent(share)
}

func capacityTable(answer apitypes.CircuitUses, in asked, order string, limit int) Table {
	rate := showAs(apitypes.MeasureBitsPerSecond)
	t := Table{Columns: []Column{{Name: "circuit"}, {Name: "site"}, {Name: "backup", Show: showYesNo}, {Name: "rate_in", Title: "RATE", Show: rate}, {Name: "rate_out", Data: true}, {Name: "in", Show: showLoad}, {Name: "out", Show: showLoad},
		{Name: "business_in", Show: showLoad}, {Name: "business_out", Show: showLoad}, {Name: "peak_in", Show: showLoad}, {Name: "peak_out", Show: showLoad}, {Name: "minutes_over_80_in", Title: "OVER 80% IN", Show: showMinutes}, {Name: "minutes_over_80_out", Title: "OUT", Show: showMinutes},
		{Name: "grows", Title: "IN 30 DAYS", Show: showChange}, {Name: "full_on"}, {Name: "covered", Show: showCovered}, {Name: "from_counters", Data: true}, {Name: "id", Data: true}}}
	list := slices.Clone(answer.Items)
	slices.SortStableFunc(list, func(a, b apitypes.CircuitUse) int {
		switch order {
		case "soonest":
			return cmp.Compare(orLast(a.FullOn), orLast(b.FullOn))
		case "grows":
			return cmp.Compare(orLowest(b.Grows), orLowest(a.Grows))
		}
		return 0 // flo-api gives the fullest first
	})
	for _, u := range list[:min(limit, len(list))] {
		share := func(v *float64, w apitypes.UseOneWay) any {
			if v == nil || w.Rate == 0 {
				return nil
			}
			return *v / float64(w.Rate)
		}
		var grows any
		if u.Grows != nil {
			grows = *u.Grows * 100
		}
		t.Rows = append(t.Rows, []any{u.Circuit.Name, u.Site.Name, u.Circuit.Backup, u.In.Rate, u.Out.Rate, share(u.In.P95, u.In), share(u.Out.P95, u.Out), share(u.In.BusinessP95, u.In), share(u.Out.BusinessP95, u.Out), share(u.In.Peak, u.In), share(u.Out.Peak, u.Out),
			known(u.In.MinutesOver80), known(u.Out.MinutesOver80), grows, known(u.FullOn), known(u.Coverage.Share), u.FromCounters, u.Circuit.Id})
	}
	in.view = "" // the note about records of routers says nothing about a counter
	t.Notes = in.notes(answer.Info)
	switch {
	case len(list) == 0:
		t.Notes = append(t.Notes, "No circuit fits. To see all of them: flo capacity")
	case len(list) > limit:
		t.Notes = append(t.Notes, fmt.Sprintf("These are %d of %s. Give a larger --limit.", limit, format.Plural(len(list), "circuit")))
	}
	return t
}

func orLast(day *string) string {
	if day == nil {
		return "9999"
	}
	return *day
}

func orLowest(v *float64) float64 {
	if v == nil {
		return math.Inf(-1)
	}
	return *v
}

func showMinutes(v any) string { return span(time.Duration(number(v)) * time.Minute) }

func showCovered(v any) string { return format.Partly(number(v)) }

func newUsual(a *App) *cobra.Command {
	s, measure := new(scope), "bits_per_second"
	c := &cobra.Command{
		Use:     "usual",
		Short:   "Hold each hour against the same hour of the last weeks",
		Long:    "Show the traffic of each hour beside its usual value: the median of the same hour and weekday in the 4 weeks before. Choose the traffic as for flo top.",
		Example: "  flo usual --site S01\n  flo usual --app backup --last 12h --direction out\n  flo usual --circuit \"S01 main\" --measure flows --period yesterday",
		Args:    cobra.NoArgs,
		RunE: func(c *cobra.Command, _ []string) error {
			if s.view != "counted" {
				return usage("flo usual takes no --view: it counts the traffic, or takes what a router saw when you name one")
			}
			in, err := s.read(c.Context(), a)
			if err != nil {
				return err
			}
			answer, err := do[apitypes.Usual](c.Context(), a, http.MethodPost, "/capacity/usual", apitypes.UsualQuery{Selection: in.Selection, Time: in.Time, Direction: apitypes.UsualQueryDirection(in.Direction), Measure: apitypes.Measure(measure)})
			if err != nil {
				return err
			}
			return a.Print(answer, usualTable(answer, in, apitypes.Measure(measure)))
		},
	}
	s.flags(a, c)
	_ = c.Flags().MarkHidden("view") // the flag is there
	c.Flags().Lookup("last").Usage = "`time` up to now, such as 6h or 7d (default 24h)"
	s.usual = "24h"
	oneOf(c, &measure, "measure", "the `measure` (default bits_per_second)", "bytes", "bits_per_second", "packets", "packets_per_second", "flows", "hosts")
	return c
}

func usualTable(answer apitypes.Usual, in asked, measure apitypes.Measure) Table {
	show := showAs(measure)
	t := Table{Columns: []Column{{Name: "time", Title: "HOUR", Show: showTime(in.zone)}, {Name: "value", Title: "NOW", Show: show}, {Name: "usual", Show: show}, {Name: "low", Show: show}, {Name: "high", Show: show}, {Name: "change_percent", Title: "CHANGE %", Show: showChange}}}
	at := func(list []*float64, i int) *float64 {
		if i < len(list) {
			return list[i]
		}
		return nil
	}
	for i, v := range answer.Value {
		usual := at(answer.Usual, i)
		var change any
		if v != nil && usual != nil && *usual > 0 {
			change = (*v - *usual) / *usual * 100
		}
		t.Rows = append(t.Rows, []any{answer.Start.Add(time.Duration(i) * time.Duration(answer.Step) * time.Second), known(v), known(usual), known(at(answer.Low, i)), known(at(answer.High, i)), change})
	}
	t.Notes = append(in.notes(answer.Info), fmt.Sprintf("Usual is the median of up to 4 earlier weeks. flo knows %s of them. LOW and HIGH are the lowest and the highest of these weeks.", format.Count(float64(answer.Weeks))))
	return t
}
