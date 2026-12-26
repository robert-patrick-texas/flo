package ranges

import (
	"cmp"
	"fmt"
	"net/netip"
	"slices"

	"github.com/gaissmai/bart"

	"github.com/robert-patrick-texas/flo/internal/model"
)

// End is what flo knows of one end of a flow.
type End struct {
	model.Facts
	Label uint32 // the label of the range. 0: none
	// ClassGiven says that a source gave the class, so that of an interface does not replace it.
	ClassGiven bool
	Provider   uint32 // the published list that holds an outside address. 0: none
}

var (
	internet   = End{Facts: model.Facts{Range: model.RangeInternet, Site: model.SiteOutside, Scope: model.ScopeInternet, Class: model.ClassInternet}}
	unassigned = End{Facts: model.Facts{Range: model.RangeUnassigned, Site: model.SiteUnknown, Scope: model.ScopePrivate, Class: model.ClassInternal}}
	nowhere    = End{Facts: model.Facts{Range: model.RangeNone, Site: model.SiteNone, Scope: model.ScopeNone, Class: model.ClassInternal}}
)

// Table finds the facts of an address, from one version of the settings. It never changes, so every worker may use it at once.
type Table struct {
	ranges    *bart.Table[End]
	providers *bart.Table[uint32]
	as        *bart.Table[uint32]
}

// NewTable makes the table of the ranges in force, for the collector: it refuses a range that is not complete. as may be nil:
// then no AS number is known.
func NewTable(s *model.Settings, as *AS) (*Table, error) {
	for i := range s.Ranges {
		r := &s.Ranges[i]
		if !r.Prefix.IsValid() || r.Number == 0 || r.Site == 0 || r.Scope == 0 || r.Class == 0 {
			return nil, fmt.Errorf("range %d (%s) lacks a number, a site, a scope or a class: publish the settings again", r.Number, r.Prefix)
		}
	}
	t := TableOf(s)
	if as != nil {
		t.as = as.table
	}
	return t, nil
}

// TableOf makes the table without AS numbers, from settings that are published.
func TableOf(s *model.Settings) *Table {
	t := &Table{ranges: new(bart.Table[End]), providers: new(bart.Table[uint32]), as: new(bart.Table[uint32])}
	for i := range s.Ranges {
		if r := &s.Ranges[i]; r.Ended == nil {
			t.ranges.Insert(r.Prefix, End{Facts: model.Facts{Range: r.Number, Site: r.Site, Scope: r.Scope, Class: r.Class}, Label: r.Label, ClassGiven: r.ClassGiven})
		}
	}
	// Private space that no range of the enterprise holds is still not on the Internet, not even with a range for all
	// of the Internet around it.
	for _, p := range privateSpace {
		_, own := t.ranges.Get(p)
		if around, held := t.ranges.LookupPrefix(p); !own && (!held || around.Scope.Outside()) {
			t.ranges.Insert(p, unassigned)
		}
	}
	// No range that is larger, such as 0.0.0.0/0, gives a multicast address a site.
	for _, p := range noSiteSpace {
		if e, ok := t.ranges.Get(p); !ok || e.Scope != model.ScopeNone {
			t.ranges.Insert(p, nowhere)
		}
	}
	// Two lists can hold the same prefix: the one with the lowest order is put in last.
	lists := slices.SortedStableFunc(slices.Values(s.Providers), func(a, b model.Provider) int { return cmp.Compare(b.Order, a.Order) })
	for _, l := range lists {
		for _, p := range l.Prefixes {
			t.providers.Insert(p, l.Number)
		}
	}
	return t
}

// ListOf gives the published list that holds all of a prefix. 0: none.
func (t *Table) ListOf(p netip.Prefix) uint32 {
	n, _ := t.providers.LookupPrefix(p)
	return n
}

// Listed says that a published list holds a part of a prefix.
func (t *Table) Listed(p netip.Prefix) bool { return t.providers.OverlapsPrefix(p) }

// Find gives the facts of an address: those of the smallest range that holds it, else of the provider whose list
// holds it, else of the kind of address space. The AS number is that of the AS data, for an outside address only.
func (t *Table) Find(a netip.Addr) End {
	if !a.IsValid() {
		return nowhere // the router sent none
	}
	e, held := t.ranges.Lookup(a)
	if !held {
		e = internet
	}
	if e.Scope.Outside() { // a list never says that private space is on the Internet
		if list, ok := t.providers.Lookup(a); ok {
			if e.Range < model.FirstNumber {
				e.Range = list
			}
			e.Provider = list
		}
	}
	if e.Scope.Outside() {
		e.AS, _ = t.as.Lookup(a)
	}
	return e
}
