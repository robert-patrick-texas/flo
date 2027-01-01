// Package enrich turns a record as a router sent it into a flow as flo stores it: what each address is, whether the
// record counts, its category and tags, and who started the conversation. The facts of addresses come from package
// ranges, the mark from counting, and the category and tags from category.
package enrich

import (
	"fmt"
	"log/slog"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"github.com/robert-patrick-texas/flo/internal/category"
	"github.com/robert-patrick-texas/flo/internal/counting"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/ranges"
)

var _ model.Enricher = (*Enricher)(nil)

// Enricher adds to each record what flo knows on its arrival, by the newest settings that it was given.
type Enricher struct {
	inForce atomic.Pointer[rules]
	recent  *conversations
	log     *slog.Logger

	loading sync.Mutex // one Use at a time
	as      asData
}

// rules is one version of the settings, made ready. Nobody changes it: a record sees one version from end to end.
type rules struct {
	version  uint32
	ranges   *ranges.Table
	counting *counting.Rules
	category *category.Rules
	fault    string // why the AS data is not that of these settings
}

// New makes an Enricher with its first settings. The log gets a warning when the AS data cannot be used.
func New(s *model.Settings, log *slog.Logger) (*Enricher, error) {
	return newEnricher(s, log, remembered)
}

func newEnricher(s *model.Settings, log *slog.Logger, conversations int) (*Enricher, error) {
	e := &Enricher{recent: newConversations(conversations), log: log}
	if err := e.Use(s); err != nil {
		return nil, err
	}
	return e, nil
}

// Use puts new settings in force, without a stop. After an error, those from before stay in force.
//
// AS data that cannot be read is no error: it only names networks outside, and must not hold back a correction of
// what counts. The data from before stays in use, and Faults says so.
func (e *Enricher) Use(s *model.Settings) error {
	e.loading.Lock()
	defer e.loading.Unlock()
	fault := e.as.load(s.ASFile)
	if fault != "" {
		e.log.Warn(fault)
	}
	addresses, err := ranges.NewTable(s, e.as.data)
	if err != nil {
		return fmt.Errorf("version %d of the settings cannot be used: %w", s.Version, err)
	}
	what, err := category.New(s)
	if err != nil {
		return fmt.Errorf("version %d of the settings cannot be used: %w", s.Version, err)
	}
	e.inForce.Store(&rules{version: s.Version, ranges: addresses, counting: counting.New(s), category: what, fault: fault})
	return nil
}

// Faults says what a person should know of the settings in force.
func (e *Enricher) Faults() []string {
	if fault := e.inForce.Load().fault; fault != "" {
		return []string{fault}
	}
	return nil
}

// Enrich fills f from r. It allocates only for tags.
func (e *Enricher) Enrich(r *model.Record, f *model.Flow) {
	now := e.inForce.Load()
	src, dst := now.ranges.Find(r.Src), now.ranges.Find(r.Dst)
	addAS(&src, r.SrcAS)
	addAS(&dst, r.DstAS)
	in, role := now.counting.Input(r)
	if in != nil && in.Class != 0 && !src.ClassGiven {
		// The interface says who is behind it, such as a partner. It is a default: a class that a source gave stays, such as that of
		// an employee inside the subnet of a partner. A watched and a threat range stay what they are too.
		src.Class = src.Class&^(model.ClassInternal|model.ClassInternet) | in.Class
	}
	f.Record = *r
	f.SrcFacts, f.DstFacts = src.Facts, dst.Facts
	f.InRole, f.Mark = role, now.counting.Mark(r, in, role, src.Facts, dst.Facts)
	f.Category, f.Rule = now.category.Category(r, &src, &dst)
	f.Initiator = e.recent.initiator(r, dst.Scope)
	f.Tags = now.category.Tags(r, &src, &dst)
	f.Settings = now.version
}

// addAS takes the AS number that the router sent when the AS data has none, for an outside address. Many routers send
// a private number, which names nobody.
func addAS(e *ranges.End, sent uint32) {
	private := sent >= 64512 && sent <= 65535 || sent >= 4_200_000_000 || sent == 23456
	if e.AS == 0 && e.Scope.Outside() && !private {
		e.AS = sent
	}
}

// asData is the AS data in use, and the file that it came from. A file is read again only when it changed.
type asData struct {
	data  *ranges.AS
	path  string
	size  int64
	since time.Time
}

// load says what is wrong with the file, or "".
func (a *asData) load(path string) (fault string) {
	if path == "" {
		*a = asData{}
		return ""
	}
	about, err := os.Stat(path)
	if err == nil && path == a.path && about.Size() == a.size && about.ModTime().Equal(a.since) {
		return ""
	}
	var read *ranges.AS
	if err == nil {
		read, err = ranges.ReadAS(path)
	}
	if err != nil {
		use := "flod uses the AS data from before"
		if a.data == nil {
			use = "flod has no AS data, and uses the AS numbers that the routers send"
		}
		return fmt.Sprintf("%s: get the AS data again: %v", use, err)
	}
	*a = asData{read, path, about.Size(), about.ModTime()}
	return ""
}
