package model

import (
	"net/netip"
	"time"

	"github.com/robert-patrick-texas/flo/internal/servers"
)

// Settings is the published settings file: all that the collector and the query layer need, checked and
// complete. flo-api and flo-worker publish it, flod loads it, and flogen writes one for its network.
// Lists are sorted by number. Disabled things are in it, because old flows still carry their numbers.
type Settings struct {
	Format      int       `json:"format"` // SettingsFormat
	Version     uint32    `json:"version"`
	PublishedAt time.Time `json:"published_at"`

	Regions       []Region       `json:"regions"`
	Sites         []Site         `json:"sites"`
	Routers       []Router       `json:"routers"`
	Ignored       []netip.Addr   `json:"ignored"` // senders that an admin does not want to see
	Interfaces    []Interface    `json:"interfaces"`
	Circuits      []Circuit      `json:"circuits"`
	Organizations []Organization `json:"organizations"`
	Labels        []Label        `json:"labels"`
	Ranges        []Range        `json:"ranges"`
	Providers     []Provider     `json:"providers"`
	Groups        []Group        `json:"groups"`
	Categories    []Category     `json:"categories"` // in the order in which their rules are tried
	Tags          []Tag          `json:"tags"`
	ASFile        string         `json:"as_file"` // the AS data (contract/csv.md) in the folder of this file, or "". ReadSettings gives the whole path
}

// Fresh says that a router of these settings can be new: flod writes a row for each router at the end of each minute, and has none of a new
// one yet. Later than that, a router without a row is silent.
func (s *Settings) Fresh(now time.Time) bool { return now.Sub(s.PublishedAt) < 2*time.Minute }

const SettingsFormat = 1

type Region struct {
	ID   uint32 `json:"id"`
	Name string `json:"name"`
}

type Site struct {
	ID     uint32   `json:"id"`
	Code   string   `json:"code"`
	Name   string   `json:"name"`
	Region uint32   `json:"region"`
	Kind   SiteKind `json:"kind"`
	Behind uint32   `json:"behind,omitempty"` // the site whose firewall it lies behind, such as a DMZ or a VPN (D-64). 0: none
	// Deleted says that only old flows carry its number. It keeps Behind: a rebuild must count those flows as before.
	Deleted bool `json:"deleted,omitempty"`
}

type Router struct {
	ID       uint32     `json:"id"`
	Name     string     `json:"name"`
	Address  netip.Addr `json:"address"` // the one it sends flows from
	Site     uint32     `json:"site"`
	Position string     `json:"position"` // as in docs/design/counting.md; information, never a rule
	Retired  bool       `json:"retired"`  // it sends no more; its past flows keep its name
}

// Interface keeps one identity while its index changes: a router can renumber when it restarts.
type Interface struct {
	ID          uint32        `json:"id"`
	Router      uint32        `json:"router"`
	Name        string        `json:"name"`
	Source      string        `json:"source,omitempty"` // who gave its name: "vakr", "snmp", "router", "csv" or "flo"
	Description string        `json:"description"`
	Speed       uint64        `json:"speed"` // bit/s; 0: not known
	Role        Role          `json:"role"`
	Measured    string        `json:"measured,omitempty"` // MeasuredLeaving, or "": as it arrives, which is the default
	Class       Class         `json:"class"`              // default class of addresses that arrive on it; 0: none
	Addresses   []netip.Addr  `json:"addresses"`          // its own, for the peer router rule: IPv4, IPv6, link-local, and shared ones (HSRP, VRRP)
	Indexes     []IndexPeriod `json:"indexes"`            // oldest first; two periods of a router never share an index
}

// MeasuredLeaving says that the router measures what arrives on an interface where it leaves, such as on the LANs (D-66).
const MeasuredLeaving = "leaving"

// Leaving says whether what arrives here counts by the records that the router makes as it leaves. Then those of its arrival do not count.
func (x *Interface) Leaving() bool { return x != nil && x.Measured == MeasuredLeaving }

// IndexPeriod says when an index meant this interface. A record belongs to the period that holds the time when the
// router sent it: Record.Sent. A period that is published late began in the past, so flo-worker
// then rebuilds the marks (kind role) from its From on.
type IndexPeriod struct {
	Index uint32     `json:"index"`
	From  time.Time  `json:"from"`
	To    *time.Time `json:"to"` // nil: still valid
}

type Circuit struct {
	ID        uint32 `json:"id"`
	Name      string `json:"name"`
	Carrier   string `json:"carrier"`
	Interface uint32 `json:"interface"` // Interface.ID
	RateIn    uint64 `json:"rate_in"`   // bit/s
	RateOut   uint64 `json:"rate_out"`
	Backup    bool   `json:"backup"`
	Internet  bool   `json:"internet"` // it leads to the Internet, not to the WAN
}

type Organization struct {
	ID     uint32 `json:"id"`
	Code   string `json:"code"`
	Name   string `json:"name"`
	Parent uint32 `json:"parent"` // 0: none. A parent includes its children
}

type Label struct {
	ID       uint32 `json:"id"`
	Name     string `json:"name"`
	Slug     string `json:"slug"`
	Disabled bool   `json:"disabled"`
}

// Range is one row of the merged table: one for each prefix that any source, label, group, rule or watch
// list names. Its facts are complete: ranking, containing ranges and overrule are already applied. So
// the smallest Range that holds an address says everything, and nobody looks at the larger ones.
//
// A range that is gone keeps its row, with Ended, for as long as the longest summary is kept: stored flows still
// carry its number. Its facts are those of the range that holds the prefix now, so a question about an
// organization or a label finds the old flows too.
type Range struct {
	Number       uint32            `json:"number"`
	Prefix       netip.Prefix      `json:"prefix"`
	Parent       uint32            `json:"parent"` // the smallest range around it, or RangeInternet, RangeUnassigned, or RangeNone for multicast
	Since        time.Time         `json:"since"`  // published first. Older flows carry another number: contract/query.md, "Range numbers"
	Ended        *time.Time        `json:"ended"`  // nil: in force. Else no new flow gets the number: flod skips the row
	Site         uint32            `json:"site"`   // SiteOutside and SiteUnknown are values too
	Scope        Scope             `json:"scope"`
	Class        Class             `json:"class"`
	ClassGiven   bool              `json:"class_given,omitempty"` // a source gave it internal, extranet or internet: the class of an interface does not replace it
	Organization uint32            `json:"organization"`          // 0: none, which is a value in reports
	Label        uint32            `json:"label"`                 // the label that applies; disabled ones are passed over. 0: none
	Function     string            `json:"function"`
	Tags         map[string]string `json:"tags,omitempty"` // address tags, looked up when a query runs
	// WatchOnly says that nothing but the list of watched and threat ranges names the prefix. A read-only account sees the
	// range around it in its place (D-32). It stays on a range that has ended.
	WatchOnly bool `json:"watch_only,omitempty"`
}

// Provider is a published list of addresses, such as Microsoft 365. All its prefixes share one number.
type Provider struct {
	Number   uint32         `json:"number"`
	Name     string         `json:"name"`
	Slug     string         `json:"slug"`
	Order    int            `json:"order"` // the lower one wins where two lists hold a prefix of the same size
	Prefixes []netip.Prefix `json:"prefixes"`
}

// MaxGroupDepth is how deep groups may stand in groups. Publishing refuses more, and a circle.
const MaxGroupDepth = 10

// Group is a filter on the far end of a conversation. It applies when a query runs.
type Group struct {
	ID       uint32  `json:"id"`
	Name     string  `json:"name"`
	Slug     string  `json:"slug"`
	Rest     bool    `json:"rest"` // Internet and Internet other: everything that Excludes does not hold
	Includes Members `json:"includes"`
	Excludes Members `json:"excludes"`
	Order    int     `json:"order"` // where a chart needs one group for each conversation, the lower one wins
	Disabled bool    `json:"disabled"`
}

// Members is what a group includes or leaves out. The lists add up. Every prefix named here is a Range too.
type Members struct {
	Enterprise bool           `json:"enterprise,omitempty"` // every address that is not outside (Scope.Outside): NAT addresses and multicast too
	Sites      []uint32       `json:"sites,omitempty"`
	Labels     []uint32       `json:"labels,omitempty"`
	Providers  []uint32       `json:"providers,omitempty"` // Provider.Number
	Classes    Class          `json:"classes,omitempty"`   // any of them, as the flow carries it from its arrival
	Prefixes   []netip.Prefix `json:"prefixes,omitempty"`
	Groups     []uint32       `json:"groups,omitempty"` // never a circle: publishing refuses it
}

type Category struct {
	ID       uint16 `json:"id"`
	Name     string `json:"name"`
	Slug     string `json:"slug"`
	Slot     uint8  `json:"slot"` // its color, 1 to 8. 0: none, so it joins Other in a chart
	Disabled bool   `json:"disabled"`
	Rules    []Rule `json:"rules"` // any one is enough
}

type Tag struct {
	ID       uint32     `json:"id"`
	Name     string     `json:"name"`
	Slug     string     `json:"slug"`
	Rules    []Rule     `json:"rules"`
	From     *time.Time `json:"from"` // nil: no limit
	To       *time.Time `json:"to"`
	Disabled bool       `json:"disabled"` // it still marks flows; only pages hide it
	Deleted  bool       `json:"deleted"`  // it marks nothing more
}

// Rule matches a record when every test that it has holds. Ports and addresses are tested on the same
// end, and either end will do: "UDP 3478 at Microsoft" never matches a user's own port 3478. A changed
// rule gets a new number, so the number in a flow always says what was tested.
type Rule struct {
	Number     uint32         `json:"number"`
	DSCP       []uint8        `json:"dscp,omitempty"`
	Protocols  []uint8        `json:"protocols,omitempty"`
	Ports      []PortRange    `json:"ports,omitempty"`
	Prefixes   []netip.Prefix `json:"prefixes,omitempty"`
	Labels     []uint32       `json:"labels,omitempty"`
	Providers  []uint32       `json:"providers,omitempty"`
	Sites      []uint32       `json:"sites,omitempty"`
	Classes    Class          `json:"classes,omitempty"` // never threat or watched: publishing refuses it (D-26)
	Groups     []uint32       `json:"groups,omitempty"`  // tags only
	RouterApps []string       `json:"router_apps,omitempty"`
}

// PortRange is some ports in a row, both ends included.
type PortRange = servers.PortRange
