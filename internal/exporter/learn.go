package exporter

import (
	"fmt"
	"slices"
	"strings"
	"time"

	nf "github.com/netsampler/goflow2/v2/decoders/netflow"

	"github.com/robert-patrick-texas/flo/internal/decode"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// learn takes in templates and option data.
func (r *Router) learn(d *domain, at int64) {
	p := &r.packet
	d.News = d.News || p.News
	for _, c := range p.Changes {
		r.event(d, at, model.EventTemplate, describe(c))
	}
	for _, x := range p.Refused {
		if !r.useless[x.ID] {
			r.useless[x.ID] = true
			r.event(d, at, model.EventTemplate, fmt.Sprintf("Template %d cannot be used: it has %d fields, or the router has too many templates. flo reads %d fields at most, each with a length, and keeps %d templates. The data of this template is dropped.", x.ID, x.Fields, decode.MaxFields, decode.MaxTemplates))
		}
	}
	for _, k := range p.Learned.Kinds {
		if !slices.Contains(d.Options, k) {
			d.Options, d.News = append(d.Options, k), true
			slices.Sort(d.Options)
		}
	}
	for _, i := range p.Learned.Interfaces {
		if old, had := r.interfaces[i.Index]; old == i || (!had && len(r.interfaces) >= maxNames) {
			continue
		}
		r.interfaces[i.Index] = i
		if len(r.news) < 2*maxNames {
			r.news = append(r.news, model.RouterInterface{Time: at / 1000, Router: r.id, Index: i.Index, Name: i.Name, Description: i.Description})
		}
	}
	news := p.Rate > 0 && d.sampled(fromFlows, 0, p.Rate, at)
	for _, s := range p.Learned.Samplers {
		news = d.sampled(samplerKey(s.Interface, s.ID), s.ID, s.Rate, at) || news
	}
	if !news {
		return
	}
	if rate, changed := d.highest(); changed {
		d.News = true
		if rate > 1 {
			r.event(d, at, model.EventSampled, fmt.Sprintf("The router reports one packet in %d. Every total that it touches is incomplete: turn sampling off.", rate))
		}
	}
}

func (r *Router) event(d *domain, at int64, kind model.EventKind, detail string) {
	if len(r.events) < maxEvents {
		r.events = append(r.events, model.RouterEvent{Time: at / 1000, Router: r.id, Domain: d.ID, Kind: kind, Detail: detail})
	}
}

// tellClock is how long a clock is wrong before flo tells a person, in ms. When the server of flo stood still for some seconds, such as a virtual
// machine for a snapshot, the packets that waited look like those of a wrong clock, from all routers at once.
const tellClock = 30_000

// checkClock looks whether a clock is wrong by more than flo lets pass, and reports it once when it stays so.
func (r *Router) checkClock(d *domain, at int64) {
	switch off := model.ClockIsOff(d.Behind, d.ClockOff); {
	case off && !d.ClockOff:
		d.ClockOff, d.OffSince = true, at
	case !off:
		d.ClockOff, d.OffSince = false, 0
	case d.OffSince > 0 && at-d.OffSince >= tellClock:
		d.OffSince = 0
		word := "behind"
		if d.Behind < 0 {
			word = "ahead"
		}
		by := time.Duration(max(d.Behind, -d.Behind)) * time.Millisecond
		r.event(d, at, model.EventClock, fmt.Sprintf("The clock of the router is %s %s. flo corrects the times of its flows: set NTP on the router.", by.Round(time.Second), word))
	}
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
