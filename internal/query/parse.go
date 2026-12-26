package query

import (
	"context"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// Limits of the search box, as in contract/openapi/query.yaml.
const (
	maxText     = 500
	maxTerms    = 50
	maxMistakes = 20
)

// word is one part of the typed text, with its place counted in characters.
type word struct {
	text       string // without quotes
	start, end int
}

// comma stands for a comma inside quotes: it belongs to the name.
const comma = '\x01'

// split cuts text at spaces. Quotes hold a name with spaces together.
func split(text string) []word {
	var out []word
	var b strings.Builder
	start, quoted, open := 0, false, false
	flush := func(end int) {
		if open {
			out = append(out, word{b.String(), start, end})
		}
		b.Reset()
		open = false
	}
	at := 0
	for _, r := range text {
		switch {
		case r == '"':
			quoted = !quoted
			if !open {
				start, open = at, true
			}
		case !quoted && (r == ' ' || r == '\t' || r == '\n'):
			flush(at)
		default:
			if !open {
				start, open = at, true
			}
			if quoted && r == ',' {
				r = comma
			}
			b.WriteRune(r)
		}
		at++
	}
	flush(at)
	return out
}

// parser turns the words into terms, and keeps what it does not understand.
type parser struct {
	q   *Querier
	ix  *index
	v   model.Viewer
	out *model.Parsed
}

// mistake is a word that means nothing. It is never left out without a word about it.
type mistake string

func (m mistake) Error() string { return string(m) }

// Parse reads the text of the search box: contract/query.md, "The search box".
func (q *Querier) Parse(ctx context.Context, v model.Viewer, text string) (*model.Parsed, error) {
	p := &parser{q: q, ix: q.current(), v: v, out: &model.Parsed{Terms: []model.Term{}, Chips: []apitypes.Chip{}, Mistakes: []apitypes.SearchMistake{}}}
	if utf8.RuneCountInString(text) > maxText {
		return nil, invalid("The search text is too long.", "Use "+itoa(maxText)+" characters at most.")
	}
	words := split(text)
	for i := 0; i < len(words); i++ {
		w := words[i]
		if i+1 < len(words) {
			switch lower := strings.ToLower(w.text); {
			case lower == "port" || lower == "-port" || w.text == ">" || w.text == "<": // the next word belongs to it
				join := ""
				if strings.HasSuffix(lower, "port") {
					join = ":"
				}
				w = word{w.text + join + words[i+1].text, w.start, words[i+1].end}
				i++
			case w.text == "<->" || w.text == "\u2194":
				continue // both ends are terms of their own: only traffic between the two has both
			}
		}
		terms, chips, err := p.word(ctx, w.text)
		if m, ok := err.(mistake); ok {
			if len(p.out.Mistakes) < maxMistakes {
				p.out.Mistakes = append(p.out.Mistakes, apitypes.SearchMistake{Start: int64(w.start), End: int64(w.end), Message: string(m)})
			}
			continue
		}
		if err != nil {
			return nil, err
		}
		if len(p.out.Terms)+len(terms) > maxTerms {
			return nil, invalid("The search has too many parts.", "Use "+itoa(maxTerms)+" at most.")
		}
		p.out.Terms, p.out.Chips = append(p.out.Terms, terms...), append(p.out.Chips, chips...)
	}
	return p.out, nil
}

// word reads one word. It gives one term, or an error of the type mistake.
func (p *parser) word(ctx context.Context, text string) ([]model.Term, []apitypes.Chip, error) {
	body, no := strings.CutPrefix(text, "-")
	if body == "" {
		return nil, nil, mistake("This is not a word that flo knows.")
	}
	t, label, err := p.meaning(ctx, body)
	if err != nil {
		return nil, nil, err
	}
	c := apitypes.Chip{Field: t.Field, Label: label, Restricted: p.restricted(t)}
	if no {
		if t.Op != "" {
			return nil, nil, mistake("A size cannot be turned around. Use < in place of >.")
		}
		t.Op, c.Label = apitypes.TermOpNot, "Not "+c.Label
	}
	return []model.Term{t}, []apitypes.Chip{c}, nil
}

func (p *parser) restricted(t model.Term) bool {
	_, f, _ := model.FindField(t.Field)
	return slices.ContainsFunc(t.Values, func(v string) bool {
		n, _ := strconv.ParseUint(v, 10, 32)
		r := p.ix.ranges[uint32(n)]
		return f.Name == "class" && (v == "threat" || v == "watched") || f.Name == "range" && r != nil && r.Class.Restricted()
	})
}

var classes = []string{"threat", "watched", "extranet", "internal", "internet"}

func (p *parser) meaning(ctx context.Context, w string) (model.Term, string, error) {
	lower := strings.ToLower(w)
	switch {
	case w[0] == '>' || w[0] == '<':
		return size(w)
	case slices.Contains(classes, lower):
		return p.values("class", []string{lower})
	}
	if a, err := netip.ParseAddr(w); err == nil && a.Zone() == "" {
		return model.Term{Field: "host", Values: []string{a.Unmap().String()}}, a.Unmap().String(), nil
	}
	if x, err := netip.ParsePrefix(w); err == nil {
		return model.Term{Field: "address", Values: []string{x.Masked().String()}}, x.Masked().String(), nil
	}
	if name, _, both := strings.Cut(lower, "/"); both {
		if n, ok := protocolNumber(name); ok && hasPorts(n) {
			return p.values("service", []string{lower})
		}
	} else if n, ok := protocolNumber(lower); ok && protocols[n] != "" && !strings.ContainsAny(lower[:1], "0123456789") {
		return p.values("protocol", []string{lower})
	}
	if field, rest, found := strings.Cut(w, ":"); found {
		return p.values(strings.ToLower(field), splitValues(rest))
	}
	return p.bare(ctx, w)
}

func splitValues(s string) []string {
	list := slices.DeleteFunc(strings.Split(s, ","), func(v string) bool { return v == "" })
	for i := range list {
		list[i] = strings.ReplaceAll(list[i], string(comma), ",")
	}
	return list
}

// size reads >1GB, <10KB, >1h and <5s.
func size(w string) (model.Term, string, error) {
	digits := strings.TrimLeft(w[1:], "0123456789.")
	n, err := strconv.ParseFloat(w[1:len(w)-len(digits)], 64)
	units := map[string]struct {
		field string
		times float64
	}{"b": {"bytes", 1}, "kb": {"bytes", 1e3}, "mb": {"bytes", 1e6}, "gb": {"bytes", 1e9}, "tb": {"bytes", 1e12}, "pb": {"bytes", 1e15},
		"s": {"seconds", 1}, "m": {"seconds", 60}, "h": {"seconds", 3600}, "d": {"seconds", 86400}}
	u, ok := units[strings.ToLower(digits)]
	if err != nil || !ok || n*u.times >= 1<<63 {
		return model.Term{}, "", mistake("Write a size or a time with its unit, such as >1GB or >5m.")
	}
	op, says := apitypes.TermOpOver, "Over "
	if w[0] == '<' {
		op, says = apitypes.TermOpUnder, "Under "
	}
	return model.Term{Field: u.field, Op: op, Values: []string{strconv.FormatUint(uint64(n*u.times), 10)}}, says + w[1:], nil
}

// names of fields that are shorter than the ones in the API.
var short = map[string]string{"org": "organization", "started": "initiator", "ip": "address", "addr": "address", "proto": "protocol", "application": "app"}

// titles are the names of the fields for a chip.
var titles = map[string]string{"site": "Site", "region": "Region", "site_kind": "Kind of site", "label": "Label", "organization": "Organization", "range": "Range", "scope": "Scope", "class": "Class",
	"provider": "Provider", "group": "Group", "as": "AS", "host": "Host", "address": "Address", "port": "Port", "app": "Application", "tag": "Tag", "initiator": "Started", "protocol": "Protocol", "service": "Service",
	"dscp": "DSCP", "router_app": "Router's application", "vrf": "VRF", "router": "Router", "interface": "Interface", "role": "Role", "circuit": "Circuit", "carrier": "Carrier", "hour": "Hour", "weekday": "Day"}

// values reads "field:a,b". The field may have an end.
func (p *parser) values(name string, values []string) (model.Term, string, error) {
	end, field, both := strings.Cut(name, ".")
	if !both {
		end, field = "", name
	}
	if s, ok := short[field]; ok {
		field = s
	}
	full := field
	if both {
		full = end + "." + field
	}
	_, f, ok := model.FindField(full)
	title := titles[f.Name]
	if !ok || !f.Select || title == "" {
		return model.Term{}, "", mistake("flo cannot search by " + strconv.Quote(name) + ".")
	}
	if len(values) == 0 {
		return model.Term{}, "", mistake("Write what to look for after " + name + ":")
	}
	t := model.Term{Field: full}
	var shown []string
	for _, v := range values {
		id, label, err := p.value(f.Name, v)
		if err != nil {
			return model.Term{}, "", err
		}
		t.Values, shown = append(t.Values, id), append(shown, label)
	}
	if both {
		title = map[string]string{"near": "Near ", "far": "Far ", "src": "Source ", "dst": "Destination "}[end] + strings.ToLower(title[:1]) + title[1:]
	}
	return t, title + " " + strings.Join(shown, " or "), nil
}

// value turns one typed value into that of a Term.
func (p *parser) value(field, v string) (id, label string, err error) {
	lower := strings.ToLower(v)
	switch field {
	case "initiator":
		if id := map[string]string{"here": "near", "there": "far", "near": "near", "far": "far", "unknown": "unknown"}[lower]; id != "" {
			return id, map[string]string{"near": "here", "far": "there", "unknown": "by an unknown end"}[id], nil
		}
		return "", "", mistake("Write started:here or started:there.")
	case "host", "address":
		if a, err := netip.ParseAddr(v); err == nil {
			return a.Unmap().String(), a.Unmap().String(), nil
		}
		if x, err := netip.ParsePrefix(v); err == nil && field == "address" {
			return x.Masked().String(), x.Masked().String(), nil
		}
		return "", "", mistake("Write an address such as 192.0.2.77.")
	case "protocol":
		if n, ok := protocolNumber(lower); ok {
			return itoa(n), protocolName(n), nil
		}
		return "", "", mistake("There is no protocol " + v + ".")
	case "class":
		if (lower == "threat" || lower == "watched") && !p.v.Role.Allows(model.Operator) {
			return "", "", refused()
		}
	case "router_app":
		return v, v, nil
	case "range":
		return p.rangeValue(v)
	}
	if things, ok := p.things(field); ok {
		return find(field, things, v)
	}
	n, err := valueOf(field, lower)
	if err != nil {
		if x, ok := err.(apitypes.Problem); ok {
			return "", "", mistake(x.Title + " " + x.Next)
		}
		return "", "", err
	}
	if field == "service" {
		return serviceName(n), serviceName(n), nil
	}
	return lower, lower, nil
}

func (p *parser) rangeValue(v string) (id, label string, err error) {
	x, err := netip.ParsePrefix(v)
	for i := range p.ix.s.Ranges {
		if r := &p.ix.s.Ranges[i]; err == nil && r.Prefix == x.Masked() && r.Ended == nil && (!r.Class.Restricted() || p.v.Role.Allows(model.Operator)) {
			return itoa(r.Number), r.Prefix.String(), nil
		}
	}
	return "", "", mistake("flo has no range " + v + ". Without \"range:\" it looks for the addresses.")
}
