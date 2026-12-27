package imports

import (
	"cmp"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/audit"
	"github.com/robert-patrick-texas/flo/internal/jobs"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/settings"
)

const (
	readLimit = 10 * time.Minute // for all that one run of a source reads
	maxAnswer = 256 << 20        // of one answer of another tool
)

// plainNumbers writes a role and a kind of site as numbers. Their words have none for "not said".
var plainNumbers = json.JoinOptions(
	json.WithMarshalers(json.JoinMarshalers(
		json.MarshalToFunc(func(e *jsontext.Encoder, r model.Role) error { return e.WriteToken(jsontext.Uint(uint64(r))) }),
		json.MarshalToFunc(func(e *jsontext.Encoder, k model.SiteKind) error { return e.WriteToken(jsontext.Uint(uint64(k))) }))),
	json.WithUnmarshalers(json.JoinUnmarshalers(
		json.UnmarshalFromFunc(func(d *jsontext.Decoder, r *model.Role) error { return number8(d, (*uint8)(r)) }),
		json.UnmarshalFromFunc(func(d *jsontext.Decoder, k *model.SiteKind) error { return number8(d, (*uint8)(k)) }))))

func number8(d *jsontext.Decoder, to *uint8) error {
	t, err := d.ReadToken()
	if err != nil {
		return err
	}
	n, err := t.Uint()
	*to = uint8(n)
	return err
}

// Run starts a run of a source now, and gives the ID of the job. With hold a person applies what it finds.
func (i *Imports) Run(ctx context.Context, who audit.Actor, id int64, hold bool) (int64, error) {
	if err := settings.Check(who.Viewer, "runSource"); err != nil {
		return 0, err
	}
	var job int64
	_, err := i.o.Store.Change(ctx, who, false, func(ctx context.Context, tx *settings.Tx) error {
		var kind string
		err := tx.QueryRow(ctx, "SELECT kind FROM source WHERE id = $1 AND deleted_at IS NULL", id).Scan(&kind)
		if errors.Is(err, pgx.ErrNoRows) {
			return apitypes.NotFound("source")
		}
		if err == nil && kind == "csv" {
			return apitypes.NotPossible("This source is what people and CSV files say, so there is nothing to read.", "Import a file.")
		}
		if err == nil {
			job, err = tx.Enqueue(ctx, readJob, map[string]any{"source": id, "hold": hold}, fmt.Sprint(id))
		}
		if err == nil { // one that waits already gets the wish of this person
			_, err = tx.Exec(ctx, "UPDATE job SET input = jsonb_build_object('source', $2::bigint, 'hold', $3::boolean) WHERE id = $1 AND state = 'waiting'", job, id, hold)
		}
		return err
	})
	return job, err
}

// readSource is the job of one run: it reads, plans, and applies what is routine. What is not waits as an import.
func (i *Imports) readSource(ctx context.Context, input []byte, progress func(float64)) (any, error) {
	var in struct {
		Source int64 `json:"source"`
		Hold   *bool `json:"hold"` // what a person said. nil: the clock began this run
	}
	if err := json.Unmarshal(input, &in); err != nil {
		return nil, err
	}
	s, err := i.source(ctx, in.Source)
	if err != nil {
		return nil, i.ran(ctx, in.Source, false, "", err)
	}
	limited, stop := context.WithTimeout(ctx, readLimit)
	defer stop()
	said, err := i.ask(limited, s)
	if err != nil {
		return nil, i.ran(ctx, s.ID, false, "", fmt.Errorf("%s was not read, and what it said last stays in use: %w", s.Name, err))
	}
	progress(0.5)
	hold, err := i.holds(ctx, s.ID, in.Hold)
	if err != nil {
		return nil, i.ran(ctx, s.ID, false, "", err)
	}
	text, good, err := i.apart(ctx, s, said, hold)
	if err = i.ran(ctx, s.ID, good, said.warning, err); err != nil {
		return nil, err
	}
	return jobs.Result{Summary: strings.TrimSpace(text + " " + said.warning)}, nil
}

// holds says whether a run only shows what it finds. While a plan waits that a person asked to look at, the runs of the clock apply
// nothing either.
func (i *Imports) holds(ctx context.Context, source int64, wish *bool) (hold bool, err error) {
	if wish != nil {
		return *wish, nil
	}
	err = i.o.DB.QueryRow(ctx, "SELECT EXISTS (SELECT FROM import WHERE source_id = $1 AND kind = $2 AND state = 'planned' AND hold)", source, sourceRun).Scan(&hold)
	return hold, err
}

// stored is what a source said, for as long as it waits for an admin.
type stored struct {
	Import   *model.Import
	Replaces map[string]string
	Notes    []string
	warning  string
}

func (s *stored) data() *data {
	d := dataOf(s.Import)
	d.replaces, d.notes = s.Replaces, s.Notes
	return d
}

func (i *Imports) ask(ctx context.Context, s *Source) (*stored, error) {
	r, err := i.reader(*s)
	if err != nil {
		return nil, err
	}
	d, err := r.read(ctx)
	if err != nil {
		return nil, err
	}
	return &stored{Import: &d.Import, Replaces: d.replaces, Notes: d.notes, warning: d.warning}, nil
}

// reader reads one source.
type reader interface {
	read(context.Context) (*data, error)
}

// other is a reader of another package.
type other struct{ model.Importer }

func (o other) read(ctx context.Context) (*data, error) {
	in, err := o.ReadSource(ctx)
	if err != nil {
		return nil, err
	}
	return &data{Import: *in}, nil
}

func (i *Imports) reader(s Source) (reader, error) {
	switch s.Kind {
	case hirdirKind:
		return i.hirdir(s)
	case vakrKind:
		return i.vakr(s)
	}
	from := i.o.Sources[s.Kind]
	if from == nil {
		return nil, apitypes.NotPossible("flo reads no source of the kind "+s.Kind+" by itself.", "Import its file instead.")
	}
	in, err := from(s)
	return other{in}, err
}

func (i *Imports) source(ctx context.Context, id int64) (*Source, error) {
	s := &Source{ID: id}
	var sealed, options []byte
	err := i.o.DB.QueryRow(ctx, "SELECT kind, name, address, coalesce(user_name, ''), options, secrets FROM source WHERE id = $1 AND deleted_at IS NULL", id).Scan(&s.Kind, &s.Name, &s.Address, &s.User, &options, &sealed)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, apitypes.NotFound("source")
	}
	if err == nil {
		err = json.Unmarshal(options, &s.Options)
	}
	if err != nil || sealed == nil {
		return s, err
	}
	if i.o.Opener == nil {
		return nil, fmt.Errorf("the secret of %s cannot be opened: %w", s.Name, cmp.Or(i.o.OpenErr, errors.New("this program has no key")))
	}
	if s.Secret, err = settings.OpenSource(i.o.Opener, sealed); err != nil {
		return nil, fmt.Errorf("the source %s: %w", s.Name, err)
	}
	return s, nil
}

// ran notes how a run ended. good: what the source says is in use now. The page of the source shows a warning in the place of an error.
// It gives back the error of the run.
func (i *Imports) ran(ctx context.Context, id int64, good bool, warning string, failed error) error {
	text := warning
	if failed != nil {
		text = strings.ToValidUTF8(strings.ReplaceAll(failed.Error(), "\x00", ""), "")
		text = text[:min(len(text), 1000)]
	}
	_, err := i.o.DB.Exec(context.WithoutCancel(ctx), "UPDATE source SET last_run_at = now(), last_good_at = CASE WHEN $2 THEN now() ELSE last_good_at END, last_error = nullif($3, '') WHERE id = $1", id, good, strings.ToValidUTF8(text, ""))
	return cmp.Or(failed, err)
}

// apart takes the interfaces of vakr by themselves: a new pair waits for a person, and the names of the routers that are paired already
// do not. A person who wants to look first gets one plan with both.
func (i *Imports) apart(ctx context.Context, s *Source, said *stored, hold bool) (text string, good bool, err error) {
	if s.Kind != vakrKind || len(said.Import.Routers) == 0 || hold {
		return i.take(ctx, s, said, hold)
	}
	ports := &stored{Import: &model.Import{Interfaces: said.Import.Interfaces}}
	text, good, err = i.take(ctx, s, ports, hold)
	said.warning = strings.TrimSpace(said.warning + " " + ports.warning)
	if err != nil {
		return text, good, err
	}
	pairs, _, err := i.take(ctx, s, &stored{Import: &model.Import{Routers: said.Import.Routers}, Notes: said.Notes}, hold)
	return text + " " + pairs, good, err
}

// take plans what a source said. good says that it is in use now.
func (i *Imports) take(ctx context.Context, s *Source, said *stored, hold bool) (text string, good bool, err error) {
	from := origin{source: s.ID, kind: s.Kind, name: s.Name}
	d := said.data()
	plan, _, err := i.run(ctx, audit.System, from, choice{}, d, true, nil)
	if err != nil {
		return "", false, err
	}
	said.warning = strings.TrimSpace(said.warning + " " + strings.Join(d.leftBehind[:min(len(d.leftBehind), maxNamed)], " "))
	numbers := fmt.Sprintf("%s: %d to add, %d to change, %d to remove, %d the same.", s.Name, plan.Added, plan.Changed, plan.Removed, plan.Same)
	content, state := []byte(nil), "planned"
	switch {
	case len(plan.Mistakes) > 0:
		state = "refused"
	case plan.Added+plan.Changed+plan.Removed == 0 && plan.Effect.NeedsApproval == "":
		// The remarks and the conflicts of this run are new all the same.
		_, _, err := i.run(ctx, audit.System, from, choice{}, d, false, nil)
		return numbers, err == nil, err
	case !hold && plan.Effect.NeedsApproval == "":
		return i.publish(ctx, s, from, d)
	default:
		if hold && plan.Effect.NeedsApproval == "" {
			plan.Effect.NeedsApproval = "A person asked to look first."
		}
		if content, err = json.Marshal(said, plainNumbers); err != nil {
			return "", false, err
		}
		if len(content) > maxAnswer {
			return "", false, apitypes.NotPossible("What "+s.Name+" says is too large to wait for an admin.", "Run it with a smaller part of its data.")
		}
	}
	if err := i.wait(ctx, s, state, plan, content, hold); err != nil {
		return "", false, err
	}
	if state == "refused" {
		m := plan.Mistakes[0]
		return "", false, apitypes.NotPossible(fmt.Sprintf("%s says %d things that flo cannot take. The first: %s %s", s.Name, len(plan.Mistakes), m.Field, m.Message), "Correct it there, or look at the import.")
	}
	return numbers + " It waits for an admin. " + plan.Effect.NeedsApproval, false, nil
}

// publish applies a routine run.
func (i *Imports) publish(ctx context.Context, s *Source, from origin, d *data) (string, bool, error) {
	var id int64
	plan, p, err := i.run(ctx, audit.System, from, choice{}, d, false, func(ctx context.Context, tx *settings.Tx) error {
		return tx.QueryRow(ctx, "INSERT INTO import (kind, source_id, name, state, applied_at) VALUES ($1, $2, $3, 'applied', now()) RETURNING id", sourceRun, s.ID, s.Name).Scan(&id)
	})
	if err != nil {
		return "", false, err
	}
	if len(plan.Mistakes) > 0 {
		return "", false, jobs.Again(errors.New("the settings changed while "+s.Name+" was read"), time.Minute)
	}
	return fmt.Sprintf("%s: %d added, %d changed, %d removed.", s.Name, plan.Added, plan.Changed, plan.Removed), true, i.done(ctx, id, plan, p.Version)
}

// wait keeps a plan for an admin. The one of an earlier run is out of date then. The same plan again is no news.
func (i *Imports) wait(ctx context.Context, s *Source, state string, plan *apitypes.ImportPlan, content []byte, hold bool) error {
	raw, err := json.Marshal(plan, json.Deterministic(true))
	if err != nil {
		return err
	}
	return pgx.BeginFunc(ctx, i.o.DB, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE import SET at = now(), content = $4, hold = $6 WHERE id = (SELECT max(id) FROM import WHERE source_id = $1 AND kind = $5) AND state = $2 AND plan = $3::jsonb`, s.ID, state, raw, content, sourceRun, hold)
		if err != nil || tag.RowsAffected() > 0 {
			return err
		}
		if _, err := tx.Exec(ctx, "UPDATE import SET state = 'dropped', content = NULL WHERE source_id = $1 AND kind = $2 AND state = 'planned'", s.ID, sourceRun); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, "INSERT INTO import (kind, source_id, name, state, plan, needs_approval, content, hold) VALUES ($1, $2, $3, $4, $5, nullif($6, ''), $7, $8)", sourceRun, s.ID, s.Name, state, raw, plan.Effect.NeedsApproval, content, hold)
		return err
	})
}

// caller asks another tool of the enterprise over HTTP. It never uses network.https_proxy, which is for what leaves the server.
type caller struct {
	http  *http.Client
	base  *url.URL
	token string
}

func (i *Imports) caller(s Source) (*caller, error) {
	base, err := url.Parse(s.Address)
	if err != nil || base.Host == "" {
		return nil, apitypes.NotPossible("The address of "+s.Name+" is not a URL.", "Give one such as https://tool.example.com.")
	}
	if s.Secret != "" && base.Scheme != "https" && base.Hostname() != "127.0.0.1" && base.Hostname() != "::1" && base.Hostname() != "localhost" {
		return nil, apitypes.NotPossible("The address of "+s.Name+" begins with http, so everybody on the way could read its token.", "Give an https address.")
	}
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.Proxy = nil
	if i.o.CAFile != "" {
		pem, err := os.ReadFile(i.o.CAFile)
		if err != nil {
			return nil, fmt.Errorf("the certificate of network.ca_file cannot be read: %w", err)
		}
		pool, err := x509.SystemCertPool()
		if err != nil {
			return nil, err
		}
		if !pool.AppendCertsFromPEM(pem) {
			return nil, fmt.Errorf("%s holds no certificate: look at network.ca_file", i.o.CAFile)
		}
		t.TLSClientConfig = &tls.Config{RootCAs: pool}
	}
	return &caller{base: base, token: s.Secret, http: &http.Client{Transport: t, Timeout: 2 * time.Minute, CheckRedirect: func(r *http.Request, via []*http.Request) error {
		if r.URL.Host != base.Host || r.URL.Scheme != base.Scheme || len(via) > 3 {
			return errors.New("it sends flo to another address, and the token goes to no other")
		}
		return nil
	}}}, nil
}

// get reads one answer. path is added to the address of the source, and query to its own.
func (c *caller) get(ctx context.Context, path string, query url.Values) ([]byte, error) {
	u := *c.base
	u.Path = strings.TrimSuffix(u.Path, "/") + path
	if query != nil {
		all := u.Query()
		for k, v := range query {
			all[k] = v
		}
		u.RawQuery = all.Encode()
	}
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	r.Header.Set("Accept", "application/json")
	r.Header.Set("User-Agent", "flo")
	if c.token != "" {
		r.Header.Set("Authorization", "Bearer "+c.token)
	}
	answer, err := c.http.Do(r)
	if err != nil {
		return nil, fmt.Errorf("%s does not answer: %w", c.base.Host, err)
	}
	defer answer.Body.Close()
	switch answer.StatusCode {
	case http.StatusOK:
	case http.StatusUnauthorized, http.StatusForbidden:
		return nil, apitypes.NotPossible(fmt.Sprintf("%s refuses the token of flo (%d).", c.base.Host, answer.StatusCode), "It may have ended. Make a new one there, and put it in the source.")
	default:
		return nil, refusal{fmt.Errorf("%s answers %s to %s", c.base.Host, answer.Status, u.Path)}
	}
	return whole(answer.Body, "the answer of "+c.base.Host)
}

// whole reads everything, or says that it is too much: a part of it would look like a damaged file.
func whole(from io.Reader, what string) ([]byte, error) {
	body, err := io.ReadAll(io.LimitReader(from, maxAnswer+1))
	if err != nil {
		return nil, fmt.Errorf("%s broke off: %w", what, err)
	}
	if len(body) > maxAnswer {
		return nil, fmt.Errorf("%s has more than %d MB", what, maxAnswer>>20)
	}
	return body, nil
}

// refusal is an answer that says no to one question. The next one may get what it asks for.
type refusal struct{ error }
