package alerts

import (
	"cmp"
	"context"
	"slices"
	"strconv"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/format"
)

// reached is the rule: the Internet reached a server that is not marked as public (docs/DECISIONS.md, D-76).
func (e *Engine) reached(ctx context.Context, r *rule, f *found) error {
	clients, err := e.o.Query.ServersReached(ctx, r.viewer())
	if err != nil {
		return err
	}
	if clients == nil {
		f.cannot("flo does not know now which servers the Internet reached: it has not counted them yet, or the flow database reads too much. Look at Collector health.")
		for key := range r.open {
			f.hold[key] = true
		}
		return nil
	}
	_, names, err := e.o.Query.Servers(ctx)
	if err != nil {
		return err
	}
	from := f.to.Add(-farBack)
	for _, s := range names {
		n, known := clients[s.Number]
		id := strconv.FormatUint(uint64(s.Number), 10)
		key := "server:" + id
		if !known {
			f.hold[key] = true
		}
		if n == 0 {
			continue
		}
		f.causes = append(f.causes, cause{key: key, since: r.since(key, from), title: "The Internet reached " + s.Name, value: float64(n),
			why: format.Plural(n, "client") + " on the Internet began a connection to it since " + e.clock(from, f.to) + ", and got through the firewall. This address and port of the server are not marked as public." +
				" Mark them as public, or close them at the firewall.",
			about: []apitypes.Ref{{Kind: "server", Id: id, Name: s.Name}}, page: explore,
			focus: apitypes.Focus{Selection: []apitypes.Term{{Field: "server", Values: []string{id}}, {Field: "far.scope", Values: []string{"internet"}}, {Field: "initiator", Values: []string{"far"}}}}})
	}
	slices.SortStableFunc(f.causes, func(a, b cause) int { return cmp.Compare(b.value, a.value) })
	return nil
}
