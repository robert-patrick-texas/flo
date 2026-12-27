package api

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// searches writes the log of searches. A page asks several questions for one search, and again each minute, so the same text of
// one person is one line in a while.
type searches struct {
	s    *Server
	mu   sync.Mutex
	last map[string]time.Time // whom the limits count, and the text
}

const (
	sameSearch  = 10 * time.Minute
	maxSearches = 10_000 // that are remembered
)

func newSearches(s *Server) *searches { return &searches{s: s, last: map[string]time.Time{}} }

// focus logs the typed text of a question, and the hosts and addresses that its selection names.
func (x *searches) focus(c *call, f apitypes.Focus) {
	parts := []string{}
	for _, t := range f.Selection {
		if _, field, _ := model.FindField(t.Field); field.Name == "host" || field.Name == "address" || field.Name == "conversation" {
			parts = append(parts, t.Field+":"+strings.Join(t.Values, ","))
		}
	}
	x.note(c, strings.TrimSpace(strings.Join(append(parts, f.Search), " ")))
}

// note logs one text. A database that takes no changes stops nobody from reading, so a fault goes to the journal.
func (x *searches) note(c *call, text string) {
	if text == "" || !x.fresh(c.who.Key+" "+text) {
		return
	}
	who := c.actor()
	text = strings.ToValidUTF8(strings.ReplaceAll(text, "\x00", ""), "?") // PostgreSQL takes neither
	if _, err := x.s.DB.Exec(c.ctx(), "INSERT INTO search_log (account_id, actor, text) VALUES ($1, $2, $3)", who.ID(), who.Shown(), text); err != nil {
		x.s.Log.Warn("a search was not logged", "error", err)
	}
}

func (x *searches) fresh(key string) bool {
	x.mu.Lock()
	defer x.mu.Unlock()
	now := x.s.Now()
	if at, ok := x.last[key]; ok && now.Sub(at) < sameSearch {
		return false
	}
	if len(x.last) >= maxSearches {
		clear(x.last) // a few lines come twice then
	}
	x.last[key] = now
	return true
}

// countDisabled notes which disabled thing a question named.
func (s *Server) countDisabled(c *call, f apitypes.Focus, err error) {
	if p, ok := errors.AsType[apitypes.Problem](err); !ok || p.Code != "disabled" {
		return
	}
	now := s.Settings.Current()
	off := map[string]func(uint64) bool{
		"label": func(id uint64) bool {
			return slices.ContainsFunc(now.Labels, func(x model.Label) bool { return uint64(x.ID) == id && x.Disabled })
		},
		"group": func(id uint64) bool {
			return slices.ContainsFunc(now.Groups, func(x model.Group) bool { return uint64(x.ID) == id && x.Disabled })
		},
		"tag": func(id uint64) bool {
			return slices.ContainsFunc(now.Tags, func(x model.Tag) bool { return uint64(x.ID) == id && x.Disabled })
		},
		"app": func(id uint64) bool {
			return slices.ContainsFunc(now.Categories, func(x model.Category) bool { return uint64(x.ID) == id && x.Disabled })
		},
	}
	for _, t := range f.Selection {
		_, field, _ := model.FindField(t.Field)
		for _, v := range t.Values {
			id, _ := strconv.ParseUint(v, 10, 32)
			if is := off[field.Name]; is == nil || !is(id) {
				continue
			}
			kind := field.Name
			if kind == "app" {
				kind = "category"
			}
			if err := s.Settings.CountUse(context.WithoutCancel(c.ctx()), kind, int64(id)); err != nil {
				s.Log.Warn("the use of a disabled thing was not counted", "error", err)
			}
		}
	}
}
