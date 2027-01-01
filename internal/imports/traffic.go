package imports

import (
	"context"
	"fmt"
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/ClickHouse/ch-go"
	"github.com/ClickHouse/ch-go/proto"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/counting"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/ranges"
	"github.com/robert-patrick-texas/flo/internal/settings"
)

const (
	mostNew    = 300              // new ranges and interfaces with another role, each: they are looked up one by one
	measureFor = 30 * time.Second // of one question
)

// measure says in a plan how much traffic of the past day it touches, and how many stored records its roles would count in another
// way. Without an answer the plan stands all the same, and says so.
func (i *Imports) measure(ctx context.Context, p *settings.Preview, e *apitypes.Effect) {
	if i.o.Flows == nil {
		return
	}
	ports := newRoles(p)
	if len(p.Own)+len(p.Fresh)+len(ports) == 0 {
		return
	}
	if len(p.Fresh) > mostNew || len(ports) > mostNew {
		e.Warnings = fewer(append(e.Warnings, "flo cannot say how much traffic it touches: the import has too many new ranges or roles."))
		return
	}
	roles := ""
	if len(ports) > 0 {
		roles = counting.New(p.After).Otherwise(ports...)
	}
	touched, counted, err := i.sums(ctx, touching(p, roles), "["+strings.Trim(strings.ReplaceAll(fmt.Sprint(p.Own), " ", ","), "[]")+"]")
	if err == nil && counted > 0 {
		if e.BytesDay = new(float64(touched)); roles == "" { // a role also decides about traffic that is not counted now
			e.ShareDay = new(float64(touched) / float64(counted))
		}
	} else {
		e.Warnings = fewer(append(e.Warnings, "How much traffic it touches is not known now."))
	}
	if roles == "" {
		return
	}
	n, _, err := i.sums(ctx, "SELECT count() AS a, toUInt64(0) AS b FROM flow WHERE "+roles, "[]")
	if err != nil {
		e.Warnings = fewer(append(e.Warnings, "How many stored records change is not known now."))
		return
	}
	e.RecordsChanged = new(int64(n))
}

// touching makes the question for the traffic of the past day, and for all that is counted. Only the records have addresses and
// interfaces: without a need for them the summary answers.
func touching(p *settings.Preview, roles string) string {
	side := func(end string) string {
		any := []string{end + "_range IN {own:Array(UInt32)}"}
		for _, f := range p.Fresh {
			any = append(any, fmt.Sprintf("(%s_range = %d AND %s_addr BETWEEN toIPv6('%s') AND toIPv6('%s'))", end, f.Around, end, wide(f.Prefix.Addr()), wide(ranges.Last(f.Prefix))))
		}
		return strings.Join(any, " OR ")
	}
	from := model.Settled(time.Now()).Add(-24 * time.Hour).Truncate(5 * time.Minute).Unix()
	// Nothing when a part of that time went early: then the traffic is not known. A part that is still to come went while the clock was ahead.
	since := func(table string) string {
		return fmt.Sprintf("%s WHERE time >= %d AND (SELECT max(until) FROM removed_part WHERE table = '%[1]s' AND until <= %[3]d) <= %[2]d", table, from, time.Now().Add(24*time.Hour).Unix())
	}
	moved := "(" + side("src") + " OR " + side("dst") + ")"
	if roles == "" && len(p.Fresh) == 0 {
		return fmt.Sprintf("SELECT sumIf(bytes, %s) AS a, sum(bytes) AS b FROM %s", moved, since("range_pair_5m"))
	}
	if moved = "mark = 1 AND " + moved; roles != "" {
		moved += " OR " + roles
	}
	return fmt.Sprintf("SELECT sumIf(bytes, %s) AS a, sumIf(bytes, mark = 1) AS b FROM %s", moved, since("flow"))
}

// wide writes an address as the flow database holds it: IPv4 as ::ffff:a.b.c.d.
func wide(a netip.Addr) string { return netip.AddrFrom16(a.As16()).String() }

// newRoles gives the interfaces that get another role or other sites that enter, or that are measured in another way: their records can count otherwise
// then.
func newRoles(p *settings.Preview) (list []*model.Interface) {
	was := map[uint32]model.Interface{}
	for _, x := range p.Before.Interfaces {
		was[x.ID] = x
	}
	for _, x := range p.After.Interfaces {
		old := was[x.ID]
		if sameRole := x.Role == old.Role || old.Role == 0 && x.Role == model.RoleNotSet; sameRole && x.Leaving() == old.Leaving() && slices.Equal(x.Only, old.Only) || len(x.Indexes) == 0 {
			continue
		}
		list = append(list, &x)
	}
	return list
}

// sums asks for two numbers, a and b. The collector goes first: the question has a limit, and gives way to everything else.
func (i *Imports) sums(ctx context.Context, sql, own string) (one, two uint64, err error) {
	db, err := i.o.Flows(ctx)
	if err != nil {
		return 0, 0, err
	}
	ctx, stop := context.WithTimeout(ctx, measureFor)
	defer stop()
	var a, b proto.ColUInt64
	err = db.Do(ctx, ch.Query{Body: sql, Parameters: ch.Parameters(map[string]any{"own": own}), Settings: []ch.Setting{ch.SettingInt("priority", 10), ch.SettingInt("max_threads", 4),
		ch.SettingInt("max_query_size", 1<<20), ch.SettingInt("max_ast_elements", 200_000)}, // a file can give hundreds of interfaces another role
		Result: proto.Results{{Name: "a", Data: &a}, {Name: "b", Data: &b}}, OnResult: func(context.Context, proto.Block) error {
			for j := range a {
				one, two = a[j], b[j]
			}
			return nil
		}})
	return one, two, err
}
