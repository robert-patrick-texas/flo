package query

import (
	"cmp"
	"context"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// thing is something that a person can name: what to type for it, and what to show.
type thing struct {
	id     string
	typed  string // a code, a slug or a name
	name   string
	detail string
}

// things lists what a field can name. Disabled things are not in it: they are found by ID only.
func (p *parser) things(field string) ([]thing, bool) {
	var out []thing
	add := func(id uint32, typed, name, detail string) {
		out = append(out, thing{itoa(id), typed, name, detail})
	}
	s := p.ix.s
	switch field {
	case "site":
		for _, x := range s.Sites {
			add(x.ID, x.Code, x.Code, x.Name)
		}
	case "region":
		for _, x := range s.Regions {
			add(x.ID, model.Slug(x.Name), x.Name, "")
		}
	case "label":
		for _, x := range s.Labels {
			if !x.Disabled {
				add(x.ID, x.Slug, x.Name, "")
			}
		}
	case "organization":
		for _, x := range s.Organizations {
			add(x.ID, x.Code, x.Name, x.Code)
		}
	case "group":
		for i := range s.Groups {
			if x := &s.Groups[i]; !x.Disabled && (p.v.Role.Allows(model.Operator) || !p.ix.restricted(x, 0)) {
				add(x.ID, x.Slug, x.Name, "")
			}
		}
	case "provider":
		for _, x := range s.Providers {
			add(x.Number, x.Slug, x.Name, "")
		}
	case "app":
		for _, x := range s.Categories {
			if !x.Disabled {
				add(uint32(x.ID), x.Slug, x.Name, "")
			}
		}
		add(uint32(model.Unclassified), "unclassified", "Unclassified", "")
	case "tag":
		for _, x := range s.Tags {
			if !x.Disabled && !x.Deleted {
				add(x.ID, x.Slug, x.Name, "")
			}
		}
	default:
		return p.lineThings(field)
	}
	return out, true
}

func (p *parser) lineThings(field string) ([]thing, bool) {
	var out []thing
	s := p.ix.s
	switch field {
	case "router":
		for _, x := range s.Routers {
			out = append(out, thing{itoa(x.ID), x.Name, x.Name, p.ix.ref("site", x.Site).Name})
		}
	case "interface":
		for _, x := range s.Interfaces {
			name, detail := p.ix.name("interface", x.ID)
			out = append(out, thing{itoa(x.ID), name, name, detail})
		}
	case "circuit":
		for _, x := range s.Circuits {
			out = append(out, thing{itoa(x.ID), x.Name, x.Name, x.Carrier})
		}
	case "carrier":
		for _, x := range p.ix.carriers {
			out = append(out, thing{x, x, x, ""})
		}
	case "server":
		r, err := p.servers()
		if err != nil {
			p.fault = err
			break
		}
		for _, x := range r.list {
			out = append(out, thing{itoa(x.Number), x.Slug, x.Name, ""})
		}
	default:
		return nil, false
	}
	return out, true
}

// find looks a name up. Upper and lower case are the same, and a name works as well as its slug.
func find(field string, list []thing, v string) (id, label string, err error) {
	for _, of := range []func(thing) string{func(t thing) string { return t.typed }, func(t thing) string { return t.name }} {
		for _, t := range list {
			if strings.EqualFold(of(t), v) {
				return t.id, strings.TrimSpace(t.name + " " + siteName(field, t.detail)), nil
			}
		}
	}
	m := "There is no " + strings.ToLower(titles[field]) + " " + v + "."
	if near := nearest(list, v); near != "" {
		m += " Did you mean " + near + "?"
	}
	return "", "", mistake(m)
}

func siteName(field, detail string) string {
	if field == "site" {
		return detail
	}
	return ""
}

// nearest gives the one that differs in the fewest letters, or "" when none is close.
func nearest(list []thing, v string) string {
	best, name := 1+min(2, len(v)/2), ""
	for _, t := range list {
		if d := distance(strings.ToLower(t.typed), strings.ToLower(v), best); d < best {
			best, name = d, t.typed
		}
	}
	return name
}

// distance is how many letters to change, add or take away. It stops at limit.
func distance(a, b string, limit int) int {
	if len(a)-len(b) >= limit || len(b)-len(a) >= limit {
		return limit
	}
	row := make([]int, len(b)+1)
	for j := range row {
		row[j] = j
	}
	for i := range len(a) {
		last := row[0]
		row[0] = i + 1
		for j := range len(b) {
			cost := last
			if a[i] != b[j] {
				cost++
			}
			last = row[j+1]
			row[j+1] = min(cost, row[j]+1, row[j+1]+1)
		}
	}
	return row[len(b)]
}

// namedFields are those whose things a word names without the field, after a site, a router and a host. All of them are offered too.
var namedFields = []string{"label", "app", "region", "group", "organization", "provider", "circuit", "tag", "server"}

// longName is of how many words a name can be that is typed without quotes.
const longName = 8

// phrase finds the longest name of several words that the text begins with. So "S01 backup" is the circuit of that name, as the box offers
// it, and not the site S01 and the application Backup. n is how many words it has. 0: there is none.
func (p *parser) phrase(words []word) (w word, n int) {
	if len(words) < 2 {
		return w, 0
	}
	if p.names == nil {
		p.names = map[string]string{}
		for _, field := range slices.Backward(namedFields) { // the first field wins
			list, _ := p.things(field)
			for _, t := range list {
				p.names[strings.ToLower(t.typed)], p.names[strings.ToLower(t.name)] = field, field
			}
		}
	}
	text := words[0].text
	for i, next := range words[1:min(len(words), longName)] {
		text += " " + next.text
		if field := p.names[strings.ToLower(text)]; field != "" {
			w, n = word{field + ":" + strings.ReplaceAll(text, ",", string(comma)), words[0].start, next.end}, i+2
		}
	}
	return w, n
}

// bare finds a word without a field: a site, a router or a host with exactly this name, then another thing with this name, then the hosts
// whose names begin with the word.
func (p *parser) bare(ctx context.Context, w string) (model.Term, string, error) {
	for _, field := range []string{"site", "router"} {
		if t, label, err := p.values(field, []string{w}); err == nil {
			return t, label, nil
		}
	}
	named := func() (t model.Term, label string, err error) {
		for _, field := range namedFields {
			if t, label, err = p.values(field, []string{w}); err == nil {
				break
			}
		}
		return t, label, err
	}
	if p.q.o.Directory != nil {
		found, known := p.hosts[w]
		if !known {
			var err error
			if found, err = p.q.hostsNamed(ctx, w); err != nil {
				return model.Term{}, "", err
			}
			p.hosts[w] = found
		}
		if len(found) > 0 {
			if t, label, err := named(); err == nil && !p.q.isHost(ctx, w, found) {
				return t, label, nil
			}
			t := model.Term{Field: "host"}
			for _, a := range found {
				t.Values = append(t.Values, a.String())
			}
			label := "Host " + w
			if len(found) > 1 {
				label = "Hosts " + w + "\u2026"
			}
			return t, label, nil
		}
	}
	if t, label, err := named(); err == nil {
		return t, label, nil
	}
	m := "flo does not know " + w + "."
	if strings.ContainsAny(w, "<>") {
		return model.Term{}, "", mistake(m + " Write a size or a duration by itself, such as >1GB, <10KB, >1h or <5s.")
	}
	sites, _ := p.things("site")
	as, isAS := strings.CutPrefix(strings.ToLower(w), "as")
	if _, err := strconv.ParseUint(as, 10, 32); err == nil && isAS {
		m += " For an AS number, write as:" + as + "."
	} else if err == nil {
		m += " For a port, write port:" + as + "."
	} else if near := nearest(sites, w); near != "" {
		m = "There is no site " + w + ". Did you mean " + near + "?"
	}
	return model.Term{}, "", mistake(m)
}

// isHost says that one of the hosts has exactly this name, with or without its domain.
func (q *Querier) isHost(ctx context.Context, w string, found []netip.Addr) bool {
	names, _ := q.names(ctx, found, nil)
	for _, name := range names {
		if first, _, _ := strings.Cut(name, "."); strings.EqualFold(name, w) || strings.EqualFold(first, w) {
			return true
		}
	}
	return false
}

const maxSuggestions = 20

// Suggest gives names for the last word of the text: those that begin with it come before those that hold it. Words before it
// that are in the name too belong to it: a suggestion says from which character on it takes the place of the text.
func (q *Querier) Suggest(ctx context.Context, v model.Viewer, text string) (*model.Suggestions, error) {
	p := q.parser(ctx, v)
	out := &model.Suggestions{Items: []apitypes.Suggestion{}}
	text, w := lastWord(text)
	last, minus := strings.CutPrefix(unmarked(w.text), "-")
	fields := []string{"site", "region", "app", "label", "group", "organization", "router", "provider", "circuit", "tag", "server"}
	name, begin, given := strings.Cut(last, ":")
	lead := ""
	if given {
		end, field, both := strings.Cut(strings.ToLower(name), ".")
		if !both {
			end, field = "", strings.ToLower(name)
		} else {
			lead = end + "."
		}
		if s, ok := short[field]; ok {
			field = s
		}
		if _, _, known := model.FindField(lead + field); !known {
			return out, nil // no such end, or a field that belongs to none
		}
		fields = []string{field}
	} else {
		begin = last
	}
	begin = strings.ToLower(begin)
	if begin == "" && !given {
		return out, nil
	}
	for _, first := range []bool{true, false} {
		for _, field := range fields {
			list, _ := p.things(field)
			for _, t := range list {
				typed, shown := strings.ToLower(t.typed), strings.ToLower(t.name)
				starts := strings.HasPrefix(typed, begin) || strings.HasPrefix(shown, begin)
				held := strings.Contains(shown, begin) || strings.Contains(strings.ToLower(t.detail), begin)
				if starts != first || (!starts && !held) || len(out.Items) == maxSuggestions {
					continue
				}
				start := w.start
				if !given && !minus {
					start = begins(text, shown+" "+strings.ToLower(siteName(field, t.detail)))
				}
				out.Items = append(out.Items, apitypes.Suggestion{Ref: apitypes.Ref{Kind: field, Id: t.id, Name: t.name, Detail: t.detail}, Text: lead + spelled(field) + ":" + quoted(t.typed), Start: int64(start)})
			}
		}
	}
	err := cmp.Or(p.suggestHosts(ctx, begin, given, int64(w.start), out), p.fault)
	slices.SortStableFunc(out.Items, func(a, b apitypes.Suggestion) int { return cmp.Compare(a.Start, b.Start) }) // the most words first
	for i := range out.Items {
		if minus {
			out.Items[i].Text = "-" + out.Items[i].Text // the page puts it in the place of the whole word
		}
	}
	return out, err
}

// lastWord gives the word that a person types now, and the text before it. It is empty after a space.
func lastWord(text string) (string, word) {
	words, typed := split(text), []rune(text)
	if len(words) == 0 || words[len(words)-1].end < len(typed) {
		return text, word{start: len(typed)}
	}
	w := words[len(words)-1]
	return string(typed[:w.start]), w
}

// begins gives where a name begins in the text before the last word: at its end, or as far back as each word is one of the name.
func begins(text, name string) int {
	words := strings.Fields(name)
	for {
		before := strings.TrimRight(text, " \t")
		from := strings.LastIndexAny(before, " \t") + 1
		if from == len(before) || !slices.Contains(words, strings.ToLower(before[from:])) {
			return utf8.RuneCountInString(text)
		}
		text = text[:from]
	}
}

// suggestHosts fills the room that is left with host names.
func (p *parser) suggestHosts(ctx context.Context, begin string, given bool, start int64, out *model.Suggestions) error {
	if given || p.q.o.Directory == nil || len(begin) < 3 || len(out.Items) >= maxSuggestions {
		return nil
	}
	found, err := p.q.hostsNamed(ctx, begin)
	if err != nil {
		return err
	}
	found = found[:min(len(found), maxSuggestions-len(out.Items))]
	names, _ := p.q.names(ctx, found, nil)
	for _, a := range found {
		if n := names[a]; n != "" {
			out.Items = append(out.Items, apitypes.Suggestion{Ref: apitypes.Ref{Kind: "host", Id: a.String(), Name: n, Detail: a.String()}, Text: a.String(), Start: start})
		}
	}
	return nil
}

func spelled(field string) string {
	if field == "organization" {
		return "org"
	}
	return field
}

// quoted writes a name as split reads it.
func quoted(s string) string {
	if strings.ContainsAny(s, " \t\n,\"") {
		return `"` + strings.ReplaceAll(s, `"`, `""`) + `"`
	}
	return s
}
