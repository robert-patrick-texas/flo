package query

import (
	"context"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/category"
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

// split cuts text at spaces. Quotes hold a name with spaces together. Two quotes inside quotes are one that belongs to the
// name, as in a CSV.
func split(text string) []word {
	var out []word
	var b strings.Builder
	start, quoted, open := 0, false, false
	flush := func(end int) {
		if open {
			out = append(out, word{norm.NFC.String(b.String()), start, end}) // the form in which names are stored
		}
		b.Reset()
		open = false
	}
	runes := []rune(text)
	for at := 0; at < len(runes); at++ {
		r := runes[at]
		switch {
		case r == '"' && quoted && at+1 < len(runes) && runes[at+1] == '"':
			b.WriteRune(r)
			at++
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
	}
	flush(len(runes))
	return out
}

// parser turns the words into terms, and keeps what it does not understand.
type parser struct {
	q   *Querier
	ix  *index
	v   model.Viewer
	out *model.Parsed

	servers func() (*roster, error) // asked for when a word could be one, and once
	fault   error                   // why nobody knows them
	hosts   map[string][]netip.Addr // what the directory said of a word
	names   map[string]string       // the field of each thing, by its name in small letters. See phrase
}

// mistake is a word that means nothing. It is never left out without a word about it.
type mistake string

func (m mistake) Error() string { return string(m) }

// Parse reads the text of the search box: contract/query.md, "The search box".
func (q *Querier) Parse(ctx context.Context, v model.Viewer, text string) (*model.Parsed, error) {
	p := q.parser(ctx, v)
	p.hosts, p.out = map[string][]netip.Addr{}, &model.Parsed{Terms: []model.Term{}, Chips: []apitypes.Chip{}, Mistakes: []apitypes.SearchMistake{}}
	if utf8.RuneCountInString(text) > maxText {
		return nil, apitypes.Invalid("The search text is too long.", "Use "+itoa(maxText)+" characters at most.")
	}
	words := split(text)
	last, left := -1, -1 // the term of the word before, and of the one at the left of <->. -1: none
	for i := 0; i < len(words) && len(p.out.Mistakes) < maxMistakes; i++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		w := words[i]
		if w.text == "<->" || w.text == "\u2194" {
			if i == 0 || i+1 == len(words) || left >= 0 {
				p.wrong(w, oneAtEachSide)
			}
			left, last = last, -1
			continue
		}
		if named, n := p.phrase(words[i:]); n > 0 {
			w, i = named, i+n-1
		}
		for i+1 < len(words) {
			join, goes := goesOn(w.text, words[i+1].text)
			if !goes {
				break
			}
			i++
			w = word{w.text + join + words[i].text, w.start, words[i].end}
		}
		n := len(p.out.Terms)
		if err := p.add(ctx, w); err != nil {
			return nil, err
		}
		if last = -1; len(p.out.Terms) > n {
			last = n
		}
		if left >= 0 && last >= 0 && !p.between(left, last) {
			p.wrong(w, oneAtEachSide)
		}
		left = -1
	}
	if p.fault != nil && len(p.out.Mistakes) > 0 {
		return nil, p.fault // a word can be the name of a server
	}
	return p.out, nil
}

func (q *Querier) parser(ctx context.Context, v model.Viewer) *parser {
	return &parser{q: q, ix: q.current(), v: v, servers: sync.OnceValues(func() (*roster, error) { return q.roster(ctx) })}
}

const oneAtEachSide = "Write one address, site or range at each side of <->, such as S01 <-> S02."

func (p *parser) wrong(w word, message string) {
	p.out.Mistakes = append(p.out.Mistakes, apitypes.SearchMistake{Start: int64(w.start), End: int64(w.end), Message: message})
}

// add reads one word and keeps its terms, or the mistake.
func (p *parser) add(ctx context.Context, w word) error {
	terms, chips, err := p.word(ctx, w.text)
	if m, ok := err.(mistake); ok {
		p.wrong(w, string(m))
		return nil
	}
	if err != nil {
		return err
	}
	if len(p.out.Terms)+len(terms) > maxTerms {
		return apitypes.Invalid("The search has too many parts.", "Use "+itoa(maxTerms)+" at most.")
	}
	p.out.Terms, p.out.Chips = append(p.out.Terms, terms...), append(p.out.Chips, chips...)
	return nil
}

// between holds two terms to the two ends of the traffic. As two terms for either end, one end could satisfy both: a host
// and the range around it.
func (p *parser) between(left, right int) bool {
	for _, x := range []struct {
		n   int
		end string
	}{{left, "near"}, {right, "far"}} {
		t, c := &p.out.Terms[x.n], &p.out.Chips[x.n]
		if _, f, _ := model.FindField(t.Field); !f.Ends || strings.Contains(t.Field, ".") || t.Op == apitypes.TermOpNot {
			return false
		}
		t.Field = x.end + "." + t.Field
		c.Field, c.Label = t.Field, atEnd(x.end, c.Label)
	}
	return true
}

// atEnd says in a label which end it is about.
func atEnd(end, label string) string {
	for field, title := range titles {
		if strings.HasPrefix(label, title+" ") {
			label = spoken(field) + label[len(title):]
			break
		}
	}
	return map[string]string{"near": "Near ", "far": "Far ", "src": "Source ", "dst": "Destination "}[end] + label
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
	if !p.v.Role.Allows(model.Operator) {
		return false // nothing tells a reader that a prefix is such a range
	}
	_, f, _ := model.FindField(t.Field)
	return slices.ContainsFunc(t.Values, func(v string) bool {
		n, _ := strconv.ParseUint(v, 10, 32)
		switch f.Name {
		case "class":
			return v == "threat" || v == "watched"
		case "range":
			r := p.ix.ranges[uint32(n)]
			return r != nil && r.Class.Restricted()
		case "group":
			g := p.ix.groups[uint32(n)]
			return g != nil && p.ix.restricted(g, 0)
		case "address", "host":
			x, err := netip.ParsePrefix(v)
			if a, not := netip.ParseAddr(v); not == nil { // a range can be one address
				x, err = netip.PrefixFrom(a, a.BitLen()), nil
			}
			return err == nil && slices.ContainsFunc(p.ix.s.Ranges, func(r model.Range) bool {
				return r.Ended == nil && r.Class.Restricted() && r.Prefix == x
			})
		}
		return false
	})
}

func (p *parser) meaning(ctx context.Context, marked string) (model.Term, string, error) {
	w := unmarked(marked)
	lower := strings.ToLower(w)
	switch {
	case w[0] == '>' || w[0] == '<':
		return size(w)
	case slices.ContainsFunc(model.Classes(), func(c model.Class) bool { return c.String() == lower }):
		return p.values("class", []string{lower})
	}
	if a, err := netip.ParseAddr(w); err == nil && a.Zone() == "" {
		return model.Term{Field: "host", Values: []string{a.Unmap().String()}}, a.Unmap().String(), nil
	}
	if x, err := netip.ParseAddrPort(w); err == nil {
		return model.Term{}, "", mistake("Write the port as a word of its own: " + x.Addr().String() + " port:" + itoa(x.Port()))
	}
	if x, err := netip.ParsePrefix(w); err == nil {
		return model.Term{Field: "address", Values: []string{x.Masked().String()}}, x.Masked().String(), nil
	}
	if name, _, both := strings.Cut(lower, "/"); both {
		if n, ok := protocolNumber(name); ok && category.HasPorts(n) {
			return p.values("service", []string{lower})
		}
	} else if n, ok := protocolNumber(lower); ok && protocols[n] != "" && !strings.ContainsAny(lower[:1], "0123456789") {
		return p.values("protocol", []string{lower})
	}
	if field, rest, found := strings.Cut(marked, ":"); found { // only here does a comma part two values
		return p.values(strings.ToLower(unmarked(field)), splitValues(rest))
	}
	return p.bare(ctx, w)
}

func splitValues(s string) []string {
	list := slices.DeleteFunc(strings.Split(s, ","), func(v string) bool { return v == "" })
	for i := range list {
		list[i] = unmarked(list[i])
	}
	return list
}

func unmarked(s string) string { return strings.ReplaceAll(s, string(comma), ",") }

// names of fields that are shorter than the ones in the API.
var short = map[string]string{"org": "organization", "started": "initiator", "ip": "address", "addr": "address", "proto": "protocol", "application": "app"}

// titles are the names of the fields for a chip.
var titles = map[string]string{"site": "Site", "region": "Region", "site_kind": "Kind of site", "label": "Label", "organization": "Organization", "range": "Range", "scope": "Scope", "class": "Class",
	"provider": "Provider", "group": "Group", "as": "AS", "host": "Host", "address": "Address", "server": "Server", "port": "Port", "app": "Application", "tag": "Tag", "initiator": "Started", "protocol": "Protocol", "service": "Service",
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
	label := title + " " + strings.Join(shown, " or ")
	if both {
		label = atEnd(end, label)
	}
	return t, label, nil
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
			return "", "", apitypes.HiddenRanges()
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
	switch field {
	case "service":
		return serviceName(n), serviceName(n), nil
	case "dscp":
		return itoa(n), dscpName(n), nil
	}
	return lower, lower, nil
}

func (p *parser) rangeValue(v string) (id, label string, err error) {
	x, err := netip.ParsePrefix(v)
	for i := range p.ix.s.Ranges {
		if r := &p.ix.s.Ranges[i]; err == nil && r.Prefix == x.Masked() && r.Ended == nil && (p.v.Role.Allows(model.Operator) || !r.WatchOnly) {
			return itoa(r.Number), r.Prefix.String(), nil
		}
	}
	return "", "", mistake("flo has no range " + v + ". Without \"range:\" it looks for the addresses.")
}
