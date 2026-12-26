package query

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// askTruth holds every total of a truth file against the query layer, as a person would ask for it: by the words of the
// search box. It knows nothing of how the file was made.
func askTruth(t *testing.T, q *Querier, s *model.Settings, truth *model.Truth) {
	t.Helper()
	when := model.TimeRange{From: truth.From, To: truth.To}
	total := func(in model.Query) model.InOut {
		in.Kind, in.Time = "total", when
		var sum model.InOut
		for measure, into := range map[apitypes.Measure][2]*uint64{"bytes": {&sum.In.Bytes, &sum.Out.Bytes}, "packets": {&sum.In.Packets, &sum.Out.Packets}, "flows": {&sum.In.Flows, &sum.Out.Flows}} {
			in.Measure = measure
			a := ask(t, q, in)
			*into[0], *into[1] = number(a.Total.In), number(a.Total.Out)
		}
		return sum
	}
	add := func(x model.InOut) model.Amount { x.In.Add(x.Out); return x.In }
	if got := add(total(model.Query{View: "counted"})); got != truth.Total {
		t.Errorf("the total is %+v, want %+v", got, truth.Total)
	}
	if got := add(total(model.Query{View: "outside"})); got != truth.Outside {
		t.Errorf("outside is %+v, want %+v", got, truth.Outside)
	}
	for kind, list := range map[string]map[string]model.InOut{"site": truth.Sites, "org": truth.Organizations, "group": truth.Groups, "far.provider": truth.Providers, "interface": truth.Interfaces, "host": truth.Hosts} {
		for name, want := range list {
			in := model.Query{View: "counted", Search: kind + `:"` + name + `"`}
			switch {
			case kind == "interface":
				in.View = "interface"
			case kind == "org" && name == "":
				in = model.Query{View: "counted", Selection: []model.Term{is("organization", "0")}}
			}
			if got := total(in); got != want {
				t.Errorf("%s %q is %+v, want %+v", kind, name, got, want)
			}
		}
	}
	for name, want := range truth.Applications {
		if got := add(total(model.Query{View: "counted", Search: `app:"` + name + `"`})); got != want {
			t.Errorf("application %s is %+v, want %+v", name, got, want)
		}
	}
	numbers := map[string]string{"outside": "1", "unknown": "2", "none": "3"}
	for _, x := range s.Sites {
		numbers[x.Code] = itoa(x.ID)
	}
	for pair, want := range truth.SitePairs {
		from, to, _ := strings.Cut(pair, ">")
		if got := add(total(model.Query{View: "counted", Selection: []model.Term{is("src.site", numbers[from]), is("dst.site", numbers[to])}})); got != want {
			t.Errorf("%s is %+v, want %+v", pair, got, want)
		}
	}
	line := ask(t, q, model.Query{View: "counted", Kind: "series", Step: 60, Time: when})
	for i, m := range truth.Minutes {
		if got := number(line.Total.PointsIn[i]) + number(line.Total.PointsOut[i]); got != m.Amount.Bytes || !m.Time.Equal(line.Start.Add(time.Duration(i)*time.Minute)) {
			t.Errorf("%v has %d bytes, want %d", m.Time, got, m.Amount.Bytes)
		}
	}
}

// truthOf works a truth file out from the transfers, never from the records.
func truthOf(s *model.Settings, list []talk, from, to time.Time) *model.Truth {
	t := &model.Truth{From: from, To: to, Sites: map[string]model.InOut{}, SitePairs: map[string]model.Amount{}, Applications: map[string]model.Amount{}, Interfaces: map[string]model.InOut{}, Organizations: map[string]model.InOut{},
		Groups: map[string]model.InOut{}, Providers: map[string]model.InOut{}, Hosts: map[string]model.InOut{}}
	a, z := from.UnixMilli(), to.UnixMilli()
	whole := func(c choice) model.InOut { return c.truth(list, a, z) }
	names := map[uint32]string{model.SiteOutside: "outside", model.SiteUnknown: "unknown", model.SiteNone: "none"}
	for _, x := range s.Sites {
		names[x.ID] = x.Code
		t.Sites[x.Code] = whole(choice{anchor: atSite(x.ID)})
	}
	org := func(ids ...string) choice {
		return choice{anchor: func(h host) bool { return slices.Contains(ids, organizationOf(h)) }}
	}
	t.Organizations = map[string]model.InOut{"ops": whole(org("101", "102")), "ops-field": whole(org("102")), "partner-a": whole(org("103")), "": whole(choice{anchor: func(h host) bool { return organizationOf(h) == "0" }})}
	for slug, far := range map[string]func(host) bool{"enterprise": func(h host) bool { return !outsideEnd(h) }, "internet": outsideEnd, "internet-business": func(h host) bool { return h.Range == microsoft }} {
		t.Groups[slug] = whole(choice{far: far})
	}
	t.Providers["Microsoft 365"] = t.Groups["internet-business"]
	t.Hosts["198.18.1.10"] = whole(choice{anchor: inPrefix("198.18.1.10/32")})
	for _, x := range list {
		n := x.within(a, z)
		t.Total.Add(n)
		if outsideEnd(x.src) || outsideEnd(x.dst) {
			t.Outside.Add(n)
		}
		add(t.SitePairs, names[x.src.Site]+">"+names[x.dst.Site], n)
		add(t.Applications, map[uint16]string{web: "Web browsing", backup: "Backup", model.Unclassified: "Unclassified"}[x.app], n)
		if lan := t.Interfaces["s01-wan-r01:Te0/0/1"]; x.src.Site == s01 || x.dst.Site == s01 {
			if x.src.Site == s01 {
				lan.In.Add(n)
			}
			if x.dst.Site == s01 {
				lan.Out.Add(n)
			}
			t.Interfaces["s01-wan-r01:Te0/0/1"] = lan
		}
	}
	for at := from; at.Before(to); at = at.Add(time.Minute) {
		m := choice{}.truth(list, at.UnixMilli(), at.UnixMilli()+60_000)
		m.In.Add(m.Out)
		t.Minutes = append(t.Minutes, model.MinuteAmount{Time: at, Amount: m.In})
	}
	return t
}

func add(m map[string]model.Amount, key string, n model.Amount) {
	v := m[key]
	v.Add(n)
	m[key] = v
}

// TestTruth asks for every total of a truth file.
func TestTruth(t *testing.T) {
	p, s := database(t), settings()
	list := talks(s, 600, 5*time.Hour, 51)
	store(t, p, counted(list))
	healthy(t, p, at(8, 0), at(15, 0), nil)
	truth := truthOf(s, list, at(10, 0), at(15, 0))
	if truth.Total.Bytes == 0 || truth.Outside.Bytes == 0 || len(truth.SitePairs) < 8 || truth.Organizations["partner-a"].Out.Bytes == 0 {
		t.Fatalf("the test network has too little traffic: %+v", truth)
	}
	askTruth(t, querier(p, s), s, truth)
}
