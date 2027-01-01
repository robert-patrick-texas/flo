package api

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/chstore"
	"github.com/robert-patrick-texas/flo/internal/doctor"
	"github.com/robert-patrick-texas/flo/internal/format"
	"github.com/robert-patrick-texas/flo/internal/jobs/servercount"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/query"
	"github.com/robert-patrick-texas/flo/internal/tally"
)

// kindCount is how far flo-worker has counted one of its kinds.
type kindCount struct {
	what   tally.What
	until  map[int64]time.Time // by collector. One that is not there was never counted
	missed bool                // somebody would miss it: there is a server, or a tunnel, or Host pairs are on and a flow has come
}

// howFar gives all kinds, in the order in which a page names them.
func (s *Server) howFar(ctx context.Context) (out []kindCount, err error) {
	servers, _, err := s.Settings.Servers(ctx)
	if err != nil {
		return nil, err
	}
	tunnels := slices.ContainsFunc(s.Settings.Current().Connections, func(c model.Connection) bool { return len(c.Tunnels) > 0 })
	newest, err := s.Questions.Newest(ctx)
	if err != nil {
		return nil, err
	}
	out = []kindCount{{what: tally.Servers, missed: len(servers.Servers()) > 0}, {what: tally.Pairs, missed: s.Config().Int("retention.pair_days") > 0 && !newest.IsZero()}, {what: tally.Tunnels, missed: tunnels}}
	for i := range out {
		all, err := s.Questions.Counted(ctx, out[i].what)
		if err != nil {
			return nil, err
		}
		out[i].until = map[int64]time.Time{}
		if !out[i].missed {
			s.unmissed.Store(out[i].what, s.Now())
		}
		for n, x := range all {
			if x.Until > 0 && (out[i].missed || out[i].what == tally.Servers) {
				out[i].until[int64(n)] = unix(int64(x.Until))
			}
		}
	}
	return out, nil
}

// countWords names a kind at the begin of a sentence, and its job.
var countWords = map[tally.What][2]string{
	tally.Servers: {"The traffic of the enterprise servers is", servercount.Kind},
	tally.Pairs:   {"The list of Host pairs is", servercount.KindPairs},
	tally.Tunnels: {"The traffic of VPN and partners is", servercount.KindTunnels},
}

// tellCount puts the counts into the answer, and says when one is behind. One that never came to an end is behind when somebody misses it for as
// long, such as since the first tunnel or since Host pairs are on. After an update that is since flo-api runs: flo counts the stored days then.
func (s *Server) tellCount(c *apitypes.Collector, all []kindCount) {
	for _, n := range all {
		words := countWords[n.what]
		since := s.started
		if at, ok := s.unmissed.Load(n.what); ok {
			since = model.Later(since, at.(time.Time))
		}
		text := words[0] + " not counted yet. No flow is lost. The page Admin, Jobs shows how far the job " + words[1] + " is. Is there none? Then look on the server at journalctl -u flo-worker."
		if until, ok := n.until[c.Id]; ok {
			*map[tally.What]**time.Time{tally.Servers: &c.ServersCounted, tally.Pairs: &c.PairsCounted, tally.Tunnels: &c.TunnelsCounted}[n.what] = &until
			since = until
			text = fmt.Sprintf("%s counted only up to %s. No flow is lost. flo-worker counts it, and waits while the spool is more than a quarter full. Look at the spool first, and then on the server at journalctl -u flo-worker.",
				words[0], until.In(s.Config().Zone()).Format("2006-01-02 15:04"))
		}
		if n.missed && s.Now().Sub(since) > query.LateAfter {
			c.Warnings = append(c.Warnings, text)
		}
	}
}

// pairRoom is what Host pairs take on the disk, and how many whole days of them are there.
type pairRoom struct{ bytes, days int64 }

func (s *Server) pairRoom(ctx context.Context) (out pairRoom, err error) {
	size, err := query.Small[struct{ N int64 }](ctx, s.Questions, "SELECT toInt64(sum(total_bytes)) AS N FROM system.tables WHERE database = currentDatabase() AND name = '"+chstore.HostPairs+"'", &query.Args{})
	if err != nil || len(size) == 0 {
		return out, err
	}
	// The database knows these days from its parts, without reading a row.
	days, err := query.Small[struct{ Day, Rows int64 }](ctx, s.Questions, "SELECT toYYYYMMDD(time) AS Day, count() AS Rows FROM "+chstore.HostPairs+" GROUP BY Day", &query.Args{})
	today, _ := strconv.ParseInt(s.Now().UTC().Format("20060102"), 10, 64)
	out.bytes = size[0].N
	for _, d := range days {
		if d.Day < today {
			out.days++
		}
	}
	return out, err
}

const maxSize = string(apitypes.CollectorLimitByMaxSize)

// space is what a collector measured of the disk, in its last minute and before. Limit is empty while flod has not measured it.
type space struct {
	Limit                              string
	Allowed, Used, RecordSize, SumSize int64
	DiskAll                            int64   // the size of the disk
	RecordDaysNow                      int64   // whole days
	DiskUsed, Size                     float64 // Size is that of the flow data
	DiskFirst, SizeFirst               float64 // the same in the first minute that the growth counts from
	DiskSince, SizeSince               int64   // when that was. 0: there is none yet
	Measured, Over                     int64   // the minutes of the past hour, and those over the limit
}

// settles is how long the disk may take to get the space of what was removed: a query that still reads it holds the files.
const settles = 10 * time.Minute

// spaceColumns gives the columns of space. now and hour are moments, and hour is an hour ago. The growth counts from the last removal before its
// time on, because of a limit or because a person asked for it: over a removal it would be too small, or none. Host pairs that go because of their own
// share do not count: that can be a day of them each day, and then nobody would ever know the growth.
func spaceColumns(now, hour string) string {
	grows := fmt.Sprintf(" AND time > (SELECT max(removed) FROM removed_part WHERE removed <= %s AND why IN ('limit', 'person')) + %d", now, int(settles.Seconds()))
	// first gives a figure in the first minute that has it. One that nobody measured is stored as 0, and from there all of it would be growth.
	first := func(figure, measured, name string) string {
		when := measured + grows
		return "argMinIf(" + figure + ", time, " + when + ") AS " + name + "First, toUnixTimestamp(minIf(time, " + when + ")) AS " + name + "Since"
	}
	return `argMax(limit_by, time) AS Limit, argMax(limit_bytes, time) AS Allowed, argMax(limit_used, time) AS Used, argMax(disk_all, time) AS DiskAll, argMax(record_bytes, time) AS RecordSize, argMax(summary_bytes, time) AS SumSize,
		argMax(record_days, time) AS RecordDaysNow, argMax(disk_used, time) AS DiskUsed, RecordSize + SumSize AS Size,
		` + first("disk_used", "disk_all > 0", "Disk") + ", " + first("record_bytes + summary_bytes", "limit_by != ''", "Size") + `,
		countIf(time >= ` + hour + ` AND limit_by != '') AS Measured, countIf(time >= ` + hour + ` AND limit_by != '' AND limit_used > limit_bytes) AS Over`
}

// early is what flo removed before its time because of a limit of the disk. What would be gone by its age in any case does not count.
type early struct {
	last      time.Time // zero: never
	records   bool
	shortened []apitypes.SummaryGone
}

func (s *Server) early(ctx context.Context) (out early, err error) {
	now, keep, a := s.Now(), chstore.KeepFrom(s.Config()), &query.Args{}
	rows, err := query.Small[struct {
		Name                 string
		Whole, Limit, Newest int64
	}](ctx, s.Questions, `SELECT table AS Name, toUnixTimestamp(max(until)) AS Whole, toUnixTimestamp(maxIf(until, why = 'limit')) AS Limit, toUnixTimestamp(maxIf(removed, why = 'limit' AND removed <= `+a.Moment(now)+`)) AS Newest
		FROM removed_part FINAL WHERE until <= `+a.Moment(now.Add(day))+` GROUP BY table`, a) // one that is still to come went while the clock was ahead
	if err != nil {
		return out, err
	}
	out.shortened = []apitypes.SummaryGone{}
	for _, table := range append([]chstore.Summary{{Table: "flow", Days: keep.Flows}}, chstore.Summaries(keep)...) {
		for _, r := range rows {
			if r.Name != table.Table || r.Limit == 0 {
				continue
			}
			if at := unix(r.Newest); r.Newest > 0 && at.After(out.last) {
				out.last = at
			}
			switch {
			case !unix(r.Limit).AddDate(0, 0, table.Days).After(now):
			case table.Table == "flow":
				out.records = true
			case table.Table == chstore.HostPairs: // they are the first to go, and that is no fault. The page says how many days are there
			default:
				out.shortened = append(out.shortened, apitypes.SummaryGone{Table: table.Name, Before: unix(r.Whole)})
			}
		}
	}
	return out, nil
}

// tell puts the space into the answer. What flod did not measure is null.
func (r *collectorRow) tell(c *apitypes.Collector) {
	if r.Limit == "" {
		return
	}
	c.LimitBy, c.LimitBytes, c.LimitUsed = new(apitypes.CollectorLimitBy(r.Limit)), &r.Allowed, &r.Used
	c.DiskBytes, c.RecordBytes, c.SummaryBytes, c.RecordDays = &r.DiskAll, &r.RecordSize, &r.SumSize, &r.RecordDaysNow
}

// nowFor is how long a removal because of a limit says that flo removes data early now. At the limit one day of records goes for each new
// day, and a quiet day makes less space than the next one needs.
const nowFor = 2 * day

// daysLeft counts to the limit that is nearest, by the growth of what counts against it. nil: that does not grow, or flod has measured it for
// less than a day since the last removal, or not at all. Right after a removal there is some space, and it is used up within a day: that is 0 too.
func (r *collectorRow) daysLeft(gone early, now time.Time) *float64 {
	room, since, growth := float64(r.Allowed-r.Used), r.DiskSince, r.DiskUsed-r.DiskFirst
	if r.Limit == maxSize {
		since, growth = r.SizeSince, r.Size-r.SizeFirst
	}
	if r.Limit == "" {
		return nil
	}
	oneDay := float64(r.RecordSize) / float64(r.RecordDaysNow+1) // the day of now has records too
	if room <= 0 || now.Sub(gone.last) < nowFor && room < 2*oneDay {
		return new(0.0)
	}
	long := float64(r.Last-since) / 86400
	if since == 0 || long < 1 || growth <= 0 {
		return nil
	}
	return new(room / (growth / long))
}

// stuckAfter is how long the data is over its limit before that is a fault: flo removes a part each ten minutes while it finds one.
const (
	stuckAfter    = time.Hour
	fewestToJudge = 30 // minutes of that hour that flod must have measured
)

// more says for each limit how flo gets more space.
var more = map[string]string{"": "Give the disk more space", "disk_percent": "Give the disk more space, or raise retention.disk_percent", "disk_free": "Give the disk more space, or lower retention.disk_free", maxSize: "Raise retention.max_size"}

// warnings says what the limit costs. To reach it is no fault: flo holds what its disk allows (docs/DECISIONS.md, D-43). It costs days while
// those that are there and those that still fit are fewer than wanted. Then more space helps, and with enough of it the warnings end. A
// summary that went just now is always told.
func (r *collectorRow) warnings(gone early, left *float64, wanted int64, now time.Time) (out []string) {
	option := "retention." + r.Limit
	short := left != nil && float64(r.RecordDaysNow)+*left < float64(wanted)
	if gone.records && short {
		out = append(out, fmt.Sprintf("flo keeps %s of flow records, and retention.flow_days asks for %d: %s does not allow that many. %s. Or ask for fewer days.", format.Plural(r.RecordDaysNow, "day"), wanted, option, more[r.Limit]))
	}
	if len(gone.shortened) > 0 && (short || now.Sub(gone.last) < nowFor) {
		var whole []string
		for _, x := range gone.shortened {
			whole = append(whole, x.Table+" before "+x.Before.Format(time.DateOnly))
		}
		out = append(out, fmt.Sprintf("%s. What is gone: %s. %s.", doctor.Shortened, strings.Join(whole, ", "), more[r.Limit]))
	}
	if r.Measured >= fewestToJudge && r.Over == r.Measured && now.Sub(gone.last) > stuckAfter {
		what, next := "The disk of the flow database", "Make space on that disk, or give it more."
		if r.Limit == maxSize {
			what, next = "The flow data", "Raise that option, or keep fewer days of summaries: retention.minute_days and retention.hour_days."
		}
		out = append(out, fmt.Sprintf("%s%s: it takes %s of what %s allows. %s", what, doctor.OverLimit, format.Percent(float64(r.Used)/float64(max(1, r.Allowed))), option, next))
	}
	return out
}
