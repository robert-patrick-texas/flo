package rebuild

import (
	"context"
	"fmt"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/ClickHouse/ch-go"
	"github.com/ClickHouse/ch-go/proto"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/audit"
	"github.com/robert-patrick-texas/flo/internal/category"
	"github.com/robert-patrick-texas/flo/internal/counting"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/ranges"
	"github.com/robert-patrick-texas/flo/internal/settings"
)

// choose says what a rebuild changes in a record. The rules are those of a flow on its arrival, from the same packages, with the settings
// of now.
func (r *Rebuilder) choose(ctx context.Context, w *work, in settings.RoleRebuild) error {
	switch in.Kind {
	case apitypes.RebuildKindRole:
		return w.roles(append(slices.Clone(in.Interfaces), in.Id))
	case apitypes.RebuildKindRange:
		return r.oneRange(w, uint32(in.Id))
	case apitypes.RebuildKindSite:
		return r.oneSite(w, uint32(in.Id))
	case apitypes.RebuildKindCategory:
		return w.categories()
	case apitypes.RebuildKindTag:
		i := slices.IndexFunc(w.settings.Tags, func(t model.Tag) bool { return int64(t.ID) == in.Id })
		if i < 0 {
			return apitypes.NotFound("tag")
		}
		only := *w.settings
		only.Tags = w.settings.Tags[i : i+1]
		rules, err := category.New(&only)
		if err != nil {
			return err
		}
		w.change = w.tagger(uint32(in.Id), func(_ *block, _ int, r *model.Record, src, dst *ranges.End) bool {
			return len(rules.Tags(r, src, dst)) > 0
		})
		return nil
	case apitypes.RebuildKindTagRemove:
		w.where = fmt.Sprintf("has(tags, %d)", uint32(in.Id))
		w.change = w.tagger(uint32(in.Id), func(*block, int, *model.Record, *ranges.End, *ranges.End) bool { return false })
		return nil
	case apitypes.RebuildKindTagAdd:
		return r.matching(ctx, w, in)
	}
	return errInput(fmt.Sprintf("flo cannot rebuild %q.", in.Kind), "Choose role, range, site, category, tag, tag-add or tag-remove.")
}

// record gives the fields of a record that a rule can test.
func (b *block) record(i int) (r model.Record) {
	r = model.Record{Router: b.u32("router")[i], Start: int64(b.ms("start")[i]), End: int64(b.ms("end")[i]), Exported: int64(b.ms("exported")[i]), Received: int64(b.ms("received")[i]), ClockShift: b.i64("clock_shift")[i], Clock: b.i64("clock")[i],
		Src: b.address("src_addr", i), Dst: b.address("dst_addr", i), SrcPort: b.u16("src_port")[i], DstPort: b.u16("dst_port")[i], Protocol: b.u8("protocol")[i], DSCP: b.u8("dscp")[i], VRF: b.u32("vrf")[i],
		Bytes: b.u64("bytes")[i], Packets: b.u64("packets")[i], InIf: b.u32("in_if")[i], OutIf: b.u32("out_if")[i], Leaving: b.u8("leaving")[i] == 1, App: b.cols["router_app"].(*proto.ColLowCardinality[string]).Row(i)}
	if b.u8("ip_version")[i] == 4 {
		r.Src, r.Dst = r.Src.Unmap(), r.Dst.Unmap()
	}
	if next := b.address("next_hop", i); !next.IsUnspecified() {
		r.NextHop = next.Unmap()
	}
	return r
}

// facts gives what was written of one end when the flow arrived.
func (b *block) facts(end string, i int) model.Facts {
	return model.Facts{Range: b.u32(end + "_range")[i], Site: b.u32(end + "_site")[i], Scope: model.Scope(b.u8(end + "_scope")[i]), Class: model.Class(b.u8(end + "_class")[i]), AS: b.u32(end + "_as")[i]}
}

func (b *block) setFacts(end string, i int, f model.Facts) {
	b.u32(end + "_range")[i], b.u32(end + "_site")[i], b.u32(end + "_as")[i] = f.Range, f.Site, f.AS
	b.u8(end + "_scope")[i], b.u8(end + "_class")[i] = uint8(f.Scope), uint8(f.Class)
}

// roles gives the marks again. A role of one router changes what the other routers of its site count (the peer router rule), so all
// records of those sites are held against the roles of now. Without an interface it is every router.
func (w *work) roles(interfaces []int64) error {
	named, router, site := map[int64]bool{}, map[uint32]bool{}, map[uint32]bool{} // an import names thousands
	for _, id := range interfaces {
		named[id] = true
	}
	for _, x := range w.settings.Interfaces {
		if named[int64(x.ID)] {
			router[x.Router] = true
		}
	}
	for _, x := range w.settings.Routers {
		if router[x.ID] {
			site[x.Site] = true
		}
	}
	if len(site) > 0 {
		var list []uint32
		for _, x := range w.settings.Routers {
			if site[x.Site] {
				list = append(list, x.ID)
			}
		}
		w.where = "router IN (" + listed(list) + ")"
	} else if slices.ContainsFunc(interfaces, func(id int64) bool { return id != 0 }) {
		return apitypes.NotFound("interface")
	}
	rules, table := counting.New(w.settings), ranges.TableOf(w.settings)
	w.sums, w.coverage = true, true
	w.change = func(b *block) (n int) {
		for i := range b.rows {
			r := b.record(i)
			src := table.Find(r.Src)
			if b.arrives(i, &r, rules, &src) {
				n++
			}
		}
		return n
	}
	return nil
}

// behind adds what sites behind a firewall sent, and those that were behind one when their records came. The marks of such a packet hang
// together: a router in the DMZ and the one at the firewall both report it. With the marks of one of them by the settings of now, and those of
// the other by older ones, it would count twice or not at all.
func (w *work) behind(ctx context.Context) error {
	if !w.coverage {
		return nil
	}
	sites, err := numbersOf(ctx, w.flows, fmt.Sprintf("SELECT DISTINCT src_site AS n FROM flow WHERE time >= %d AND time < %d AND in_role = %d AND mark = %d AND src_site >= %d",
		w.from.Unix(), w.to.Unix(), model.RoleFirewall, model.Counted, model.FirstNumber))
	if err != nil {
		return err
	}
	for _, x := range w.settings.Sites {
		if x.Behind != 0 {
			sites = append(sites, x.ID)
		}
	}
	if len(sites) > 0 {
		w.where += " OR src_site IN (" + listed(sites) + ")"
	}
	return nil
}

// ends adds the routers with a record whose mark goes by another way of measuring than that of now (D-66). A router can make two records of a
// packet, of its arrival and as it leaves, and the settings say which one counts. With one of them by the settings of now and the other by older
// ones, the packet would count twice or not at all: they need not have the same addresses, because the router can translate in between. The peer
// router rule ties the routers of a site together, so all of them come along, as after a new role.
func (w *work) ends(ctx context.Context) error {
	if !w.coverage {
		return nil
	}
	ports, site := "(0, 0)", map[uint32]uint32{} // no record comes from router 0: an empty list is no SQL
	for i := range w.settings.Interfaces {
		if x := &w.settings.Interfaces[i]; x.Leaving() {
			for _, p := range x.Indexes {
				ports += fmt.Sprintf(", (%d, %d)", x.Router, p.Index)
			}
		}
	}
	for _, x := range w.settings.Routers {
		site[x.ID] = x.Site
	}
	stale, err := numbersOf(ctx, w.flows, fmt.Sprintf("SELECT DISTINCT router AS n FROM flow WHERE time >= %d AND time < %d AND ((leaving = 1) != (mark = %d)) != ((router, in_if) IN (%s)) AND NOT (leaving = 1 AND dst_scope = %d) AND NOT %s",
		w.from.Unix(), w.to.Unix(), model.Extra, ports, model.ScopeNone, model.ImpossibleSQL), append([]ch.Setting{ch.SettingInt("max_query_size", 64<<20), ch.SettingInt("max_ast_elements", 1<<20)}, quiet...)...)
	if err != nil || len(stale) == 0 {
		return err
	}
	sites := map[uint32]bool{}
	for _, id := range stale {
		sites[site[id]] = true
	}
	for _, x := range w.settings.Routers {
		if sites[x.Site] {
			stale = append(stale, x.ID)
		}
	}
	w.where += " OR router IN (" + listed(stale) + ")"
	return nil
}

func listed(ids []uint32) string {
	list := make([]string, len(ids))
	for i, id := range ids {
		list[i] = strconv.FormatUint(uint64(id), 10)
	}
	return strings.Join(list, ", ")
}

// arrives gives a record the role, the mark and the class that it would get on its arrival by the settings of now. src is what they say of its
// source. It says whether one of them differs.
func (b *block) arrives(i int, r *model.Record, rules *counting.Rules, src *ranges.End) bool {
	was, role, mark := b.facts("src", i), &b.u8("in_role")[i], &b.u8("mark")[i]
	in, now := rules.Input(r)
	f := was
	if !src.ClassGiven {
		f.Class = classBehind(in, f.Class, src.Class, f.Scope)
	}
	counts := rules.Mark(r, in, now, f)
	differs := f != was || uint8(now) != *role || uint8(counts) != *mark
	b.setFacts("src", i, f)
	*role, *mark = uint8(now), uint8(counts)
	return differs
}

// classBehind gives the class of an address that no source gave one: that of the interface that it arrived on, such as a partner's, else
// the usual one of its scope. own is that of its range. Watched and threat stay.
func classBehind(in *model.Interface, class, own model.Class, scope model.Scope) model.Class {
	const usual = model.ClassInternal | model.ClassInternet | model.ClassExtranet
	switch {
	case in != nil && in.Class != 0:
		return class&^usual | in.Class
	case class&model.ClassExtranet == 0 || own&model.ClassExtranet != 0:
		return class // it has no default of an interface to take back
	case scope.Outside():
		return class&^usual | model.ClassInternet
	}
	return class&^usual | model.ClassInternal
}

// table finds the facts of an address by the settings of now, with the AS data.
func (w *work) table() (*ranges.Table, error) {
	var as *ranges.AS
	if w.settings.ASFile != "" {
		var err error
		if as, err = ranges.ReadAS(w.settings.ASFile); err != nil {
			return nil, err
		}
	}
	return ranges.NewTable(w.settings, as)
}

// oneRange gives the facts of now to every address of a range that is newer than some flows. A new scope or site can change what a firewall
// interface counts, so the mark follows, by the roles of now.
func (r *Rebuilder) oneRange(w *work, number uint32) error {
	i := slices.IndexFunc(w.settings.Ranges, func(x model.Range) bool { return x.Number == number })
	if i < 0 || w.settings.Ranges[i].Ended != nil {
		return apitypes.NotFound("range")
	}
	one := w.settings.Ranges[i : i+1]
	return r.restate(w, one, "", func(a netip.Addr, _ *ranges.End) bool { return one[0].Prefix.Contains(a) })
}

// oneSite does the same for all ranges of a site. It can also lie behind the firewall of another site now, or of none (D-64), so all that it
// sent gets its mark again, whatever range it had.
func (r *Rebuilder) oneSite(w *work, id uint32) error {
	if !slices.ContainsFunc(w.settings.Sites, func(x model.Site) bool { return x.ID == id }) {
		return apitypes.NotFound("site")
	}
	mine := slices.DeleteFunc(slices.Clone(w.settings.Ranges), func(x model.Range) bool { return x.Site != id || x.Ended != nil })
	return r.restate(w, mine, fmt.Sprintf("src_site = %d", id), func(_ netip.Addr, now *ranges.End) bool { return now.Site == id })
}

// mostRanges is how many ranges a statement names. With more, every record of the time is looked at.
const mostRanges = 500

// restate gives the facts of now to the addresses in some ranges for which belongs says so, and the mark that follows to each record that
// has one, or for which also holds.
func (r *Rebuilder) restate(w *work, list []model.Range, also string, belongs func(netip.Addr, *ranges.End) bool) error {
	table, err := w.table()
	if err != nil {
		return err
	}
	wide := func(a netip.Addr) string { return "toIPv6('" + netip.AddrFrom16(a.As16()).String() + "')" } // as the table has IPv4
	var where []string
	if also != "" {
		where = append(where, also)
	}
	for _, x := range list {
		inside := "BETWEEN " + wide(x.Prefix.Addr()) + " AND " + wide(ranges.Last(x.Prefix))
		where = append(where, "src_addr "+inside, "dst_addr "+inside)
	}
	if len(list) <= mostRanges {
		w.where = strings.Join(where, " OR ")
	}
	w.sums, w.coverage = true, true
	w.change = restating(table, counting.New(w.settings), belongs)
	w.known = func(ctx context.Context, from time.Time) error {
		for _, x := range list {
			if w.to.Before(x.Since) {
				continue // flows between the end of the period and the first ones with the number still have the old one
			}
			if err := r.o.Store.NoteRebuilt(ctx, x.Number, from.Add(2*hour-time.Second).Truncate(hour)); err != nil { // a flow from before can last into the first hour
				return err
			}
		}
		return nil
	}
	return nil
}

func restating(table *ranges.Table, rules *counting.Rules, belongs func(netip.Addr, *ranges.End) bool) func(*block) int {
	return func(b *block) (n int) {
		roles, marks := b.u8("in_role"), b.u8("mark")
		for i := range b.rows {
			r, src, dst := b.record(i), b.facts("src", i), b.facts("dst", i)
			role, mark, from := roles[i], marks[i], table.Find(r.Src)
			for _, x := range []struct {
				end string
				a   netip.Addr
				was model.Facts
			}{{"src", r.Src, src}, {"dst", r.Dst, dst}} {
				now := table.Find(x.a)
				if !belongs(x.a, &now) {
					continue
				}
				if now.AS == 0 && now.Scope.Outside() {
					now.AS = x.was.AS // the router said it
				}
				b.setFacts(x.end, i, now.Facts)
			}
			b.arrives(i, &r, rules, &from)
			if b.facts("src", i) != src || b.facts("dst", i) != dst || roles[i] != role || marks[i] != mark {
				n++
			}
		}
		return n
	}
}

// ends gives both ends as they were on arrival, with the label and the list of now: those are not stored.
func (b *block) ends(i int, r *model.Record, table *ranges.Table) (src, dst ranges.End) {
	src, dst = table.Find(r.Src), table.Find(r.Dst)
	src.Facts, dst.Facts = b.facts("src", i), b.facts("dst", i)
	return src, dst
}

func (w *work) categories() error {
	rules, err := category.New(w.settings)
	if err != nil {
		return err
	}
	table := ranges.TableOf(w.settings)
	w.sums = true
	w.change = func(b *block) (n int) {
		ids, numbers := b.u16("category"), b.u32("rule")
		for i := range b.rows {
			r := b.record(i)
			src, dst := b.ends(i, &r, table)
			id, rule := rules.Category(&r, &src, &dst)
			if id != ids[i] || rule != numbers[i] {
				ids[i], numbers[i] = id, rule
				n++
			}
		}
		return n
	}
	return nil
}

type test func(b *block, i int, r *model.Record, src, dst *ranges.End) bool

// tagger puts one tag on the records that match, and takes it from the others. The tags of a record stay sorted.
func (w *work) tagger(id uint32, match test) func(*block) int {
	table := ranges.TableOf(w.settings)
	return func(b *block) (n int) {
		old := b.tags()
		tags := make([][]uint32, b.rows)
		for i := range b.rows {
			r := b.record(i)
			src, dst := b.ends(i, &r, table)
			tags[i] = old.Row(i)
			at, has := slices.BinarySearch(tags[i], id)
			if want := match(b, i, &r, &src, &dst); want == has {
				continue
			} else if want {
				tags[i] = slices.Insert(slices.Clone(tags[i]), at, id)
			} else {
				tags[i] = slices.Delete(slices.Clone(tags[i]), at, at+1)
			}
			n++
		}
		if n > 0 {
			old.Reset()
			old.AppendArr(tags)
		}
		return n
	}
}

// matching reads the search of tag-add. Each part of it must hold, at either end. A part that needs to know which end is the near one is
// refused: a stored record has none.
func (r *Rebuilder) matching(ctx context.Context, w *work, in settings.RoleRebuild) error {
	if !slices.ContainsFunc(w.settings.Tags, func(t model.Tag) bool { return int64(t.ID) == in.Id && !t.Deleted }) {
		return apitypes.NotFound("tag")
	}
	if strings.TrimSpace(in.Match) == "" {
		return errInput("Nothing says which flows get the tag.", `Give a search such as "site:S01 port:445".`)
	}
	p, err := r.o.Search.Parse(ctx, audit.System.Viewer, in.Match)
	if err != nil {
		return err
	}
	if len(p.Mistakes) > 0 {
		return errInput("The search has a mistake: "+p.Mistakes[0].Message, "Correct it, and try again.")
	}
	var all []test
	for _, t := range p.Terms {
		one, err := w.term(t)
		if err != nil {
			return err
		}
		if t.Op == apitypes.TermOpNot {
			all = append(all, func(b *block, i int, r *model.Record, src, dst *ranges.End) bool { return !one(b, i, r, src, dst) })
		} else {
			all = append(all, one)
		}
	}
	add := w.tagger(uint32(in.Id), func(b *block, i int, r *model.Record, src, dst *ranges.End) bool {
		if tags := b.tags().Row(i); slices.Contains(tags, uint32(in.Id)) {
			return true // it only adds
		}
		for _, t := range all {
			if !t(b, i, r, src, dst) {
				return false
			}
		}
		return true
	})
	w.change = add
	return nil
}
