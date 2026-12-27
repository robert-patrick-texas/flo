package cli

import (
	"context"
	"encoding/csv"
	"fmt"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/format"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// scope is what top, compare, flows and conversations ask about. Each flag becomes a word of the search box, and flo-api
// reads the words. So a name means the same here and on the web pages.
type scope struct {
	period
	values                  []string // one for each of selectors
	host, search, direction string
	view                    string
}

// selectors are the flags that name a thing, and the word of the search box for each.
var selectors = []struct{ flag, word, about string }{
	{"site", "site", "only these `sites`, by code, such as S01 or S01,S02"},
	{"region", "region", "only these `regions`"},
	{"app", "app", "only these `applications`, such as voice-and-video"},
	{"org", "organization", "only these `organizations`, by code"},
	{"label", "label", "only these `labels`"},
	{"group", "group", "only these traffic `groups` at the other end"},
	{"provider", "provider", "only these `providers`, such as microsoft-365"},
	{"tag", "tag", "only flows with these `tags`"},
	{"port", "port", "only these `ports`"},
	{"router", "router", "only what these `routers` saw"},
	{"interface", "interface", "only what crossed these `interfaces`, such as s01-wan-r01:Te0/0/0"},
	{"circuit", "circuit", "only what crossed these `circuits`"},
}

func (s *scope) flags(a *App, c *cobra.Command, views ...string) {
	f := c.Flags()
	s.values = make([]string, len(selectors))
	for i, x := range selectors {
		f.StringVar(&s.values[i], x.flag, "", x.about)
		offer(c, x.flag, suggestions(a, x.word))
	}
	f.StringVar(&s.host, "host", "", "only this `address`, prefix or host name")
	f.StringVar(&s.search, "search", "", "`text` as in the search box, such as \"far.site:DC1 port:445 -app:backup\"")
	s.period.flags(c, "1h")
	s.direction = "both"
	oneOf(c, &s.direction, "direction", "only one `way`, seen from the near end (default both)", "both", "in", "out")
	s.view = "counted"
	oneOf(c, &s.view, "view", "which `records` (default counted, or interface when you name a router)", append([]string{"counted", "interface", "outside"}, views...)...)
}

// text joins the flags to one search text.
func (s *scope) text() string {
	var words []string
	if s.host != "" {
		words = append(words, hostWord(s.host))
	}
	for i, x := range selectors {
		if s.values[i] != "" {
			words = append(words, x.word+":"+quoted(s.values[i]))
		}
	}
	if s.search != "" {
		words = append(words, s.search)
	}
	return strings.Join(words, " ")
}

func hostWord(host string) string {
	word, parts := "host:", namesOf(host)
	for _, part := range parts {
		if _, err := netip.ParseAddr(part); err == nil {
			continue
		}
		if _, err := netip.ParsePrefix(part); err != nil {
			return quoted(host) // a name: the search box knows it by itself
		}
		word = "address:"
	}
	return word + strings.Join(parts, ",")
}

// namesOf cuts typed names at the commas. A name that holds a comma has quotes around it, as in a CSV.
func namesOf(typed string) []string {
	r := csv.NewReader(strings.NewReader(typed))
	r.LazyQuotes, r.TrimLeadingSpace, r.FieldsPerRecord = true, true, -1
	lines, err := r.ReadAll()
	if err != nil {
		return []string{typed}
	}
	names := slices.Concat(lines...)
	for i := range names {
		names[i] = strings.TrimSpace(names[i])
	}
	return names
}

// quoted writes typed names as the search box reads them, with quotes around each one that needs them.
func quoted(typed string) string {
	names := namesOf(typed)
	for i, n := range names {
		if strings.ContainsAny(n, " \t,\"") {
			names[i] = `"` + strings.ReplaceAll(n, `"`, `""`) + `"`
		}
	}
	return strings.Join(names, ",")
}

// asked is a scope that flo-api understood.
type asked struct {
	apitypes.Focus
	view string
	zone *time.Location
	ends [2]time.Time // of the period, by the clock of this computer
}

func (s *scope) read(ctx context.Context, a *App) (asked, error) {
	out := asked{view: s.view}
	if strings.HasPrefix(s.host, "-") { // the search box would take it as "not", and answer about all others
		return out, usage("%s is not a host. To leave one out: --search \"-host:192.0.2.25\"", s.host)
	}
	var err error
	if out.Time, out.ends[0], out.ends[1], err = s.period.read(ctx, a); err != nil {
		return out, err
	}
	out.zone = a.tz
	out.Direction = apitypes.FocusDirection(s.direction)
	text := s.text()
	if text == "" {
		return out, nil
	}
	parsed, err := do[apitypes.Parsed](ctx, a, http.MethodPost, "/search/parse", apitypes.SearchText{Text: text})
	if err != nil {
		return out, err
	}
	if err := mistakesIn(text, parsed.Mistakes); err != nil {
		if slices.ContainsFunc(s.values, func(v string) bool { return strings.Contains(v, ",") }) {
			err = usage("%w\nA name that holds a comma needs quotes of its own: --label '\"Voice, Video\"'", err)
		}
		return out, err
	}
	if s.host != "" && len(parsed.Terms) > 0 {
		if _, f, _ := model.FindField(parsed.Terms[0].Field); f.Name != "host" && f.Name != "address" {
			return out, usage("%s is not a host: flo knows it as %s. Use the flag for that", s.host, parsed.Chips[0].Label)
		}
	}
	out.Selection = parsed.Terms
	if s.view == "counted" { // the word "all" is no view of a chart, and stays
		out.view = string(model.ViewFor(apitypes.QueryViewCounted, parsed.Terms))
	}
	return out, nil
}

// mistakesIn shows each word that means nothing. Without it, the answer would be about more than what was typed.
func mistakesIn(text string, found []apitypes.SearchMistake) error {
	if len(found) == 0 {
		return nil
	}
	letters := []rune(text)
	var lines []string
	for _, m := range found {
		from := min(max(0, int(m.Start)), len(letters))
		to := min(max(from, int(m.End)), len(letters))
		lines = append(lines, fmt.Sprintf("%s: %s", string(letters[from:to]), m.Message))
	}
	return usage("%s", strings.Join(lines, "\n"))
}

// namesRouter says that the selection holds a router or a part of one.
func (q asked) namesRouter() bool {
	return model.ViewFor(apitypes.QueryViewCounted, q.Selection) == apitypes.QueryViewInterface
}

// notes say what the numbers stand for, and how complete they are.
func (q asked) notes(i apitypes.Info) []string {
	newest := "No flow has come yet."
	if !i.Newest.IsZero() {
		newest = "The newest data is " + age(i.AgeSeconds) + " old."
	}
	out := []string{fmt.Sprintf("%s. Read from %s. %s", between(i.From, i.To, q.zone), source(i.Resolution), newest)}
	switch q.view {
	case "interface":
		out = append(out, "This is what the routers saw, counted or not. Never add it to a total of the enterprise.")
	case "outside":
		out = append(out, "This was seen outside the firewall, with translated addresses. Never add it to a total of the enterprise.")
	}
	if i.Demo {
		out = append(out, "The numbers belong to the demo network.")
	}
	return append(out, coverageNotes(i.Coverage, q.zone)...)
}

func between(from, to time.Time, zone *time.Location) string {
	at := showTime(zone)
	return fmt.Sprintf("From %s to %s (%s)", at(from), at(to), zone)
}

func source(r apitypes.InfoResolution) string {
	return map[apitypes.InfoResolution]string{apitypes.InfoResolutionRecords: "the flow records", apitypes.InfoResolutionMinute: "the summary by the minute",
		apitypes.InfoResolutionN5Minutes: "the summary by 5 minutes", apitypes.InfoResolutionHour: "the summary by the hour"}[r]
}

func age(seconds int64) string { return span(time.Duration(seconds) * time.Second) }

// maxSilent is how many silences a table names. A router can have several. The API gives mostSilent at most, and does not say more.
const (
	maxSilent  = 10
	mostSilent = 200
)

func coverageNotes(c apitypes.Coverage, zone *time.Location) []string {
	out := []string{format.Covered(c) + "."}
	if c.Lost > 0 {
		out = append(out, format.Percent(c.Lost)+" of the records were lost on the way to flo.")
	}
	at := showTime(zone)
	for _, s := range c.Silent[:min(len(c.Silent), maxSilent)] {
		line := fmt.Sprintf("%s (%s) has been silent since %s.", s.Router.Name, s.Site.Name, at(s.From))
		if !s.To.IsZero() {
			line = fmt.Sprintf("%s (%s) was silent from %s to %s.", s.Router.Name, s.Site.Name, at(s.From), at(s.To))
		}
		out = append(out, line)
	}
	if more := len(c.Silent) - maxSilent; more > 0 {
		orMore := map[bool]string{true: " or more"}[len(c.Silent) == mostSilent]
		out = append(out, "More silences that are not named here: "+format.Count(float64(more))+orMore+".")
	}
	return append(out, c.Notes...)
}

// suggestions gives the names of a kind that begin with what is typed, for the TAB key.
func suggestions(a *App, word string) cobra.CompletionFunc {
	return func(c *cobra.Command, _ []string, typed string) ([]string, cobra.ShellCompDirective) {
		none := cobra.ShellCompDirectiveNoFileComp
		ctx, stop := context.WithTimeout(c.Context(), 2*time.Second) // nobody waits longer for the TAB key
		defer stop()
		before, last := lastName(typed)
		found, err := do[apitypes.Suggestions](ctx, a, http.MethodPost, "/search/suggest", apitypes.SearchText{Text: word + ":" + last})
		if err != nil {
			return nil, none
		}
		var out []string
		for _, s := range found.Items {
			if _, name, ok := strings.Cut(s.Text, ":"); ok && s.Ref.Kind == word {
				if !strings.Contains(name, ",") { // with one, it keeps its quotes
					name = strings.Join(namesOf(name), "")
				}
				out = append(out, cobra.CompletionWithDesc(before+name, s.Ref.Detail))
			}
		}
		return slices.Compact(out), none
	}
}

// lastName cuts what is typed so far at the last comma that stands in no quotes: what is ready, and the name that begins.
func lastName(typed string) (before, last string) {
	at, open := 0, false
	for i, r := range typed {
		switch {
		case r == '"':
			open = !open
		case r == ',' && !open:
			at = i + 1
		}
	}
	return typed[:at], strings.Trim(typed[at:], `" `)
}
