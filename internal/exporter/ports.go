package exporter

import (
	"fmt"
	"strings"

	nf "github.com/netsampler/goflow2/v2/decoders/netflow"

	"github.com/robert-patrick-texas/flo/internal/decode"
)

// notMetered is how long an entry interface may send no record of traffic that did leave, before flo says that nothing
// counts it.
const notMetered = 10 * minute

// ports are the interfaces that the flows of a router name.
type ports struct {
	version uint32          // of the settings that seen belongs to
	seen    map[uint32]bool // looked up already
	strange map[uint32]bool // not in the settings, and reported
	uses    map[uint32]*use // only for a router that also meters leaving traffic
}

// use is what the records of one interface say about its metering.
type use struct {
	entry       bool
	since, last int64 // the first and the last record of traffic that came in here and left, since the last arrival
}

// news says whether an index is one that the settings do not have, and that nobody was told of. It looks once for each
// version of the settings.
func (p *ports) news(index, version uint32, known func() bool) bool {
	if p.seen == nil || p.version != version {
		p.version, p.seen = version, map[uint32]bool{}
	}
	if p.seen[index] || len(p.seen) >= maxNames {
		return false
	}
	p.seen[index] = true
	if known() {
		delete(p.strange, index)
		return false
	}
	if p.strange[index] || len(p.strange) >= maxNames {
		return false
	}
	if p.strange == nil {
		p.strange = map[uint32]bool{}
	}
	p.strange[index] = true
	return true
}

func (p *ports) arrive(index uint32, at int64) {
	if p.uses != nil {
		if u := p.uses[index]; u != nil {
			u.since, u.last = 0, 0
		}
	}
}

func (p *ports) leave(index uint32, entry bool, at int64) {
	if p.uses == nil {
		p.uses = map[uint32]*use{}
	}
	u := p.uses[index]
	if u == nil {
		if len(p.uses) >= maxNames {
			return
		}
		u = new(use)
		p.uses[index] = u
	}
	u.entry, u.last = entry, max(u.last, at)
	if u.since == 0 {
		u.since = at
	}
}

// unmetered says whether traffic left in a minute that no record of an arrival has. now is in ms.
func (p *ports) unmetered(m, now int64) bool {
	for _, u := range p.uses {
		if u.entry && u.since > 0 && now-u.since >= notMetered && u.since < (m+1)*minute && u.last >= m*minute {
			return true
		}
	}
	return false
}

// describe says in words how a template changed.
func describe(c decode.Change) string {
	added, removed := missingIn(c.New.Fields, c.Old.Fields), missingIn(c.Old.Fields, c.New.Fields)
	text := fmt.Sprintf("Template %d changed.", c.New.ID)
	if len(added) > 0 {
		text += " New: " + strings.Join(added, ", ") + "."
	}
	if len(removed) > 0 {
		text += " Gone: " + strings.Join(removed, ", ") + "."
	}
	if len(added)+len(removed) == 0 {
		text += " It has the same fields with another order or length."
	}
	return text
}

// missingIn names the fields of a that b does not have.
func missingIn(a, b []nf.Field) []string {
	type number struct {
		vendor uint32
		field  uint16
	}
	have := map[number]bool{}
	for _, f := range b {
		have[number{f.Pen, f.Type}] = true
	}
	var out []string
	for _, f := range a {
		if have[number{f.Pen, f.Type}] {
			continue
		}
		name := decode.FieldName(f)
		if name == "" {
			name = fmt.Sprintf("%d/%d", f.Pen, f.Type)
		}
		out = append(out, name)
	}
	return out
}
