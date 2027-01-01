package settings

import (
	"cmp"
	"context"
	"fmt"
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/category"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// An enterprise server is a row of server. Its addresses are in server_entry, and those that have another address outside the firewall in
// published_server. The view server_part has both (contract/postgres/0460_servers.sql).

const serverKind = "server"

// Limits of all servers together (docs/DECISIONS.md, D-74).
const (
	maxServers     = 5000
	maxServerParts = 20_000
)

// maxParts is how many entries one server has at most. The contract says it: a server that a file brings with more could never be saved in its form.
func maxParts() int {
	all, _ := limits() // within gives the fault
	return *all["EnterpriseServerInput"].Properties["entries"].MaxItems
}

// The figures and what flo knows of an address are not in the settings database: internal/api fills them.
const serverFields = `x.id, x.revision, x.name, x.slug, x.note, x.from_at AS "from", x.to_at AS "to", x.source, x.updated_at AS changed_at, (SELECT a.name FROM account a WHERE a.id = x.updated_by) AS updated_by,
	x.counted_since, NULL AS bytes_day, NULL AS reached, false AS counting, '[]'::jsonb AS entries`

func (s *Store) enterpriseServers() *Set[apitypes.EnterpriseServerInput, apitypes.EnterpriseServer] {
	return &Set[apitypes.EnterpriseServerInput, apitypes.EnterpriseServer]{s: s, kind: serverKind, op: "EnterpriseServer", table: "server", hard: true, sourced: true,
		fields: serverFields, order: "x.name", find: "concat_ws(' ', x.name, x.note)", // internal/api makes the list that people see: it looks in more, and sorts it
		uses:  inViews("server"),
		taken: map[string]string{"server_slug_key": "name"},
		check: func(_ context.Context, _ *Tx, _ *apitypes.EnterpriseServer, in *apitypes.EnterpriseServerInput) error {
			var m mistakes
			m.named(&in.Name, &in.Note)
			m.moment("from", in.From)
			m.moment("to", in.To)
			in.From, in.To = stored6(in.From), stored6(in.To)
			if !in.From.IsZero() && !in.To.IsZero() && !in.To.After(in.From) {
				m.add("to", "comes before from")
			}
			in.Entries = m.serverEntries(in.Entries)
			return m.problem()
		},
		columns: func(in *apitypes.EnterpriseServerInput) map[string]any {
			return map[string]any{"name": in.Name, "slug": model.Slug(in.Name), "note": in.Note, "from_at": orNever(in.From), "to_at": orNever(in.To)}
		},
		after: func(ctx context.Context, tx *Tx, id int64, old *apitypes.EnterpriseServer, in *apitypes.EnterpriseServerInput) error {
			if old != nil && tx.Source == "" { // Set leaves the word of a firewall there. A server is of whoever typed something in it last
				if _, err := tx.Exec(ctx, "UPDATE server SET source = 'flo' WHERE id = $1", id); err != nil {
					return err
				}
			}
			w := ServerWrite{ID: id, Name: in.Name, From: in.From, To: in.To, WasFrom: in.From, WasTo: in.To, Entries: in.Entries}
			if old != nil {
				w.WasFrom, w.WasTo = old.From, old.To
			}
			wrong, err := tx.writeServers(ctx, []ServerWrite{w})
			if err != nil || len(wrong) == 0 {
				return err
			}
			var m mistakes
			for _, x := range wrong {
				m.add("entries", "%s", x.Text)
			}
			return apitypes.Problem{Code: "taken", Status: 409, Title: wrong[0].Text, Next: "Give one of the two another address or other ports. Or end one server before the other one begins.", Fields: m}
		},
		removes: func(ctx context.Context, tx *Tx, id int64, _ *apitypes.EnterpriseServer) error {
			_, err := tx.Exec(ctx, "UPDATE published_server SET deleted_at = now(), revision = revision + 1, updated_at = now(), updated_by = $2 WHERE server_id = $1 AND deleted_at IS NULL", id, tx.Who.ID())
			return err
		},
		more: func(ctx context.Context, db querier, list []*apitypes.EnterpriseServer) error {
			ids := make([]int64, len(list))
			for i, x := range list {
				ids[i] = x.Id
			}
			parts, err := serverParts(ctx, db, "server_id = ANY($1)", ids)
			putEntries(list, parts)
			return err
		},
	}
}

// stored6 gives a time as PostgreSQL keeps it: to the microsecond.
func stored6(t time.Time) time.Time { return t.UTC().Truncate(time.Microsecond) }

// orNever gives NULL for the zero time.
func orNever(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

// Typed gives an entry as somebody types it.
func Typed(e apitypes.ServerEntry) apitypes.ServerEntryInput {
	return apitypes.ServerEntryInput{Range: e.Range, Protocol: e.Protocol, Ports: e.Ports, Public: apitypes.ServerEntryInputPublic(e.Public), PublicAddress: e.PublicAddress, PublicPort: e.PublicPort}
}

// ServerName brings the name of a server into its normal form, for an import, and says what is wrong with it.
func ServerName(name string) (string, []apitypes.FieldProblem) {
	in := apitypes.EnterpriseServerInput{Name: name}
	var m mistakes
	if m.named(&in.Name, &in.Note); len(m) == 0 {
		_ = m.within(&in) // m has what it finds
	}
	return in.Name, m
}

// ServerEntries brings the entries of a server into their normal form, for an import: sorted, each once, and a range of addresses as prefixes. The
// field of a mistake begins with entries and the place of the entry.
func ServerEntries(list []apitypes.ServerEntryInput) ([]apitypes.ServerEntryInput, []apitypes.FieldProblem) {
	var m mistakes
	return m.serverEntries(list), m
}

func (m *mistakes) serverEntries(list []apitypes.ServerEntryInput) []apitypes.ServerEntryInput {
	out := []apitypes.ServerEntryInput{}
	for i, e := range list {
		out = append(out, m.serverEntry(fmt.Sprintf("entries.%d.", i), e)...)
	}
	slices.SortStableFunc(out, inPlace)
	out = slices.CompactFunc(out, func(a, b apitypes.ServerEntryInput) bool { return inPlace(a, b) == 0 })
	for i := 1; i < len(out); i++ {
		if a, b := out[i-1], out[i]; a.Public != "other" && b.Public != "other" && SamePart(a, b) {
			m.add("entries", "%s is there twice, once public and once not", PartText(b))
		}
	}
	if most := maxParts(); len(out) > most {
		m.add("entries", "has %d prefixes: %d at most", len(out), most)
	}
	return out
}

// SamePart says that two entries hold the same flows.
func SamePart(a, b apitypes.ServerEntryInput) bool {
	return a.Range == b.Range && a.Protocol == b.Protocol && slices.Equal(a.Ports, b.Ports)
}

// inPlace is the order of the entries of one server: by address, and the larger range first.
func inPlace(a, b apitypes.ServerEntryInput) int {
	p, q := serverRange(a.Range), serverRange(b.Range)
	return cmp.Or(p.Addr().Compare(q.Addr()), p.Bits()-q.Bits(), cmp.Compare(a.Protocol, b.Protocol),
		slices.CompareFunc(a.Ports, b.Ports, func(x, y apitypes.PortSpan) int { return cmp.Or(cmp.Compare(x.From, y.From), cmp.Compare(x.To, y.To)) }),
		strings.Compare(string(a.Public), string(b.Public)), strings.Compare(a.PublicAddress, b.PublicAddress), cmp.Compare(a.PublicPort, b.PublicPort))
}

// rangeText writes a range that is one address without its length, as people do.
func rangeText(p netip.Prefix) string {
	if p.IsSingleIP() {
		return p.Addr().String()
	}
	return p.String()
}

// serverRange reads a range in its normal form.
func serverRange(text string) netip.Prefix {
	if a, err := netip.ParseAddr(text); err == nil {
		return netip.PrefixFrom(a, a.BitLen())
	}
	p, _ := netip.ParsePrefix(text)
	return p
}

func (m *mistakes) serverEntry(at string, e apitypes.ServerEntryInput) (out []apitypes.ServerEntryInput) {
	had := len(*m)
	prefixes, err := ParseRange(e.Range)
	if err != nil {
		m.add(at+"range", "%s", err)
	}
	e.Ports = m.ports(at+"ports", e.Ports)
	if len(e.Ports) > 0 && !category.HasPorts(uint8(e.Protocol)) {
		m.add(at+"protocol", "has no ports: choose TCP or UDP, or leave out the ports")
	}
	switch e.Public {
	case "no", "same":
		if e.PublicAddress != "" || e.PublicPort != 0 {
			m.add(at+"public_address", "is only for a server with another address outside")
		}
	case "other":
		if len(prefixes) > 1 || err == nil && !prefixes[0].IsSingleIP() {
			m.add(at+"range", "is one address, when it has another address outside")
		} else if err == nil {
			e = m.published(at, e, prefixes[0].Addr())
		}
	default:
		m.add(at+"public", "is no, same or other")
	}
	if len(*m) > had {
		return nil
	}
	for _, p := range prefixes {
		e.Range = rangeText(p)
		out = append(out, e)
	}
	return out
}

// published holds an entry with another address outside to the rules of a published server.
func (m *mistakes) published(at string, e apitypes.ServerEntryInput, inside netip.Addr) apitypes.ServerEntryInput {
	var of mistakes
	in := apitypes.PublishedServerInput{Protocol: e.Protocol, PublicAddress: e.PublicAddress, PublicPort: e.PublicPort, ServerAddress: inside.String()}
	if len(e.Ports) > 1 || len(e.Ports) == 1 && e.Ports[0].From != e.Ports[0].To {
		m.add(at+"ports", "is one port, or empty for all, when it has another address outside")
		return e
	}
	if len(e.Ports) == 1 {
		in.ServerPort = e.Ports[0].From
	}
	of.address("public_address", &in.PublicAddress)
	of.mapping(&in)
	for _, x := range of {
		m.add(at+strings.Replace(x.Field, "server_address", "range", 1), "%s", x.Message)
	}
	e.PublicAddress = in.PublicAddress
	return e
}

// ports sorts ranges of ports, and joins those that touch.
func (m *mistakes) ports(field string, list []apitypes.PortSpan) (out []apitypes.PortSpan) {
	for _, p := range list {
		if p.From < 1 || p.To > 65535 || p.From > p.To {
			m.add(field, "%d-%d is no range of ports from 1 to 65535", p.From, p.To)
			return nil
		}
	}
	for _, p := range slices.SortedFunc(slices.Values(list), func(a, b apitypes.PortSpan) int { return cmp.Compare(a.From, b.From) }) {
		if n := len(out); n > 0 && p.From <= out[n-1].To+1 {
			out[n-1].To = max(out[n-1].To, p.To)
		} else {
			out = append(out, p)
		}
	}
	return out
}
