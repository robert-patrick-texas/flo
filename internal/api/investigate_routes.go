package api

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"golang.org/x/text/unicode/norm"

	"github.com/robert-patrick-texas/flo/contract"
	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/investigate"
	"github.com/robert-patrick-texas/flo/internal/query"
)

func init() { add((*Server).investigateRoutes) }

func (s *Server) investigateRoutes() handlers {
	h := handlers{"addPin": s.addPin}
	crud(h, "Investigation", "Investigations", s.Settings.Investigations, kind[apitypes.Investigation]{list: s.investigations, fill: func(c *call, list []*apitypes.Investigation) error {
		s.dressPins(c, list...)
		return nil
	}})
	return h
}

// investigations gives a page of the list. It reads one after the other, and lets the answers of its pins go: all of a page at
// once could be hundreds of megabytes.
func (s *Server) investigations(c *call) (*listOf[apitypes.Investigation], error) {
	from, err := c.place()
	if err != nil {
		return nil, err
	}
	args := pgx.NamedArgs{"find": norm.NFC.String(strings.ReplaceAll(c.text("find"), "\x00", "")), "open": nil}
	if c.text("open") != "" {
		args["open"] = c.yes("open")
	}
	rows, err := s.DB.Query(c.ctx(), `SELECT id FROM investigation WHERE deleted_at IS NULL AND disabled_at IS NULL AND ((content->'open')::boolean = @open OR @open::boolean IS NULL)
		AND position(lower(@find::text COLLATE "pg_c_utf8") IN lower(concat_ws(' ', title, ticket, content->>'note') COLLATE "pg_c_utf8")) > 0
		ORDER BY (content->'open')::boolean DESC, updated_at DESC, id DESC`, args)
	if err != nil {
		return nil, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return nil, err
	}
	from = min(from, len(ids))
	to := min(from+int(cmp.Or(c.number("limit"), 50)), len(ids))
	out := &listOf[apitypes.Investigation]{Items: []apitypes.Investigation{}, Total: int64(len(ids))}
	if to < len(ids) {
		out.Next = fmt.Sprint(to)
	}
	for _, id := range ids[from:to] {
		x, err := s.Settings.Investigations.Get(c.ctx(), c.actor(), id)
		if p, ok := errors.AsType[apitypes.Problem](err); ok && p.Status == http.StatusNotFound {
			continue // somebody deleted it in this moment
		}
		if err != nil {
			return nil, err
		}
		s.dressPins(c, x)
		for i := range x.Pins {
			x.Pins[i].Answer = nil
		}
		out.Items = append(out.Items, *x)
	}
	return out, nil
}

// dressPins says which pins are about detail that is gone, and takes out what a read-only account must not learn.
func (s *Server) dressPins(c *call, list ...*apitypes.Investigation) {
	reach, err := s.Questions.Reach(c.ctx())
	if err != nil {
		s.Log.Debug("it is not known which pins have expired", "error", err)
	}
	for _, x := range list {
		if c.reader() {
			x.Pins = slices.DeleteFunc(x.Pins, func(p apitypes.Pin) bool { return investigate.CountsRanges(&p) })
		}
		n := int64(0)
		x.ExpiredPins = nil
		for i := range x.Pins {
			p := &x.Pins[i]
			if p.Expired = nil; reach != nil {
				p.Expired = new(s.expired(reach, p))
			}
			if p.Expired != nil && *p.Expired {
				n++
			}
			if c.reader() {
				investigate.ForReader(p)
			}
		}
		if reach != nil {
			x.ExpiredPins = &n
		}
	}
}

func (s *Server) expired(reach *query.Reach, p *apitypes.Pin) bool {
	if p.Source == "getCoverage" || p.Source == "getLoss" { // they come from the measures of the routers
		from, _ := p.Ask["from"].(string)
		began, err := time.Parse(time.RFC3339, from)
		return err == nil && began.Before(s.Now().AddDate(0, 0, -s.Config().Int("retention.health_days")))
	}
	in := investigate.Asked(p)
	now, before := investigate.Answered(p)
	return reach.Gone(in, now) || reach.Gone(in, before)
}

// addPin asks the question of a chart again, with fixed times, and keeps the answer. So nobody can store numbers that flo never
// gave.
func (s *Server) addPin(c *call) (any, error) {
	in, err := read[apitypes.PinInput](c)
	if err == nil {
		err = investigate.Check(&in)
	}
	if err == nil {
		err = investigate.Fix(in.Source, in.Ask, s.Now(), s.Config().Zone())
	}
	if err != nil {
		return nil, err
	}
	x, err := s.Settings.Investigations.Get(c.ctx(), c.actor(), c.id())
	if err != nil {
		return nil, err
	}
	pin := apitypes.Pin{Title: in.Title, Page: in.Page, Visual: in.Visual, Focus: in.Focus, Source: apitypes.PinSource(in.Source), Ask: in.Ask, Note: in.Note}
	if x.Revision == c.number("revision") { // else AddPin refuses, and the question would be asked for nothing
		size, err := s.answerPin(c, &pin)
		if err == nil {
			err = investigate.Full(x, size)
		}
		if err != nil {
			return nil, err
		}
	}
	if x, err = s.Settings.AddPin(c.ctx(), c.actor(), c.id(), c.number("revision"), pin); err != nil {
		return nil, err
	}
	s.dressPins(c, x)
	return x, nil
}

// asksOfPin is how often flo asks for fewer rows, until an answer has room.
const asksOfPin = 4

// answerPin asks the question of a pin, and gives the size of its answer.
func (s *Server) answerPin(c *call, p *apitypes.Pin) (size int, err error) {
	for n := 1; ; n++ {
		raw, err := s.askAs(c, string(p.Source), p.Ask)
		if err != nil {
			return 0, err
		}
		if len(raw) <= investigate.MostAnswer {
			if err := json.Unmarshal(raw, &p.Answer); err != nil {
				return 0, err
			}
			if p.Answer["next"] != nil { // a list with more pages. Its cursor means nothing later on
				delete(p.Answer, "next")
				p.Cut = true
			}
			return len(raw), nil
		}
		if n == asksOfPin || !investigate.Fewer(p.Ask, len(raw)) {
			return 0, investigate.TooLarge(len(raw))
		}
		p.Cut = true
	}
}

// askAs sends a question to another route of this server as if the page of the person had sent it: the same rights, the same
// checks and the same limits hold, for each route that there is.
func (s *Server) askAs(c *call, operation string, ask map[string]any) ([]byte, error) {
	r, err := s.requestFor(c.r, operation, ask)
	if err != nil {
		return nil, err
	}
	w := &written{header: http.Header{}, status: http.StatusOK}
	s.ServeHTTP(w, r)
	if w.status == http.StatusOK {
		return w.body.Bytes(), nil
	}
	var p apitypes.Problem
	if err := json.Unmarshal(w.body.Bytes(), &p); err != nil || p.Code == "" {
		return nil, fmt.Errorf("%s answered %d without a problem: %w", operation, w.status, err)
	}
	return nil, p
}

// requestFor puts each part of a question where its route takes it: in the path, in the query, and the others in the body.
func (s *Server) requestFor(from *http.Request, operation string, ask map[string]any) (*http.Request, error) {
	routes, err := contract.Routes()
	if err != nil {
		return nil, err
	}
	for _, route := range routes {
		if route.Operation != operation {
			continue
		}
		op := s.doc.Paths.Value(route.Path).GetOperation(route.Method)
		path, params, body := route.Path, url.Values{}, map[string]any{}
		for name, value := range ask {
			body[name] = value
		}
		for _, p := range op.Parameters {
			value, given := body[p.Value.Name]
			if delete(body, p.Value.Name); !given {
				continue
			}
			if p.Value.In == "path" {
				path = strings.ReplaceAll(path, "{"+p.Value.Name+"}", url.PathEscape(inPath(value)))
			} else {
				params.Set(p.Value.Name, inPath(value))
			}
		}
		if op.RequestBody == nil && len(body) > 0 || strings.Contains(path, "{") {
			return nil, apitypes.Invalid("This chart cannot be asked again as it was given.", "ask has the fields that "+operation+" takes: contract/openapi has them.")
		}
		to, err := url.Parse("/api/v1" + path + "?" + params.Encode())
		if err != nil {
			return nil, err
		}
		r := from.Clone(from.Context())
		r.Method, r.URL, r.Body, r.ContentLength = route.Method, to, http.NoBody, 0
		r.GetBody = nil // the check of the contract left the body of the other request there
		if op.RequestBody != nil {
			raw, err := json.Marshal(body)
			if err != nil {
				return nil, err
			}
			r.Body, r.ContentLength = io.NopCloser(bytes.NewReader(raw)), int64(len(raw))
		}
		return r, nil
	}
	return nil, apitypes.Invalid("flo has no route "+operation+".", "Pin a chart of a page of flo.")
}

// inPath writes a value of JSON for an address: a number as it is, and not as 1e+06.
func inPath(value any) string {
	if text, ok := value.(string); ok {
		return text
	}
	raw, _ := json.Marshal(value) // it was JSON
	return string(raw)
}

// written keeps an answer in place of sending it. The routes that a pin may ask hold their own size.
type written struct {
	header http.Header
	status int
	body   bytes.Buffer
}

func (w *written) Header() http.Header         { return w.header }
func (w *written) WriteHeader(status int)      { w.status = status }
func (w *written) Write(p []byte) (int, error) { return w.body.Write(p) }
