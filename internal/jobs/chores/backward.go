package chores

import (
	"cmp"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"time"

	"github.com/ClickHouse/ch-go"
	"github.com/ClickHouse/ch-go/proto"
	"github.com/jackc/pgx/v5"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/format"
	"github.com/robert-patrick-texas/flo/internal/jobs"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/ranges"
)

const (
	mostContacts = 50      // hosts that a result names
	mostADay     = 100_000 // hosts of one day that are looked at by name. Beyond, only their number is known
	mostKept     = 500_000 // of all days
)

// Contact is a host that had to do with the range.
type Contact struct {
	Host    string    `json:"host"`
	Records uint64    `json:"records"`
	First   time.Time `json:"first"`
	Last    time.Time `json:"last"`
}

// Contacts is what a search backward found. Records are those of all routers: a flow that two of them saw is there twice, so there is no
// sum of bytes.
type Contacts struct {
	Summary string    `json:"summary"`
	Prefix  string    `json:"prefix"`
	Since   time.Time `json:"since,omitzero"` // the first day that still has its records
	Records uint64    `json:"records"`
	First   time.Time `json:"first,omitzero"`
	Last    time.Time `json:"last,omitzero"`
	Hosts   []Contact `json:"hosts"`
	More    int       `json:"more_hosts"` // beside those that are named
	AtLeast bool      `json:"at_least"`   // there are more hosts than flo counted
}

// backward looks for flows of the past with a range that is watched now, one day after the other, the newest first. Its result is for
// admins, as every job.
func (c *Chores) backward(ctx context.Context, input []byte, progress func(float64)) (any, error) {
	out, err := c.searchBack(ctx, input, progress)
	return out, jobs.IfAway(err)
}

func (c *Chores) searchBack(ctx context.Context, input []byte, progress func(float64)) (any, error) {
	var in struct {
		Range  int64  `json:"watch_range"`
		Prefix string `json:"prefix"`
	}
	if err := json.Unmarshal(input, &in); err != nil {
		return nil, err
	}
	still := func() (is bool, err error) {
		err = c.o.DB.QueryRow(ctx, "SELECT prefix = $2::cidr AND deleted_at IS NULL AND disabled_at IS NULL FROM watch_range WHERE id = $1", in.Range, in.Prefix).Scan(&is)
		if errors.Is(err, pgx.ErrNoRows) {
			return false, nil
		}
		return is, err
	}
	p, err := netip.ParsePrefix(in.Prefix)
	if err != nil {
		return nil, apitypes.NotPossible(in.Prefix+" is not a prefix.", "Save the watched range again.")
	}
	days, err := c.days(ctx)
	if err != nil {
		return nil, err
	}
	out := &Contacts{Prefix: in.Prefix, Hosts: []Contact{}}
	hosts := map[netip.Addr]*Contact{}
	for n, d := range days {
		if is, err := still(); err != nil {
			return nil, err
		} else if !is { // another job looks for the new prefix
			return jobs.Result{Summary: "The range has changed, or is not watched any more, so this search ended."}, nil
		}
		if err := c.contacts(ctx, p, d, out, hosts); err != nil {
			return nil, err
		}
		progress(float64(n+1) / float64(len(days)))
	}
	if len(days) > 0 {
		out.Since = time.Date(int(days[len(days)-1]/10_000), time.Month(days[len(days)-1]/100%100), int(days[len(days)-1]%100), 0, 0, 0, 0, time.UTC)
	}
	out.finish(hosts, c.o.Zone())
	return out, nil
}

func (o *Contacts) finish(hosts map[netip.Addr]*Contact, zone *time.Location) {
	for _, h := range hosts {
		o.Hosts = append(o.Hosts, *h)
	}
	slices.SortFunc(o.Hosts, func(a, b Contact) int { return cmp.Or(cmp.Compare(b.Records, a.Records), cmp.Compare(a.Host, b.Host)) })
	if o.More = max(0, len(o.Hosts)-mostContacts); o.More > 0 {
		o.Hosts = o.Hosts[:mostContacts]
	}
	const day, minute = "2006-01-02", "2006-01-02 15:04 MST"
	switch {
	case o.Since.IsZero():
		o.Summary = "There are no stored flows to search yet."
	case o.Records == 0:
		o.Summary = fmt.Sprintf("No stored flow has contact with %s. The records go back to %s.", o.Prefix, o.Since.Format(day))
	default:
		few := ""
		if o.AtLeast {
			few = "at least "
		}
		o.Summary = fmt.Sprintf("Records that show contact with %s: %s, of %s%s, from %s to %s. The records go back to %s.", o.Prefix, format.Count(float64(o.Records)), few, format.Plural(len(o.Hosts)+o.More, "host"), o.First.In(zone).Format(minute), o.Last.In(zone).Format(minute), o.Since.Format(day))
	}
}

// days gives the days that have flow records, the newest first.
func (c *Chores) days(ctx context.Context) (out []uint32, err error) {
	db, err := c.o.Flows(ctx)
	if err != nil {
		return nil, jobs.Away(err, time.Minute)
	}
	var n proto.ColUInt32
	err = db.Do(ctx, ch.Query{Body: "SELECT DISTINCT toUInt32OrZero(partition) AS n FROM system.parts WHERE database = currentDatabase() AND active AND table = 'flow' ORDER BY n DESC",
		Result: proto.Results{{Name: "n", Data: &n}}, OnResult: func(context.Context, proto.Block) error { out = append(out, n...); return nil }})
	return out, err
}

// contacts adds what one day has. The host is the other end of the flow. The numbers of the day are those of all hosts, also where the
// list of hosts ends before.
func (c *Chores) contacts(ctx context.Context, p netip.Prefix, day uint32, out *Contacts, hosts map[netip.Addr]*Contact) error {
	db, err := c.o.Flows(ctx)
	if err != nil {
		return jobs.Away(err, time.Minute)
	}
	address := func(key string, a netip.Addr) proto.Parameter {
		return proto.Parameter{Key: key, Value: "'" + netip.AddrFrom16(a.As16()).String() + "'"} // as the table has IPv4
	}
	const inside = "BETWEEN toIPv6({from:String}) AND toIPv6({to:String})"
	var host proto.ColIPv6
	var records, allRecords, allHosts proto.ColUInt64
	var first, last, begin, end proto.ColDateTime
	added := false
	return db.Do(ctx, ch.Query{Body: fmt.Sprintf(`SELECT *, sum(records) OVER () AS all_records, count() OVER () AS all_hosts, min(first) OVER () AS begin, max(last) OVER () AS end FROM
		(SELECT if(src_addr %[1]s, dst_addr, src_addr) AS host, count() AS records, min(time) AS first, max(time) AS last FROM flow
			WHERE toYYYYMMDD(time) = %[2]d AND (src_addr %[1]s OR dst_addr %[1]s) AND ip_version = %[3]d GROUP BY host) ORDER BY records DESC, host LIMIT %[4]d`, inside, day, version(p), mostADay),
		Parameters: []proto.Parameter{address("from", p.Addr()), address("to", ranges.Last(p))}, Settings: []ch.Setting{ch.SettingInt("priority", 10)},
		Result: proto.Results{{Name: "host", Data: &host}, {Name: "records", Data: &records}, {Name: "first", Data: &first}, {Name: "last", Data: &last},
			{Name: "all_records", Data: &allRecords}, {Name: "all_hosts", Data: &allHosts}, {Name: "begin", Data: &begin}, {Name: "end", Data: &end}},
		OnResult: func(context.Context, proto.Block) error {
			if !added && host.Rows() > 0 { // each row has them
				added = true
				out.Records += allRecords[0]
				out.First, out.Last = model.Earlier(out.First, begin.Row(0).UTC()), model.Later(out.Last, end.Row(0).UTC())
				out.AtLeast = out.AtLeast || allHosts[0] > mostADay
			}
			for i := range host.Rows() {
				a, since, until := host.Row(i).ToIP().Unmap(), first.Row(i).UTC(), last.Row(i).UTC()
				h := hosts[a]
				if h == nil {
					if len(hosts) >= mostKept {
						out.AtLeast = true
						continue
					}
					h = &Contact{Host: a.String()}
					hosts[a] = h
				}
				h.Records += records[i]
				h.First, h.Last = model.Earlier(h.First, since), model.Later(h.Last, until)
			}
			return nil
		}})
}

func version(p netip.Prefix) int {
	if p.Addr().Is4() {
		return 4
	}
	return 6
}
