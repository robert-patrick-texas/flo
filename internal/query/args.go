package query

import (
	"fmt"
	"net/netip"
	"strconv"
	"strings"

	"github.com/ClickHouse/ch-go/proto"
)

// args collects the parameters of one SQL query. Each method gives what to write in the SQL, such as {p3:UInt32}. The same
// value gets the same parameter.
type args struct {
	list []proto.Parameter
	seen map[string]string
}

// add takes a value in the text form of ClickHouse, as in a TSV file.
func (a *args) add(kind, value string) string {
	key := kind + " " + value
	if p, ok := a.seen[key]; ok {
		return p
	}
	name := "p" + strconv.Itoa(len(a.list))
	a.list = append(a.list, proto.Parameter{Key: name, Value: quote(value)})
	p := "{" + name + ":" + kind + "}"
	if a.seen == nil {
		a.seen = map[string]string{}
	}
	a.seen[key] = p
	return p
}

func (a *args) text(s string) string { return a.add("String", tsv(s)) }
func (a *args) number(n int64) string {
	return a.add("Int64", strconv.FormatInt(n, 10))
}
func (a *args) float(f float64) string {
	return a.add("Float64", strconv.FormatFloat(f, 'g', -1, 64))
}

// seconds is a moment for a column of the type DateTime.
func (a *args) seconds(s int64) string { return "toDateTime(" + a.number(max(s, 0)) + ")" }

func (a *args) ids(list []uint32) string {
	b := make([]byte, 0, 2+8*len(list))
	b = append(b, '[')
	for i, n := range list {
		if i > 0 {
			b = append(b, ',')
		}
		b = strconv.AppendUint(b, uint64(n), 10)
	}
	return a.add("Array(UInt32)", string(append(b, ']')))
}

func (a *args) keys(list []uint64) string {
	b := []byte{'['}
	for i, n := range list {
		if i > 0 {
			b = append(b, ',')
		}
		b = strconv.AppendUint(b, n, 10)
	}
	return a.add("Array(UInt64)", string(append(b, ']')))
}

// array takes values that are ready as literals: numbers, or text that literal made.
func (a *args) array(kind string, values []string) string {
	return a.add("Array("+kind+")", "["+strings.Join(values, ",")+"]")
}

func (a *args) address(ip netip.Addr) string {
	return a.add("IPv6", mapped(ip))
}

func (a *args) addresses(list []netip.Addr) string {
	out := make([]string, len(list))
	for i, ip := range list {
		out[i] = quote(mapped(ip))
	}
	return a.array("IPv6", out)
}

// mapped writes an address as the table holds it: IPv4 as ::ffff:a.b.c.d.
func mapped(ip netip.Addr) string { return netip.AddrFrom16(ip.As16()).String() }

// tsv escapes text as ClickHouse reads a value, and quote makes a literal of it.
func tsv(s string) string {
	return strings.NewReplacer(`\`, `\\`, "\t", `\t`, "\n", `\n`, "\r", `\r`, "\x00", `\0`).Replace(s)
}

func quote(s string) string {
	return "'" + strings.NewReplacer(`\`, `\\`, `'`, `\'`, "\t", `\t`, "\n", `\n`).Replace(s) + "'"
}

func in(column, list string) string { return column + " IN " + list }

func and(parts ...string) string { return join(" AND ", parts) }
func or(parts ...string) string  { return join(" OR ", parts) }

// join leaves out empty parts. No part at all gives "".
func join(word string, parts []string) string {
	var out []string
	for _, p := range parts {
		if p != "" {
			out = append(out, p)
		}
	}
	switch len(out) {
	case 0:
		return ""
	case 1:
		return out[0]
	}
	return "(" + strings.Join(out, word) + ")"
}

func not(s string) string { return fmt.Sprintf("NOT (%s)", s) }
