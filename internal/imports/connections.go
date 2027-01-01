package imports

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/format"
	"github.com/robert-patrick-texas/flo/internal/settings"
)

// connectionLine is a row of a file with VPNs and partners: one tunnel of the connection with that name (docs/DECISIONS.md, D-81). The fields of the
// connection itself are empty where the row does not say them.
type connectionLine struct {
	line                           int
	name, kind, site, ranges, ends string
	hides                          *bool
	provider                       string // the slug of a provider list
	tunnel                         apitypes.TunnelInput
}

func connectionRow(d *data, r *row) {
	x := connectionLine{line: r.line, name: r.needed("name"), kind: strings.ToLower(r.text("kind")), site: r.text("site"), ranges: strings.Join(strings.Fields(r.text("ranges")), " "), hides: r.yes("hides"), ends: r.text("ends_at")}
	x.tunnel = apitypes.TunnelInput{Outside: strings.Fields(r.needed("outside")), Use: "any", Ports: strings.Fields(strings.ToLower(r.text("ports")))}
	if use := strings.ToLower(r.text("use")); use != "" {
		x.tunnel.Use = apitypes.TunnelInputUse(use)
	}
	for _, text := range strings.Fields(r.text("other_end")) {
		slug, provider := strings.CutPrefix(text, "provider:")
		switch {
		case !provider:
			x.tunnel.OtherEnd = append(x.tunnel.OtherEnd, text)
		case x.provider != "":
			r.bad("other_end", "names two provider lists: one tunnel has one")
		default:
			x.provider = strings.ToLower(slug)
		}
	}
	if x.kind != "" && !slices.Contains([]string{"vpn", "zero-trust", "partner"}, x.kind) {
		r.bad("kind", "%q is not vpn, zero-trust or partner", x.kind)
	}
	if !slices.Contains([]string{"any", "main", "backup"}, string(x.tunnel.Use)) {
		r.bad("use", "%q is not any, main or backup", x.tunnel.Use)
	}
	d.connections = append(d.connections, x)
}

// placesKnown are the numbers of the things that a file of connections names, by the words of the file.
type placesKnown struct{ sites, providers map[string]int64 }

func (c *change) knownPlaces(ctx context.Context) (k placesKnown, err error) {
	read := func(sql string) (map[string]int64, error) {
		type row struct {
			ID   int64
			Name string
		}
		rows, err := all(ctx, c.tx, func(r *row) string { return r.Name }, sql)
		out := make(map[string]int64, len(rows))
		for name, r := range rows {
			out[name] = r.ID
		}
		return out, err
	}
	if k.sites, err = read("SELECT id, upper(code) FROM site WHERE deleted_at IS NULL"); err == nil {
		k.providers, err = read("SELECT id, slug FROM provider WHERE deleted_at IS NULL")
	}
	return k, err
}

// connectionsOf puts the rows of each connection together, in the order of the file, and names those that say two things.
func (c *change) connectionsOf(list []connectionLine, k placesKnown) (order []string, said map[string]*connectionLine, tunnels map[string][]apitypes.TunnelInput) {
	said, tunnels = map[string]*connectionLine{}, map[string][]apitypes.TunnelInput{}
	for _, x := range list {
		key := strings.ToLower(x.name)
		first := said[key]
		if first == nil {
			first = &x
			order, said[key] = append(order, key), first
		}
		for column, two := range map[string][2]string{"kind": {first.kind, x.kind}, "site": {strings.ToUpper(first.site), strings.ToUpper(x.site)}, "ranges": {first.ranges, x.ranges}, "hides": {saidYes(first.hides), saidYes(x.hides)}} {
			if two[1] != "" && two[0] != two[1] {
				c.mistake(x.line, column, "differs from line %d, which is the first one of %s: say it there alone", first.line, first.name)
			}
		}
		if x.ends != "" {
			if id := k.sites[strings.ToUpper(x.ends)]; id == 0 {
				c.mistake(x.line, "ends_at", "%q is not the code of a site", x.ends)
			} else {
				x.tunnel.EndsAtId = &id
			}
		}
		if x.provider != "" {
			if id := k.providers[x.provider]; id == 0 {
				c.mistake(x.line, "other_end", "%q is not a provider list of flo", x.provider)
			} else {
				x.tunnel.ProviderId = &id
			}
		}
		tunnels[key] = append(tunnels[key], x.tunnel)
	}
	return order, said, tunnels
}

// saidYes gives the cell again. "": not said.
func saidYes(v *bool) string {
	if v == nil {
		return ""
	}
	return yesNo(*v)
}

// connections writes the VPNs and partners of a file, all in one go, by the rules of the servers: what somebody typed in flo stays, unless the person says
// otherwise, and a whole file takes away only what a file brought.
func (c *change) connections(ctx context.Context, list []connectionLine) error {
	if list == nil {
		return nil
	}
	now, err := c.tx.EveryConnection(ctx)
	if err != nil {
		return err
	}
	k, err := c.knownPlaces(ctx)
	if err != nil {
		return err
	}
	have := map[string]*apitypes.Connection{}
	for i := range now {
		have[strings.ToLower(now[i].Name)] = &now[i]
	}
	order, said, tunnels := c.connectionsOf(list, k)
	if len(order) > settings.MaxConnections { // the wrong file, as a rule. Nobody else can change a setting until this one is read
		c.mistake(0, "", "the file has %s VPNs and partners, and flo takes %s: is it the right file?", format.Count(float64(len(order))), format.Count(settings.MaxConnections))
		return nil
	}
	var rows []settings.ConnectionWrite
	line := map[string]int{}
	for _, key := range order {
		x := said[key]
		line[key] = x.line
		w, err := c.connection(ctx, x, tunnels[key], have[key], k)
		if err != nil {
			return err
		}
		if w != nil {
			rows = append(rows, *w)
		}
	}
	remove := c.leftOutConnections(now, said)
	if len(c.plan.Mistakes) > 0 || len(rows)+len(remove) == 0 {
		return nil
	}
	clash, err := c.tx.PutConnections(ctx, c.from.name, rows, remove)
	if clash != nil {
		at := 0
		for _, w := range rows {
			if w.ID == clash.Connection {
				at = line[strings.ToLower(w.In.Name)]
			}
		}
		column := map[string]string{"site_id": "site", "ranges": "ranges", "tunnels": "outside"}[clash.Field]
		c.mistake(at, column, "%s %s", clash.Text, clash.Next)
	}
	return err
}

func (c *change) leftOutConnections(now []apitypes.Connection, said map[string]*connectionLine) (remove []int64) {
	if !c.choice.replace {
		return nil
	}
	had := 0
	for i := range now {
		x := &now[i]
		if x.Source != c.from.kind {
			continue
		}
		if had++; said[strings.ToLower(x.Name)] == nil {
			remove = append(remove, x.Id)
			c.removed(x.Name, values{"tunnels": tunnelsText(typedTunnels(x))})
		}
	}
	c.tooMany(len(remove), had, "VPNs and partners from files")
	return remove
}

// connection says what a file does to one connection. nil: nothing.
func (c *change) connection(ctx context.Context, x *connectionLine, tunnels []apitypes.TunnelInput, old *apitypes.Connection, k placesKnown) (*settings.ConnectionWrite, error) {
	w := &settings.ConnectionWrite{Source: c.from.kind, In: apitypes.ConnectionInput{Name: x.name, Kind: apitypes.ConnectionKind(x.kind), Tunnels: tunnels}}
	was := apitypes.ConnectionInput{}
	owner := ""
	if old != nil {
		was = apitypes.ConnectionInput{Name: old.Name, Kind: old.Kind, SiteId: old.SiteId, Ranges: old.Ranges, Hides: old.Hides, Tunnels: typedTunnels(old)}
		owner = old.Source
		w.ID, w.Source, w.In.Name = old.Id, c.owner(owner), old.Name
		if w.In.SiteId, w.In.Ranges, w.In.Hides = was.SiteId, was.Ranges, was.Hides; x.kind == "" {
			w.In.Kind = was.Kind
		}
	}
	if x.kind == "" && old == nil {
		c.mistake(x.line, "kind", "is missing: vpn, zero-trust or partner")
		return nil, nil
	}
	if !c.insideOf(x, &w.In, k) {
		return nil, nil
	}
	wrong := settings.ConnectionInput(&w.In)
	if len(wrong) == 0 {
		w.In.Tunnels = c.joinTunnels(was.Tunnels, w.In.Tunnels)
		var err error
		if wrong = settings.ConnectionInput(&w.In); len(wrong) == 0 { // more than 16 of them, together with those that are there
			if wrong, err = c.tx.ConnectionFits(ctx, &w.In); err != nil {
				return nil, err
			}
		}
	}
	for _, m := range wrong {
		c.mistake(x.line, columnOfConnection(m.Field), "%s: %s", x.name, m.Message)
	}
	if len(wrong) > 0 {
		return nil, nil
	}
	before, after := differ(c.connectionValues(was, k), c.connectionValues(w.In, k))
	if old != nil {
		all := len(after)
		if after = c.settle("connection", old.Name, owner, before, after); len(after) < all {
			after = values{} // a question about one field holds back the whole connection: half of it would be another tunnel
		}
	}
	c.row(x.line, w.In.Name, old != nil, before, after)
	if len(after) == 0 {
		return nil, nil
	}
	return w, nil
}

// insideOf takes from a file what comes out inside. false: it names a site that flo does not have.
func (c *change) insideOf(x *connectionLine, in *apitypes.ConnectionInput, k placesKnown) bool {
	if x.hides != nil {
		in.Hides = *x.hides
	}
	if x.site != "" {
		id := k.sites[strings.ToUpper(x.site)]
		if id == 0 {
			c.mistake(x.line, "site", "%q is not the code of a site", x.site)
			return false
		}
		in.SiteId, in.Ranges = &id, nil
	}
	if x.ranges != "" {
		if in.Ranges = strings.Fields(x.ranges); x.site == "" {
			in.SiteId = nil
		}
	}
	return true
}

// joinTunnels gives each tunnel of a file the number of the one that is there for the same traffic: one of its outside addresses, and the same other end. A
// tunnel that the file does not name stays, but for a whole file.
func (c *change) joinTunnels(had, list []apitypes.TunnelInput) []apitypes.TunnelInput {
	rest := slices.Clone(had)
	for i := range list {
		t := &list[i]
		at := slices.IndexFunc(rest, func(o apitypes.TunnelInput) bool {
			return slices.Equal(o.OtherEnd, t.OtherEnd) && sameNumber(o.ProviderId, t.ProviderId) && slices.ContainsFunc(o.Outside, func(a string) bool { return slices.Contains(t.Outside, a) })
		})
		if at < 0 {
			continue
		}
		t.Id = rest[at].Id
		rest = slices.Delete(rest, at, at+1)
	}
	if c.choice.replace {
		return list
	}
	return append(rest, list...)
}

func sameNumber(a, b *int64) bool { return a == b || a != nil && b != nil && *a == *b }

// columnOfConnection gives the column of the file for a field such as tunnels.0.outside.1.
func columnOfConnection(field string) string {
	parts := strings.Split(field, ".")
	if parts[0] == "tunnels" && len(parts) > 2 {
		return strings.TrimSuffix(parts[2], "_id")
	}
	if parts[0] == "tunnels" {
		return "outside"
	}
	return strings.TrimSuffix(parts[0], "_id")
}

func (c *change) connectionValues(x apitypes.ConnectionInput, k placesKnown) values {
	v := values{"kind": string(x.Kind), "ranges": strings.Join(x.Ranges, " "), "hides": "", "site": "", "tunnels": tunnelsText(x.Tunnels)}
	if x.Hides {
		v["hides"] = "yes"
	}
	if x.SiteId != nil {
		v["site"] = nameOf(k.sites, *x.SiteId)
	}
	return v
}

func nameOf(names map[string]int64, id int64) string {
	for name, n := range names {
		if n == id {
			return name
		}
	}
	return fmt.Sprint(id)
}

func typedTunnels(x *apitypes.Connection) []apitypes.TunnelInput {
	out := make([]apitypes.TunnelInput, len(x.Tunnels))
	for i, t := range x.Tunnels {
		out[i] = apitypes.TunnelInput{Id: t.Id, Outside: t.Outside, OtherEnd: t.OtherEnd, ProviderId: t.ProviderId, EndsAtId: t.EndsAtId, Use: apitypes.TunnelInputUse(t.Use), Ports: t.Ports}
	}
	return out
}

// tunnelsText says what the tunnels of a connection are, for a plan. The places have their numbers: the plan is about what differs.
func tunnelsText(list []apitypes.TunnelInput) string {
	var out []string
	for _, t := range list {
		text := strings.Join(t.Outside, " ")
		switch {
		case t.ProviderId != nil:
			text += fmt.Sprintf(" to the provider list %d", *t.ProviderId)
		case len(t.OtherEnd) == 0:
			text += " to anybody"
		}
		if len(t.OtherEnd) > 0 {
			text += " to " + strings.Join(t.OtherEnd, " ")
		}
		if t.EndsAtId != nil {
			text += fmt.Sprintf(" at the site %d", *t.EndsAtId)
		}
		if t.Use != "any" {
			text += ", " + string(t.Use)
		}
		if len(t.Ports) > 0 {
			text += ", " + strings.Join(t.Ports, " ")
		}
		out = append(out, text)
	}
	slices.Sort(out)
	return strings.Join(out, "; ")
}
