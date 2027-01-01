package imports

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/settings"
)

// site is a row as it is now. The pointers are nil where nobody said a value.
type site struct {
	ID             int64
	Code, Name     string
	Kind           string
	Region         string
	RegionID       *int64
	Behind         string // the codes, with a space between them
	BehindIDs      []int64
	Latitude       *float64
	Longitude      *float64
	HirdirID       string
	Source         string
	Enabled, InUse bool
}

func (c *change) allSites(ctx context.Context, key func(*site) string) (map[string]*site, error) {
	return all(ctx, c.tx, key, `SELECT s.id, s.code, s.name, s.kind, coalesce(r.name, ''), s.region_id, coalesce(g.codes, ''), g.ids, s.latitude, s.longitude, coalesce(s.hirdir_id, ''), s.source, s.disabled_at IS NULL,
		EXISTS (SELECT FROM router o WHERE o.site_id = s.id AND o.state = 'accepted' AND o.deleted_at IS NULL)
		FROM site s LEFT JOIN region r ON r.id = s.region_id
			CROSS JOIN LATERAL (SELECT string_agg(b.code, ' ' ORDER BY w.place) AS codes, array_agg(b.id::bigint ORDER BY w.place) AS ids FROM site_gateway w JOIN site b ON b.id = w.gateway_id WHERE w.site_id = s.id) g
		WHERE s.deleted_at IS NULL`)
}

func byCode(s *site) string { return strings.ToUpper(s.Code) }

func degrees(v *float64) string {
	if v == nil {
		return ""
	}
	return strconv.FormatFloat(*v, 'f', -1, 64)
}

// placed is a site of a file that lies behind the firewalls of others. Those can have a later line, so all are set at the end.
type placed struct {
	line   int
	id     int64
	owner  string
	behind string // their codes
	in     apitypes.SiteInput
}

// sites has two rounds: see placed.
func (c *change) sites(ctx context.Context, list []model.ImportedSite) error {
	if list == nil {
		return nil
	}
	codes, err := c.allSites(ctx, byCode)
	if err != nil {
		return err
	}
	keys := map[string]*site{}
	for _, s := range codes {
		if s.HirdirID != "" {
			keys[s.HirdirID] = s
		}
	}
	regions, err := c.regions(ctx)
	if err != nil {
		return err
	}
	named, ended, supplied := map[int64]bool{}, 0, 0
	var behind []placed
	for _, x := range codes {
		if x.Enabled && c.supplies(x.Source, x.HirdirID) {
			supplied++
		}
	}
	for _, s := range list {
		old := keys[s.HirdirID]
		if old == nil && !s.Ended { // an old record may have a code that is in use again
			if old = codes[strings.ToUpper(s.Code)]; old != nil && s.HirdirID != "" {
				c.first = append(c.first, "site "+old.Code)
			}
		}
		if old != nil {
			named[old.ID] = true
			if s.Ended && old.Enabled && !old.InUse {
				ended++
			}
		}
		if err := c.site(ctx, s, old, regions, &behind); err != nil {
			return err
		}
	}
	for _, x := range behind {
		if err := c.putBehind(ctx, x); err != nil {
			return err
		}
	}
	c.tooManyEnd(ended, supplied, "sites")
	return c.leftOut(ctx, len(codes), "sites", func(yield func(gone) bool) {
		for _, first := range []bool{true, false} { // a site is in use while another one lies behind it
			for _, s := range codes {
				if (len(s.BehindIDs) > 0) == first && s.Source == c.from.kind && !named[s.ID] && !yield(gone{"site", s.Code, s.ID, c.store.Sites.DeleteIn}) {
					return
				}
			}
		}
	})
}

func (c *change) putBehind(ctx context.Context, x placed) error {
	for _, code := range strings.Fields(x.behind) {
		var id int64
		err := c.tx.QueryRow(ctx, `SELECT id FROM site WHERE upper(code) = upper($1 COLLATE "C") AND deleted_at IS NULL`, code).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			c.mistake(x.line, "behind", "%q is not the code of a site", code)
			return nil
		}
		if err != nil {
			return err
		}
		x.in.BehindIds = append(x.in.BehindIds, id)
	}
	return c.try(ctx, x.line, x.in.Code, func() error {
		return c.as(c.owner(x.owner), func() error {
			_, err := c.store.Sites.UpdateIn(ctx, c.tx, x.id, settings.Newest, x.in)
			return err
		})
	})
}

// siteValues gives the fields of a site before and after a row of a source.
func siteValues(s model.ImportedSite, was site) (before, after values) {
	if s.Behind = strings.Join(strings.Fields(s.Behind), " "); strings.EqualFold(s.Behind, was.Behind) {
		s.Behind = ""
	}
	before = values{"code": was.Code, "name": was.Name, "kind": was.Kind, "region": was.Region, "behind": was.Behind, "latitude": degrees(was.Latitude), "longitude": degrees(was.Longitude)}
	after = values{"code": text(s.Code, was.Code), "name": text(s.Name, was.Name), "kind": was.Kind, "region": text(s.Region, was.Region), "latitude": text(degrees(s.Latitude), before["latitude"]), "longitude": text(degrees(s.Longitude), before["longitude"])}
	if s.Kind != 0 {
		after["kind"] = s.Kind.String()
	}
	if after["behind"] = text(s.Behind, was.Behind); strings.EqualFold(s.Behind, none) {
		after["behind"] = ""
	}
	return before, after
}

func (c *change) site(ctx context.Context, s model.ImportedSite, old *site, regions map[string]*region, behind *[]placed) error {
	if s.Ended {
		return c.endSite(ctx, s, old)
	}
	if r := regions[strings.ToLower(s.Region)]; r != nil {
		s.Region = r.Name
	}
	was := site{Kind: model.FieldSite.String(), Name: s.Code, Enabled: true}
	if old != nil {
		was = *old
	}
	before, after := siteValues(s, was)
	if old != nil {
		before, after = differ(before, after)
		after = c.settle("site", old.Code, old.Source, before, after)
	}
	c.row(s.Line, text(s.Code, was.Code), old != nil, before, after)
	in := apitypes.SiteInput{Code: text(after["code"], was.Code), Name: text(after["name"], was.Name), Kind: apitypes.SiteInputKind(text(after["kind"], was.Kind)),
		RegionId: was.RegionID, BehindIds: was.BehindIDs, Latitude: was.Latitude, Longitude: was.Longitude, Enabled: was.Enabled}
	gateway, moves := after["behind"]
	if moves {
		in.BehindIds = nil
	}
	if after["latitude"] != "" || after["longitude"] != "" {
		in.Latitude, in.Longitude = s.Latitude, s.Longitude
	}
	return c.try(ctx, s.Line, text(s.Code, was.Code), func() error {
		return c.as(c.owner(was.Source), func() (err error) {
			if name := after["region"]; name != "" {
				if in.RegionId, err = c.region(ctx, regions, name); err != nil {
					return err
				}
			}
			id := was.ID
			if old == nil {
				id, _, err = c.store.Sites.CreateIn(ctx, c.tx, in)
			} else if len(after) > 0 {
				_, err = c.store.Sites.UpdateIn(ctx, c.tx, id, settings.Newest, in)
			}
			if err != nil {
				return err
			}
			if gateway != "" {
				*behind = append(*behind, placed{s.Line, id, was.Source, gateway, in})
			}
			if s.HirdirID == "" {
				return nil
			}
			return c.tx.SetKey(ctx, "site", "hirdir", id, s.HirdirID)
		})
	})
}

// endSite disables a site that the source retired. One with routers stays: their traffic would have no place.
func (c *change) endSite(ctx context.Context, s model.ImportedSite, old *site) error {
	if old == nil || !old.Enabled {
		return nil
	}
	if old.InUse {
		c.note("Retired in "+c.from.name+", but still with routers in flo, so they stay: %s.", old.Code)
		return nil
	}
	c.row(s.Line, old.Code, true, values{"state": "in use"}, values{"state": "retired"})
	return c.try(ctx, s.Line, old.Code, func() error {
		_, err := c.store.Sites.UpdateIn(ctx, c.tx, old.ID, settings.Newest, apitypes.SiteInput{Code: old.Code, Name: old.Name, Kind: apitypes.SiteInputKind(old.Kind), RegionId: old.RegionID, BehindIds: old.BehindIDs, Latitude: old.Latitude, Longitude: old.Longitude})
		return err
	})
}

type region struct {
	ID   int64
	Name string
}

func (c *change) regions(ctx context.Context) (map[string]*region, error) {
	return all(ctx, c.tx, func(r *region) string { return strings.ToLower(r.Name) }, "SELECT id, name FROM region WHERE deleted_at IS NULL")
}

// region gives the ID of a region, and makes the region when it is new.
func (c *change) region(ctx context.Context, known map[string]*region, name string) (*int64, error) {
	r := known[strings.ToLower(name)]
	if r == nil {
		id, _, err := c.store.Regions.CreateIn(ctx, c.tx, apitypes.RegionInput{Name: name, Enabled: true})
		if err != nil {
			return nil, err
		}
		r = &region{id, name}
		known[strings.ToLower(name)] = r
		c.note("flo has no regions with these names yet, and makes them: %s.", name)
	}
	return &r.ID, nil
}

// gone is a thing that a whole file does not name.
type gone struct {
	word, name string
	id         int64
	remove     func(ctx context.Context, tx *settings.Tx, id, revision int64) error
}

// leftOut removes what a file does not name, when the person asked for that. had is how many things there were.
func (c *change) leftOut(ctx context.Context, had int, what string, list func(func(gone) bool)) error {
	if !c.choice.replace {
		return nil
	}
	n := 0
	for g := range list {
		n++
		c.removed(g.name, nil)
		if err := c.try(ctx, 0, g.word+" "+g.name+", which is not in the file", func() error { return g.remove(ctx, c.tx, g.id, settings.Newest) }); err != nil {
			return err
		}
	}
	c.tooMany(n, had, what)
	return nil
}

type organization struct {
	ID       int64
	Code     string
	Name     string
	Parent   string
	ParentID *int64
	Enabled  bool
}

// organizations has two rounds: a file can name a parent before the line of the parent.
func (c *change) organizations(ctx context.Context, list []model.ImportedOrganization) error {
	if list == nil {
		return nil
	}
	have, err := all(ctx, c.tx, func(o *organization) string { return strings.ToLower(o.Code) }, `SELECT o.id, o.code, o.name, coalesce(p.code, ''), o.parent_id, o.disabled_at IS NULL
		FROM organization o LEFT JOIN organization p ON p.id = o.parent_id WHERE o.deleted_at IS NULL`)
	if err != nil {
		return err
	}
	had := len(have)
	fresh, named := map[string]bool{}, map[string]bool{}
	for _, o := range list {
		key := strings.ToLower(o.Code)
		named[key] = true
		if have[key] != nil {
			continue
		}
		fresh[key] = true
		c.row(o.Line, o.Code, false, nil, values{"name": o.Name, "parent": o.Parent})
		if err := c.try(ctx, o.Line, o.Code, func() error {
			id, _, err := c.store.Organizations.CreateIn(ctx, c.tx, apitypes.OrganizationInput{Code: o.Code, Name: o.Name, Enabled: true})
			have[key] = &organization{ID: id, Code: o.Code, Name: o.Name, Enabled: true}
			return err
		}); err != nil {
			return err
		}
	}
	for _, o := range list {
		if err := c.organization(ctx, o, have, fresh[strings.ToLower(o.Code)]); err != nil {
			return err
		}
	}
	return c.leftOut(ctx, had, "organizations", func(yield func(gone) bool) {
		// Children first: a parent is in use while it has one.
		for left := true; left; {
			left = false
			for key, o := range have {
				if named[key] || hasChild(have, o.Code) {
					continue
				}
				delete(have, key)
				left = true
				if !yield(gone{"organization", o.Code, o.ID, c.store.Organizations.DeleteIn}) {
					return
				}
			}
		}
	})
}

func hasChild(have map[string]*organization, code string) bool {
	for _, o := range have {
		if strings.EqualFold(o.Parent, code) {
			return true
		}
	}
	return false
}

func (c *change) organization(ctx context.Context, o model.ImportedOrganization, have map[string]*organization, fresh bool) error {
	old := have[strings.ToLower(o.Code)]
	in := apitypes.OrganizationInput{Code: old.Code, Name: o.Name, ParentId: old.ParentID, Enabled: old.Enabled}
	if o.Parent != "" && !strings.EqualFold(o.Parent, old.Parent) {
		parent := have[strings.ToLower(o.Parent)]
		if parent == nil {
			c.mistake(o.Line, "parent", "%q is not the code of an organization", o.Parent)
			return nil
		}
		in.ParentId = &parent.ID
	}
	before, after := differ(values{"name": old.Name, "parent": old.Parent}, values{"name": o.Name, "parent": text(o.Parent, old.Parent)})
	if !fresh {
		c.row(o.Line, old.Code, true, before, after)
	}
	if len(after) == 0 {
		return nil
	}
	old.Parent = text(o.Parent, old.Parent)
	return c.try(ctx, o.Line, fmt.Sprintf("organization %s", o.Code), func() error {
		_, err := c.store.Organizations.UpdateIn(ctx, c.tx, old.ID, settings.Newest, in)
		return err
	})
}
