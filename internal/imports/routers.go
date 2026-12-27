package imports

import (
	"context"
	"strings"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/settings"
)

type router struct {
	ID             int64
	Name           string
	Address        string
	SiteID         int64
	Site           string
	LocationID     *int64
	Location       string
	Position       string
	InterfacesFrom string
	SnmpAddress    string
	SnmpCredential *int64
	Note           string
	HirdirID       string
	VakrID         string
	Source         string
	Enabled        bool
}

func (c *change) allRouters(ctx context.Context) (map[string]*router, error) {
	return all(ctx, c.tx, func(r *router) string { return strings.ToLower(r.Name) }, `SELECT x.id, x.name, host(x.address), x.site_id, s.code, x.location_id, coalesce(l.name, ''), x.position, x.interfaces_from,
		coalesce(host(x.snmp_address), ''), x.snmp_credential_id, x.note, coalesce(x.hirdir_id, ''), coalesce(x.vakr_id, ''), x.source, x.state = 'accepted'
		FROM router x JOIN site s ON s.id = x.site_id LEFT JOIN location l ON l.id = x.location_id WHERE x.deleted_at IS NULL AND x.state <> 'ignored'`)
}

// known finds a router by the key of the other tool, else by its name, else by an address. first says that nobody has
// confirmed the pair yet. What the other tool retired is found by its key alone: it keeps old records under a name that is in use again.
func known(have map[string]*router, r model.ImportedRouter) (old *router, first bool) {
	for _, x := range have {
		if r.HirdirID != "" && x.HirdirID == r.HirdirID || r.VakrID != "" && x.VakrID == r.VakrID {
			return x, false
		}
	}
	if r.Ended {
		return nil, false
	}
	if x := have[strings.ToLower(r.Name)]; x != nil {
		return x, r.HirdirID+r.VakrID != ""
	}
	for _, a := range r.Propose {
		for _, x := range have {
			if x.Enabled && x.Address == a.Unmap().String() {
				return x, true
			}
		}
	}
	return nil, false
}

func (c *change) routers(ctx context.Context, list []model.ImportedRouter) error {
	if list == nil {
		return nil
	}
	have, err := c.allRouters(ctx)
	if err != nil {
		return err
	}
	sites, err := c.allSites(ctx, byCode)
	if err != nil {
		return err
	}
	named, ended, supplied := map[int64]bool{}, 0, 0
	for _, x := range have {
		if x.Enabled && c.supplies(x.Source, x.HirdirID) {
			supplied++
		}
	}
	for _, r := range list {
		old, first := known(have, r)
		if old != nil {
			named[old.ID] = true
			if first {
				c.first = append(c.first, "router "+old.Name)
			}
			if r.Ended && old.Enabled {
				ended++
			}
		}
		if err := c.router(ctx, r, old, sites); err != nil {
			return err
		}
	}
	c.tooManyEnd(ended, supplied, "routers")
	return c.leftOut(ctx, len(have), "routers", func(yield func(gone) bool) {
		for _, r := range have {
			if r.Source == c.from.kind && !named[r.ID] && !yield(gone{"router", r.Name, r.ID, c.store.Routers.DeleteIn}) {
				return
			}
		}
	})
}

// router writes one. A source that knows only how a router is managed proposes an address: for a new router a person confirms
// that flows come from it, and for one that is there it changes nothing.
func (c *change) router(ctx context.Context, r model.ImportedRouter, old *router, sites map[string]*site) error {
	was := router{InterfacesFrom: "router", Enabled: true}
	if old != nil {
		was = *old
	}
	if r.Ended {
		if old == nil || !old.Enabled {
			return nil
		}
		c.row(r.Line, old.Name, true, values{"state": "accepted"}, values{"state": "retired"})
		in := was.input()
		in.Enabled = false
		return c.saveRouter(ctx, r, &was, in, "", true)
	}
	address := was.Address
	if r.Address.IsValid() {
		address = r.Address.String()
	} else if old == nil && len(r.Propose) > 0 {
		address = r.Propose[0].Unmap().String()
		c.first = append(c.first, "router "+r.Name+" with the address "+address)
	}
	if strings.EqualFold(r.Location, was.Location) {
		r.Location = was.Location
	}
	before := values{"name": was.Name, "address": was.Address, "site": was.Site, "location": was.Location, "position": was.Position, "interfaces_from": was.InterfacesFrom}
	after := values{"name": text(r.Name, was.Name), "address": address, "site": text(r.Site, was.Site), "location": text(r.Location, was.Location), "position": text(r.Position, was.Position), "interfaces_from": text(r.InterfacesFrom, was.InterfacesFrom)}
	if s := sites[strings.ToUpper(r.Site)]; s != nil {
		after["site"] = s.Code
	}
	if old != nil {
		before, after = differ(before, after)
		after = c.settle("router", old.Name, old.Source, before, after)
	}
	if to := after["site"]; to != "" && sites[strings.ToUpper(to)] == nil {
		c.mistake(r.Line, "site", "%q is not the code of a site. Import the sites first", to)
		return nil
	} else if old == nil && to == "" {
		if c.from.file {
			c.mistake(r.Line, "site", "is missing: a new router needs one")
		} else {
			c.note("Without a site in "+c.from.name+", so flo leaves them out: %s.", r.Name)
		}
		return nil
	}
	c.row(r.Line, text(r.Name, was.Name), old != nil, before, after)
	in := was.input()
	in.Name, in.Address, in.Position = text(after["name"], was.Name), text(after["address"], was.Address), text(after["position"], was.Position)
	in.InterfacesFrom = apitypes.RouterInputInterfacesFrom(text(after["interfaces_from"], was.InterfacesFrom))
	if to := after["site"]; to != "" {
		if in.SiteId = sites[strings.ToUpper(to)].ID; in.SiteId != was.SiteID {
			in.LocationId = nil // it is a place in the old site
		}
	}
	return c.saveRouter(ctx, r, &was, in, after["location"], len(after) > 0)
}

func (r *router) input() apitypes.RouterInput {
	return apitypes.RouterInput{Name: r.Name, Address: r.Address, SiteId: r.SiteID, LocationId: r.LocationID, Position: r.Position, InterfacesFrom: apitypes.RouterInputInterfacesFrom(r.InterfacesFrom),
		SnmpAddress: r.SnmpAddress, SnmpCredentialId: r.SnmpCredential, Note: r.Note, Enabled: r.Enabled}
}

func (c *change) saveRouter(ctx context.Context, r model.ImportedRouter, was *router, in apitypes.RouterInput, location string, differs bool) error {
	return c.try(ctx, r.Line, text(r.Name, was.Name), func() error {
		return c.as(c.owner(was.Source), func() (err error) {
			if location != "" {
				if in.LocationId, err = c.location(ctx, in.SiteId, location); err != nil {
					return err
				}
			}
			id := was.ID
			if id == 0 {
				id, _, err = c.store.Routers.CreateIn(ctx, c.tx, in)
			} else if differs {
				_, err = c.store.Routers.UpdateIn(ctx, c.tx, id, settings.Newest, in)
			}
			if err == nil && r.HirdirID != "" {
				err = c.tx.SetKey(ctx, "router", "hirdir", id, r.HirdirID)
			}
			if err == nil && r.VakrID != "" {
				err = c.tx.SetKey(ctx, "router", "vakr", id, r.VakrID)
			}
			return err
		})
	})
}

// location gives the ID of a place inside a site, and makes it when it is new.
func (c *change) location(ctx context.Context, site int64, name string) (*int64, error) {
	var id *int64
	err := c.tx.QueryRow(ctx, "SELECT min(id) FROM location WHERE site_id = $1 AND "+settings.SameName("name", "$2")+" AND deleted_at IS NULL", site, name).Scan(&id)
	if err != nil || id != nil {
		return id, err
	}
	made, _, err := c.store.Locations.CreateIn(ctx, c.tx, apitypes.LocationInput{SiteId: site, Name: name, Enabled: true})
	return &made, err
}
