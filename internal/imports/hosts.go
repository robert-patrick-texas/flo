package imports

import (
	"context"
	"maps"
	"net/netip"
	"slices"

	"github.com/robert-patrick-texas/flo/internal/settings"
)

// given is the given name of an address as it is now.
type given struct {
	Address netip.Addr
	Name    string
	Source  string
}

// hosts writes the names of a file, all in one go. A name that somebody gave in flo stays, unless the person says otherwise, and a whole file
// takes away only what a file brought.
func (c *change) hosts(ctx context.Context, list []host) error {
	if list == nil {
		return nil
	}
	have, err := all(ctx, c.tx, func(n *given) string { return n.Address.String() }, "SELECT address, name, source FROM given_name")
	if err != nil {
		return err
	}
	var rows []settings.GivenName
	said := make(map[string]bool, len(list))
	for _, h := range list {
		object := h.Address.String()
		said[object] = true
		old := have[object]
		before, after := values{}, values{"name": h.Name}
		if old != nil {
			before, after = differ(values{"name": old.Name}, after)
			after = c.settle("host name", object, old.Source, before, after)
		}
		if c.row(h.line, object, old != nil, before, after); len(after) > 0 {
			rows = append(rows, h.GivenName)
		}
	}
	var remove []netip.Addr
	if c.choice.replace {
		had := 0
		for _, object := range slices.Sorted(maps.Keys(have)) {
			old := have[object]
			if old.Source != c.from.kind {
				continue
			}
			if had++; !said[object] {
				remove = append(remove, old.Address)
				c.removed(object, values{"name": old.Name})
			}
		}
		c.tooMany(len(remove), had, "names of hosts from files")
	}
	if len(c.plan.Mistakes) > 0 || len(rows)+len(remove) == 0 {
		return nil
	}
	return c.tx.PutHostNames(ctx, c.from.name, rows, remove)
}
