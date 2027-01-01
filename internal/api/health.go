package api

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/format"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/query"
)

const (
	silentAfter = 3 * time.Minute // as flod says it
	trendCells  = 48
	clockOff    = 5 * time.Second // a clock that is further off is a fault. From there on flo corrects its times: model.ClockIsOff
	lossFault   = 0.001           // so much loss is one
)

// measured is what the collector measured of a router in a period. Data quality and the lists of routers show the same faults.
type measured struct {
	Router                  uint32
	Last                    int64 // of a minute with a packet. 0: none in the period
	Reporting               bool  // in the newest minute. See reports
	Seen                    int64 // that newest minute
	Now, Average, Low, Peak float64
	PeakTime                int64
	Lost                    float64 // in the past hour
	LostAll                 float64 // in the period
	ClockMs                 int64
	Sampling                uint32
	Extra, Unmetered        bool
	Leaves                  bool  // the settings ask for records of what leaves it, by one of its interfaces
	Undirected              bool  // and its records do not say which direction they are of
	Quiet                   int64 // the minutes in which it sent nothing
	QuietFrom, QuietTo      int64 // the first of them, and the last one
	BadTime, Copies         float64
	// When each fault was seen first in the period. 0: not at all.
	LostFrom, SampledFrom, ExtraFrom, UnmeteredFrom, ClockFrom, BadFrom, CopiesFrom int64
}

// measures reads router_1m. routers nil means all of them.
func (s *Server) measures(ctx context.Context, v model.Viewer, routers []uint32, from, to time.Time) (map[uint32]*measured, error) {
	a := &query.Args{}
	only := ""
	if routers != nil {
		only = " AND router IN " + a.Numbers(routers)
	}
	hour, five := a.Moment(to.Add(-time.Hour)), a.Moment(to.Add(-5*time.Minute))
	const lost = "lost_records + no_template + broken"
	rows, err := query.Rows[measured](ctx, s.Questions, v, `SELECT router AS Router, toUnixTimestamp(maxIf(time, packets > 0)) AS Last, toBool(argMax(reporting, time)) AS Reporting, toUnixTimestamp(max(time)) AS Seen,
		coalesce(avgIf(records, time >= `+five+`), 0) / 60 AS Now, coalesce(avg(records), 0) / 60 AS Average, min(records) / 60 AS Low, max(peak) / 10 AS Peak, toUnixTimestamp(argMax(time, peak)) AS PeakTime,
		coalesce(sumIf(lost, time >= `+hour+`) / nullIf(sumIf(records + lost, time >= `+hour+`), 0), 0) AS Lost, coalesce(sum(lost) / nullIf(sum(records + lost), 0), 0) AS LostAll,
		argMax(clock, time) AS ClockMs, argMax(sampling, time) AS Sampling, toBool(max(extra) > 0) AS Extra, toBool(max(unmetered)) AS Unmetered, sum(bad_time) AS BadTime, sum(copies) AS Copies, countIf(NOT reporting) AS Quiet, toUnixTimestamp(minIf(time, NOT reporting)) AS QuietFrom, toUnixTimestamp(maxIf(time, NOT reporting)) AS QuietTo,
		toUnixTimestamp(minIf(time, lost > 0)) AS LostFrom, toUnixTimestamp(minIf(time, sampling > 1)) AS SampledFrom, toUnixTimestamp(minIf(time, extra > 0)) AS ExtraFrom, toUnixTimestamp(minIf(time, unmetered)) AS UnmeteredFrom,
		toUnixTimestamp(minIf(time, abs(clock) > `+a.Number(clockOff.Milliseconds())+`)) AS ClockFrom, toUnixTimestamp(minIf(time, bad_time > 0)) AS BadFrom, toUnixTimestamp(minIf(time, copies > 0)) AS CopiesFrom
		FROM (SELECT router, time, max(reporting) AS reporting, sum(packets) AS packets, sum(records) AS records, sum(`+lost+`) AS lost, sum(peak_10s) AS peak, argMax(clock_ms, abs(clock_ms)) AS clock,
			max(sampling) AS sampling, sum(extra) AS extra, max(unmetered) AS unmetered, sum(bad_time) AS bad_time, sum(copies) AS copies
			FROM router_1m FINAL WHERE time >= `+a.Moment(from)+" AND time < "+a.Moment(to)+only+" GROUP BY router, time) GROUP BY router", a)
	if err != nil {
		return nil, err
	}
	out := map[uint32]*measured{}
	for i := range rows {
		out[rows[i].Router] = &rows[i]
	}
	return out, s.directions(ctx, v, out)
}

// directions says of some routers whether the settings ask for records of what leaves them, and whether their records tell the two directions apart.
func (s *Server) directions(ctx context.Context, v model.Viewer, of map[uint32]*measured) error {
	a, asked := &query.Args{}, []uint32{}
	for _, x := range s.Settings.Current().Interfaces {
		if m := of[x.Router]; m != nil && x.Leaving() && !m.Leaves {
			m.Leaves, asked = true, append(asked, x.Router)
		}
	}
	if len(asked) == 0 {
		return nil
	}
	rows, err := query.Rows[struct{ Router uint32 }](ctx, s.Questions, v, "SELECT DISTINCT router AS Router FROM "+query.RouterStates+" WHERE live AND JSONExtractBool(state, 'undirected') AND router IN "+a.Numbers(asked), a)
	for _, x := range rows {
		of[x.Router].Undirected = true
	}
	return err
}

// reports says that the router sent something in the newest minute, and that this minute is not old: when flod stops, or the flow
// database gets nothing, no router reports.
func (m *measured) reports(now time.Time) bool {
	return m.Reporting && now.Sub(unix(m.Seen)) <= silentAfter+time.Minute
}

// known is until when flo knows how the routers are: to, or the moment from which on a correction of stored flows holds up what flod
// measures. No router is silent for that.
func (s *Server) known(ctx context.Context, all map[uint32]*measured, to time.Time) (time.Time, error) {
	last := int64(0)
	for _, m := range all {
		last = max(last, m.Seen)
	}
	if to.Sub(unix(last)) <= silentAfter+time.Minute {
		return to, nil
	}
	held, err := s.held(ctx, unix(last))
	if held {
		to = unix(last).Add(time.Minute)
	}
	return to, err
}

// fault is one thing that is wrong with a router.
type fault struct {
	kind         apitypes.RouterFaultFault
	detail, next string
	since        time.Time // the zero time: not known
}

// faults says what is wrong with a router at the end of a period, the worst first. now is from when a silence is measured.
func (m *measured) faults(to, now time.Time) []fault {
	var out []fault
	put := func(is bool, f fault) {
		if is {
			out = append(out, f)
		}
	}
	silent := "Nothing came in this period."
	if m.Last > 0 {
		silent = "Nothing came for " + format.Length(now.Sub(unix(m.Last))) + "."
	}
	put(!m.reports(to), fault{"silent", silent, "Look at the router and at the way to flo.", unix(cmp.Or(m.Last, m.QuietFrom))})
	put(m.Undirected, fault{"missing-field", "It measures both directions, and its records do not say which one they are of. So its totals are wrong.", "Add match flow direction to the flow record of the router.", time.Time{}})
	put(m.Unmetered && !m.Undirected, fault{"arrival-not-metered", "The router does not measure all that comes in as the settings say. What it leaves out counts nowhere.",
		"Give that interface a monitor with input. Or say in flo that it is measured where its traffic leaves, and give each LAN a monitor with output.", unix(m.UnmeteredFrom)})
	put(m.Sampling > 1, fault{"sampled", fmt.Sprintf("It measures one packet in %d. Totals are too low by that much.", m.Sampling), "Turn sampling off.", unix(m.SampledFrom)})
	put(m.LostAll >= lossFault, fault{"losing", fmt.Sprintf("%.1f%% of its records did not arrive, or could not be read.", 100*m.LostAll), "Look at the way to flo, and at the load of the router.", unix(m.LostFrom)})
	put(m.Extra && !m.Leaves, fault{"egress-metering", "It also measures traffic that leaves. flo leaves those records out of totals.", "Take the monitor with output away. Or say in flo that the interface where the traffic comes in is measured where it leaves.", unix(m.ExtraFrom)})
	put(m.Copies > 0, fault{"copies", fmt.Sprintf("%.0f packets came twice, or held flows that another exporter of the router had sent. flo counted each flow once.", m.Copies),
		"A router sends each packet once. Look for a second exporter in its settings, a mirror port, a device that copies flow packets, or a loop.", unix(m.CopiesFrom)})
	off := time.Duration(m.ClockMs) * time.Millisecond
	put(off.Abs() > clockOff, fault{"clock", "Its clock is " + offWords(off) + ".", "Set the time of the router by NTP.", unix(m.ClockFrom)})
	put(m.BadTime > 0, fault{"bad-times", fmt.Sprintf("%.0f records had a time of no use. flo took the time when they arrived.", m.BadTime), "Look at the clock and the software of the router.", unix(m.BadFrom)})
	return out
}

func offWords(d time.Duration) string {
	word := "behind"
	if d < 0 {
		d, word = -d, "ahead"
	}
	return format.Length(d) + " " + word
}

// routerHealth gives the health of the past day, for the routers of a page or for all.
func (s *Server) routerHealth(ctx context.Context, v model.Viewer, routers []uint32) (map[uint32]*apitypes.RouterHealth, error) {
	to := s.Now().Truncate(time.Minute)
	all, err := s.measures(ctx, v, routers, to.Add(-day), to)
	if err != nil {
		return nil, err
	}
	if to, err = s.known(ctx, all, to); err != nil {
		return nil, err
	}
	out := map[uint32]*apitypes.RouterHealth{}
	for id, m := range all {
		h := &apitypes.RouterHealth{State: "silent", RecordsPerSecond: m.Now, Average: m.Average, Low: m.Low, Peak: m.Peak, PeakAt: unix(m.PeakTime), Lost: m.Lost, ClockMs: m.ClockMs, Faults: []string{}, Trend: []*float64{}}
		if m.Last > 0 {
			h.Last = new(unix(m.Last))
		}
		switch {
		case m.reports(to):
			h.State = "reporting"
		case m.Last == 0:
			h.State = "never"
		}
		for _, f := range m.faults(to, to) {
			h.Faults = append(h.Faults, f.detail)
		}
		out[id] = h
	}
	return out, nil
}

// trends adds the small line of the past day to the health of the routers of a page.
func (s *Server) trends(ctx context.Context, v model.Viewer, health map[uint32]*apitypes.RouterHealth) error {
	step := day / trendCells
	to := s.Now().Truncate(time.Minute)
	from, a, ids := to.Add(-day), &query.Args{}, []uint32{}
	for id := range health {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	rows, err := query.Rows[struct {
		Router uint32
		Cell   int
		Rate   float64
	}](ctx, s.Questions, v, "SELECT router AS Router, toUInt32(intDiv(toUnixTimestamp(time) - "+a.Number(from.Unix())+", "+a.Number(int64(step.Seconds()))+`)) AS Cell, sum(records) / uniqExact(time) / 60 AS Rate
		FROM router_1m FINAL WHERE time >= `+a.Moment(from)+" AND time < "+a.Moment(to)+" AND router IN "+a.Numbers(ids)+" GROUP BY Router, Cell", a)
	if err != nil {
		return err
	}
	for _, h := range health {
		h.Trend = make([]*float64, trendCells)
	}
	for _, r := range rows {
		if r.Cell < trendCells {
			health[r.Router].Trend[r.Cell] = &r.Rate
		}
	}
	return nil
}

// senders lists the addresses that sent in the last minutes and are not registered. ignored gives those that an admin hides.
func (s *Server) senders(ctx context.Context, v model.Viewer, ignored bool) ([]apitypes.Sender, error) {
	a := &query.Args{}
	rows, err := query.Rows[struct {
		apitypes.Sender
		FirstAt, LastAt int64
	}](ctx, s.Questions, v, `SELECT toString(address) AS address, domain, argMax(format, time) AS format, toUnixTimestamp(min(time)) AS FirstAt, toUnixTimestamp(max(time)) + 60 AS LastAt,
		sumIf(packets, time >= `+a.Moment(s.Now().Add(-senderNow))+`) / `+a.Number(int64(senderNow.Seconds()))+` AS packets_per_second FROM sender_1m FINAL WHERE time >= `+a.Moment(s.Now().Add(-day))+" AND time <= "+a.Moment(s.Now())+
		" GROUP BY address, domain ORDER BY packets_per_second DESC, address, domain LIMIT 10000", a)
	if err != nil {
		return nil, err
	}
	now := s.Settings.Current()
	known, hidden := map[string]bool{}, map[string]bool{}
	for _, r := range now.Routers {
		if !r.Retired {
			known[r.Address.Unmap().String()] = true
		}
	}
	for _, x := range now.Ignored {
		hidden[x.Unmap().String()] = true
	}
	out := []apitypes.Sender{}
	for _, r := range rows {
		x := r.Sender
		x.Address = plainAddress(x.Address)
		if x.First, x.Last, x.Ignored = unix(r.FirstAt), unix(r.LastAt), hidden[x.Address]; known[x.Address] || x.Ignored != ignored {
			continue
		}
		out = append(out, x)
	}
	return out, nil
}

// senderNow is over how long the rate of a sender is measured.
const senderNow = 5 * time.Minute

// worst sorts faults by how much they hurt a total.
func worst(a, b apitypes.RouterFault) int {
	order := []apitypes.RouterFaultFault{"silent", "arrival-not-metered", "leaving-not-metered", "sampled", "losing", "no-addresses", "arrival-metered-too", "egress-metering", "copies", "missing-field", "clock", "bad-times"}
	return cmp.Or(slices.Index(order, a.Fault)-slices.Index(order, b.Fault), cmp.Compare(a.Router.Name, b.Router.Name))
}
