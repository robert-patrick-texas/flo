package model

import (
	"context"
	"errors"
	"io"
	"net/netip"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
)

// The interfaces between the parts. The package that is named after each one implements it, and the
// folder fake has a stand-in for the tests of its users.

// Enricher turns a decoded record into a stored one. Package enrich. Enrich runs on every worker at once
// and allocates nothing but Tags. Use puts new settings in place without a stop.
type Enricher interface {
	Use(*Settings) error
	Enrich(*Record, *Flow)
}

// ErrSpoolFull says that the disk space for waiting flows is used up.
var ErrSpoolFull = errors.New("the spool is full: the flow database has been away for too long, or is too slow")

// FlowSink takes flows for storage. Package spool. When Put returns nil, the flows survive a crash of
// flod. When the spool is full it returns ErrSpoolFull, and the caller counts them as NotStored, for each router. Put does
// not keep the slice: the caller fills it again.
type FlowSink interface {
	Put(context.Context, []Flow) error
}

// HealthSink takes the measures of routers and of the collector itself. Package spool: they wait on disk like the
// flows, or a database that was away would leave a gap in coverage where no flow is missing. A measure that is sent
// twice replaces itself.
//
// So flod can correct one: a router is silent only after 3 minutes without a packet. flod then sends its RouterMinute
// and the CoverageMinute of those 3 minutes again, with Reporting false.
type HealthSink interface {
	PutHealth(context.Context, Health) error
}

// Health is what flod measured in one minute, and what it learned since the last call.
type Health struct {
	Collector  CollectorMinute
	Routers    []RouterMinute
	Coverage   []CoverageMinute
	Senders    []Sender
	States     []RouterState
	Events     []RouterEvent
	Interfaces []RouterInterface
}

// CounterSink takes interface counters from vakr or SNMP. Package chstore.
type CounterSink interface {
	PutCounters(context.Context, []InterfaceCounters) error
}

// SettingsSource gives the settings in force. Nobody changes what it returns; a new version is a new
// value. Package settings for flo-api and flo-worker; flod reads the file.
type SettingsSource interface {
	Current() *Settings
}

// SourceRange is what one source says of one prefix, before the ranking. nil is "not said", and the next
// source decides. An empty value is the word "none": cleared on purpose.
type SourceRange struct {
	Source       string // name of the source, for the page
	Rank         int    // 0 is the highest: CSV
	Prefix       netip.Prefix
	Site         *string // code
	Scope        *Scope
	Class        *Class
	Organization *string // code
	Function     *string
	Tags         map[string]string
	Overrule     string // "", "fields" or "all"
	Expires      time.Time
}

// MergeRanges ranks what the sources say (docs/design/addresses.md). It gives one Range for each prefix,
// with codes already turned into numbers by names, and the values that lost. It does not set Number and
// Since: publishing does, and ranges.Finish then sets Parent and Label. Package ranges.
type MergeRanges func(rows []SourceRange, names *Settings) ([]Range, []RangeConflict, error)

// RangeConflict is a value that a higher source replaced by another one for the same prefix.
type RangeConflict struct {
	Prefix              netip.Prefix
	Field               string
	Winner, WinnerValue string
	Loser, LoserValue   string
	Masked              bool // only an admin may see LoserValue
}

// ExplainRange says for one address which source gave each fact, and which ones lost, by the rules of
// MergeRanges. rows are those whose prefix holds the address, and names the settings: a site that flo does not have
// never wins. The caller first passes the rows through ranges.Unmasked for everyone but an admin, and through
// ranges.Unwatched for a read-only account. Package ranges: Explain.
type ExplainRange func(rows []SourceRange, names *Settings, address netip.Addr) []apitypes.Fact

// Directory looks up what the settings database knows and the settings file does not hold. The query layer
// uses it for names. Package settings. A name that is not known is missing from the map, and is no error.
type Directory interface {
	HostNames(context.Context, []netip.Addr) (map[netip.Addr]string, error)
	// FindHosts gives the addresses of the names that begin with a text, 100 at most.
	FindHosts(ctx context.Context, begin string) ([]netip.Addr, error)
	ASNames(context.Context, []uint32) (map[uint32]string, error)
	// Covering gives what each source says of the ranges that hold an address.
	Covering(context.Context, netip.Addr) ([]SourceRange, error)
}

// Querier answers every question about flows. Package query. It never takes typed text into SQL. An error
// that a person can act on is an apitypes.Problem.
type Querier interface {
	Query(context.Context, Viewer, Query) (*Answer, error)
	Flows(context.Context, Viewer, FlowQuery) (*FlowPage, error)
	Conversations(context.Context, Viewer, ConversationQuery) (*ConversationPage, error)
	// Export writes all rows that match, as CSV or JSON, up to the limit of the options query.export_*.
	Export(context.Context, Viewer, apitypes.ExportRequest, io.Writer) (rows int64, err error)
	Parse(context.Context, Viewer, string) (*Parsed, error)
	Suggest(context.Context, Viewer, string) (*Suggestions, error)
	ExplainAddress(context.Context, Viewer, netip.Addr) (*AddressExplained, error)
	ExplainInterface(ctx context.Context, v Viewer, id int64, at time.Time) (*InterfaceExplained, error)
}

// Importer reads one outside system or file. Packages connect, imports and snmp. The worker compares what
// it gives with what is there, makes the plan, and publishes. ReadSource never changes anything.
type Importer interface {
	ReadSource(context.Context) (*Import, error)
}

// JobFunc does the work of one kind of job. It must be safe to run again from the start. progress takes
// 0 to 1. The result is stored as JSON. Package jobs runs them; alerts, snmp, imports and connect each
// give a map of kind to JobFunc.
type JobFunc func(ctx context.Context, input []byte, progress func(float64)) (result any, err error)
