package servers

import "slices"

// Piece is a condition for a question about one server: what fits the Entry and none of Not. An end of a flow fits a piece of a server
// exactly when Find gives that server.
//
// Two pieces of one server can hold the same flow, so a question joins them with OR and never adds up what each one gives. Pieces that
// differ in Public never do: those that are not public hold exactly the flows whose winning entry is not public.
type Piece struct {
	Entry
	Not []Entry // what wins over the entry somewhere: smaller ranges and closer conditions of other servers, and those of this one that differ in Public
}

// Pieces gives the rule of one server as conditions. nil: it has no entry. The number of conditions is that of the pieces and of all
// their Not.
func (t *Table) Pieces(server uint32) []Piece {
	var out []Piece
	for i := range t.entries {
		e := &t.entries[i]
		if e.Server != server {
			continue
		}
		p, from := Piece{Entry: *e}, 0
		if e.Range.IsSingleIP() { // only entries of the same address meet it, and those that win stand right before it
			for from = i; from > 0 && t.entries[from-1].Range == e.Range; from-- {
			}
		}
		for _, first := range t.entries[from:i] {
			if (first.Server != server || first.Public != e.Public) && first.meets(e) {
				p.Not = append(p.Not, first)
			}
		}
		out = append(out, p)
	}
	return out
}

// meets says whether some flow can fit both. The range of e is no larger than that of o, or the two have nothing in common.
func (e *Entry) meets(o *Entry) bool {
	return o.Range.Contains(e.Range.Addr()) &&
		(e.Protocol == 0 || o.Protocol == 0 || e.Protocol == o.Protocol) &&
		(len(e.Ports) == 0 || len(o.Ports) == 0 || slices.ContainsFunc(e.Ports, func(p PortRange) bool {
			return slices.ContainsFunc(o.Ports, func(q PortRange) bool { return p.From <= q.To && q.From <= p.To })
		})) &&
		(e.To == 0 || o.From < e.To) && (o.To == 0 || e.From < o.To)
}
