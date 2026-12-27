package api

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/jackc/pgx/v5"
	"golang.org/x/text/unicode/norm"

	"github.com/robert-patrick-texas/flo/contract"
	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/auth"
	"github.com/robert-patrick-texas/flo/internal/investigate"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/pgjson"
	"github.com/robert-patrick-texas/flo/internal/query"
)

func init() { add((*Server).investigateRoutes) }

func (s *Server) investigateRoutes() handlers {
	h, seen := handlers{"addPin": s.addPin}, &shownPins{}
	list := func(c *call) (*listOf[apitypes.Investigation], error) { return s.investigations(c, seen) }
	crud(h, "Investigation", "Investigations", s.Settings.Investigations, kind[apitypes.Investigation]{list: list, fill: func(c *call, list []*apitypes.Investigation) error {
		s.dressPins(c, list...)
		for _, x := range list {
			s.sawPins(c, x)
		}
		return nil
	}})
	return h
}

// inList reads an investigation without what its list does not show: the notes, and the answers but for their periods. An answer
// can have 500 KB, and a page of the list 10,000 of them.
const inList = `SELECT jsonb_build_object('id', x.id, 'revision', x.revision, 'created_at', x.created_at, 'updated_at', x.updated_at, 'enabled', true,
	'updated_by', (SELECT a.name FROM account a WHERE a.id = x.updated_by), 'owner', coalesce((SELECT a.name FROM account a WHERE a.id = x.owner_id), 'flo'),
	'title', x.title, 'ticket', x.ticket, 'open', x.content->'open', 'note', x.content->'note', 'pins', coalesce((SELECT jsonb_agg(p - 'answer' - 'focus' - 'note' || jsonb_build_object('answer',
		(SELECT jsonb_object_agg(name, CASE WHEN name IN ('info', 'before') THEN part ELSE jsonb_build_object('info', part->'info', 'before', part->'before') END)
			FROM jsonb_each(CASE WHEN @reader::boolean AND jsonb_typeof(p->'answer'->@theirs::text) = 'object' THEN p->'answer'->@theirs::text ELSE p->'answer' END) AS a (name, part)
			WHERE name <> @theirs::text AND jsonb_typeof(part) = 'object')) ORDER BY place)
		FROM jsonb_array_elements(x.content->'pins') WITH ORDINALITY AS l (p, place)), '[]'))
	FROM investigation x WHERE x.id = @id AND x.deleted_at IS NULL`

// investigations gives a page of the list. It reads one after the other: all of a page at once could be hundreds of megabytes.
func (s *Server) investigations(c *call, seen *shownPins) (*listOf[apitypes.Investigation], error) {
	from, err := c.place()
	if err != nil {
		return nil, err
	}
	if strings.Contains(c.text("find"), "\x00") {
		return nil, apitypes.Invalid("The text to search for has a character that no text has.", "Type it again.")
	}
	args := pgx.NamedArgs{"find": norm.NFC.String(c.text("find")), "open": nil}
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
		rows, err := s.DB.Query(c.ctx(), inList, pgx.NamedArgs{"id": id, "reader": c.reader(), "theirs": investigate.ForReaders})
		if err != nil {
			return nil, err
		}
		x, err := pgx.CollectExactlyOneRow(rows, pgjson.Row[apitypes.Investigation])
		if err == nil && c.reader() {
			err = s.onlyShown(c, &x, seen)
		}
		if p, ok := errors.AsType[apitypes.Problem](err); ok && p.Status == http.StatusNotFound || errors.Is(err, pgx.ErrNoRows) {
			continue // somebody deleted it in this moment
		}
		if err != nil {
			return nil, err
		}
		s.dressPins(c, &x)
		for i := range x.Pins {
			p := &x.Pins[i]
			p.Answer = nil
			delete(p.Ask, "selection")
			delete(p.Ask, "search")
		}
		out.Items = append(out.Items, x)
	}
	return out, nil
}

// shownPins remembers which pins of each investigation a read-only account gets. To know it, flo reads every kept answer, and
// the settings of the moment say which ranges are watched.
type shownPins struct {
	mu  sync.Mutex
	of  *model.Settings
	ids map[[2]int64][]string // by the ID of the investigation and its revision
}

// maxShown is how many investigations it remembers. Then it begins again.
const maxShown = 2000

// onlyShown takes the pins away that a read-only account does not get.
func (s *Server) onlyShown(c *call, x *apitypes.Investigation, seen *shownPins) error {
	now, key := s.Settings.Current(), [2]int64{x.Id, x.Revision}
	seen.mu.Lock()
	if seen.of != now || len(seen.ids) >= maxShown {
		seen.of, seen.ids = now, map[[2]int64][]string{}
	}
	ids, known := seen.ids[key]
	seen.mu.Unlock()
	if !known {
		whole, err := s.Settings.Investigations.Get(c.ctx(), c.actor(), x.Id)
		if err != nil {
			return err
		}
		s.dressPins(c, whole)
		for _, p := range whole.Pins {
			ids = append(ids, p.Id)
		}
		seen.mu.Lock()
		if seen.of == now && whole.Revision == x.Revision {
			seen.ids[key] = ids
		}
		seen.mu.Unlock()
	}
	x.Pins = slices.DeleteFunc(x.Pins, func(p apitypes.Pin) bool { return !slices.Contains(ids, p.Id) })
	return nil
}

// dressPins leaves in each pin what the viewer may see, and says which pins are about detail that is gone.
func (s *Server) dressPins(c *call, list ...*apitypes.Investigation) {
	reach, err := s.Questions.Reach(c.ctx())
	if err != nil {
		s.Log.Debug("it is not known which pins have expired", "error", err)
	}
	var secret []netip.Prefix
	for _, r := range s.Settings.Current().Ranges {
		if r.WatchOnly {
			secret = append(secret, r.Prefix)
		}
	}
	for _, x := range list {
		gone, pins := int64(0), []apitypes.Pin{}
		for _, p := range x.Pins {
			// The settings store has taken the pins away whose question or answer names what a read-only account must not know.
			if !investigate.Show(&p, c.reader()) || c.reader() && (investigate.Names(&p, secret) || s.Questions.Secret(c.ctx(), p.Focus.Selection, p.Focus.Search)) {
				continue
			}
			if p.Expired = nil; reach != nil {
				p.Expired = s.expired(c.ctx(), reach, &p)
			}
			if p.Expired != nil && *p.Expired {
				gone++
			}
			pins = append(pins, p)
		}
		if x.Pins, x.ExpiredPins = pins, nil; reach != nil {
			x.ExpiredPins = &gone
		}
	}
}

// sawPins notes which watched and threat ranges the pins of an investigation select, and which ones their answers name.
func (s *Server) sawPins(c *call, x *apitypes.Investigation) {
	for i := range x.Pins {
		p := &x.Pins[i]
		in := investigate.Asked(p)
		for _, f := range []apitypes.Focus{p.Focus, focusOf(in.Selection, in.Search)} {
			s.searches.saw(c, s.Questions.Watched(c.ctx(), c.who.Viewer, f)...)
		}
		s.searches.saw(c, s.searches.kept(c, p.Answer)...)
	}
}

// expired says whether the detail behind a pin is gone. nil: its answer does not say what it was read from.
func (s *Server) expired(ctx context.Context, reach *query.Reach, p *apitypes.Pin) *bool {
	if p.Source == "getCoverage" || p.Source == "getLoss" { // they come from the measures of the routers
		from, _ := p.Ask["from"].(string)
		began, err := time.Parse(time.RFC3339, from)
		return new(err == nil && began.Before(s.Now().AddDate(0, 0, -s.Config().Int("retention.health_days"))))
	}
	in := investigate.Asked(p)
	if p.Source == "listCircuitUse" || p.Source == "getInterfacePage" {
		in.View = apitypes.QueryViewInterface
	}
	var gone *bool
	for _, period := range investigate.Periods(p) {
		of := in
		if period.Outside {
			of.View = apitypes.QueryViewOutside
		}
		gone = new(gone != nil && *gone || reach.Gone(ctx, of, period.Info))
	}
	return gone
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
		if err = investigate.Full(x, &pin); err == nil {
			err = s.answerPin(c, &pin)
		}
		if err == nil {
			err = investigate.Full(x, &pin)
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

// answerPin asks the question of a pin as the person, and as a read-only account.
func (s *Server) answerPin(c *call, p *apitypes.Pin) error {
	reader := *c.who
	reader.Role, reader.Me.Role = model.ReadOnly, model.ReadOnly
	ask := func(who *auth.Identity) ([]byte, error) {
		raw, err := s.askAs(c, who, string(p.Source), p.Ask)
		if len(raw) > investigate.MostAnswer && p.Ask["limit"] == nil {
			if short := investigate.Shorten(raw); short != nil {
				raw, p.Cut = short, true
			}
		}
		return raw, err
	}
	for n := 1; ; n++ {
		raw, err := ask(c.who)
		if err != nil {
			return err
		}
		size := len(raw)
		var theirs []byte
		if size <= investigate.MostAnswer {
			theirs, err = ask(&reader)
			if p, ok := errors.AsType[apitypes.Problem](err); ok && p.Status < 500 && p.Status != http.StatusTooManyRequests {
				theirs, err = nil, nil // such an account may not ask it
			}
			if err != nil {
				return err
			}
			size = max(size, len(theirs))
		}
		if size <= investigate.MostAnswer {
			return investigate.Keep(p, raw, theirs)
		}
		if n == asksOfPin || !investigate.Fewer(p.Ask, size) {
			return investigate.TooLarge(size)
		}
		p.Cut = true
	}
}

// askAs sends a question to another route of this server, for a person: the same rights, the same checks and the same limits hold
// as for a page, for each route that there is.
func (s *Server) askAs(c *call, who *auth.Identity, operation string, ask map[string]any) ([]byte, error) {
	routes, err := contract.Routes()
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(routes, func(r contract.Route) bool { return r.Operation == operation })
	if i < 0 {
		return nil, apitypes.Invalid("flo has no route "+operation+".", "Pin a chart of a page of flo.")
	}
	op, err := s.operation(routes[i])
	if err != nil {
		return nil, err
	}
	r, err := requestFor(c.r, op, ask)
	if err != nil {
		return nil, err
	}
	to := &call{s: s, w: c.w, r: r, op: op, who: who, from: c.from}
	if err := allowed(to); err != nil {
		return nil, err
	}
	if err := s.check(to); err != nil {
		return nil, err
	}
	var h handler // each route has one: see New
	for _, area := range areas {
		if found := area(s)[operation]; found != nil {
			h = found
		}
	}
	v, err := h(to)
	if err != nil {
		return nil, err
	}
	var raw bytes.Buffer
	err = apitypes.Write(&raw, v)
	return raw.Bytes(), err
}

// requestFor puts each part of a question where its route takes it: in the path, in the query, and the others in the body.
func requestFor(from *http.Request, op *operation, ask map[string]any) (*http.Request, error) {
	r := from.Clone(from.Context())
	params, body := url.Values{}, maps.Clone(ask)
	missing := false
	for _, p := range op.at.Operation.Parameters {
		value, given := body[p.Value.Name]
		delete(body, p.Value.Name)
		switch {
		case p.Value.In == openapi3.ParameterInPath:
			r.SetPathValue(p.Value.Name, inPath(value))
			missing = missing || !given
		case given:
			params.Set(p.Value.Name, inPath(value))
		}
	}
	if op.at.Operation.RequestBody == nil && len(body) > 0 || missing {
		return nil, apitypes.Invalid("This chart cannot be asked again as it was given.", "ask has the fields that "+op.Operation+" takes: contract/openapi has them.")
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	r.Method, r.URL = op.Method, &url.URL{Path: "/api/v1" + op.Path, RawQuery: params.Encode()}
	r.Body, r.ContentLength = io.NopCloser(bytes.NewReader(raw)), int64(len(raw))
	if op.at.Operation.RequestBody == nil {
		r.Body, r.ContentLength = http.NoBody, 0
	}
	r.GetBody = nil // the check of the contract left the body of the other request there
	return r, nil
}

// inPath writes a value of JSON for an address: a number as it is, and not as 1e+06.
func inPath(value any) string {
	if text, ok := value.(string); ok {
		return text
	}
	raw, _ := json.Marshal(value) // it was JSON
	return string(raw)
}
