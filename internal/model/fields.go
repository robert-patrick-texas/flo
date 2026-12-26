package model

import "slices"

// Kinds of values that a field of a Term or of group_by takes.
type FieldKind string

const (
	FieldID     FieldKind = "id"     // the ID of a thing. In typed text: its code or slug
	FieldText   FieldKind = "text"   // a word or an address
	FieldNumber FieldKind = "number" // a number; over and under work
)

// Field is a fact about a flow that a query can select or group by. contract/query.md explains each one
// for people, and a test keeps the two lists equal.
type Field struct {
	Name    string
	Kind    FieldKind
	Ends    bool // it belongs to an end: near.site, far.site, src.site and dst.site. Without an end: either one
	Group   bool // it can stand in group_by
	Select  bool // it can stand in a Term
	Records bool // no summary has it: the query reads flow records, so it reaches back only as far as they do
	Partly  bool // only the summary of the view interface has it: the other views read flow records
}

// Fields has every field, in the order of contract/query.md.
var Fields = []Field{
	{Name: "site", Kind: FieldID, Ends: true, Group: true, Select: true},
	{Name: "region", Kind: FieldID, Ends: true, Group: true, Select: true},
	{Name: "site_kind", Kind: FieldText, Ends: true, Group: true, Select: true},
	{Name: "label", Kind: FieldID, Ends: true, Group: true, Select: true},
	{Name: "organization", Kind: FieldID, Ends: true, Group: true, Select: true},
	{Name: "range", Kind: FieldID, Ends: true, Group: true, Select: true},
	{Name: "scope", Kind: FieldText, Ends: true, Group: true, Select: true},
	{Name: "class", Kind: FieldText, Ends: true, Group: true, Select: true},
	{Name: "provider", Kind: FieldID, Ends: true, Group: true, Select: true},
	{Name: "group", Kind: FieldID, Ends: true, Group: true, Select: true}, // without an end: the far one
	{Name: "as", Kind: FieldNumber, Ends: true, Group: true, Select: true},
	{Name: "host", Kind: FieldText, Ends: true, Group: true, Select: true, Records: true},
	{Name: "address", Kind: FieldText, Ends: true, Select: true, Records: true},
	{Name: "port", Kind: FieldNumber, Ends: true, Group: true, Select: true, Records: true},
	{Name: "app", Kind: FieldID, Group: true, Select: true},
	{Name: "tag", Kind: FieldID, Group: true, Select: true, Records: true},
	{Name: "initiator", Kind: FieldText, Group: true, Select: true},
	{Name: "protocol", Kind: FieldNumber, Group: true, Select: true, Records: true},
	{Name: "service", Kind: FieldText, Group: true, Select: true, Records: true},
	{Name: "dscp", Kind: FieldNumber, Group: true, Select: true, Partly: true},
	{Name: "router_app", Kind: FieldText, Group: true, Select: true, Records: true},
	{Name: "vrf", Kind: FieldNumber, Group: true, Select: true, Records: true},
	{Name: "router", Kind: FieldID, Group: true, Select: true, Partly: true},
	{Name: "interface", Kind: FieldID, Group: true, Select: true, Partly: true},
	{Name: "role", Kind: FieldText, Group: true, Select: true, Partly: true},
	{Name: "circuit", Kind: FieldID, Group: true, Select: true, Partly: true},
	{Name: "carrier", Kind: FieldText, Group: true, Select: true, Partly: true},
	{Name: "data_center", Kind: FieldID, Group: true, Records: true}, // only beside near.site
	{Name: "conversation", Kind: FieldText, Group: true, Records: true},
	{Name: "hour", Kind: FieldNumber, Group: true, Select: true},
	{Name: "weekday", Kind: FieldNumber, Group: true, Select: true},
	{Name: "bytes", Kind: FieldNumber, Select: true, Records: true},
	{Name: "packets", Kind: FieldNumber, Select: true, Records: true},
	{Name: "seconds", Kind: FieldNumber, Select: true, Records: true},
}

// Ends are the words before a field with an end.
var Ends = []string{"near", "far", "src", "dst"}

// FindField reads "far.site" as the end "far" and the field "site". A field without an end gives "".
func FindField(name string) (end string, f Field, ok bool) {
	for _, e := range Ends {
		if rest, found := cutEnd(name, e); found {
			end, name = e, rest
			break
		}
	}
	i := slices.IndexFunc(Fields, func(f Field) bool { return f.Name == name })
	if i < 0 || (end != "" && !Fields[i].Ends) {
		return "", Field{}, false
	}
	return end, Fields[i], true
}

func cutEnd(name, end string) (string, bool) {
	if len(name) > len(end)+1 && name[:len(end)] == end && name[len(end)] == '.' {
		return name[len(end)+1:], true
	}
	return name, false
}
