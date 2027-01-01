package query

import (
	"net/netip"
	"slices"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// question is one Query after everything in it is checked and looked up. The builders of SQL read it.
type question struct {
	ix     *index
	reader bool // the viewer may not know which ranges are watched or a threat (D-26)
	view   apitypes.QueryView
	every  bool // records of every mark: the view "all" of a list of records

	terms  []term
	sizes  []term // bytes, packets, seconds: they test a whole conversation, or one record
	by     []column
	dir    model.Direction // 0: both
	hosts  bool            // the measure is the number of different hosts at the far end
	both   bool            // each row has all of its own traffic, at both ends of a flow (contract/query.md, "both_ends")
	paired bool            // Host pairs may answer: they are counted here (retention.pair_days), and the question did not leave them
	byHour bool            // it is about bytes, and no point is shorter than an hour
	pairs  bool            // each row is a conversation: where both ends could be near, the left one is
	among  []netip.Addr    // the read is held to what these take part in. nil: it is not
	once   bool            // a record that arrived and left by chosen interfaces counts once
	whole  bool            // the read for the rows gives the total of all hosts too: see oneRead

	pairsFirst bool // see Querier

	zone   *time.Location
	parts  int64 // ms of one part of an hour in which the hour of the day never changes: 0 when nobody asks for it
	points bool  // the answer has points, and one can be a day: in a zone with half an hour it begins inside an hour of UTC

	chosen  *chosen  // view interface: which interfaces
	joined  bool     // routers in a row: each direction of a conversation from one router
	centers bool     // the data center on the way: contract/query.md
	tunnels []uint32 // for it: the routers with the interface of a tunnel
	exits   bool     // also what a router at a firewall kept of the traffic that leaves there: see byGateway

	need      map[string]bool // the facts of a flow that the question reads
	family    family
	strangers bool           // traffic between two outside addresses is in the period: see eitherEnd
	hidden    pairs          // for a reader: from each range that he does not see to the one that shows in its place
	fresh     []*model.Range // new ranges: older records carry the number of a larger one
	until     int64          // ms: up to when they do, or up to when host_5m has nothing of the host that is named
	counts    *counts        // how far flo-worker counted the tables of the question. nil: it reads no such table
	wide      bool           // its servers have too many entries for a question to the records
	notes     []string
}

// column is one field of group_by.
type column struct{ end, field string }

// facts that a summary by site, by range and so on holds. The time is in all of them.
var (
	pairFacts    = []string{"site", "app", "initiator"}
	rangeFacts   = []string{"site", "app", "initiator", "range", "provider", "scope", "class"}
	outsideFacts = []string{"site", "app", "provider", "as", "outside-scope"}
	lineFacts    = []string{"router", "interface", "app", "dscp"}
)

// factOf says which stored fact a field comes from.
func factOf(field string) string {
	switch field {
	case "region", "site_kind":
		return "site"
	case "label", "organization":
		return "range"
	case "role", "circuit", "carrier":
		return "interface"
	case "hour", "weekday":
		return ""
	}
	return field
}

func columnsOf(names []string) []column {
	var out []column
	for _, name := range names {
		end, f, _ := model.FindField(name)
		if f.Ends && end == "" {
			end = "near"
			if f.Name == "group" {
				end = "far"
			}
		}
		out = append(out, column{end, f.Name})
	}
	return out
}

func (q *question) has(field string) bool {
	return slices.ContainsFunc(q.by, func(c column) bool { return c.field == field })
}

// prepare works out which facts the question needs and which family of tables answers it.
func (q *question) prepare() error {
	q.need = map[string]bool{}
	if q.reader {
		q.hidden = q.ix.visible()
	}
	for _, t := range q.terms {
		q.needs(t.field, t.ids)
	}
	for _, c := range q.by {
		var ids []uint32
		if c.field == "group" {
			for _, g := range q.ix.ordered(q.reader) {
				ids = append(ids, g.ID)
			}
		}
		q.needs(c.field, ids)
	}
	q.pairs = q.has("conversation")
	if q.centers = q.has("data_center"); q.centers {
		q.need["router"] = true
	}
	if q.view == apitypes.QueryViewInterface {
		if err := q.choose(); err != nil {
			return err
		}
	}
	q.pick()
	return nil
}

func (q *question) needs(field string, ids []uint32) {
	if field == "group" {
		if slices.Contains(ids, 0) {
			for _, g := range q.ix.ordered(q.reader) {
				ids = append(ids, g.ID)
			}
		}
		q.ix.facts(ids, q.need, 0)
		return
	}
	if isClock(field) {
		q.parts = hour
	}
	if f := factOf(field); f != "" {
		q.need[f] = true
	}
}

func isClock(field string) bool { return field == "hour" || field == "weekday" }

func (q *question) clocks() (out []column) {
	for _, c := range q.by {
		if isClock(c.field) {
			out = append(out, c)
		}
	}
	return out
}

func (q *question) within(facts []string) bool {
	for f, needed := range q.need {
		if needed && !slices.Contains(facts, f) {
			return false
		}
	}
	return true
}

// pick chooses the family of tables.
func (q *question) pick() {
	q.family = q.choice()
	if q.need["provider"] && !slices.Equal(q.family, outside) {
		q.need["range"] = true // the number of a list is a range number
	}
}

// choice is the first family of the view that holds every fact (contract/query.md, "Which table").
func (q *question) choice() family {
	switch {
	case q.ofHostPairs():
		return hostPairs
	case q.hosts || q.every || q.joined || q.centers || len(q.sizes) > 0:
		return records
	case q.view == apitypes.QueryViewInterface:
		if q.within(lineFacts) {
			return lines
		}
		return records
	case q.view == apitypes.QueryViewOutside:
		if q.outside() {
			return outside
		}
		return records
	case q.need["server"] && q.within(serverFacts):
		return serverTables
	case q.within(pairFacts):
		return sitePairs
	case q.heldOutside() && q.outside():
		return outside
	}
	if q.within(rangeFacts) {
		return rangePairs
	}
	if q.ofHosts() {
		return hosts5m
	}
	return records
}

// heldOutside says that a term holds the question to traffic with an end of scope internet.
func (q *question) heldOutside() bool {
	return slices.ContainsFunc(q.terms, func(t term) bool {
		if t.not || t.end == "near" || t.end == "src" || t.end == "dst" {
			return false
		}
		switch t.field {
		case "scope":
			return len(t.ids) == 1 && t.ids[0] == uint32(model.ScopeInternet)
		case "as", "provider":
			return !slices.Contains(t.ids, 0)
		}
		return false
	})
}

// outside says that the summary outside holds every fact. It knows the scope of the outside end only, so the one
// question about a scope that it can answer is "the far end is outside". It has a flow of a known range inside a published
// list under no list.
func (q *question) outside() bool {
	if q.need["provider"] && q.ix.inLists() || q.strangers && q.eitherEnd() {
		return false
	}
	need := q.need
	defer func() { q.need = need }()
	q.need = map[string]bool{}
	for f, needed := range need {
		q.need[f] = needed
	}
	if q.need["scope"] && !q.has("scope") && q.scopesAreOutside() {
		q.need["scope"], q.need["outside-scope"] = false, true
	}
	return q.within(outsideFacts)
}

// eitherEnd says that the question is about the provider or the AS number of another end than the far one. When both ends
// are outside, the summary outside has those of the destination only.
func (q *question) eitherEnd() bool {
	theirs := func(field string) bool { return field == "as" || field == "provider" || field == "group" }
	return slices.ContainsFunc(q.terms, func(t term) bool { return theirs(t.field) && !t.narrows }) ||
		slices.ContainsFunc(q.by, func(c column) bool { return theirs(c.field) && c.end != "far" })
}

// scopesAreOutside says that every scope in the question is "outside, at the far end". What is seen outside the firewall can
// have no end outside, such as a tunnel between two sites, and the summary does not tell it from the rest.
func (q *question) scopesAreOutside() bool {
	if q.view == apitypes.QueryViewOutside {
		return false
	}
	for _, t := range q.terms {
		if t.field == "group" {
			return false
		}
		if t.field == "scope" && (t.not || t.end == "near" || t.end == "src" || t.end == "dst" || len(t.ids) != 1 || t.ids[0] != uint32(model.ScopeInternet)) {
			return false
		}
	}
	return !q.has("group")
}

// ofHosts says that host_5m can answer: a ranking of enterprise hosts at the near end, or one enterprise host. With two
// hosts, one row cannot say whether the other end is selected too. Beside a place, a host without an end can be the far
// one, and host_5m keeps the row of the near one.
func (q *question) ofHosts() bool {
	for _, c := range q.by {
		if c.field == "host" && c.end != "near" || c.field == "initiator" {
			return false
		}
	}
	named := 0
	for _, t := range q.terms {
		if t.field != "host" {
			continue
		}
		if named++; named > 1 || t.not || len(t.addrs) != 1 || !q.ix.enterprise(t.addrs[0]) {
			return false
		}
		if t.end != "near" && (t.end != "" || q.anchors()[0].rank != t.rank) {
			return false
		}
	}
	for f, needed := range q.need {
		if needed && f != "site" && f != "host" {
			return false
		}
	}
	return q.need["host"]
}

// hostTerm says that the question is held to one host.
func (q *question) hostTerm() bool {
	return slices.ContainsFunc(q.terms, func(t term) bool { return t.field == "host" })
}
