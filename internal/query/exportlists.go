package query

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/safetext"
)

// exportBatch is how many records get their names at once.
const exportBatch = 5000

// exportFlows writes records as the database gives them, without holding them all.
func (q *Querier) exportFlows(ctx context.Context, v model.Viewer, in model.FlowQuery, s *sheet) (int64, error) {
	in.Cursor = ""
	l, err := q.listing(ctx, v, in)
	if err != nil {
		return 0, err
	}
	err = q.gated(ctx, v, exportTime, func(ctx context.Context) error {
		k, err := q.horizon(ctx)
		if err != nil {
			return err
		}
		l.keep(k)
		if err := q.cover(ctx, l.qu, l.p); err != nil {
			return err
		}
		names := slices.Concat([]string{"start", "end", "exported", "received", "router"}, prefixed("src_", endNames), prefixed("dst_", endNames),
			[]string{"protocol", "tcp_flags", "dscp", "vrf", "next_hop", "bytes", "packets", "in_interface", "out_interface", "in_role", "mark", "category", "initiator", "tags", "router_app"})
		if err := s.begin(names, in, q.info(l.qu.ix, l.p, k), "bytes"); err != nil {
			return err
		}
		var batch []stored
		write := func() error {
			for _, r := range q.named(ctx, l.qu, batch) {
				if err := s.add(recordCells(r), r); err != nil {
					return err
				}
			}
			batch = batch[:0]
			return nil
		}
		// One more than the limit, so that the file can say that there are more.
		err = q.records(ctx, l, span{l.p.from - longest, l.p.to}, int(s.limits.ExportRows)+1, func(r stored) error {
			if batch = append(batch, r); len(batch) < exportBatch {
				return nil
			}
			return write()
		})
		if err != nil {
			return err
		}
		return write()
	})
	return s.end(err)
}

func recordCells(r apitypes.FlowRecord) []string {
	at := func(t time.Time) string { return t.Format("2006-01-02T15:04:05.000Z07:00") }
	var tags []string
	for _, t := range r.Tags {
		tags = append(tags, t.Name)
	}
	n := func(v int64) string { return strconv.FormatInt(v, 10) }
	return slices.Concat([]string{at(r.Start), at(r.End), at(r.Exported), at(r.Received), safetext.Cell(r.Router.Name)}, endCells(r.Src), endCells(r.Dst),
		[]string{r.ProtocolName, r.TcpFlags, n(r.Dscp), n(r.Vrf), r.NextHop, n(r.Bytes), n(r.Packets), safetext.Cell(r.InInterface.Name), safetext.Cell(r.OutInterface.Name), r.InRole, string(r.Mark),
			safetext.Cell(r.Category.Name), string(r.Initiator), safetext.Cell(strings.Join(tags, ";")), safetext.Cell(r.RouterApp)})
}

// exportTalks writes conversations. The routers that saw each one are left out: they are a list in a list.
func (q *Querier) exportTalks(ctx context.Context, v model.Viewer, in model.ConversationQuery, s *sheet) (int64, error) {
	in.Cursor = ""
	qu, p, _, err := q.talking(ctx, v, in)
	if err != nil {
		return 0, err
	}
	err = q.gated(ctx, v, exportTime, func(ctx context.Context) error {
		k, err := q.horizon(ctx)
		if err != nil {
			return err
		}
		(&listing{qu: qu, p: p}).keep(k)
		if err := q.cover(ctx, qu, p); err != nil {
			return err
		}
		names := slices.Concat([]string{"start", "end"}, prefixed("near_", endNames), prefixed("far_", endNames), []string{"protocol", "category", "initiator", "bytes_in", "bytes_out", "packets_in", "packets_out"})
		if err := s.begin(names, in, q.info(qu.ix, p, k), "bytes"); err != nil {
			return err
		}
		rows, err := q.joinedRows(ctx, qu, p, in, int(min(s.limits.ExportRows, maxExportRows))+1, 0)
		if err != nil {
			return err
		}
		for batch := range slices.Chunk(rows, exportBatch) {
			for _, c := range q.talksOf(ctx, qu, batch) {
				if err := s.add(talkCells(c), c); err != nil {
					return err
				}
			}
		}
		return nil
	})
	return s.end(err)
}

func talkCells(c apitypes.Conversation) []string {
	n := func(p *int64) string {
		if p == nil {
			return ""
		}
		return strconv.FormatInt(*p, 10)
	}
	return slices.Concat([]string{c.Start.Format(time.RFC3339Nano), c.End.Format(time.RFC3339Nano)}, endCells(c.Near), endCells(c.Far),
		[]string{c.ProtocolName, safetext.Cell(c.Category.Name), string(c.Initiator), n(c.BytesIn), n(c.BytesOut), n(c.PacketsIn), n(c.PacketsOut)})
}
