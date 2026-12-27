package imports

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json/v2"
	"fmt"
	"io"
	"math"
	"net/netip"
	"net/url"
	"os"
	"slices"
	"strings"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// bundleFormat is the one major version of the exchange format that flo reads (contract/netops).
const bundleFormat = "netops/exchange/1"

// record has what each record of a bundle has.
type record struct {
	ID     string `json:"id"`
	HID    string `json:"hid"`
	Status string `json:"record_status"`
}

// key is hirdir's own key where it is known.
func (r record) key() string { return cmp.Or(r.HID, r.ID) }

type bundleEnd struct {
	Device    string `json:"device_id"`
	Interface string `json:"interface"`
	Network   string `json:"carrier_network_id"`
	Others    []struct {
		Device    string `json:"device_id"`
		Interface string `json:"interface"`
	} `json:"other_devices"`
}

type bundleDevice struct {
	record
	Name       string `json:"name"`
	Site       string `json:"site_id"`
	Location   string `json:"location_id"`
	Type       string `json:"type"`
	AdminState string `json:"admin_state"`
	Addresses  []struct {
		Address string `json:"address"`
		Primary bool   `json:"primary"`
	} `json:"management_addresses"`
	Replaces      []string `json:"replaces"`
	Registrations []struct {
		System string `json:"system"`
		Status string `json:"status"`
	} `json:"registrations"`
}

type bundleCircuit struct {
	record
	Name       string     `json:"name"`
	Enterprise string     `json:"enterprise_circuit_id"`
	CarrierID  string     `json:"carrier_circuit_id"`
	Type       string     `json:"circuit_type"`
	Carrier    string     `json:"carrier"`
	Port       float64    `json:"port_mbps"`
	Down       float64    `json:"down_mbps"`
	Up         float64    `json:"up_mbps"`
	A          *bundleEnd `json:"a"`
	Z          *bundleEnd `json:"z"`
}

// bundle is what flo reads of the file. It passes over every other field, as the format asks of a reader.
type bundle struct {
	Contract string `json:"contract"`
	Mode     string `json:"mode"`
	Audience string `json:"audience"`
	Regions  []struct {
		record
		Name string `json:"name"`
	} `json:"regions"`
	Sites []struct {
		record
		Code      string   `json:"code"`
		Name      string   `json:"name"`
		Region    string   `json:"region_id"`
		Latitude  *float64 `json:"latitude"`
		Longitude *float64 `json:"longitude"`
	} `json:"sites"`
	Locations []struct {
		record
		Name string `json:"name"`
	} `json:"locations"`
	Devices  []bundleDevice `json:"devices"`
	Networks []struct {
		record
		Name string `json:"name"`
	} `json:"carrier_networks"`
	Circuits   []bundleCircuit `json:"circuits"`
	Tombstones []struct {
		record
		Entity string `json:"entity"`
		Reason string `json:"reason"`
		By     string `json:"replaced_by"`
	} `json:"tombstones"`
}

// audience is the short name that hirdir has for flo.
const audience = "flo"

// readBundle reads hirdir's file. Missing is never "deleted": only a record that is marked as retired ends. A mistake names the place in
// the file, because a file on one line has no lines to name.
func readBundle(content []byte) (*data, error) {
	var b bundle
	if err := json.UnmarshalRead(bytes.NewReader(content), &b); err != nil {
		return nil, apitypes.NotPossible("The file is not a whole bundle of hirdir: "+err.Error()+".", "Export it again: one that was cut off is not JSON any more.")
	}
	switch {
	case b.Contract != bundleFormat:
		return nil, apitypes.NotPossible(fmt.Sprintf("The file has the format %q, and flo reads %s.", b.Contract, bundleFormat), "Export the bundle for other tools in hirdir.")
	case b.Mode != "full":
		return nil, apitypes.NotPossible("The file has only changes, and flo reads a full bundle.", "Export a full one in hirdir.")
	case b.Audience != "" && b.Audience != audience:
		return nil, apitypes.NotPossible("This bundle was written for "+b.Audience+", and has the devices that "+b.Audience+" should have.", "In hirdir, export the bundle for flo.")
	}
	r := &bundleReader{b: &b, d: &data{replaces: map[string]string{}}, sites: map[string]string{}, names: map[string]string{}, routers: map[string]string{}, used: map[string]bool{}}
	r.places()
	r.devices()
	r.circuits()
	r.ended()
	return r.d, nil
}

type bundleReader struct {
	b       *bundle
	d       *data
	sites   map[string]string // ID to code
	names   map[string]string // ID of a region, a location or a carrier network to its name
	routers map[string]string // ID of a device to its name in flo
	used    map[string]bool   // names of circuits
}

func (r *bundleReader) bad(list string, at int, field, format string, args ...any) {
	r.d.mistake(0, fmt.Sprintf("%s.%d.%s", list, at, field), format, args...)
}

const (
	retired = "retired"
	draft   = "draft"
)

func (r *bundleReader) places() {
	for _, x := range r.b.Regions {
		r.names[x.ID] = x.Name
	}
	for _, x := range r.b.Locations {
		r.names[x.ID] = x.Name
	}
	for _, x := range r.b.Networks {
		r.names[x.ID] = x.Name
	}
	r.d.Sites = []model.ImportedSite{}
	codes := map[string]bool{}
	for i, x := range r.b.Sites {
		upper := strings.ToUpper(x.Code)
		if x.key() == "" || x.Code == "" || codes[upper] {
			r.bad("sites", i, "code", "%q is missing, has no ID, or stands twice", x.Code)
			continue
		}
		if (x.Latitude == nil) != (x.Longitude == nil) {
			r.bad("sites", i, "latitude", "and longitude go together: %s has only one", x.Code)
		}
		codes[upper], r.sites[x.ID] = true, x.Code
		r.d.Sites = append(r.d.Sites, model.ImportedSite{Code: x.Code, Name: x.Name, Region: r.names[x.Region], Latitude: x.Latitude, Longitude: x.Longitude, HirdirID: x.key(), Ended: x.Status == retired})
	}
}

// devices takes the routers. A bundle for flo has what a person chose for it. One for everybody has switches and access points too.
func (r *bundleReader) devices() {
	r.d.Routers = []model.ImportedRouter{}
	others, unshared := 0, []string{}
	seen := map[string]bool{}
	for i, x := range r.b.Devices {
		if x.key() == "" || x.Name == "" || seen[x.key()] {
			r.bad("devices", i, "name", "%q has no name or no ID, or stands twice", x.Name)
			continue
		}
		seen[x.key()] = true
		if x.Status == draft {
			continue
		}
		if r.b.Audience == "" && x.Type != "" && !strings.Contains(strings.ToLower(x.Type), "router") {
			others++
			continue
		}
		for _, g := range x.Registrations {
			if g.System == audience && g.Status == "removed" {
				unshared = append(unshared, x.Name)
			}
		}
		site, there := r.sites[x.Site]
		if x.Site != "" && !there {
			r.bad("devices", i, "site_id", "%s is at a site that is not in the file", x.Name)
			continue
		}
		if slices.Contains(unshared, x.Name) {
			continue
		}
		out := model.ImportedRouter{Name: x.Name, Site: site, Location: r.names[x.Location], HirdirID: x.key(), Ended: x.Status == retired || x.AdminState == retired}
		for j, a := range x.Addresses {
			address, err := netip.ParseAddr(a.Address)
			if err != nil {
				r.bad("devices", i, fmt.Sprintf("management_addresses.%d", j), "%q of %s is not an address", a.Address, x.Name)
				continue
			}
			if a.Primary {
				out.Propose = slices.Insert(out.Propose, 0, address)
			} else {
				out.Propose = append(out.Propose, address)
			}
		}
		for _, old := range x.Replaces {
			r.d.replaces[old] = x.key()
		}
		r.routers[x.ID] = x.Name
		r.d.Routers = append(r.d.Routers, out)
	}
	if others > 0 {
		r.d.notes = append(r.d.notes, fmt.Sprintf("The bundle is not written for flo alone, so %d devices that are no routers are left out.", others))
	}
	if len(unshared) > 0 {
		r.d.notes = append(r.d.notes, "hirdir does not share these with flo any more. They stay in flo until you disable them: "+names(unshared)+".")
	}
}

func bits(mbps float64) uint64 { return uint64(math.Round(mbps * 1e6)) }

// circuits gives each router that a circuit lands on a circuit of its own: its use is measured at each end. The key has both.
func (r *bundleReader) circuits() {
	r.d.Circuits = []model.ImportedCircuit{}
	elsewhere, noRate := 0, []string{}
	devices := map[string]bool{}
	for _, x := range r.b.Devices {
		devices[x.ID] = true
	}
	for i, x := range r.b.Circuits {
		if x.key() == "" {
			r.bad("circuits", i, "id", "is missing")
			continue
		}
		if x.Status == draft {
			continue
		}
		if x.Status == retired {
			r.d.Circuits = append(r.d.Circuits, model.ImportedCircuit{HirdirID: x.key(), Ended: true})
			continue
		}
		type landing struct{ device, port string }
		var ends []landing
		internet := strings.EqualFold(x.Type, "internet")
		for _, e := range []*bundleEnd{x.A, x.Z} {
			if e == nil {
				continue
			}
			internet = internet || strings.EqualFold(r.names[e.Network], "internet")
			all := []landing{{e.Device, e.Interface}}
			for _, o := range e.Others {
				all = append(all, landing{o.Device, o.Interface})
			}
			for _, o := range all {
				if o.device != "" && !devices[o.device] {
					r.bad("circuits", i, "device_id", "%s lands on a device that is not in the file", x.label())
				}
				if r.routers[o.device] != "" {
					ends = append(ends, o)
				}
			}
		}
		down, up := bits(cmp.Or(x.Down, x.Port)), bits(cmp.Or(x.Up, x.Port))
		switch {
		case len(ends) == 0:
			elsewhere++
			continue
		case down == 0 || up == 0:
			noRate = append(noRate, x.label())
			continue
		}
		for _, e := range ends {
			name := x.label()
			if len(ends) > 1 {
				name += " at " + r.routers[e.device]
			}
			r.d.Circuits = append(r.d.Circuits, model.ImportedCircuit{Name: r.unique(name, x), Carrier: x.Carrier, Router: r.routers[e.device], Interface: e.port, RateIn: down, RateOut: up, Internet: &internet, HirdirID: x.key() + "/" + e.device})
		}
	}
	if elsewhere > 0 {
		r.d.notes = append(r.d.notes, fmt.Sprintf("%d circuits land on no router of flo, and are left out.", elsewhere))
	}
	if len(noRate) > 0 {
		r.d.notes = append(r.d.notes, "These circuits have no rate in hirdir, and are left out: "+names(noRate)+".")
	}
}

func (x *bundleCircuit) label() string { return cmp.Or(x.Name, x.Enterprise, x.CarrierID, x.key()) }

// unique adds an ID to a name that another circuit has. In hirdir two may have one name, and in flo not.
func (r *bundleReader) unique(name string, x bundleCircuit) string {
	for _, more := range []string{x.Enterprise, x.CarrierID, x.key()} {
		if !r.used[name] {
			break
		}
		if more != "" {
			name += " (" + more + ")"
		}
	}
	r.used[name] = true
	return name
}

// ended reads what hirdir says of records that are gone. One that is only not shared any more stays.
func (r *bundleReader) ended() {
	unshared := 0
	for _, x := range r.b.Tombstones {
		if x.Reason == "not_shared" {
			unshared++
			continue
		}
		switch x.Entity {
		case "site":
			r.d.Sites = append(r.d.Sites, model.ImportedSite{HirdirID: x.key(), Ended: true})
		case "device":
			if x.By != "" {
				r.d.replaces[x.key()] = x.By
				continue
			}
			r.d.Routers = append(r.d.Routers, model.ImportedRouter{HirdirID: x.key(), Ended: true})
		case "circuit":
			r.d.Circuits = append(r.d.Circuits, model.ImportedCircuit{HirdirID: x.key(), Ended: true})
		}
	}
	if unshared > 0 {
		r.d.notes = append(r.d.notes, fmt.Sprintf("hirdir does not share %d records any more. What flo has of them stays.", unshared))
	}
}

// rekey gives a router the key of the hardware that took its place.
func (c *change) rekey(ctx context.Context, replaces map[string]string) error {
	if len(replaces) == 0 {
		return nil
	}
	have, err := c.allRouters(ctx)
	if err != nil {
		return err
	}
	taken := map[string]bool{}
	for _, r := range have {
		taken[r.HirdirID] = true
	}
	for _, r := range have {
		if to := replaces[r.HirdirID]; r.HirdirID != "" && to != "" && !taken[to] {
			taken[to] = true
			if err := c.tx.SetKey(ctx, "router", "hirdir", r.ID, to); err != nil {
				return err
			}
			c.note("New hardware took the place of these routers. Look at the address that they send from: %s.", r.Name)
		}
	}
	return nil
}

// hirdirReader reads the bundle from a file on this server or from hirdir itself.
type hirdirReader struct {
	path string
	from *caller
}

// bundlePath is where hirdir gives the bundle for flo. A source may name another path.
const bundlePath = "/api/v1/exports/netops"

func (i *Imports) hirdir(s Source) (model.Importer, error) {
	if strings.HasPrefix(s.Address, "/") {
		return hirdirReader{path: s.Address}, nil
	}
	c, err := i.caller(s)
	return hirdirReader{from: c}, err
}

func (h hirdirReader) read(ctx context.Context) (*data, error) {
	if h.path != "" {
		f, err := os.Open(h.path)
		if err != nil {
			return nil, fmt.Errorf("the file of the source cannot be read: %w", err)
		}
		defer f.Close()
		content, err := io.ReadAll(io.LimitReader(f, maxAnswer))
		if err != nil {
			return nil, err
		}
		return readBundle(content)
	}
	path, query := "", url.Values(nil)
	if h.from.base.Path == "" || h.from.base.Path == "/" {
		path, query = bundlePath, url.Values{"audience": {audience}}
	}
	content, err := h.from.get(ctx, path, query)
	if err != nil {
		return nil, err
	}
	return readBundle(content)
}

// ReadSource gives the part of the bundle that a model.Import can hold.
func (h hirdirReader) ReadSource(ctx context.Context) (*model.Import, error) {
	d, err := h.read(ctx)
	if err != nil {
		return nil, err
	}
	return &d.Import, nil
}
