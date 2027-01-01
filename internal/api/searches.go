package api

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/audit"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// searches writes the log of searches. A page asks several questions for one search, and again each minute, so the same text of
// one person is one line in a while.
type searches struct {
	s *Server
	*recent[searchKey]
	seen *recent[searchKey] // looks at watched and threat ranges
}

// searchKey stands for whom the limits count, and the text. The text itself can be long.
type searchKey [sha256.Size]byte

const (
	sameSearch  = 10 * time.Minute
	maxSearches = 10_000 // that are remembered
	maxSearch   = 4096   // bytes of a line in the log. A selection can have thousands of values
)

func newSearches(s *Server) *searches {
	return &searches{s, newRecent[searchKey](s.Now, sameSearch, maxSearches), newRecent[searchKey](s.Now, time.Hour, maxSearches)}
}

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

// note logs one text, once flo has taken the question. It does so too when the person left before the answer. A database that
// takes no changes stops nobody from reading, so a fault goes to the journal.
func (x *searches) note(c *call, text string) {
	key := searchKey(sha256.Sum256([]byte(c.who.Key + " " + text)))
	if text == "" || !x.fresh(key) {
		return
	}
	who := c.actor()
	if len(text) > maxSearch {
		text = strings.ToValidUTF8(text[:maxSearch], "") + " and more"
	}
	text = strings.ToValidUTF8(strings.ReplaceAll(text, "\x00", ""), "?") // PostgreSQL takes neither
	if _, err := x.s.DB.Exec(context.WithoutCancel(c.ctx()), "INSERT INTO search_log (account_id, actor, text) VALUES ($1, $2, $3)", who.ID(), who.Shown(), text); err != nil {
		x.s.Log.Warn("a search was not logged", "error", err)
		x.forget(key) // the next try is a new one
	}
}

// saw notes in the audit which watched and threat ranges a person saw: one line for each person, range and hour. The parts of a
// question name some, and the rows of a list others.
func (x *searches) saw(c *call, ranges ...string) { x.sawBy(c.ctx(), c.actor(), ranges) }

func (x *searches) sawBy(ctx context.Context, who audit.Actor, ranges []string) {
	for _, name := range ranges {
		key := searchKey(sha256.Sum256([]byte(who.Key + " saw " + name)))
		if !x.seen.fresh(key) {
			continue
		}
		if err := audit.Write(context.WithoutCancel(ctx), x.s.DB, audit.Entry{Who: who, Action: audit.Viewed, Kind: "watch", Name: name}); err != nil {
			x.s.Log.Warn("a look at a watched range is not in the audit", "error", err)
			x.seen.forget(key)
		}
	}
}

// listed gives the watched and threat ranges in the rows of an answer. A reader gets no such class.
func (x *searches) listed(c *call, answer any) (out []string) {
	add := func(ends ...apitypes.FlowEnd) {
		for _, e := range ends {
			if e.Class == "threat" || e.Class == "watched" {
				out = append(out, e.Range.Name)
			}
		}
	}
	switch list := answer.(type) {
	case *model.FlowPage:
		for i := range list.Items {
			add(list.Items[i].Src, list.Items[i].Dst)
		}
	case *model.ConversationPage:
		for i := range list.Items {
			add(list.Items[i].Near, list.Items[i].Far)
		}
	case *apitypes.Contacts:
		for i := range list.Items {
			add(list.Items[i].Host, list.Items[i].Far)
		}
	case *apitypes.FanOuts:
		for i := range list.Items {
			add(list.Items[i].Host)
		}
	case *apitypes.NewContacts:
		for i := range list.Items {
			add(list.Items[i].Host, list.Items[i].Far)
		}
	case *apitypes.RarePorts:
		for i := range list.Items {
			add(list.Items[i].Client, list.Items[i].Server)
		}
	case *apitypes.HostPairs:
		for _, x := range list.Items {
			add(apitypes.FlowEnd{Class: x.Client.Class, Range: x.Client.Range}, apitypes.FlowEnd{Class: x.Server.Class, Range: x.Server.Range})
		}
	case *model.Answer:
		return x.s.Questions.Shown(c.ctx(), c.who.Viewer, list)
	case *apitypes.SettingsVersionList:
		return x.s.Questions.Watched(c.ctx(), c.who.Viewer, focusOf([]model.Term{prefixesIn(list)}, ""))
	case *apitypes.AlertList:
		for _, a := range list.Items {
			for _, x := range a.About {
				if a.Restricted && x.Kind == "range" {
					out = append(out, x.Name)
				}
			}
		}
	case *apitypes.ServerPage:
		add(serversOf(list.Needs)...)
	case *apitypes.SitePage:
		add(serversOf(list.DependsOn)...)
	case *apitypes.ApplicationPage:
		for i := range list.Servers {
			add(list.Servers[i].Server)
		}
	}
	return out
}

// prefixesIn gives the prefixes that the versions name: each one says in a sentence what changed.
func prefixesIn(list *apitypes.SettingsVersionList) model.Term {
	t := model.Term{Field: "address"}
	for _, v := range list.Items {
		for _, word := range strings.Fields(v.Summary) {
			if _, err := netip.ParsePrefix(word); err == nil {
				t.Values = append(t.Values, word)
			}
		}
	}
	return t
}

// kept is listed for an answer that a pin keeps.
func (s *searches) kept(c *call, answer any) (out []string) {
	switch x := answer.(type) {
	case []any:
		for _, v := range x {
			out = append(out, s.kept(c, v)...)
		}
	case map[string]any:
		if _, ok := x["columns"].([]any); ok {
			var a model.Answer
			if raw, err := json.Marshal(x); err == nil && json.Unmarshal(raw, &a) == nil {
				return s.listed(c, &a)
			}
		}
		if r, ok := x["range"].(map[string]any); ok && (x["class"] == "threat" || x["class"] == "watched") {
			out = append(out, fmt.Sprint(r["name"]))
		}
		for _, v := range x {
			out = append(out, s.kept(c, v)...)
		}
	}
	return out
}

func serversOf(needs []apitypes.ServiceNeed) []apitypes.FlowEnd {
	out := make([]apitypes.FlowEnd, len(needs))
	for i := range needs {
		out[i] = needs[i].Server
	}
	return out
}

// taken says that flo understood a question, whatever came of it.
func taken(err error) bool {
	p, ok := errors.AsType[apitypes.Problem](err)
	return !ok || p.Status != http.StatusBadRequest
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
