package flogen

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"math"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/robert-patrick-texas/flo/internal/model"
)

// publish puts the routers and their interfaces into the settings, as the faults of the scenario leave them.
func (n *Network) publish(loopback bool, from time.Time, faults []Fault) {
	for i, r := range n.Routers {
		if loopback {
			r.Address = v4(127, 1, 1+i/250, 1+i%250)
		}
		if has(faults, "unregistered", r.Name) != nil {
			continue
		}
		n.Settings.Routers = append(n.Settings.Routers, r.Router)
		for _, f := range r.list {
			f.Addresses = []netip.Addr{f.addr[0], f.addr[1], f.local}
			f.Indexes = []model.IndexPeriod{{Index: f.index, From: published}}
			if has(faults, "not-set", r.Name) != nil && f.Role.Entry() {
				f.Role = model.RoleNotSet
			}
			if t := has(faults, "restart", r.Name); t != nil && t.Renumber {
				// The last records with the old numbers leave in the second of the restart.
				at := from.Add(time.Duration(t.From)*time.Second + 500*time.Millisecond)
				f.Indexes[0].To = &at
				f.Indexes = append(f.Indexes, model.IndexPeriod{Index: f.index + renumbered, From: at})
			}
			n.Settings.Interfaces = append(n.Settings.Interfaces, f.Interface)
		}
	}
	n.Settings.Circuits = slices.DeleteFunc(n.Settings.Circuits, func(c model.Circuit) bool { // of a router that flo does not know
		return !slices.ContainsFunc(n.Settings.Interfaces, func(f model.Interface) bool { return f.ID == c.Interface })
	})
}

// renumbered is what a restart adds to each interface index, when the scenario says so.
const renumbered = 40

// WriteFiles writes the published settings file for flod and the CSV files for flo import into a folder.
func (n *Network) WriteFiles(dir string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if err := model.WriteSettings(filepath.Join(dir, model.SettingsFile), n.Settings); err != nil {
		return err
	}
	for kind, rows := range n.tables() {
		var b bytes.Buffer
		w := csv.NewWriter(&b)
		if err := w.WriteAll(append([][]string{model.CSVColumns[kind]}, rows...)); err != nil {
			return err
		}
		if err := model.WriteFile(filepath.Join(dir, kind+".csv"), b.Bytes(), 0o644); err != nil {
			return err
		}
	}
	return nil
}

// tables gives the rows of each CSV file. A renumbered interface has its first index: a CSV file has no dates.
func (n *Network) tables() map[string][][]string {
	s, t := n.Settings, map[string][][]string{}
	add := func(kind string, row ...string) { t[kind] = append(t[kind], row) }
	router := map[uint32]string{}
	for i, x := range s.Sites {
		add("sites", append(append([]string{x.Code, x.Name, s.Regions[x.Region-s.Regions[0].ID].Name, x.Kind.String()}, place(i)...), n.codesOf(x.Gateways))...)
	}
	for _, r := range s.Routers {
		router[r.ID] = r.Name
		add("routers", r.Name, r.Address.String(), n.codes[r.Site], "", r.Position, "csv")
	}
	port := map[uint32]model.Interface{}
	for _, f := range s.Interfaces {
		port[f.ID] = f
		role := ""
		if f.Role != model.RoleNotSet {
			role = f.Role.String()
		}
		add("interfaces", router[f.Router], f.Name, strconv.Itoa(int(f.Indexes[0].Index)), f.Description, amount(f.Speed), role, f.Class.String(), join(f.Addresses), f.Measured, n.codesOf(f.Only))
	}
	for _, c := range s.Circuits {
		f := port[c.Interface]
		add("circuits", c.Name, router[f.Router], f.Name, amount(c.RateIn), amount(c.RateOut), c.Carrier, yes(c.Backup), yes(c.Internet))
	}
	org, label := map[uint32]string{0: "none"}, map[uint32]string{}
	for _, o := range s.Organizations {
		parent := ""
		if o.Parent != 0 {
			parent = org[o.Parent]
		}
		org[o.ID] = o.Code
		add("organizations", o.Code, o.Name, parent)
	}
	for _, l := range s.Labels {
		label[l.ID] = l.Name
	}
	for _, r := range s.Ranges {
		add("ranges", n.rangeRow(&r, org[r.Organization])...)
		if r.Label != 0 {
			add("labels", label[r.Label], r.Prefix.String())
		}
	}
	for _, z := range slices.Concat(n.outside, n.providers, n.threat[:], n.watched[:]) {
		add("as-data", z.prefix.String(), strconv.Itoa(int(z.AS)), fmt.Sprintf("Example network %d", z.AS))
	}
	n.connectionRows(add)
	for i, g := range n.Centers[:n.gateways] {
		if i > 0 && g.zones["published"] == n.Centers[0].zones["published"] {
			continue // this gateway shares the servers of the first one
		}
		for i := range 2 * publishedServers {
			public, server := n.published(g, i%2, i/2)
			add("published-servers", fmt.Sprintf("Published server %d", i/2+1), "tcp", public.Address.String(), "443", server.Address.String(), "443", server.Site)
		}
	}
	return t
}

// connectionRows gives a row for each tunnel.
func (n *Network) connectionRows(add func(kind string, row ...string)) {
	for _, c := range n.Settings.Connections {
		site := ""
		if c.Site != 0 {
			site = n.codes[c.Site]
		}
		for _, x := range c.Tunnels {
			add("connections", c.Name, c.Kind, spaced(x.Outside), n.otherEnd(&x), n.codes[x.EndsAt], x.Use, site, spaced(c.Ranges), yes(c.Hides), spaced(x.Ports))
		}
	}
}

// spaced writes several values with a space between them.
func spaced[T fmt.Stringer](list []T) string {
	var out []string
	for _, x := range list {
		out = append(out, x.String())
	}
	return strings.Join(out, " ")
}

// otherEnd writes the other end of a tunnel as a file has it.
func (n *Network) otherEnd(x *model.Tunnel) string {
	text := spaced(x.Other)
	for _, p := range n.Settings.Providers {
		if p.Number == x.Provider {
			text = strings.TrimSpace(text + " provider:" + p.Slug)
		}
	}
	return text
}

// codesOf gives several sites in one field of a file.
func (n *Network) codesOf(sites []uint32) string {
	var list []string
	for _, id := range sites {
		list = append(list, n.codes[id])
	}
	return strings.Join(list, " ")
}

// rangeRow is the row of a range. A watched one has its class only: with another fact everybody would see it.
func (n *Network) rangeRow(r *model.Range, org string) []string {
	const why = "made up by flogen"
	if r.WatchOnly {
		return []string{r.Prefix.String(), "", "", r.Class.String(), "", "", "", "", "", why}
	}
	site := n.codes[r.Site]
	if r.Site < model.FirstNumber {
		site = "none"
	}
	return []string{r.Prefix.String(), site, r.Scope.String(), r.Class.String(), org, r.Function, "", "", "", why}
}

// dry are parts of the United States without a coast, a large lake or a border in them: south, north, west and east, in degrees. The data
// centers and the clouds come first, so they stand far apart.
var dry = [][4]float64{
	{38.6, 41.2, -88, -77.5}, {33, 35, -116, -107}, {45, 48, -121, -109}, {31, 32.7, -93, -82}, {42, 45, -106, -97}, {38.6, 41.2, -122, -110},
	{33, 35, -99, -81}, {45, 48, -109, -97}, {35.3, 38.3, -90, -78}, {31, 32.7, -103, -93}, {42.2, 44.2, -75.8, -72}, {35.3, 38.3, -119, -107},
	{42, 45, -97, -89}, {38.6, 41.2, -110, -99}, {28.2, 30, -99, -97}, {42, 45, -123, -106}, {35.3, 38.3, -107, -90}, {27.5, 29.5, -82, -81.2}, {38.6, 41.2, -99, -88},
}

// place gives a site a made-up latitude and longitude on land. The factors keep the sites of one part away from each other.
func place(i int) []string {
	_, y := math.Modf(float64(i) * .697)
	_, x := math.Modf(float64(i) * .176)
	d := dry[i%len(dry)]
	return []string{fmt.Sprintf("%.2f", d[0]+y*(d[1]-d[0])), fmt.Sprintf("%.2f", d[2]+x*(d[3]-d[2]))}
}

func join(a []netip.Addr) string {
	s := make([]string, len(a))
	for i := range a {
		s[i] = a[i].String()
	}
	return strings.Join(s, ";")
}

func amount(v uint64) string {
	if v == 0 {
		return ""
	}
	return strconv.FormatUint(v, 10)
}

func yes(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}
