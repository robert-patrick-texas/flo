package imports

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/robert-patrick-texas/flo/internal/model"
)

const (
	vakrPage    = 500    // rows of one answer: the most that vakr gives
	vakrMost    = 20_000 // devices, or interfaces of one device
	vakrDetails = 1000   // interfaces that are asked one by one in a run, for their speed
	megabit     = 1_000_000
)

// reading is how vakr writes a measure. A value that it does not know is null.
type reading struct {
	Value any  `json:"value"`
	Stale bool `json:"stale"`
}

type vakrDevice struct {
	ID       string    `json:"device_id"`
	Name     string    `json:"name"`
	Address  string    `json:"address"`
	HID      string    `json:"hid"`
	Observed time.Time `json:"observed_at"`
	Uptime   reading   `json:"uptime"`
}

type vakrPort struct {
	Ref struct {
		ID          string `json:"interface_id"`
		Name        string `json:"name"`
		Alias       string `json:"alias"`
		Description string `json:"description"`
	} `json:"ref"`
	Index     uint32   `json:"if_index"`
	Addresses []string `json:"addresses"`
}

// pages reads a list of vakr to its end.
func pages[T any](ctx context.Context, c *caller, path string) (out []T, err error) {
	query := url.Values{"limit": {strconv.Itoa(vakrPage)}}
	for {
		body, err := c.get(ctx, path, query)
		if err != nil {
			return nil, err
		}
		var page struct {
			Rows []T `json:"rows"`
			Page struct {
				Next string `json:"next_cursor"`
			} `json:"page"`
		}
		if err := json.Unmarshal(body, &page); err != nil {
			return nil, fmt.Errorf("the answer of vakr to %s is not what flo knows. flo reads the version 1 of its API: %w", path, err)
		}
		out = append(out, page.Rows...)
		if page.Page.Next == "" || len(page.Rows) == 0 {
			return out, nil
		}
		if len(out) > vakrMost {
			return nil, fmt.Errorf("vakr lists more than %d rows at %s", vakrMost, path)
		}
		query.Set("cursor", page.Page.Next)
	}
}

func vakrPorts(ctx context.Context, c *caller, device string) ([]vakrPort, error) {
	return pages[vakrPort](ctx, c, "/api/v1/devices/"+url.PathEscape(device)+"/interfaces")
}

// vakrReader reads the interfaces of the routers whose names come from vakr (interfaces_from).
type vakrReader struct {
	from *caller
	i    *Imports
}

func (i *Imports) vakr(s Source) (model.Importer, error) {
	c, err := i.caller(s)
	return vakrReader{c, i}, err
}

// ReadSource gives the interfaces of each router that is paired with a device of vakr, and proposes the missing pairs.
func (v vakrReader) ReadSource(ctx context.Context) (*model.Import, error) {
	d, err := v.read(ctx)
	if err != nil {
		return nil, err
	}
	return &d.Import, nil
}

type paired struct {
	Name, Address, HirdirID, VakrID string
}

func (v vakrReader) read(ctx context.Context) (*data, error) {
	rows, err := v.i.o.DB.Query(ctx, "SELECT name, host(address), coalesce(hirdir_id, ''), coalesce(vakr_id, '') FROM router WHERE interfaces_from = 'vakr' AND state = 'accepted' AND deleted_at IS NULL ORDER BY name")
	if err != nil {
		return nil, err
	}
	routers, err := pgx.CollectRows(rows, pgx.RowToStructByPos[paired])
	if err != nil {
		return nil, err
	}
	devices, err := pages[vakrDevice](ctx, v.from, "/api/v1/devices")
	if err != nil {
		return nil, err
	}
	d := new(data)
	ready := map[string]string{} // ID of the device to the name of the router
	var unknown []string
	for _, r := range routers {
		x, sure := pairOf(r, devices)
		if x == nil {
			unknown = append(unknown, r.Name)
			continue
		}
		if r.VakrID != x.ID {
			pair := model.ImportedRouter{Name: r.Name, VakrID: x.ID}
			if sure {
				pair.HirdirID = r.HirdirID
			}
			d.Routers = append(d.Routers, pair)
		}
		if r.VakrID == x.ID || sure {
			ready[x.ID] = r.Name
		}
	}
	if len(unknown) > 0 {
		d.notes = append(d.notes, "vakr has no device with the name or the address of these routers: "+names(unknown)+".")
	}
	d.Interfaces, err = v.interfaces(ctx, devices, ready)
	return d, err
}

// interfaces reads those of each device that is paired with a router.
func (v vakrReader) interfaces(ctx context.Context, devices []vakrDevice, ready map[string]string) (out []model.ImportedInterface, err error) {
	speeds, err := v.speeds(ctx)
	if err != nil {
		return nil, err
	}
	asked := 0
	for _, x := range devices {
		router, there := ready[x.ID]
		if !there {
			continue
		}
		ports, err := vakrPorts(ctx, v.from, x.ID)
		if err != nil {
			return nil, err
		}
		for _, p := range ports {
			in := p.imported(router, x.restart())
			if !speeds[portKey(router, p.Ref.Name)] && asked < vakrDetails {
				asked++
				if in.Speed, err = v.speed(ctx, p.Ref.ID); err != nil {
					return nil, err
				}
			}
			out = append(out, in)
		}
	}
	return out, nil
}

// pairOf finds the device of a router. sure: both tools have hirdir's key, or the pair was confirmed before. A name or an address only
// proposes a pair, and a person confirms it.
func pairOf(r paired, devices []vakrDevice) (*vakrDevice, bool) {
	for _, same := range []struct {
		sure bool
		is   func(*vakrDevice) bool
	}{
		{true, func(x *vakrDevice) bool { return r.VakrID != "" && x.ID == r.VakrID }},
		{true, func(x *vakrDevice) bool { return r.HirdirID != "" && x.HID == r.HirdirID }},
		{false, func(x *vakrDevice) bool { return strings.EqualFold(x.Name, r.Name) }},
		{false, func(x *vakrDevice) bool { return x.Address == r.Address }},
	} {
		if i := slices.IndexFunc(devices, func(x vakrDevice) bool { return same.is(&x) }); i >= 0 {
			return &devices[i], same.sure
		}
	}
	return nil, false
}

// restart is when the router started last, as far as vakr knows. An index that changed is valid from then on.
func (x *vakrDevice) restart() time.Time {
	seconds, ok := x.Uptime.Value.(float64)
	if !ok || x.Uptime.Stale || seconds <= 0 || x.Observed.IsZero() {
		return time.Time{}
	}
	return x.Observed.Add(-time.Duration(seconds * float64(time.Second))).UTC().Truncate(time.Second)
}

func (p *vakrPort) imported(router string, since time.Time) model.ImportedInterface {
	out := model.ImportedInterface{Router: router, Name: p.Ref.Name, Index: p.Index, Description: text(p.Ref.Alias, p.Ref.Description), Since: since}
	for _, a := range p.Addresses {
		bare, _, _ := strings.Cut(a, "/")
		if address, err := netip.ParseAddr(bare); err == nil {
			out.Addresses = append(out.Addresses, address.WithZone(""))
		}
	}
	return out
}

// speeds are the interfaces whose speed flo knows. vakr gives a speed only in the answer about one interface, so flo asks once.
func (v vakrReader) speeds(ctx context.Context) (map[string]bool, error) {
	rows, err := v.i.o.DB.Query(ctx, "SELECT r.name, i.name FROM interface i JOIN router r ON r.id = i.router_id WHERE i.speed > 0 AND i.deleted_at IS NULL AND r.interfaces_from = 'vakr'")
	if err != nil {
		return nil, err
	}
	out := map[string]bool{}
	var router, name string
	_, err = pgx.ForEachRow(rows, []any{&router, &name}, func() error { out[portKey(router, name)] = true; return nil })
	return out, err
}

func (v vakrReader) speed(ctx context.Context, id string) (uint64, error) {
	body, err := v.from.get(ctx, "/api/v1/interfaces/"+url.PathEscape(id), nil)
	if err != nil {
		return 0, err
	}
	var one struct {
		Interface struct {
			High uint64 `json:"if_high_speed"`
			Low  uint64 `json:"if_speed"`
		} `json:"interface"`
	}
	if err := json.Unmarshal(body, &one); err != nil {
		return 0, fmt.Errorf("the answer of vakr about an interface is not what flo knows: %w", err)
	}
	if one.Interface.High > 0 {
		return one.Interface.High * megabit, nil
	}
	return one.Interface.Low, nil
}
