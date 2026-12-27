package tui

import (
	"cmp"
	"fmt"
	"net/url"

	tea "charm.land/bubbletea/v2"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/format"
)

// iface is the page of one interface: what filled this circuit?
type iface struct {
	id    string
	lists lists
}

func (o *iface) ready() *lists {
	if o.lists.all == nil {
		o.lists.all = []ranked{newRanked("apps", "app", ""), newRanked("near", "near.host", ""), newRanked("far", "far.host", "At the other end")}
	}
	return &o.lists
}

func (o iface) clone() screen {
	o.lists = o.lists.clone()
	return &o
}

func (o *iface) asks(s selection) []question {
	return append([]question{post("page", "/interfaces/"+url.PathEscape(o.id)+"/page", s.focus(), new(apitypes.InterfacePage), s.every())}, o.ready().asks(s, 20)...)
}

func (o *iface) press(m *Model, key string) (tea.Cmd, bool) { return o.ready().press(m, key) }
func (*iface) keys() string                                 { return "Tab next list  Enter narrow  o open host" }

func (o *iface) draw(m *Model, w, h int) []string {
	a, words := got[apitypes.InterfacePage](m, "page")
	if a == nil {
		return append(append([]string{strong("Interface " + cut(m.selection.choices[0].label, w-10)), ""}, wrap(words, w)...), "")
	}
	x := a.Interface
	out := []string{strong(cut("Interface "+x.Router.Name+" "+x.Name+" at "+x.Site.Name, w))}
	facts := "Role " + roleWords(x.Role) + ", " + cmp.Or(x.Description, "no description")
	if a.Circuit.Id != 0 {
		facts += ", circuit " + a.Circuit.Name
		if a.Circuit.Carrier != "" {
			facts += " of " + a.Circuit.Carrier
		}
	}
	out = append(out, cut(facts, w))
	out = append(out, figures(a, w)...)
	out = append(out, cut(a.Note+" "+problems(a), w))
	out = append(out, m.counters(a, w)...)
	out = append(out, "")
	return append(out, o.ready().draw(m, w, h-len(out))...)
}

func problems(a *apitypes.InterfacePage) string {
	if a.Errors == nil || a.Drops == nil {
		return "Nobody reads its counters for errors and drops."
	}
	return format.Count(float64(*a.Errors)) + " errors, " + format.Count(float64(*a.Drops)) + " drops."
}

// figures are the five numbers of an interface, in both directions (R-19).
func figures(a *apitypes.InterfacePage, w int) []string {
	bits := func(n *int64) string {
		if n == nil {
			return "-"
		}
		v := float64(*n)
		return amount(&v, apitypes.MeasureBitsPerSecond)
	}
	mean := func(v *float64) string {
		if v == nil {
			return "-"
		}
		return amount(v, apitypes.MeasureBitsPerSecond)
	}
	columns := []column{{width: 4}, {title: "Circuit", width: 10, right: true}, {title: "Port", width: 10, right: true, spare: true}, {title: "Measured", width: 10, right: true}, {title: "By flows", width: 9, right: true}, {title: "95th perc.", width: 10, right: true}, {title: "Of circuit", width: 10, right: true, spare: true}}
	row := func(name string, f apitypes.FiveFigures) []string {
		explained, full := "-", "-"
		if f.Explained != nil {
			explained = format.Percent(*f.Explained)
		}
		if f.P95 != nil && f.CircuitRate != nil && *f.CircuitRate > 0 {
			full = format.Percent(*f.P95 / float64(*f.CircuitRate))
		}
		return []string{name, bits(f.CircuitRate), bits(f.PortSpeed), mean(f.Measured), explained, mean(f.P95), full}
	}
	t := table{}
	return t.draw(columns, [][]string{row("In", a.In), row("Out", a.Out)}, w, 3)
}

// counters draws what the interface counted, or what the flows say when nobody reads its counters.
func (m *Model) counters(a *apitypes.InterfacePage, w int) []string {
	in, outward, from := a.CounterIn, a.CounterOut, "counters"
	if !hasValue(in, outward) {
		in, outward, from = a.FlowIn, a.FlowOut, "flows"
	}
	top := highest(in, outward)
	const words = 34
	draw := func(name string, values []*float64, look func(string) string) string {
		high := highest(values)
		text := fmt.Sprintf("%s by %s, %s at most", name, from, amount(&high, apitypes.MeasureBitsPerSecond))
		if len(values) == 0 || high == 0 && hasGap(values) {
			text = name + " by " + from + ", no data"
		}
		return left(text, words) + " " + look(chart(values, w-words-1, 1, top)[0])
	}
	return []string{draw("In", in, blue), draw("Out", outward, cyan)}
}
