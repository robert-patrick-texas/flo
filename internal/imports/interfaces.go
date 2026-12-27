package imports

import (
	"cmp"
	"context"
	"errors"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/jackc/pgx/v5"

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
	RouterID    int64
	Name        string
	Index       int64
	Description string
	Speed       int64
	Role        string
	Class       string
	Addresses   []netip.Addr
}

func portKey(router, name string) string { return strings.ToLower(router) + "\x00" + nameKey(name) }

func (c *change) allPorts(ctx context.Context) (map[string]*port, error) {
	return all(ctx, c.tx, func(p *port) string { return portKey(p.Router, p.Name) }, `SELECT i.id, r.name, r.id, i.name, coalesce(p.index, 0), i.description, coalesce(i.speed, 0), i.role, i.class, i.addresses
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
	return values{"index": number(p.Index), "description": p.Description, "speed": number(p.Speed), "role": role, "class": p.Class, "addresses": joined(p.Addresses)}
}

// saidOf gives what a source says of an interface. What it does not say is not in it.
func saidOf(i *model.ImportedInterface) values {
	out := values{}
	for field, said := range map[string]string{"index": number(i.Index), "description": i.Description, "speed": number(i.Speed), "class": i.Class.String(), "addresses": joined(i.Addresses)} {
		if said != "" {
			out[field] = said
		}
	}
	if i.Role != 0 && i.Role != model.RoleNotSet {
		out["role"] = i.Role.String()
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
	var routersLate []int64
	var since time.Time
	for _, l := range order {
		if c.from.file && l.router.InterfacesFrom != "csv" {
			c.note("These routers name their interfaces themselves or by another source, so an index, a description and a speed from the file last until the next look: %s.", l.router.Name)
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
	if len(c.plan.Mistakes) > before && !c.from.file {
		c.leftBehind = append(c.leftBehind, c.plan.Mistakes[before].Message)
		c.plan.Mistakes, l.late = c.plan.Mistakes[:before], time.Time{}
		return nil
	}
	l.late = model.Earlier(l.late, seen.RebuildFrom)
	if seen.Added+seen.Changed == 0 && !slices.ContainsFunc(l.list, func(i model.ImportedInterface) bool { return i.Role != 0 || i.Class != 0 }) {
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

type circuit struct {
	ID          int64
	Name        string
	Carrier     string
	InterfaceID *int64
	Router      string
	Interface   string
	RateIn      int64
	RateOut     int64
	Backup      bool
	Internet    bool
	HirdirID    string
	Source      string
	Enabled     bool
}

func yesNo(v bool) string {
	if v {
		return "yes"
	}
	return "no"
}

func (x *circuit) values() values {
	return values{"name": x.Name, "carrier": x.Carrier, "router": x.Router, "interface": x.Interface, "rate_in": number(x.RateIn), "rate_out": number(x.RateOut), "backup": yesNo(x.Backup), "internet": yesNo(x.Internet)}
}

func (c *change) circuits(ctx context.Context, list []model.ImportedCircuit) error {
	if list == nil {
		return nil
	}
	have, err := all(ctx, c.tx, func(x *circuit) string { return strings.ToLower(x.Name) }, `SELECT c.id, c.name, c.carrier, c.interface_id, coalesce(r.name, ''), coalesce(i.name, ''), c.rate_in, c.rate_out, c.backup, c.internet,
		coalesce(c.hirdir_id, ''), c.source, c.disabled_at IS NULL FROM circuit c LEFT JOIN interface i ON i.id = c.interface_id LEFT JOIN router r ON r.id = i.router_id WHERE c.deleted_at IS NULL`)
	if err != nil {
		return err
	}
	ports, err := c.allPorts(ctx)
	if err != nil {
		return err
	}
	keys, named, ended, supplied := map[string]*circuit{}, map[int64]bool{}, 0, 0
	for _, x := range have {
		if x.Enabled && c.supplies(x.Source, x.HirdirID) {
			supplied++
		}
		if x.HirdirID != "" {
			keys[x.HirdirID] = x
		}
	}
	for _, x := range list {
		if x.Ended { // each end of it is a circuit in flo, and the key of an end begins with that of the whole
			for _, old := range have {
				if x.HirdirID != "" && strings.HasPrefix(old.HirdirID, x.HirdirID+"/") {
					if old.Enabled {
						ended++
					}
					if err := c.circuit(ctx, x, old, ports); err != nil {
						return err
					}
				}
			}
			continue
		}
		old := keys[x.HirdirID]
		if old == nil {
			if old = have[strings.ToLower(x.Name)]; old != nil && x.HirdirID != "" {
				c.first = append(c.first, "circuit "+old.Name)
			}
		}
		if old != nil {
			named[old.ID] = true
		}
		if err := c.circuit(ctx, x, old, ports); err != nil {
			return err
		}
	}
	c.tooManyEnd(ended, supplied, "circuits")
	err = c.leftOut(ctx, len(have), "circuits", func(yield func(gone) bool) {
		for _, x := range have {
			if x.Source == c.from.kind && !named[x.ID] && !yield(gone{"circuit", x.Name, x.ID, c.store.Circuits.DeleteIn}) {
				return
			}
		}
	})
	return cmp.Or(err, c.oneCircuitEach(ctx, list))
}

// oneCircuitEach looks for two circuits on one interface: the traffic of an interface is that of one circuit. It looks at the end,
// because two circuits can change places in one file. In a file it is a mistake. What another system says of it stops nothing.
func (c *change) oneCircuitEach(ctx context.Context, list []model.ImportedCircuit) error {
	lines := map[string]int{}
	for _, x := range list {
		lines[strings.ToLower(x.Name)] = x.Line
	}
	rows, err := c.tx.Query(ctx, `SELECT r.name || ' ' || i.name, array_agg(c.name ORDER BY c.id) FROM circuit c JOIN interface i ON i.id = c.interface_id JOIN router r ON r.id = i.router_id
		WHERE c.deleted_at IS NULL AND c.disabled_at IS NULL GROUP BY i.id, r.name, i.name HAVING count(*) > 1 ORDER BY 1`)
	if err != nil {
		return err
	}
	var port string
	var circuits []string
	_, err = pgx.ForEachRow(rows, []any{&port, &circuits}, func() error {
		line := 0
		for _, name := range circuits {
			line = max(line, lines[strings.ToLower(name)])
		}
		if line > 0 {
			c.mistake(line, "interface", "%s would have the circuits %s, and an interface has one", port, strings.Join(circuits, " and "))
		} else {
			c.note("Several circuits are on each of these interfaces, and flo shows the traffic with the first one: %s.", port+" ("+names(circuits)+")")
		}
		return nil
	})
	return err
}

func (c *change) circuit(ctx context.Context, x model.ImportedCircuit, old *circuit, ports map[string]*port) error {
	want := circuit{Enabled: true}
	if old != nil {
		want = *old
	}
	was := want
	if x.Ended {
		if old == nil || !old.Enabled {
			return nil
		}
		want.Enabled = false
		c.row(x.Line, old.Name, true, values{"state": "in use"}, values{"state": "retired"})
		return c.saveCircuit(ctx, x, &was, &want, true)
	}
	want.Name, want.Carrier = text(x.Name, want.Name), text(x.Carrier, want.Carrier)
	if x.RateIn > 0 {
		want.RateIn = int64(x.RateIn)
	}
	if x.RateOut > 0 {
		want.RateOut = int64(x.RateOut)
	}
	if x.Backup != nil {
		want.Backup = *x.Backup
	}
	if x.Internet != nil {
		want.Internet = *x.Internet
	}
	if x.Interface != "" {
		switch p := ports[portKey(x.Router, x.Interface)]; {
		case p != nil:
			want.InterfaceID, want.Router, want.Interface = &p.ID, p.Router, p.Name
		case c.from.file:
			c.mistake(x.Line, "interface", "flo does not know %s of the router %s yet. Import the interfaces first, or wait until the router has named them", x.Interface, x.Router)
			return nil
		default:
			c.note("They land on an interface that flo does not know yet, and get it when it is known: %s.", want.Name)
		}
	}
	before, after := was.values(), want.values()
	if old != nil {
		before, after = differ(before, after)
		if after = c.settle("circuit", old.Name, old.Source, before, after); !c.keepsCircuit(after, &was, &want) {
			after = values{}
		}
	}
	c.row(x.Line, want.Name, old != nil, before, after)
	return c.saveCircuit(ctx, x, &was, &want, len(after) > 0)
}

// keepsCircuit puts back each value that a source of a higher rank gave. It says whether anything is left to write.
func (c *change) keepsCircuit(after values, was, want *circuit) bool {
	for field, back := range map[string]func(){
		"name": func() { want.Name = was.Name }, "carrier": func() { want.Carrier = was.Carrier },
		"rate_in": func() { want.RateIn = was.RateIn }, "rate_out": func() { want.RateOut = was.RateOut },
		"backup": func() { want.Backup = was.Backup }, "internet": func() { want.Internet = was.Internet },
		"interface": func() { want.InterfaceID, want.Router, want.Interface = was.InterfaceID, was.Router, was.Interface },
	} {
		if _, stays := after[field]; !stays && (field != "interface" || after["router"] == "") {
			back()
		}
	}
	return len(after) > 0
}

func (c *change) saveCircuit(ctx context.Context, x model.ImportedCircuit, was, want *circuit, differs bool) error {
	in := apitypes.CircuitInput{Name: want.Name, Carrier: want.Carrier, InterfaceId: want.InterfaceID, RateIn: want.RateIn, RateOut: want.RateOut, Backup: want.Backup, Internet: want.Internet, Enabled: want.Enabled}
	return c.try(ctx, x.Line, want.Name, func() error {
		return c.as(c.owner(was.Source), func() (err error) {
			id := was.ID
			if id == 0 {
				id, _, err = c.store.Circuits.CreateIn(ctx, c.tx, in)
			} else if differs {
				_, err = c.store.Circuits.UpdateIn(ctx, c.tx, id, settings.Newest, in)
			}
			if err != nil || x.HirdirID == "" || x.Ended {
				return err
			}
			return c.tx.SetKey(ctx, "circuit", "hirdir", id, x.HirdirID)
		})
	})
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
