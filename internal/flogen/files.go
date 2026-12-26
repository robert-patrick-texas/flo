package flogen

import (
	"bytes"
	"encoding/csv"
	"fmt"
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
		add("sites", x.Code, x.Name, s.Regions[x.Region-s.Regions[0].ID].Name, x.Kind.String(), fmt.Sprintf("%.2f", 30+float64(i*7%17)), fmt.Sprintf("%.2f", -120+float64(i*11%47)))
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
		add("interfaces", router[f.Router], f.Name, strconv.Itoa(int(f.Indexes[0].Index)), f.Description, amount(f.Speed), role, f.Class.String(), join(f.Addresses))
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
		site := n.codes[r.Site]
		if r.Site < model.FirstNumber {
			site = "none"
		}
		add("ranges", r.Prefix.String(), site, r.Scope.String(), r.Class.String(), org[r.Organization], r.Function, "", "", "", "made up by flogen")
		if r.Label != 0 {
			add("labels", label[r.Label], r.Prefix.String())
		}
	}
	for _, z := range slices.Concat(n.outside, n.providers, n.threat[:], n.watched[:]) {
		add("as-data", z.prefix.String(), strconv.Itoa(int(z.AS)), fmt.Sprintf("Example network %d", z.AS))
	}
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
