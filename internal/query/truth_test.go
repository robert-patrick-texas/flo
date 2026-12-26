package query

import (
	"slices"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/truth"
)

// askTruth holds every total of a truth file against the query layer.
func askTruth(t *testing.T, q *Querier, s *model.Settings, want *model.Truth) {
	t.Helper()
	got, err := truth.Ask(t.Context(), q, operator, s, want)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range truth.Differences(want, got, 0) {
		t.Error(d)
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
		t.Groups[slug] = whole(choice{keep: func(x talk, out bool) bool { return far(farOf(x, out)) }})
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
	want := truthOf(s, list, at(10, 0), at(15, 0))
	if want.Total.Bytes == 0 || want.Outside.Bytes == 0 || len(want.SitePairs) < 8 || want.Organizations["partner-a"].Out.Bytes == 0 {
		t.Fatalf("the test network has too little traffic: %+v", want)
	}
	askTruth(t, querier(p, s), s, want)
}
