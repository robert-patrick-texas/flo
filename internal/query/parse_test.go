package query

import (
	"context"
	"net/netip"
	"slices"
	"strings"
	"testing"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/model/fake"
)

// offline has no database: the search box needs none.
func offline(change ...func(*model.Settings)) *Querier {
	s := settings()
	for _, c := range change {
		c(s)
	}
	return querier(nil, s, func(o *Options) {
		o.Directory = fake.Directory{Hosts: map[netip.Addr]string{ip("198.18.1.10"): "s01-ws-010.example.com", ip("198.18.1.11"): "s01-ws-011.example.com"}}
	})
}

// typed has every line of the table in contract/query.md, "The search box".
var typed = map[string]string{
	"192.0.2.77":                    "host is 192.0.2.77",
	"::ffff:192.0.2.77":             "host is 192.0.2.77",
	"192.0.2.0/24":                  "address is 192.0.2.0/24",
	"192.0.2.77/24":                 "address is 192.0.2.0/24",
	"2001:db8:42::/48":              "address is 2001:db8:42::/48",
	"s01-ws-010":                    "host is 198.18.1.10",
	"S01-WS":                        "host is 198.18.1.10,198.18.1.11",
	"s01-wan-r01":                   "router is 301",
	"contractors":                   "label is 101",
	"web-browsing":                  "app is 101",
	"S01":                           "site is 101",
	"s01":                           "site is 101",
	"site:S01":                      "site is 101",
	"site:S01,S02":                  "site is 101,102",
	"far.site:DC1":                  "far.site is 201",
	"region:west":                   "region is 101",
	"router:s01-wan-r01":            "router is 301",
	"interface:s01-wan-r01:Te0/0/0": "interface is 3011",
	`circuit:"S01 main"`:            "circuit is 801",
	"label:contractors":             "label is 101",
	"org:ops-field":                 "organization is 102",
	"group:internet-business":       "group is 101",
	"app:backup":                    "app is 102",
	"tag:teams-unmarked":            "tag is 101",
	"provider:microsoft-365":        "provider is 1301",
	"port 445":                      "port is 445",
	"port:445":                      "port is 445",
	"tcp/443":                       "service is tcp/443",
	"udp":                           "protocol is 17",
	"udp-lite/443":                  "service is udp-lite/443",
	"dscp:46":                       "dscp is 46",
	"dscp:ef,AF41,cs1":              "dscp is 46,34,8",
	"as:64500":                      "as is 64500",
	"threat":                        "class is threat",
	"internet":                      "class is internet",
	"started:here":                  "initiator is near",
	"started:there":                 "initiator is far",
	">1GB":                          "bytes over 1000000000",
	"> 1GB":                         "bytes over 1000000000",
	"<10KB":                         "bytes under 10000",
	">1.5h":                         "seconds over 5400",
	"<5s":                           "seconds under 5",
	"-app:backup":                   "app not 102",
	"-S01":                          "site not 101",
	"192.0.2.111 <-> 198.51.100.14": "near.host is 192.0.2.111; far.host is 198.51.100.14",
	"S01 \u2194 port 443 udp":       "near.site is 101; far.port is 443; protocol is 17",
	"S01 port 445 >1GB":             "site is 101; port is 445; bytes over 1000000000",
	"range:198.18.1.0/24":           "range is 1001",
	"near.class:extranet":           "near.class is extranet",
	`label:"contractors"`:           "label is 101",
	"":                              "",
}

func TestParse(t *testing.T) {
	q := offline()
	for text, want := range typed {
		p, err := q.Parse(t.Context(), operator, text)
		if err != nil {
			t.Errorf("%q: %v", text, err)
			continue
		}
		var got []string
		for _, x := range p.Terms {
			op := string(x.Op)
			if op == "" {
				op = "is"
			}
			got = append(got, x.Field+" "+op+" "+strings.Join(x.Values, ","))
		}
		if strings.Join(got, "; ") != want || len(p.Mistakes) > 0 || len(p.Chips) != len(p.Terms) {
			t.Errorf("%q: %q, want %q, mistakes %+v", text, strings.Join(got, "; "), want, p.Mistakes)
		}
	}
}

// TestMistakes: a word that means nothing is a mistake with its place, and the rest still works.
func TestMistakes(t *testing.T) {
	q := offline(func(s *model.Settings) { s.Labels[0].Disabled = true })
	for text, want := range map[string]struct {
		start, end int64
		message    string
		terms      int
	}{
		"S02 S1 port 445":         {4, 6, "There is no site S1. Did you mean S01?", 2},
		"site:S0l":                {0, 8, "There is no site S0l. Did you mean S01?", 0},
		"label:contractors":       {0, 17, "There is no label contractors.", 0}, // a disabled thing is not found by its name
		"\u00e9t\u00e9 color:red": {4, 13, `flo cannot search by "color".`, 0},
		">5":                      {0, 2, "Write a size or a time with its unit", 0},
		"->1GB":                   {0, 5, "A size cannot be turned around", 0},
		"port:99999":              {0, 10, `"99999" is not a value of port.`, 0},
		"site:":                   {0, 5, "Write what to look for after site:", 0},
		"started:now":             {0, 11, "Write started:here or started:there.", 0},
		"-":                       {0, 1, "This is not a word that flo knows.", 0},
		"S01 <->":                 {4, 7, "Write one address, site or range at each side of <->", 1},
		"<-> S01":                 {0, 3, "Write one address, site or range at each side of <->", 1},
		"S01 <-> udp":             {8, 11, "Write one address, site or range at each side of <->", 2},
		"S01 <-> S02 <-> S05":     {16, 19, "Write one address, site or range at each side of <->", 3},
		"dscp:99":                 {0, 7, `"99" is not a value of DSCP. Write a number from 0 to 63, or a name such as EF or AF41.`, 0},
		"weekday:0":               {0, 9, "Write a number from 1 to 7.", 0},
	} {
		p, err := q.Parse(t.Context(), operator, text)
		if err != nil || len(p.Mistakes) == 0 {
			t.Errorf("%q: %+v, %v", text, p, err)
			continue
		}
		i := slices.IndexFunc(p.Mistakes, func(m apitypes.SearchMistake) bool { return strings.Contains(m.Message, want.message) })
		if i < 0 || p.Mistakes[i].Start != want.start || p.Mistakes[i].End != want.end || len(p.Terms) != want.terms {
			t.Errorf("%q: %+v and %d terms", text, p.Mistakes, len(p.Terms))
		}
	}
	if _, err := q.Parse(t.Context(), operator, strings.Repeat("a", maxText+1)); problem(err).Code != "invalid" {
		t.Errorf("a long text gives %v", err)
	}
	if _, err := q.Parse(t.Context(), operator, strings.Repeat("S01 ", maxTerms+1)); problem(err).Code != "invalid" {
		t.Errorf("many words give %v", err)
	}
	if p, _ := q.Parse(t.Context(), operator, strings.Repeat("x9 ", 60)); len(p.Mistakes) != maxMistakes {
		t.Errorf("%d mistakes", len(p.Mistakes))
	}
}

// TestTwoFormsOfALetter: an e with an accent after it is the letter of the name, and a mistake keeps its place in what was typed.
func TestTwoFormsOfALetter(t *testing.T) {
	q := offline(func(s *model.Settings) { s.Labels[0].Name = "Caf\u00e9" })
	p, err := q.Parse(t.Context(), operator, "label:Cafe\u0301 nosuch")
	if err != nil || len(p.Terms) != 1 || len(p.Mistakes) != 1 || p.Mistakes[0].Start != 12 {
		t.Errorf("%+v %v", p, err)
	}
}

// TestAnInterfaceWithoutAName is called as in the settings, and never like a real one.
func TestAnInterfaceWithoutAName(t *testing.T) {
	if x := newIndex(settings()).port(r01, 99, 0); x.Name != "ifIndex99" {
		t.Errorf("%+v", x)
	}
}

func TestSuggest(t *testing.T) {
	q := offline()
	for text, want := range map[string]string{"S0": "site:S01", "S01 app:back": "app:backup", `circuit:"S01 m`: `circuit:"S01 main"`, "far.site:dc": "far.site:DC1", "org:op": "org:ops", "main": `circuit:"S01 main"`, "s01-ws-010": "198.18.1.10",
		"-S0": "-site:S01", "port:443 -far.site:dc": "-far.site:DC1", `-circuit:"S01 m`: `-circuit:"S01 main"`, "-s01-ws-010": "-198.18.1.10"} {
		s, err := q.Suggest(t.Context(), operator, text)
		if err != nil || len(s.Items) == 0 || s.Items[0].Text != want {
			t.Errorf("%q: %+v, want %q, %v", text, s, want, err)
			continue
		}
		if p, err := q.Parse(t.Context(), operator, s.Items[0].Text); err != nil || len(p.Mistakes) > 0 {
			t.Errorf("the suggestion %q means nothing: %+v %v", want, p, err)
		}
	}
	for _, text := range []string{"", "-", "far.app:", "near.app:b", "port.org:", "xyz.site:S"} {
		if s, err := q.Suggest(t.Context(), operator, text); err != nil || len(s.Items) != 0 {
			t.Errorf("%q suggests %+v", text, s)
		}
	}
}

// TestTheNameOfAnOffer: who types the name that the box shows, and presses Enter, gets what the box offers first.
func TestTheNameOfAnOffer(t *testing.T) {
	q := offline(func(s *model.Settings) {
		s.Circuits = append(s.Circuits, model.Circuit{ID: 803, Name: "S01 backup", Carrier: "Example Carrier", Interface: 3012})
		s.Providers = append(s.Providers, model.Provider{Number: 1399, Name: "AWS", Slug: "aws"})
	})
	for text, want := range map[string]string{"AWS": "provider is 1399", "West": "region is 101", "field operations": "organization is 102", "ops-field": "organization is 102", "Microsoft 365": "provider is 1301",
		"S01 backup": "circuit is 803", "S01 main": "circuit is 801"} {
		s, err := q.Suggest(t.Context(), operator, text)
		if err != nil || len(s.Items) == 0 || s.Items[0].Ref.Kind+" is "+s.Items[0].Ref.Id != want {
			t.Errorf("%q offers %+v first, want %s (%v)", text, s, want, err)
		}
		for before, terms := range map[string]int{"": 1, "S02 ": 2} {
			p, err := q.Parse(t.Context(), operator, before+text)
			if err != nil || len(p.Mistakes) > 0 || len(p.Terms) != terms || p.Terms[terms-1].Field+" is "+p.Terms[terms-1].Values[0] != want {
				t.Errorf("%q means %+v, want %s (%v)", before+text, p, want, err)
			}
		}
	}
	if p, err := q.Parse(t.Context(), operator, "S01 backup main"); err != nil || len(p.Terms) != 1 || len(p.Mistakes) != 1 || p.Mistakes[0].Start != 11 {
		t.Errorf("a word behind a name: %+v (%v)", p, err)
	}
}

// TestAWordThatHostsBeginWith is the application of that name, as the first suggestion says. A host with exactly this name comes before it.
func TestAWordThatHostsBeginWith(t *testing.T) {
	for host, want := range map[string]string{"backup-01.example.com": "app", "backup.example.com": "host", "backup": "host"} {
		q := querier(nil, settings(), func(o *Options) {
			o.Directory = fake.Directory{Hosts: map[netip.Addr]string{ip("198.18.200.5"): host}}
		})
		if p, err := q.Parse(t.Context(), operator, "Backup"); err != nil || len(p.Terms) != 1 || p.Terms[0].Field != want {
			t.Errorf("with the host %s: %+v %v, want %s", host, p, err, want)
		}
	}
}

// TestASizeWithAWord: the form is told, because no page of names can suggest it.
func TestASizeWithAWord(t *testing.T) {
	p, err := offline().Parse(t.Context(), operator, "S01 bytes>1GB")
	if err != nil || len(p.Mistakes) != 1 || !strings.Contains(p.Mistakes[0].Message, "such as >1GB") {
		t.Errorf("%+v %v", p, err)
	}
}

// TestEverySuggestionIsUnderstood: what the search box suggests leads to the thing that it showed.
func TestEverySuggestionIsUnderstood(t *testing.T) {
	q := offline(func(s *model.Settings) {
		s.Circuits[0].Name, s.Circuits[1].Name = "MPLS,primary", `S02 "main", or not`
		s.Routers[0].Name, s.Interfaces[0].Name = `"r1"`, "Te0/0/0, WAN"
		s.Organizations[1].Name = "OPS" // the code of another one
	})
	p := &parser{q: q, ix: q.current(), v: operator}
	for _, field := range []string{"site", "region", "app", "label", "group", "organization", "router", "provider", "circuit", "tag", "interface", "carrier"} {
		list, _ := p.things(field)
		for _, x := range list {
			text := spelled(field) + ":" + quoted(x.typed)
			got, err := q.Parse(t.Context(), operator, text)
			if err != nil || len(got.Terms) != 1 || strings.Join(got.Terms[0].Values, " ") != x.id {
				t.Errorf("%s: %+v %v, want %s", text, got, err, x.id)
			}
		}
	}
	s, err := q.Suggest(t.Context(), operator, "circuit:mpls")
	if err != nil || len(s.Items) != 1 || s.Items[0].Text != `circuit:"MPLS,primary"` {
		t.Errorf("%+v %v", s, err)
	}
}

// TestACommaInAName: a name in quotes with a comma is one name, with its field and without, and in the message of a mistake.
func TestACommaInAName(t *testing.T) {
	q := offline(func(s *model.Settings) {
		s.Labels[0].Name = "A, B"
		s.Sites[1].Name, s.Sites[2].Name = "Field site 1", "Dallas, TX"
	})
	for _, text := range []string{`"A, B"`, `label:"A, B"`} {
		if p, err := q.Parse(t.Context(), operator, text); err != nil || len(p.Terms) != 1 || p.Terms[0].Values[0] != "101" {
			t.Errorf("%s: %+v %v", text, p, err)
		}
	}
	for text, want := range map[string]string{`"C, D"`: "flo does not know C, D.", `"C, D":x`: `flo cannot search by "c, d".`} {
		if p, err := q.Parse(t.Context(), operator, text); err != nil || len(p.Mistakes) != 1 || p.Mistakes[0].Message != want {
			t.Errorf("%s: %+v %v", text, p, err)
		}
	}
	// A site is offered by its name too. The code takes the place of all of it.
	for text, want := range map[string]string{"Field si": "site:S02", `"Field site 1`: "site:S02", `S01 Field site`: "S01 site:S02", `"Dallas, TX"`: "site:S05", `"Dallas, T`: "site:S05", "Dallas, TX": "site:S05", `"A, B"`: "label:contractors"} {
		s, err := q.Suggest(t.Context(), operator, text)
		if err != nil || len(s.Items) == 0 {
			t.Errorf("%s suggests nothing: %v", text, err)
			continue
		}
		if got := string([]rune(text)[:s.Items[0].Start]) + s.Items[0].Text; got != want {
			t.Errorf("%s becomes %s, want %s", text, got, want)
		}
	}
}

// TestNamesOfValues: a value that flo knows by a number or a code has the name that the pages give it.
func TestNamesOfValues(t *testing.T) {
	ix := offline().current()
	for _, x := range []struct{ field, id, want string }{{"dscp", "46", "46, EF"}, {"dscp", "38", "38, AF43"}, {"dscp", "0", "0, best effort"}, {"dscp", "7", "7"},
		{"site_kind", itoa(model.DataCenter), "Data center or cloud"}, {"site_kind", itoa(model.Gateway), "Data center with Internet access"}, {"site_kind", itoa(model.FieldSite), "Field site"},
		{"site_kind", itoa(kindNone), "Multicast or local"}, {"site", itoa(model.SiteNone), "Multicast or local"}} {
		if k := ix.key(x.field, x.id, nil, nil); k.Name != x.want {
			t.Errorf("%s %s is %q, want %q", x.field, x.id, k.Name, x.want)
		}
	}
}

// asked counts the lookups of host names.
type asked struct {
	fake.Directory
	n *int
}

func (a asked) FindHosts(ctx context.Context, begin string) ([]netip.Addr, error) {
	*a.n++
	return a.Directory.FindHosts(ctx, begin)
}

// TestLookupsHaveALimit: one text asks the directory once for each word, and no more after it is refused or nobody waits.
func TestLookupsHaveALimit(t *testing.T) {
	gone, leave := context.WithCancel(t.Context())
	leave()
	many := ""
	for i := range 100 {
		many += "z" + itoa(i) + " "
	}
	for _, c := range []struct {
		ctx  context.Context
		text string
		most int
	}{{t.Context(), strings.Repeat("a ", 250), 1}, {t.Context(), many, maxMistakes}, {gone, many, 0}} {
		n := 0
		q := querier(nil, settings(), func(o *Options) { o.Directory = asked{n: &n} })
		if _, err := q.Parse(c.ctx, operator, c.text); n > c.most || (c.most == 0) != (err != nil) {
			t.Errorf("%d lookups, %d at most, %v", n, c.most, err)
		}
	}
}

// FuzzParse: no text stops the program, and what comes out is a question that passes the rules or is refused.
func FuzzParse(f *testing.F) {
	for _, s := range []string{"S01 port 445 >1GB", `circuit:"a, b" -x`, "<->", `"`, "port", "a:b:c", ">", "\x00\xff", "near.:x", ".site:S01"} {
		f.Add(s)
	}
	q := offline()
	f.Fuzz(func(t *testing.T, text string) {
		p, err := q.Parse(t.Context(), operator, text)
		if err != nil {
			if problem(err).Code == "" {
				t.Fatalf("%q: %v", text, err)
			}
			return
		}
		if err := operator.Check(model.Question{View: "counted", Terms: p.Terms, Whole: true}); err != nil {
			t.Fatalf("%q became %+v: %v", text, p.Terms, err)
		}
		if _, err := q.resolve(t.Context(), q.current(), operator, p.Terms); err != nil && problem(err).Code == "" {
			t.Fatalf("%q: %v", text, err)
		}
		if _, err := q.Suggest(t.Context(), operator, text); err != nil {
			t.Fatal(err)
		}
	})
}

// TestWhatToTypeInstead: usual ways to write a thing that flo reads otherwise get the right one.
func TestWhatToTypeInstead(t *testing.T) {
	q := offline()
	for text, want := range map[string]string{"192.0.2.5:443": "Write the port as a word of its own: 192.0.2.5 port:443", "[2001:db8::1]:443": "Write the port as a word of its own: 2001:db8::1 port:443",
		"443": "flo does not know 443. For a port, write port:443.", "AS64500": "flo does not know AS64500. For an AS number, write as:64500.",
		"scope:inside":  `"inside" is not a value of scope. Use one of private, registered-internal, registered-no-nat, firewall-nat, internet, none.`,
		"role:edge":     `"edge" is not a value of role. Use one of not-set, hosts, cloud, firewall, wan, router, outside, unused, tunnel.`,
		"site_kind:hub": `"hub" is not a value of kind of site. Use one of field, data-center, gateway.`} {
		if p, err := q.Parse(t.Context(), operator, text); err != nil || len(p.Mistakes) != 1 || p.Mistakes[0].Message != want {
			t.Errorf("%s: %+v %v", text, p, err)
		}
	}
	for text, want := range map[string]string{">1 GB": "1000000000", "> 1 GB": "1000000000", "<5 m S01": "300", "> 1GB": "1000000000"} {
		if p, err := q.Parse(t.Context(), operator, text); err != nil || len(p.Mistakes) != 0 || p.Terms[0].Values[0] != want {
			t.Errorf("%s: %+v %v", text, p, err)
		}
	}
	if p, err := q.Parse(t.Context(), operator, ">1 S01"); err != nil || len(p.Mistakes) != 1 || len(p.Terms) != 1 {
		t.Errorf("a size without a unit: %+v %v", p, err)
	}
}

// TestASuggestionTakesTheWholeName: the words of a name that stand before the last one go with it, and no other ones.
func TestASuggestionTakesTheWholeName(t *testing.T) {
	q := offline()
	for text, want := range map[string]string{"field ops": "org:ops-field", "Field operations": "org:ops-field", "Microsoft 365": "provider:microsoft-365", "S02  Teams unm": "S02  tag:teams-unmarked", "S01 field ops": "S01 org:ops-field",
		"S01 main": `circuit:"S01 main"`, "S01 back": "S01 app:backup", "\U0001f600 Microsoft 365": "\U0001f600 provider:microsoft-365", "S01 app:back": "S01 app:backup", "S0": "site:S01", "S01 s01-ws-010": "S01 198.18.1.10"} {
		s, err := q.Suggest(t.Context(), operator, text)
		if err != nil || len(s.Items) == 0 {
			t.Errorf("%q suggests nothing: %v", text, err)
			continue
		}
		if got := string([]rune(text)[:s.Items[0].Start]) + s.Items[0].Text; got != want {
			t.Errorf("%q becomes %q, want %q", text, got, want)
		}
	}
}
