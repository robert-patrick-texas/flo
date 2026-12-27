package enrich

import (
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/model/fake"
)

func toInternet() model.Record {
	return model.Record{Router: routerID("s01-r01"), InIf: 1, OutIf: 2, Start: at, End: at + 60_000, Exported: at + 61_000, Received: at + 61_000, Protocol: 6, SrcPort: 50000, DstPort: 443,
		Src: netip.MustParseAddr("198.18.1.9"), Dst: netip.MustParseAddr("203.0.113.9"), Bytes: 1000, Packets: 1}
}

// The class of an interface is for who arrives there, and takes the place of the usual class only.
func TestClassOfAnInterface(t *testing.T) {
	for _, c := range []struct {
		of, on, want model.Class
		given        bool // a source gave the class of the range
	}{
		{model.ClassInternal, 0, model.ClassInternal, false},
		{model.ClassInternal, model.ClassExtranet, model.ClassExtranet, false},
		{model.ClassInternal, model.ClassExtranet, model.ClassInternal, true},
		{model.ClassInternal | model.ClassThreat, model.ClassExtranet, model.ClassExtranet | model.ClassThreat, false},
		{model.ClassWatched | model.ClassExtranet, model.ClassInternal, model.ClassWatched | model.ClassExtranet, true},
	} {
		s := network(t)
		for i := range s.Interfaces {
			s.Interfaces[i].Class = c.on
		}
		for i := range s.Ranges {
			s.Ranges[i].Class, s.Ranges[i].ClassGiven = c.of, c.given
		}
		r, f := toInternet(), model.Flow{}
		enricher(t, s).Enrich(&r, &f)
		if f.SrcFacts.Class != c.want || f.DstFacts.Class != model.ClassInternet {
			t.Errorf("%s on an interface for %s: %s and %s, want %s and internet", c.of, c.on, f.SrcFacts.Class, f.DstFacts.Class, c.want)
		}
	}
}

func TestASNumbers(t *testing.T) {
	s := network(t)
	path := filepath.Join(t.TempDir(), "as.csv")
	write := func(text string, changed time.Time) {
		t.Helper()
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, changed, changed); err != nil {
			t.Fatal(err)
		}
	}
	e := enricher(t, s)
	check := func(when string, sent, want uint32) {
		t.Helper()
		r, f := toInternet(), model.Flow{}
		r.SrcAS, r.DstAS = 64501, sent
		e.Enrich(&r, &f)
		if f.DstFacts.AS != want || f.SrcFacts.AS != 0 {
			t.Errorf("%s: AS %d outside and %d inside, want %d and 0", when, f.DstFacts.AS, f.SrcFacts.AS, want)
		}
	}
	use := func(file string) {
		t.Helper()
		s.ASFile = file
		if err := e.Use(s); err != nil {
			t.Fatal(err)
		}
	}
	check("from the router", 64502, 64502)
	check("a private number", 65000, 0)
	check("a private number of 32 bits", 4_200_000_001, 0)
	write("prefix,as\n203.0.113.0/24,64500\n", time.Unix(1, 0))
	use(path)
	check("from the AS data", 64502, 64500)
	write("prefix,as\n203.0.113.0/24,none\n", time.Unix(2, 0))
	use(path)
	check("a file with a mistake", 64502, 64500)
	if faults := e.Faults(); len(faults) != 1 || !strings.Contains(faults[0], "uses the AS data from before: get the AS data again") {
		t.Errorf("the faults are %q", faults)
	}
	write("prefix,as\n203.0.113.0/24,64510\n", time.Unix(3, 0))
	use(path)
	check("a new file in the same place", 64502, 64510)
	if faults := e.Faults(); len(faults) > 0 {
		t.Errorf("the file is good, and the faults are %q", faults)
	}
	use("")
	check("without AS data again", 64502, 64502)
}

// The way of a real change: published as a file with its AS data beside it, then read by the collector.
func TestPublishedFile(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "as.csv"), []byte("prefix,as\n203.0.113.0/24,64500\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	s := fake.Network()
	s.ASFile = "as.csv"
	path := filepath.Join(dir, "settings.json")
	if err := model.WriteSettings(path, s); err != nil {
		t.Fatal(err)
	}
	read, err := model.ReadSettings(path)
	if err != nil {
		t.Fatal(err)
	}
	r, f := toInternet(), model.Flow{}
	r.InIf, r.OutIf = 2, 1 // the hosts interface of S02 there
	r.Router, r.Exported, r.Received = s.Routers[1].ID, fake.Start.UnixMilli(), fake.Start.UnixMilli()
	enricher(t, read).Enrich(&r, &f)
	want := model.Facts{Range: 1301, Site: model.SiteOutside, Scope: model.ScopeInternet, Class: model.ClassInternet, AS: 64500}
	if f.Mark != model.Counted || f.SrcFacts.Site != s.Sites[1].ID || f.DstFacts != want {
		t.Errorf("%s from site %d to %+v", f.Mark, f.SrcFacts.Site, f.DstFacts)
	}
}

func TestSettingsThatCannotBeUsed(t *testing.T) {
	e := enricher(t, network(t))
	bad := network(t)
	bad.Version = 58
	bad.Categories[0].Rules[0] = model.Rule{Number: 501}
	if err := e.Use(bad); err == nil {
		t.Fatal("a rule that tests nothing was taken")
	}
	r, f := toInternet(), model.Flow{}
	if e.Enrich(&r, &f); f.Settings != 57 || f.Mark != model.Counted {
		t.Errorf("the settings from before are gone: %+v", f)
	}
}

// New settings come while every worker is busy. Each record sees one version, whole: 57 with the role hosts, 58 with wan.
func TestUseWithoutAStop(t *testing.T) {
	first, second := network(t), network(t)
	second.Version = 58
	for i := range second.Interfaces {
		second.Interfaces[i].Role = model.RoleWAN
	}
	e := enricher(t, first)
	var workers sync.WaitGroup
	for range 4 {
		workers.Go(func() {
			for i := range uint16(5000) {
				r, f := toInternet(), model.Flow{}
				r.SrcPort = 40000 + i
				e.Enrich(&r, &f)
				if (f.Settings == 57) != (f.Mark == model.Counted) || (f.Settings == 57) != (f.InRole == model.RoleHosts) {
					t.Errorf("version %d with the role %s: %s", f.Settings, f.InRole, f.Mark)
					return
				}
			}
		})
	}
	for i := range 20 {
		if err := e.Use([]*model.Settings{first, second}[i%2]); err != nil {
			t.Error(err)
		}
	}
	workers.Wait()
}
