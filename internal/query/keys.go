package query

import "github.com/robert-patrick-texas/flo/internal/model"

// key gives a column of group_by and its type.
func (b *builder) key(c column) (sql, kind string) {
	if c.field == "conversation" {
		// Where both ends could be near, the two directions of one conversation still share a row.
		return "if(c_tie, if(src_addr <= dst_addr, (src_addr, dst_addr), (dst_addr, src_addr)), if(c_o, (src_addr, dst_addr), (dst_addr, src_addr)))", "Tuple(IPv6, IPv6)"
	}
	if _, f, _ := model.FindField(c.field); !f.Ends {
		switch c.field {
		case "tag":
			return "arrayJoin(if(empty(tags), [toUInt32(0)], tags))", "UInt32"
		case "router_app":
			return "CAST(router_app, 'String')", "String"
		}
		return "toUInt32(" + b.fact(c.field) + ")", "UInt32"
	}
	kind = "UInt32"
	if c.field == "host" {
		kind = "IPv6"
	}
	near, far := "src", "dst"
	switch c.end {
	case "src", "dst":
		return b.endKey(c.field, c.end), kind
	case "far":
		near, far = far, near
	}
	if c.field == "host" && b.t != flow {
		return "host", kind
	}
	return "if(c_o, " + b.endKey(c.field, near) + ", " + b.endKey(c.field, far) + ")", kind
}

func (b *builder) endKey(field, side string) string {
	ix := b.q.ix
	switch field {
	case "region", "site_kind":
		return b.lead(b.col("site", side), ix.siteOf(field))
	case "label", "organization", "provider":
		return b.lead(b.col("range", side), ix.rangeOf(field))
	case "range":
		if hidden := ix.visible(); b.q.reader && len(hidden.from) > 0 {
			n := b.col("range", side)
			return "transform(" + n + ", " + b.a.ids(hidden.from) + ", " + b.a.ids(hidden.to) + ", " + n + ")"
		}
	case "class":
		return b.class(side)
	case "group":
		out := "multiIf("
		for _, g := range ix.ordered(b.q.reader) {
			out += b.member(g.ID, side, 0) + ", toUInt32(" + b.a.number(int64(g.ID)) + "), "
		}
		return out + "0, toUInt32(0), toUInt32(0))"
	case "host":
		return b.col("host", side)
	}
	return "toUInt32(" + b.col(field, side) + ")"
}

// class gives the first class that an address has. A reader never sees the restricted ones.
func (b *builder) class(side string) string {
	column := b.col("class", side)
	out := "multiIf("
	for _, c := range []model.Class{model.ClassThreat, model.ClassWatched, model.ClassExtranet, model.ClassInternal, model.ClassInternet} {
		if b.q.reader && c.Restricted() {
			continue
		}
		out += "bitAnd(" + column + ", " + itoa(c) + ") != 0, toUInt32(" + itoa(c) + "), "
	}
	return out + "toUInt32(0))"
}
