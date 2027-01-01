package model

import (
	"net/netip"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
)

// Import is what a file or an outside system supplies. A list that is nil was not read, and changes
// nothing. A list that is empty says that the source has none. Things name each other by code or name,
// because an import can bring a site and its routers together, before either has an ID.
type Import struct {
	Sites         []ImportedSite
	Routers       []ImportedRouter
	Interfaces    []ImportedInterface
	Circuits      []ImportedCircuit
	Organizations []ImportedOrganization
	Labels        []ImportedLabel
	Ranges        []SourceRange
	Servers       []ImportedServer
	Providers     []ImportedProvider
	AS            []ASRange
	Mistakes      []apitypes.FieldProblem // one is enough to stop the import
	Notes         []string                // what the source has and flo left out, with the reason. They stop nothing
}

// Every row has the line of the file that it came from, or 0. A field that is "" or nil was not said, and
// keeps the value that is there. HirdirID and VakrID are the keys of the other tool: names and
// addresses change, the key does not. Ended says that the source retired the thing. A thing that is
// missing from a source is never taken as ended.

type ImportedSite struct {
	Line                int
	Code, Name, Region  string
	Kind                SiteKind // 0: not said
	Latitude, Longitude *float64
	Behind              string // the codes of the sites whose firewalls it lies behind, with a space between them. none takes them away
	HirdirID            string
	Ended               bool
}

type ImportedRouter struct {
	Line                           int
	Name, Site, Location, Position string
	Address                        netip.Addr   // the one it sends flows from
	Propose                        []netip.Addr // others that it has: a person confirms which one sends
	InterfacesFrom                 string
	HirdirID, VakrID               string
	Ended                          bool
}

// ImportedInterface is an interface as its router, vakr or a CSV names it now.
type ImportedInterface struct {
	Line              int
	Router            string // name of the router
	Index             uint32 // 0: not said
	Name, Description string
	Speed             uint64
	Role              Role     // 0: not said
	Measured          string   // arriving or leaving: Interface.Measured. "": not said
	OnlySites         []string // the codes of Interface.Only. nil: not said. Empty: any source
	Class             Class
	Addresses         []netip.Addr
	Since             time.Time // the router's restart, when it is known: the index is valid from then on, and flo-worker rebuilds the marks from there
}

type ImportedCircuit struct {
	Line              int
	Name, Carrier     string
	Router, Interface string
	RateIn, RateOut   uint64 // bit/s
	Backup, Internet  *bool
	HirdirID          string
	Ended             bool
}

type ImportedOrganization struct {
	Line               int
	Code, Name, Parent string
}

type ImportedLabel struct {
	Line   int
	Label  string
	Prefix netip.Prefix
}

type ImportedServer struct {
	Line          int
	Name          string
	Protocol      uint8
	PublicAddress netip.Addr
	PublicPort    uint16 // 0: all
	ServerAddress netip.Addr
	ServerPort    uint16
	Site          string
	From          time.Time
}

type ImportedProvider struct {
	Name     string
	Prefixes []netip.Prefix
}

// ASRange is one line of the AS data: who announces a prefix.
type ASRange struct {
	Prefix netip.Prefix
	AS     uint32
	Name   string
}
