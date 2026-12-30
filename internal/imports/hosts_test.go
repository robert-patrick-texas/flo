package imports

import (
	"fmt"
	"strings"
	"testing"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/settings"
)

const hostsHead = "address,name\n"

// given has the names as they are stored, with their revision.
func (b *bench) given() string {
	b.t.Helper()
	return b.text("SELECT coalesce(string_agg(host(address) || ' ' || name || ' ' || source || ' ' || revision, ', ' ORDER BY address), '') FROM given_name")
}

func (b *bench) give(address, name string) {
	b.t.Helper()
	_, _, err := b.store.GivenNames.Create(b.ctx, b.operator, apitypes.HostNameInput{Address: address, Name: name}, false)
	must(b.t, err)
}

func TestNamesOfAFile(t *testing.T) {
	b := newBench(t)
	b.load("hosts", hostsHead+"192.0.2.7,PC-7.Example.com.\n2001:DB8::7,'-pc.example.com\n::ffff:203.0.113.9,partner.example.net\n")
	if got := b.given(); got != "192.0.2.7 pc-7.example.com csv 1, 203.0.113.9 partner.example.net csv 1, 2001:db8::7 -pc.example.com csv 1" {
		t.Error(got)
	}
	i := b.load("hosts", hostsHead+"192.0.2.7,pc-7.example.com\n203.0.113.9,other.example.net\n192.0.2.8,pc-8.example.com\n")
	if p := i.Plan; p.Added != 1 || p.Changed != 1 || p.Same != 1 || p.Removed != 0 {
		t.Errorf("%+v", p)
	}
	if got := b.given(); got != "192.0.2.7 pc-7.example.com csv 1, 192.0.2.8 pc-8.example.com csv 1, 203.0.113.9 other.example.net csv 2, 2001:db8::7 -pc.example.com csv 1" {
		t.Error(got)
	}
	// One file is one line in the audit, and none when it changes nothing.
	b.load("hosts", hostsHead+"192.0.2.7,pc-7.example.com\n")
	if got := b.text("SELECT string_agg(actor || ' ' || action || ' ' || name || ' ' || after, ', ' ORDER BY id) FROM audit WHERE kind = 'host-name'"); got !=
		`Example admin changed hosts.csv {"names_added": 3, "names_changed": 0, "names_removed": 0}, Example admin changed hosts.csv {"names_added": 1, "names_changed": 1, "names_removed": 0}` {
		t.Error(got)
	}
	_, err := b.RollBack(b.ctx, b.admin, i.Id)
	if codeOf(err) != "not_possible" || !strings.Contains(fmt.Sprintf("%+v", err), "names of hosts") {
		t.Errorf("%+v", err)
	}
	if _, err := b.Create(b.ctx, b.operator, inputOf("hosts", hostsHead)); codeOf(err) != "refused" {
		t.Errorf("an operator imports names: %v", err)
	}
}

// What a person gave or changed in flo is no prey of a file, also of a whole one.
func TestAFileOfNamesKeepsWhatPeopleGave(t *testing.T) {
	b := newBench(t)
	b.give("192.0.2.1", "mine.example.com")
	b.load("hosts", hostsHead+"192.0.2.2,file.example.com\n192.0.2.3,edited.example.com\n192.0.2.4,stays.example.com\n")
	_, _, err := b.store.GivenNames.Update(b.ctx, b.operator, int64(b.count("SELECT id FROM given_name WHERE address = '192.0.2.3'")), 1, apitypes.HostNameInput{Address: "192.0.2.3", Name: "by-hand.example.com"}, false)
	must(t, err)
	const before = "192.0.2.1 mine.example.com flo 1, 192.0.2.2 file.example.com csv 1, 192.0.2.3 by-hand.example.com flo 2, 192.0.2.4 stays.example.com csv 1"
	i := b.planOf(b.admin, "hosts", hostsHead+"192.0.2.1,theirs.example.com\n192.0.2.4,stays.example.com\n", true)
	if p := i.Plan; p.Removed != 1 || p.Changed+p.Added != 0 || len(p.Questions) != 1 || p.Questions[0].WinnerValue != "mine.example.com" || p.Questions[0].LoserValue != "theirs.example.com" {
		t.Errorf("%+v", p)
	}
	if !strings.Contains(i.NeedsApproval, "remove 1 of 2 names of hosts") {
		t.Errorf("it needs %q", i.NeedsApproval)
	}
	if got := b.given(); got != before {
		t.Errorf("the plan changed the names: %s", got)
	}
	_, err = b.Apply(b.ctx, b.admin, i.Id, apitypes.ImportChoice{})
	must(t, err)
	if got := b.given(); got != strings.Replace(before, "192.0.2.2 file.example.com csv 1, ", "", 1) {
		t.Errorf("after a whole file: %s", got)
	}
	i = b.planOf(b.admin, "hosts", hostsHead+"192.0.2.1,theirs.example.com\n", false)
	_, err = b.Apply(b.ctx, b.admin, i.Id, apitypes.ImportChoice{ReplaceEdits: true})
	must(t, err)
	if got := b.given(); !strings.HasPrefix(got, "192.0.2.1 theirs.example.com csv 2, ") {
		t.Errorf("with a yes to replace edits: %s", got)
	}
}

func TestAFileWithManyNames(t *testing.T) {
	b := newBench(t)
	file := func(n int) string {
		var text strings.Builder
		text.WriteString(hostsHead)
		for i := range n {
			fmt.Fprintf(&text, "198.%d.%d.%d,pc-%d.example.com\n", 18+i>>16, i>>8&255, i&255, i)
		}
		return text.String()
	}
	if i := b.planOf(b.admin, "hosts", file(settings.MaxEntries+1), false); i.State != "refused" || !strings.Contains(i.Plan.Mistakes[0].Message, "more than 200000 rows") {
		t.Errorf("%s %+v", i.State, i.Plan.Mistakes)
	}
	b.load("hosts", file(settings.MaxEntries))
	if n := b.count("SELECT count(*) FROM given_name"); n != settings.MaxEntries {
		t.Errorf("%d names are there", n)
	}
	if n := b.count("SELECT count(*) FROM audit WHERE kind = 'host-name'"); n != 1 {
		t.Errorf("the audit has %d lines about it", n)
	}
}
