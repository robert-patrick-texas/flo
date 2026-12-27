package api

import (
	"context"
	"fmt"
	"net/netip"
	"sync"

	"github.com/jackc/pgx/v5"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/insight/security"
	"github.com/robert-patrick-texas/flo/internal/settings"
)

func init() { add((*Server).securityRoutes) }

func (s *Server) securityRoutes() handlers {
	h, q := handlers{}, s.Questions
	page := &security.Page{Questions: q, Settings: s.Settings, Now: s.Now}
	weeks := &weeks{s: s, page: page}
	crud(h, "WatchRange", "WatchRanges", s.Settings.Watched, kind[apitypes.WatchRange]{fill: func(c *call, items []*apitypes.WatchRange) error {
		weeks.fill(c.ctx(), items)
		return s.searched(c.ctx(), items)
	}})
	h["listContacts"] = func(c *call) (any, error) {
		in, err := read[apitypes.Focus](c)
		if err != nil {
			return nil, err
		}
		out, err := page.Contacts(c.ctx(), c.actor(), in)
		if taken(err) {
			s.searches.focus(c, in)
		}
		if err != nil {
			s.countDisabled(c, in, err)
			return nil, err
		}
		return out, nil
	}
	same := func(in *apitypes.Focus) apitypes.Focus { return *in }
	h["listFanOut"] = asked(s, func(in *apitypes.FanOutQuery) apitypes.Focus { return focusOf(in.Selection, in.Search) }, q.FanOut)
	h["listNewDestinations"] = asked(s, same, q.NewDestinations)
	h["listRarePorts"] = asked(s, same, q.RarePorts)
	return h
}

// weeks holds what each watched range had to do with in the past days, for a while and for one version of the settings.
type weeks struct {
	s       *Server
	page    *security.Page
	mu      sync.Mutex
	version uint32
	last    *kept[map[netip.Prefix]security.Week]
}

// fill leaves the figures null while the flow database is away, or when nobody measured anything in those days.
func (w *weeks) fill(ctx context.Context, items []*apitypes.WatchRange) {
	if len(items) == 0 || !w.s.figures.ready(ctx) {
		return
	}
	w.mu.Lock()
	if version := w.s.Settings.Current().Version; w.last == nil || w.version != version {
		w.last, w.version = &kept[map[netip.Prefix]security.Week]{keep: figuresKept}, version
	}
	last := w.last
	w.mu.Unlock()
	found, err := last.try(ctx, w.s.Now(), w.read)
	if err != nil {
		w.s.figures.failed(err)
		return
	}
	for _, x := range items {
		p, err := netip.ParsePrefix(x.Prefix)
		if week, ok := found[p]; ok && err == nil {
			x.ContactsWeek, x.LastContact = &week.Records, week.Last
		}
	}
}

func (w *weeks) read(ctx context.Context) (map[netip.Prefix]security.Week, error) {
	rows, err := w.s.DB.Query(ctx, "SELECT prefix FROM watch_range WHERE deleted_at IS NULL")
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, pgx.RowTo[netip.Prefix])
	if err != nil {
		return nil, err
	}
	if measured, err := w.s.measuredSites(ctx, own, w.s.Now().Add(-7*day)); err != nil || len(measured) == 0 {
		return nil, err
	}
	return w.page.Weeks(ctx, own, list)
}

// searched adds what the search backward of each range found. Its whole result belongs to the jobs, which only admins see.
func (s *Server) searched(ctx context.Context, items []*apitypes.WatchRange) error {
	of := map[string]*apitypes.BackwardSearch{}
	keys := []string{}
	for _, x := range items {
		if x.Search.State == apitypes.BackwardSearchStateDone || x.Search.State == apitypes.BackwardSearchStateFailed {
			key := fmt.Sprintf("%d %s", x.Id, x.Prefix)
			of[key], keys = &x.Search, append(keys, key)
		}
	}
	if len(keys) == 0 {
		return nil
	}
	rows, err := s.DB.Query(ctx, `SELECT DISTINCT ON (unique_key) unique_key, coalesce(result->>'summary', error, '') FROM job
		WHERE kind = $1 AND unique_key = ANY($2) ORDER BY unique_key, id DESC`, settings.SearchBackward, keys)
	if err != nil {
		return err
	}
	var key, text string
	_, err = pgx.ForEachRow(rows, []any{&key, &text}, func() error { of[key].Summary = text; return nil })
	return err
}
