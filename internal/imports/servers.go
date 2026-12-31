package imports

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/settings"
)

// namedServer is a row of a file with enterprise servers: one entry of the server with that name.
type namedServer struct {
	line    int
	name    string
	entries []apitypes.ServerEntryInput // more than one, when the address is a range that becomes several prefixes
}

func namedServerRow(d *data, r *row) {
	x := namedServer{line: r.line, name: r.needed("server")}
	var wrong []apitypes.FieldProblem
	if x.name != "" {
		x.name, wrong = settings.ServerName(x.name)
		for _, m := range wrong {
			r.bad("server", "%s", m.Message)
		}
	}
	e := apitypes.ServerEntryInput{Range: r.needed("address"), Protocol: int64(r.protocol("protocol")), Ports: r.ports("ports"), Public: "no",
		PublicAddress: r.text("public_address"), PublicPort: int64(r.number("public_port", 65535))}
	if public := strings.ToLower(r.text("public")); public != "" {
		e.Public = apitypes.ServerEntryInputPublic(public)
	}
	if e.Range == "" || x.name == "" {
		return
	}
	x.entries, wrong = settings.ServerEntries([]apitypes.ServerEntryInput{e})
	for _, m := range wrong {
		_, field, _ := strings.Cut(strings.TrimPrefix(m.Field, "entries."), ".")
		r.bad(strings.Replace(field, "range", "address", 1), "%s", m.Message)
	}
	for _, e := range x.entries {
		outside := ""
		if e.Public == "other" {
			outside = e.PublicAddress + " " + strconv.FormatInt(e.PublicPort, 10)
		}
		r.once("address", model.Slug(x.name), settings.PartText(e), outside)
	}
	d.named = append(d.named, x)
}

// ports reads ports with a space between them, such as 443 8000-8100.
func (r *row) ports(column string) []apitypes.PortSpan {
	out, err := settings.ReadPorts(strings.Fields(r.text(column)))
	if err != nil {
		r.bad(column, "%s", err)
	}
	return out
}

// namedServers writes the servers of a file, all in one go. A server is there with its name, in any case of its letters. What somebody typed in flo stays,
// unless the person says otherwise, and a whole file takes away only what a file brought.
func (c *change) namedServers(ctx context.Context, list []namedServer) error {
	if list == nil {
		return nil
	}
	now, err := c.tx.EveryServer(ctx)
	if err != nil {
		return err
	}
	var at time.Time // the moment of the change for the database: what ends now ends then
	if err := c.tx.QueryRow(ctx, "SELECT now()").Scan(&at); err != nil {
		return err
	}
	have := make(map[string]*apitypes.EnterpriseServer, len(now))
	for i := range now {
		have[now[i].Slug] = &now[i]
	}
	said, order := map[string]*namedServer{}, []string{}
	for _, x := range list {
		slug := model.Slug(x.name)
		if said[slug] == nil {
			order, said[slug] = append(order, slug), &namedServer{line: x.line, name: x.name}
		}
		said[slug].entries = append(said[slug].entries, x.entries...)
	}
	var rows []settings.ServerWrite
	var lines []int
	add := func(line int, w *settings.ServerWrite) {
		if w != nil {
			rows, lines = append(rows, *w), append(lines, line)
		}
	}
	for _, slug := range order {
		add(said[slug].line, c.namedServer(said[slug], have[slug], at))
	}
	if c.choice.replace {
		c.leftOutServers(now, said, at, add)
	}
	if len(c.plan.Mistakes) > 0 || len(rows) == 0 {
		return nil
	}
	clashes, err := c.tx.PutServers(ctx, c.from.name, rows)
	for _, x := range clashes {
		line := 0
		if i := slices.IndexFunc(rows, func(w settings.ServerWrite) bool { return w.ID == x.Server }); i >= 0 {
			line = lines[i]
		}
		c.mistake(line, "address", "%s", x.Text)
	}
	return err
}

func hasEnded(x *apitypes.EnterpriseServer, at time.Time) bool {
	return !x.To.IsZero() && !x.To.After(at)
}

// leftOutServers ends those that a file brought once, and that a whole file does not name any more. Older flows keep them.
func (c *change) leftOutServers(now []apitypes.EnterpriseServer, said map[string]*namedServer, at time.Time, add func(line int, w *settings.ServerWrite)) {
	had, gone := 0, 0
	for i := range now {
		old := &now[i]
		if old.Source != c.from.kind || hasEnded(old, at) {
			continue
		}
		if had++; said[old.Slug] != nil {
			continue
		}
		if rest := c.fromElsewhere(old); len(rest) > 0 { // a firewall publishes an address of it: the server stays with that one
			add(0, c.namedServer(&namedServer{name: old.Name}, old, at))
			continue
		}
		gone++
		w := written(old)
		if w.To = at; !old.From.Before(at) { // it has not begun yet
			w.To = old.From.Add(time.Microsecond)
		}
		add(0, w)
		c.removed(old.Name, values{"addresses": partsText(w.Entries)})
	}
	c.tooMany(gone, had, "servers from files")
}

// written is a server as it is.
func written(x *apitypes.EnterpriseServer) *settings.ServerWrite {
	return &settings.ServerWrite{ID: x.Id, Name: x.Name, From: x.From, To: x.To, WasFrom: x.From, WasTo: x.To, Source: x.Source, Entries: typedEntries(x)}
}

// namedServer says what a file does to one server. nil: nothing. One that has ended goes on when a file had ended it. When a person had, the import
// asks first.
func (c *change) namedServer(x *namedServer, old *apitypes.EnterpriseServer, at time.Time) *settings.ServerWrite {
	w := &settings.ServerWrite{Name: x.name, Source: c.from.kind}
	var had []apitypes.ServerEntryInput
	all := x.entries
	if old != nil {
		w = written(old)
		had, w.Source = w.Entries, c.owner(old.Source)
		if c.choice.replace {
			all = append(slices.Clone(all), c.fromElsewhere(old)...)
		} else {
			all = append(slices.DeleteFunc(slices.Clone(had), func(e apitypes.ServerEntryInput) bool {
				return slices.ContainsFunc(x.entries, func(n apitypes.ServerEntryInput) bool { return replaces(n, e) })
			}), all...)
		}
	}
	var wrong []apitypes.FieldProblem
	w.Entries, wrong = settings.ServerEntries(all)
	for _, m := range wrong {
		c.mistake(x.line, "address", "%s: %s", x.name, m.Message)
	}
	lacks := func(list []apitypes.ServerEntryInput) func(apitypes.ServerEntryInput) bool {
		return func(e apitypes.ServerEntryInput) bool {
			return slices.ContainsFunc(list, func(o apitypes.ServerEntryInput) bool { return settings.EntryText(o) == settings.EntryText(e) })
		}
	}
	before, after := values{}, values{}
	if gone := partsText(slices.DeleteFunc(slices.Clone(had), lacks(w.Entries))); gone != "" {
		before["addresses"], after["addresses"] = gone, ""
	}
	if fresh := partsText(slices.DeleteFunc(slices.Clone(w.Entries), lacks(had))); fresh != "" {
		after["addresses"] = fresh
	}
	if old != nil {
		ended := hasEnded(old, at)
		if ended {
			before["until"], after["until"] = old.To.UTC().Format("2006-01-02 15:04 UTC"), ""
		}
		after = c.settle("server", w.Name, old.Source, before, after)
		if _, on := after["until"]; on {
			w.To, w.WasTo = time.Time{}, time.Time{} // its public addresses begin again, and never where another server had one since
		} else if ended {
			c.note("A person ended these servers, so nothing that the file says of them is in force: %s.", w.Name)
		}
	}
	c.row(x.line, w.Name, old != nil, before, after)
	if len(after) == 0 {
		return nil
	}
	return w
}

// replaces says that an entry of a file stands in the place of one that is there: the same flows, or the same public address.
func replaces(n, old apitypes.ServerEntryInput) bool {
	if (n.Public == "other") != (old.Public == "other") {
		return false
	}
	if n.Public == "other" {
		return n.Protocol == old.Protocol && n.PublicAddress == old.PublicAddress && n.PublicPort == old.PublicPort
	}
	return settings.SamePart(n, old)
}

// fromElsewhere gives the public addresses of a server that neither a file nor a person brought, but a firewall.
func (c *change) fromElsewhere(x *apitypes.EnterpriseServer) (out []apitypes.ServerEntryInput) {
	for i, e := range typedEntries(x) {
		if from := x.Entries[i].Source; e.Public == "other" && from != c.from.kind && from != "flo" {
			out = append(out, e)
		}
	}
	return out
}

func typedEntries(x *apitypes.EnterpriseServer) []apitypes.ServerEntryInput {
	out := make([]apitypes.ServerEntryInput, len(x.Entries))
	for i, e := range x.Entries {
		out[i] = settings.Typed(e)
	}
	return out
}

func partsText(list []apitypes.ServerEntryInput) string {
	var out []string
	for _, e := range list {
		out = append(out, settings.EntryText(e))
	}
	return strings.Join(out, ", ")
}
