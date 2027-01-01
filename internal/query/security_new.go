package query

import (
	"context"
	"errors"
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/ClickHouse/ch-go"
	"github.com/ClickHouse/ch-go/proto"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/format"
	"github.com/robert-patrick-texas/flo/internal/model"
)

const (
	mostNew   = 500
	farthback = 30 * 24 * time.Hour // how far a comparison goes back at most
)

// The kinds of network that a new destination can be, as the SQL numbers them.
const (
	netProvider = 1
	netRange    = 2
	netAS       = 3
	netPrefix   = 4
)

// arrival is an enterprise host and a network that it had nothing to do with before.
type arrival struct {
	X, Y  netip.Addr // the host, and the address with the most bytes
	Kind  uint8
	Net   uint32
	Base  netip.Addr // of a prefix
	V     uint8      // the IP version
	S     int64      // ms
	Fresh bool       // the host itself is new
	Bytes float64
	Cat   uint32
	one
	two
}

// NewDestinations finds the networks that a host began a conversation with for the first time. Those outside the enterprise come first:
// a backup to another data center is larger than what a person looks for here. What it only answered is no contact of its
// own. Where nobody knows who began, an older record still says that the network is not new.
func (q *Querier) NewDestinations(ctx context.Context, v model.Viewer, in apitypes.Focus) (*apitypes.NewContacts, error) {
	out := &apitypes.NewContacts{Items: []apitypes.NewContact{}}
	var err error
	out.Info, err = q.look(ctx, v, in, sighting{by: []string{"far.range"}, met: true, dir: directionOf(string(in.Direction))}, func(ctx context.Context, s *sight) error {
		out.Items = []apitypes.NewContact{} // it can be a second try
		start := max(s.since, s.p.from-farthback.Milliseconds())
		if s.qu.ofPairs() {
			start = max(s.since, min(start, s.kept.since[hostPairs[0].name])) // all days that Host pairs have, and no older ones of the records alone
		}
		out.ComparedFrom = time.UnixMilli(s.p.from).UTC()
		if start >= s.p.from {
			s.note("flo has no older records to compare with. Choose a period that begins later.")
			return nil
		}
		rows, start, err := s.arrivals(ctx, start)
		if err != nil {
			return err
		}
		out.ComparedFrom = time.UnixMilli(start).UTC()
		known, err := s.knownBefore(ctx, start, len(rows) > 0)
		if err != nil {
			return err
		}
		if !known {
			out.ComparedFrom = time.UnixMilli(s.p.from).UTC()
			return nil
		}
		if len(rows) > mostNew {
			rows = rows[:mostNew]
			s.note("There are more than " + itoa(mostNew) + " new contacts, and those of new hosts go last. Choose a shorter period, or select less.")
		}
		out.Items = s.newContacts(ctx, rows)
		return nil
	})
	if err != nil {
		return nil, err
	}
	if out.ComparedFrom.IsZero() {
		out.ComparedFrom = out.Info.From
	}
	return out, nil
}

// arrivals reads as far back as one question may. The database refuses a question that is too large before it starts, so a try
// costs little.
func (s *sight) arrivals(ctx context.Context, start int64) ([]arrival, int64, error) {
	for {
		a := &args{}
		rows, err := rowsBy[arrival](ctx, s.q, s.newSQL(a, start), a)
		back := s.p.from - start
		if e, ok := errors.AsType[*ch.Exception](err); ok && e.IsCode(proto.ErrTooManyRows) && back > 2*day {
			start = s.p.from - back/2
			continue
		}
		return rows, start, err
	}
}

func (s *sight) newSQL(a *args, start int64) string {
	before := s.qu.fit(s.kept, period{from: start, to: s.p.from})
	b := s.builder(a, s.qu, s.p.from, s.p.to)
	known := b.col("range", "dst")
	if p := s.qu.ix.visible(); len(p.from) > 0 { // for everybody: else the answer would tell a reader which range is watched
		known = "transform(" + known + ", " + a.ids(p.from) + ", " + a.ids(p.to) + ")"
	}
	kind := []string{known + " AS c_known", b.lead("c_known", s.qu.ix.rangeOf("provider")) + " AS c_list",
		"multiIf(c_list != 0, " + itoa(netProvider) + ", c_known >= " + itoa(model.FirstNumber) + ", " + itoa(netRange) + ", dst_as != 0, " + itoa(netAS) + ", " + itoa(netPrefix) + ") AS c_kind"}
	with := append(b.span(), kind...)
	columns := append([]string{"src_addr AS x", "dst_addr AS y", "c_kind AS k", "multiIf(k = " + itoa(netProvider) + ", c_list, k = " + itoa(netRange) + ", c_known, k = " + itoa(netAS) + ", dst_as, 0) AS n",
		"if(k = " + itoa(netPrefix) + ", tupleElement(IPv6CIDRToRange(dst_addr, toUInt8(if(ip_version = 4, 120, 48))), 1), toIPv6('::')) AS base", "ip_version AS ver", "from_ms AS s", "if(" + began + ", " + part("bytes") + ", 0) AS b", began + " AS own", "category AS c"},
		slices.Concat(b.facts("1", source), b.facts("2", destination))...)
	rest := and("initiator != 2", "src_scope BETWEEN 1 AND 3", "dst_scope != "+itoa(uint8(model.ScopeNone)), b.mine())
	// Of the time before the period, flo needs only which networks there were: they began at 0. So it reads a few columns of it.
	gone := []string{"src_addr AS x", "toIPv6('::') AS y"}
	for _, c := range columns[2:] {
		expression, name, _ := strings.Cut(c, " AS ")
		if !slices.Contains([]string{"k", "n", "base"}, name) {
			expression = "0"
		}
		gone = append(gone, expression+" AS "+name)
	}
	all, begun, inner := span{start, s.p.to}, s.p.from/1000, (start+999)/1000
	parts := []string{b.frame(with, strings.Join(columns, ", "), and(b.beginning(seconds{from: begun, to: secondsOf(all).to}), b.lasting(all), b.marks(), rest))}
	once := func(where ...string) {
		parts = append(parts, "SELECT DISTINCT * FROM ("+b.frame(with, strings.Join(gone, ", "), and(append(where, b.marks(), rest)...))+")")
	}
	switch {
	case s.qu.ofPairs():
		rows := s.qu.selects(a, before, shape{more: slices.Concat(kind, columns[:1], columns[2:5], []string{"(" + rest + ") AS mine"})})
		for i, c := range gone {
			if _, name, _ := strings.Cut(c, " AS "); i == 0 || i > 1 && i < 5 {
				gone[i] = name
			}
		}
		parts = append(parts, "SELECT DISTINCT "+strings.Join(gone, ", ")+" FROM ("+strings.Join(rows, " UNION ALL ")+") WHERE mine")
	case b.long():
		parts = []string{b.frame(with, strings.Join(columns, ", "), and(b.during(all), b.marks(), rest))}
	default:
		once(b.beginning(seconds{from: secondsOf(all).from, to: min(inner, begun)}), b.lasting(all))
		if inner < begun {
			once(b.beginning(seconds{from: inner, to: begun}))
		}
	}
	groups := slices.Concat([]string{"x", "k", "n", "base", "argMax(y, b) AS far", "any(ver) AS v", "min(s) AS first", "max(own) AS asks", "sum(b) AS total", "argMax(c, b) AS cat"}, choose("1", "b"), choose("2", "b"))
	facts := "range1, site1, scope1, class1, as1, range2, site2, scope2, class2, as2"
	from := a.number(s.p.from)
	return "SELECT x, far AS y, toUInt8(k) AS kind, toUInt32(n) AS net, base, toUInt8(v) AS v, toInt64(first) AS s, toBool(begun >= " + from + ") AS fresh, toFloat64(total) AS bytes, toUInt32(cat) AS cat, " + facts +
		" FROM (SELECT *, min(first) OVER (PARTITION BY x) AS begun FROM (SELECT " + strings.Join(groups, ", ") + " FROM (" + strings.Join(parts, " UNION ALL ") + ") GROUP BY x, k, n, base)) WHERE asks AND first >= " + from +
		" ORDER BY fresh, scope2 BETWEEN 1 AND 3, total DESC, first, x, k, n, base LIMIT " + itoa(mostNew+1)
}

// knownBefore says whether flo saw the time before. Where it missed a part, what looks new can be old.
func (s *sight) knownBefore(ctx context.Context, start int64, found bool) (bool, error) {
	before := &period{from: start, to: s.p.from}
	cov, err := s.q.coverage(ctx, s.qu, before, cells{}, model.Settled(s.q.o.Clock.Now()).UnixMilli())
	switch {
	case err != nil:
		return false, err
	case cov.out.Status == apitypes.CoverageStatusNone:
		s.note("No router that sees this traffic reported before this period, so nobody knows what is new.")
		return false, nil
	case found && cov.out.Share != nil && *cov.out.Share < 1:
		s.note("flo saw " + format.Partly(*cov.out.Share) + " of the traffic before this period, so a network in this list need not be new.")
	}
	return true, nil
}

func (s *sight) newContacts(ctx context.Context, rows []arrival) []apitypes.NewContact {
	var ends []place
	var as []uint32
	for _, r := range rows {
		ends = append(ends, r.one.at(r.X, 0), r.two.at(r.Y, 0))
		if r.Kind == netAS {
			as = append(as, r.Net)
		}
	}
	named := s.named(ctx, ends)
	_, names := s.q.lookup(ctx, nil, as)
	out := make([]apitypes.NewContact, len(rows))
	for i, r := range rows {
		out[i] = apitypes.NewContact{Host: named[2*i], Far: named[2*i+1], Network: s.network(&r, names), NewHost: r.Fresh, First: time.UnixMilli(r.S).UTC(), Bytes: r.Bytes, Category: s.qu.ix.ref("category", r.Cat)}
	}
	return out
}

func (s *sight) network(r *arrival, names map[uint32]string) apitypes.Ref {
	switch r.Kind {
	case netProvider:
		return s.qu.ix.ref("provider", r.Net)
	case netRange:
		return s.qu.ix.ref("range", r.Net)
	case netAS:
		k := asKey(r.Net, names)
		return apitypes.Ref{Kind: "as", Id: k.Id, Name: k.Name, Detail: k.Detail}
	}
	bits := 48
	if r.V == 4 {
		bits = 24
	}
	p := netip.PrefixFrom(r.Base.Unmap(), bits).String()
	return apitypes.Ref{Kind: "prefix", Id: p, Name: p}
}
