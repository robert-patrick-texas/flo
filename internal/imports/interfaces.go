package imports

import (
	"context"
	"errors"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/audit"
	"github.com/robert-patrick-texas/flo/internal/jobs"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/settings"
)

// port is an interface as it is now.
type port struct {
	ID          int64
	Router      string
	Name        string
	Index       int64
	Description string
	Speed       int64
	Role        string
	Measured    string
	Class       string
	Addresses   []netip.Addr
	OnlySites   []string
}

func portKey(router, name string) string { return strings.ToLower(router) + "\x00" + nameKey(name) }

func (c *change) allPorts(ctx context.Context) (map[string]*port, error) {
	return all(ctx, c.tx, func(p *port) string { return portKey(p.Router, p.Name) }, `SELECT i.id, r.name, i.name, coalesce(p.index, 0), i.description, coalesce(i.speed, 0), i.role, i.measured, i.class, i.addresses,
		ARRAY(SELECT s.code FROM unnest(i.only_sites) WITH ORDINALITY u (id, n) JOIN site s ON s.id = u.id ORDER BY u.n)
		FROM interface i JOIN router r ON r.id = i.router_id AND r.deleted_at IS NULL LEFT JOIN interface_index p ON p.interface_id = i.id AND upper_inf(p.valid) WHERE i.deleted_at IS NULL ORDER BY i.id`)
}

func joined(list []netip.Addr) string {
	text := make([]string, len(list))
	for i, a := range list {
		text[i] = a.Unmap().String()
	}
	slices.Sort(text)
	return strings.Join(text, ";")
}

func number[N int64 | uint32 | uint64](n N) string {
	if n == 0 {
		return ""
	}
	return strconv.FormatUint(uint64(n), 10)
}

func (p *port) values() values {
	role := p.Role
	if role == model.RoleNotSet.String() {
		role = ""
	}
	return values{"index": number(p.Index), "description": p.Description, "speed": number(p.Speed), "role": role, "measured": p.Measured, "class": p.Class, "addresses": joined(p.Addresses), "only_sites": strings.Join(p.OnlySites, " ")}
}

// saidOf gives what a source says of an interface. What it does not say is not in it.
func saidOf(i *model.ImportedInterface) values {
	out := values{}
	for field, said := range map[string]string{"index": number(i.Index), "description": i.Description, "speed": number(i.Speed), "measured": i.Measured, "class": i.Class.String(), "addresses": joined(i.Addresses)} {
		if said != "" {
			out[field] = said
		}
	}
	if i.Role != 0 && i.Role != model.RoleNotSet {
		out["role"] = i.Role.String()
	}
	if i.OnlySites != nil {
		out["only_sites"] = strings.Join(i.OnlySites, " ")
	}
	return out
}

// interfaces gives each router what a source says of its interfaces. One that is not in the list stays: missing is not gone.
func (c *change) interfaces(ctx context.Context, list []model.ImportedInterface) error {
	if len(list) == 0 {
		return nil
	}
	routers, err := c.allRouters(ctx)
	if err != nil {
		return err
	}
	have, err := c.allPorts(ctx)
	if err != nil {
		return err
	}
	if err := c.siteCodes(ctx, list); err != nil {
		return err
	}
	looks := map[int64]*look{}
	var order []*look
	for _, i := range list {
		r := routers[strings.ToLower(i.Router)]
		if r == nil {
			c.mistake(i.Line, "router", "%q is not the name of a router. Import the routers first", i.Router)
			continue
		}
		old, before, after := have[portKey(i.Router, i.Name)], values{}, saidOf(&i)
		if old != nil {
			i.Name = old.Name // Gi0/0/1 and GigabitEthernet0/0/1 are one interface, and the router's own word stays
			before, after = differ(old.values(), after)
		}
		_, sites := after["only_sites"]
		if old != nil && (sites || after["role"]+after["measured"] != "") && after["index"] == "" {
			c.note("A new role, other sites that enter, or another way of measuring is for the flows from now on. To count the stored ones again, start a rebuild of the role: %s.", r.Name+" "+i.Name)
		}
		row := func() { c.row(i.Line, r.Name+" "+i.Name, old != nil, before, after) }
		if old != nil && len(after) == 0 {
			row()
			continue
		}
		l := looks[r.ID]
		if l == nil {
			l = &look{router: r}
			looks[r.ID] = l
			order = append(order, l)
		}
		if after["index"] != "" && old != nil && old.Role != model.RoleNotSet.String() {
			l.late = model.Earlier(l.late, i.Since) // until now nobody knew the new index, so its flows since the restart have no role
		}
		l.list, l.rows = append(l.list, i), append(l.rows, row)
	}
	return c.observeAll(ctx, order)
}

// observeAll takes in the looks, one router after the other, and starts one rebuild for all late indexes.
func (c *change) observeAll(ctx context.Context, order []*look) error {
	var routersLate []int64
	var since time.Time
	for _, l := range order {
		if c.from.file && l.router.InterfacesFrom != "csv" {
			c.note("These routers name their interfaces themselves or by another source. The next look replaces an index, a description and a speed from the file: %s.", l.router.Name)
		}
		if err := c.observe(ctx, l); err != nil {
			return err
		}
		if !l.late.IsZero() {
			routersLate, since = append(routersLate, l.router.ID), model.Earlier(since, l.late)
		}
	}
	return Late(ctx, c.tx, routersLate, since)
}

// siteCodes writes the codes of the sites that an interface names as the sites have them.
func (c *change) siteCodes(ctx context.Context, list []model.ImportedInterface) error {
	if !slices.ContainsFunc(list, func(i model.ImportedInterface) bool { return len(i.OnlySites) > 0 }) {
		return nil
	}
	type site struct{ Code string }
	codes, err := all(ctx, c.tx, func(s *site) string { return strings.ToLower(s.Code) }, "SELECT code FROM site WHERE deleted_at IS NULL")
	if err != nil {
		return err
	}
	for _, i := range list {
		for n, code := range i.OnlySites {
			if own := codes[strings.ToLower(code)]; own != nil {
				i.OnlySites[n] = own.Code
			} else {
				c.mistake(i.Line, "only_sites", "%q is not the code of a site", code)
			}
		}
	}
	return nil
}

// look is what a source says of the interfaces of one router.
type look struct {
	router *router
	list   []model.ImportedInterface
	rows   []func()  // of the plan
	late   time.Time // since when an index had another meaning. Zero: none had
}

// observe takes in one look. What a router or a tool says of one router must not hold up the others: flo leaves that router out, and
// says so. In a file it is a mistake.
func (c *change) observe(ctx context.Context, l *look) error {
	seen, before := new(settings.Observed), len(c.plan.Mistakes)
	err := c.try(ctx, l.list[0].Line, l.router.Name, func() (err error) {
		seen, err = c.tx.Observe(ctx, l.router.ID, c.from.kind, l.list)
		return err
	})
	if err != nil {
		return err
	}
	if len(c.plan.Mistakes) > before {
		if l.late = (time.Time{}); !c.from.file {
			c.leftBehind = append(c.leftBehind, c.plan.Mistakes[before].Message)
			c.plan.Mistakes = c.plan.Mistakes[:before]
		}
		return nil
	}
	l.late = model.Earlier(l.late, seen.RebuildFrom)
	if seen.Added+seen.Changed == 0 && !slices.ContainsFunc(l.list, func(i model.ImportedInterface) bool {
		return i.Role != 0 || i.Class != 0 || i.Measured != "" || i.OnlySites != nil
	}) {
		c.plan.Same += int64(len(l.list)) // flo keeps the text in another form, such as without a space at its end
		return nil
	}
	for _, row := range l.rows {
		row()
	}
	return nil
}

// Late starts the one rebuild that late indexes need: the flows since then have the role of the interface that had the index
// before. The rebuild itself goes on to the time when the collector has the new settings. Without a router there is nothing to do.
func Late(ctx context.Context, tx *settings.Tx, routers []int64, from time.Time) error {
	if len(routers) == 0 {
		return nil
	}
	var ports []int64
	if err := tx.QueryRow(ctx, "SELECT coalesce(array_agg(id ORDER BY id), '{}') FROM interface WHERE router_id = ANY($1) AND deleted_at IS NULL", routers).Scan(&ports); err != nil {
		return err
	}
	to := time.Now().UTC().Add(jobs.Ahead)
	id, err := tx.Enqueue(ctx, "rebuild", settings.RoleRebuild{Interfaces: ports,
		Rebuild: apitypes.Rebuild{Kind: apitypes.RebuildKindRole, From: from.UTC(), To: to, Reason: "The index of an interface became known late"}}, "")
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, "UPDATE job SET run_at = $2 WHERE id = $1", id, to)
	return err
}

// shortForms leads from the short form of a type of interface to the long one: contract/netops/contract/interface-names.json,
// and a test keeps the two equal.
var shortForms = map[string]string{
	"fa": "fastethernet", "gi": "gigabitethernet", "tw": "twogigabitethernet", "fi": "fivegigabitethernet", "te": "tengigabitethernet",
	"twe": "twentyfivegige", "twentyfivegigabitethernet": "twentyfivegige", "fo": "fortygigabitethernet", "fortygige": "fortygigabitethernet",
	"hu": "hundredgige", "hundredgigabitethernet": "hundredgige", "ap": "appgigabitethernet", "eth": "ethernet", "et": "ethernet",
	"po": "port-channel", "portchannel": "port-channel", "lo": "loopback", "vl": "vlan", "tu": "tunnel", "nu": "null",
}

// nameKey brings the name of an interface into the form in which the tools compare names.
func nameKey(name string) string {
	name = strings.ToLower(strings.TrimSpace(name))
	i := strings.IndexFunc(name, unicode.IsDigit)
	if i < 0 {
		i = len(name)
	}
	kind := strings.TrimSpace(name[:i])
	return text(shortForms[kind], kind) + name[i:]
}

// Observe takes in what a source says of the interfaces of some routers. source is router, vakr or snmp. An error of single routers is one
// of those only: the others have their interfaces then.
func (i *Imports) Observe(ctx context.Context, source string, list []model.ImportedInterface) error {
	d := &data{Import: model.Import{Interfaces: list}}
	plan, _, err := i.run(ctx, audit.System, origin{kind: source, name: "interfaces from " + source}, choice{}, d, false, nil)
	if err == nil && len(plan.Mistakes) > 0 {
		err = errors.New(plan.Mistakes[0].Message)
	}
	if err == nil && len(d.leftBehind) > 0 {
		err = errors.New(names(d.leftBehind))
	}
	return err
}
