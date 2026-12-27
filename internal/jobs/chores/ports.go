package chores

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/ClickHouse/ch-go"
	"github.com/ClickHouse/ch-go/proto"

	"github.com/robert-patrick-texas/flo/internal/audit"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/settings"
)

// namedIn is how far back flo looks for interfaces that flows name. An outage of flo-worker that is longer loses nothing: the next flow
// names the interface again.
const namedIn = 15 * time.Minute

// afterRestart is how long after a restart a router still sends its table of interfaces for the first time.
const afterRestart = time.Hour

// Interfaces takes in the tables of interfaces that routers send with their flows, and gives a row to each index that nothing names. It
// changes the settings only when something is new.
func (c *Chores) Interfaces(ctx context.Context) error {
	now := c.o.Store.Current()
	if len(now.Routers) == 0 {
		return nil
	}
	said, err := c.tables(ctx, now)
	if err != nil {
		return err
	}
	var refused error // for some routers: the others go on
	if len(said) > 0 {
		if refused = c.o.Imports.Observe(ctx, "router", said); refused != nil {
			refused = fmt.Errorf("the interfaces that the routers name cannot be saved: %w", refused)
		}
		now = c.o.Store.Current()
		numbers := map[string]uint32{}
		for _, r := range now.Routers {
			numbers[r.Name] = r.ID
		}
		have := inForce(now)
		for _, x := range said {
			if is := have[[2]uint32{numbers[x.Router], x.Index}]; is != nil {
				c.told[toldKey(x.Router, x.Index)] = taken{x.Name + "\x00" + x.Description, is.ID}
			}
		}
	}
	missing, err := c.nameless(ctx, now)
	if err != nil || len(missing) == 0 {
		return errors.Join(refused, err)
	}
	_, err = c.o.Store.Change(ctx, audit.System, false, func(ctx context.Context, tx *settings.Tx) error {
		tx.Say("Flows name interfaces that nothing else names yet.")
		for router, indexes := range missing {
			if _, err := tx.NameIndexes(ctx, int64(router), indexes); err != nil {
				return err
			}
		}
		return nil
	})
	return errors.Join(refused, err)
}

// inForce gives the interface that each index of a router means now.
func inForce(s *model.Settings) map[[2]uint32]*model.Interface {
	out := map[[2]uint32]*model.Interface{}
	for i := range s.Interfaces {
		x := &s.Interfaces[i]
		for _, p := range x.Indexes {
			if p.To == nil {
				out[[2]uint32{x.Router, p.Index}] = x
			}
		}
	}
	return out
}

// nameless gives the indexes that flows name and the settings do not have. An index from before a restart is no news: it meant something
// when its last flow came.
func (c *Chores) nameless(ctx context.Context, s *model.Settings) (map[uint32][]uint32, error) {
	db, err := c.o.Flows(ctx)
	if err != nil {
		return nil, err
	}
	periods, known := map[[2]uint32][]model.IndexPeriod{}, map[uint32]bool{}
	for _, x := range s.Interfaces {
		for _, p := range x.Indexes {
			periods[[2]uint32{x.Router, p.Index}] = append(periods[[2]uint32{x.Router, p.Index}], p)
		}
	}
	for _, r := range s.Routers {
		known[r.ID] = !r.Retired
	}
	out := map[uint32][]uint32{}
	var router, port proto.ColUInt32
	var last proto.ColDateTime
	err = db.Do(ctx, ch.Query{Body: fmt.Sprintf("SELECT router, interface, max(time) AS last FROM interface_1m WHERE time >= %d AND interface != 0 GROUP BY router, interface ORDER BY router, interface LIMIT 100000", c.o.Clock.Now().Add(-namedIn).Unix()),
		Result: proto.Results{{Name: "router", Data: &router}, {Name: "interface", Data: &port}, {Name: "last", Data: &last}}, OnResult: func(context.Context, proto.Block) error {
			for i := range router.Rows() {
				named := slices.ContainsFunc(periods[[2]uint32{router[i], port[i]}], func(p model.IndexPeriod) bool { return p.To == nil || p.To.After(last.Row(i)) })
				if known[router[i]] && !named {
					out[router[i]] = append(out[router[i]], port[i])
				}
			}
			return nil
		}})
	return out, err
}

func toldKey(router string, index uint32) string { return fmt.Sprintf("%s %d", router, index) }

type tableRow struct {
	index             uint32
	name, description string
	at                time.Time
}

// tables gives what the routers say of their interfaces and flo does not have yet. It is only for those that name their interfaces
// themselves (interfaces_from = router).
func (c *Chores) tables(ctx context.Context, s *model.Settings) (out []model.ImportedInterface, err error) {
	names, err := c.selfNamed(ctx)
	if err != nil || len(names) == 0 {
		return nil, err
	}
	rows, restarts, err := c.said(ctx)
	if err != nil {
		return nil, err
	}
	have := inForce(s)
	for id, list := range rows {
		router, self := names[id]
		if !self {
			continue
		}
		for _, x := range newest(list) {
			is := have[[2]uint32{id, x.index}]
			if is != nil && is.Name == x.name && (x.description == "" || is.Description == x.description) || is != nil && c.told[toldKey(router, x.index)] == (taken{x.name + "\x00" + x.description, is.ID}) {
				continue
			}
			in := model.ImportedInterface{Router: router, Index: x.index, Name: x.name, Description: x.description}
			if slices.ContainsFunc(s.Interfaces, func(f model.Interface) bool { return f.Router == id && f.Name == x.name && len(f.Indexes) > 0 }) || is != nil {
				// The index means something else than before: since the restart, or else since the router said so.
				if in.Since = x.at; !restarts[id].IsZero() && !restarts[id].After(x.at) && x.at.Sub(restarts[id]) < afterRestart {
					in.Since = restarts[id]
				}
			}
			out = append(out, in)
		}
	}
	return out, nil
}

// newest leaves one row for each index and one for each name: after a restart the old rows are there too.
func newest(list []tableRow) (out []tableRow) {
	slices.SortFunc(list, func(a, b tableRow) int { return b.at.Compare(a.at) })
	index, name := map[uint32]bool{}, map[string]bool{}
	for _, x := range list {
		if x.name == "" || index[x.index] || name[x.name] {
			continue
		}
		index[x.index], name[x.name] = true, true
		out = append(out, x)
	}
	return out
}

func (c *Chores) selfNamed(ctx context.Context) (map[uint32]string, error) {
	rows, err := c.o.DB.Query(ctx, "SELECT id, name FROM router WHERE interfaces_from = 'router' AND state = 'accepted' AND deleted_at IS NULL")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[uint32]string{}
	for rows.Next() {
		var id int64
		var name string
		if err := rows.Scan(&id, &name); err != nil {
			return nil, err
		}
		out[uint32(id)] = name
	}
	return out, rows.Err()
}

// said reads the tables of all routers, and when each one restarted last.
func (c *Chores) said(ctx context.Context) (rows map[uint32][]tableRow, restarts map[uint32]time.Time, err error) {
	db, err := c.o.Flows(ctx)
	if err != nil {
		return nil, nil, err
	}
	rows, restarts = map[uint32][]tableRow{}, map[uint32]time.Time{}
	var router, port proto.ColUInt32
	var at proto.ColDateTime
	var name, description proto.ColStr
	err = db.Do(ctx, ch.Query{Body: "SELECT router, interface, time, name, description FROM router_interface FINAL LIMIT 1000000",
		Result: proto.Results{{Name: "router", Data: &router}, {Name: "interface", Data: &port}, {Name: "time", Data: &at}, {Name: "name", Data: &name}, {Name: "description", Data: &description}}, OnResult: func(context.Context, proto.Block) error {
			for i := range router.Rows() {
				rows[router[i]] = append(rows[router[i]], tableRow{port[i], name.Row(i), description.Row(i), at.Row(i).UTC()})
			}
			return nil
		}})
	if err != nil {
		return nil, nil, err
	}
	err = db.Do(ctx, ch.Query{Body: "SELECT router, max(time) AS at FROM router_event WHERE kind = '" + string(model.EventRestart) + "' GROUP BY router",
		Result: proto.Results{{Name: "router", Data: &router}, {Name: "at", Data: &at}}, OnResult: func(context.Context, proto.Block) error {
			for i := range router.Rows() {
				restarts[router[i]] = at.Row(i).UTC()
			}
			return nil
		}})
	return rows, restarts, err
}
