package imports

import (
	"cmp"
	"context"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/settings"
)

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
