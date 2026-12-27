package api

import (
	"context"
	"fmt"
	"net/netip"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/insight/security"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/settings"
)

func init() { add((*Server).securityRoutes) }

func (s *Server) securityRoutes() handlers {
	h, q := handlers{}, s.Questions
	page := &security.Page{Questions: q, Settings: s.Settings, Now: s.Now}
	weeks := &weeks{s: s, page: page}
	looks := &looks{s: s, last: map[look]time.Time{}}
	fill := func(c *call, items []*apitypes.WatchRange) error {
		weeks.fill(c.ctx(), items)
		return s.searched(c.ctx(), items)
	}
	crud(h, "WatchRange", "WatchRanges", s.Settings.Watched, kind[apitypes.WatchRange]{fill: fill, list: func(c *call) (*listOf[apitypes.WatchRange], error) {
		f := settings.Filter{Find: c.text("find"), State: c.text("state"), Cursor: c.text("cursor"), Limit: int(c.number("limit")), Logged: looks.logged(c)}
		p, err := s.Settings.Watched.List(c.ctx(), c.actor(), f)
		if err != nil {
			return nil, err
		}
		looks.note(c)
		return &listOf[apitypes.WatchRange]{p.Items, p.Next, p.Total}, fill(c, pointers(p.Items))
	}})
	same := func(in *apitypes.Focus) apitypes.Focus { return *in }
	h["listContacts"] = func(c *call) (any, error) {
		return asked(s, same, func(ctx context.Context, _ model.Viewer, in apitypes.Focus) (*apitypes.Contacts, error) {
			return page.Contacts(ctx, c.actor(), in)
		})(c)
	}
	h["listFanOut"] = asked(s, func(in *apitypes.FanOutQuery) apitypes.Focus { return focusOf(in.Selection, in.Search) }, q.FanOut)
	h["listNewDestinations"] = asked(s, same, q.NewDestinations)
	h["listRarePorts"] = asked(s, same, q.RarePorts)
	return h
}

// looks remembers who saw the list of watched ranges. While a search runs, an open page reads the list again every few seconds: that is one
// look, and one line in the audit, until the list can have changed.
type looks struct {
	s    *Server
	mu   sync.Mutex
	last map[look]time.Time
}

type look struct {
	who, query string
	address    netip.Addr
	settings   uint32
}

const (
	sameLook = 10 * time.Minute
	maxLooks = 1000 // that are remembered
)

func (x *looks) of(c *call) look {
	return look{c.who.Key, c.r.URL.RawQuery, c.actor().Address, x.s.Settings.Current().Version}
}

func (x *looks) logged(c *call) bool {
	x.mu.Lock()
	defer x.mu.Unlock()
	at, ok := x.last[x.of(c)]
	return ok && x.s.Now().Sub(at) < sameLook
}

// note remembers a look that the audit has. One that was refused, or that failed, has no line there.
func (x *looks) note(c *call) {
	x.mu.Lock()
	defer x.mu.Unlock()
	key, now := x.of(c), x.s.Now()
	if at, ok := x.last[key]; ok && now.Sub(at) < sameLook {
		return
	}
	if len(x.last) >= maxLooks {
		clear(x.last) // a few lines come twice then
	}
	x.last[key] = now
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
