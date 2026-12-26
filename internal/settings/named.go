package settings

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/audit"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/secret"
)

// The table setting has the choices that an admin makes on a page and not in /etc/flo. Each has a name here.
const (
	rankingName  = "ranking"
	linksName    = "tool-links"
	channelsName = "alert-channels"
	asFileName   = "as-file"
	demoName     = "demo"
)

var fileName = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]*$`)

// named reads a choice and its revision. One that nobody made has the revision 0, and v stays as it was.
func named(ctx context.Context, db querier, name string, v any) (revision int64, err error) {
	var raw []byte
	err = db.QueryRow(ctx, "SELECT value, revision FROM setting WHERE name = $1", name).Scan(&raw, &revision)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	return revision, json.Unmarshal(raw, v)
}

func (tx *Tx) put(ctx context.Context, name string, v any) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO setting (name, value, updated_by) VALUES ($1, $2, $3)
		ON CONFLICT (name) DO UPDATE SET value = EXCLUDED.value, revision = setting.revision + 1, updated_at = now(), updated_by = EXCLUDED.updated_by`, name, raw, tx.Who.ID())
	return err
}

// change writes a choice that a person changed. old and new go to the audit, so they hold no secret.
func (tx *Tx) change(ctx context.Context, name string, has, revision int64, stored, old, new any) error {
	if has != revision {
		return wrongRevision("page")
	}
	if err := tx.put(ctx, name, stored); err != nil {
		return err
	}
	before, err := fieldsOf(old)
	if err != nil {
		return err
	}
	after, err := fieldsOf(new)
	if err != nil {
		return err
	}
	delete(before, "revision")
	delete(after, "revision")
	b, a := audit.Diff(before, after)
	return audit.Write(ctx, tx, audit.Entry{Who: tx.Who, Action: audit.Changed, Kind: name, Name: strings.ReplaceAll(name, "-", " "), Before: b, After: a})
}

// defaultRanking is that of docs/design/addresses.md, with the sources that the pilot reads.
func defaultRanking() apitypes.Ranking {
	return apitypes.Ranking{Addresses: []string{"csv", "infoblox", "hirdir"}, Routers: []string{"csv", "hirdir", "vakr"}, PublishedServers: []string{"csv", "palo-alto", "infoblox"}}
}

func ranking(ctx context.Context, db querier) (*apitypes.Ranking, error) {
	r := defaultRanking()
	revision, err := named(ctx, db, rankingName, &r)
	r.Revision = revision
	return &r, err
}

// Ranking gives the order of the sources, highest first.
func (s *Store) Ranking(ctx context.Context, who audit.Actor) (*apitypes.Ranking, error) {
	if err := Check(who.Viewer, "getRanking"); err != nil {
		return nil, err
	}
	return ranking(ctx, s.db)
}

// SetRanking changes the order. It can give thousands of ranges another site, so look at the dry run first.
func (s *Store) SetRanking(ctx context.Context, who audit.Actor, in apitypes.Ranking, dry bool) (*Preview, error) {
	if err := Check(who.Viewer, "setRanking"); err != nil {
		return nil, err
	}
	return s.Change(ctx, who, dry, func(ctx context.Context, tx *Tx) error {
		var m mistakes
		usual := defaultRanking()
		for _, x := range []struct {
			field     string
			got, want []string
		}{{"addresses", in.Addresses, usual.Addresses}, {"routers", in.Routers, usual.Routers}, {"published_servers", in.PublishedServers, usual.PublishedServers}} {
			if len(x.got) == 0 || x.got[0] != "csv" {
				m.add(x.field, "begins with csv: it always comes first")
			}
			got, want := slices.Clone(x.got), slices.Clone(x.want)
			slices.Sort(got)
			slices.Sort(want)
			if !slices.Equal(got, want) {
				m.add(x.field, "holds each of these once: %s", strings.Join(x.want, ", "))
			}
		}
		if err := m.problem(); err != nil {
			return err
		}
		old, err := ranking(ctx, tx)
		if err != nil {
			return err
		}
		tx.publish = true
		tx.Say("The order of the sources changes.")
		revision := in.Revision
		in.Revision = 0
		return tx.change(ctx, rankingName, old.Revision, revision, in, old, in)
	})
}

// ToolLinks gives the links to the other tools.
func (s *Store) ToolLinks(ctx context.Context) (*apitypes.ToolLinks, error) {
	l := new(apitypes.ToolLinks)
	revision, err := named(ctx, s.db, linksName, l)
	l.Revision = revision
	return l, err
}

// SetToolLinks changes them. in.Revision is the one that the person began with.
func (s *Store) SetToolLinks(ctx context.Context, who audit.Actor, in apitypes.ToolLinks) (*apitypes.ToolLinks, error) {
	if err := Check(who.Viewer, "setToolLinks"); err != nil {
		return nil, err
	}
	var m mistakes
	if err := m.within(&in); err != nil {
		return nil, err
	}
	m.link("hirdir_router", in.HirdirRouter, false)
	m.link("hirdir_site", in.HirdirSite, false)
	m.link("sunstone_site", in.SunstoneSite, false)
	m.link("vakr_router", in.VakrRouter, false)
	m.link("vakr_interface", in.VakrInterface, false)
	if err := m.problem(); err != nil {
		return nil, err
	}
	old, err := s.ToolLinks(ctx)
	if err != nil {
		return nil, err
	}
	_, err = s.Change(ctx, who, false, func(ctx context.Context, tx *Tx) error {
		has, err := named(ctx, tx, linksName, new(apitypes.ToolLinks))
		if err != nil {
			return err
		}
		revision := in.Revision
		in.Revision = 0
		return tx.change(ctx, linksName, has, revision, in, old, in)
	})
	if err != nil {
		return nil, err
	}
	return s.ToolLinks(ctx)
}

// Channels is where alerts go, as stored. The sealed parts open for flo-worker only.
type Channels struct {
	apitypes.AlertChannels
	SealedURL    []byte `json:"sealed_url,omitempty"`
	SealedSecret []byte `json:"sealed_secret,omitempty"`
}

const webhookUse = "webhook"

// Webhook opens the address and the key of the webhook.
func (c *Channels) Webhook(o *secret.Opener) (address, key string, err error) {
	if len(c.SealedURL) == 0 {
		return "", "", nil
	}
	a, err := o.Open(webhookUse, c.SealedURL)
	if err != nil || len(c.SealedSecret) == 0 {
		return string(a), "", err
	}
	k, err := o.Open(webhookUse, c.SealedSecret)
	return string(a), string(k), err
}

// Channels reads where alerts go. Without a choice, nothing is sent.
func (s *Store) Channels(ctx context.Context) (*Channels, error) { return channels(ctx, s.db) }

func channels(ctx context.Context, db querier) (*Channels, error) {
	c := &Channels{AlertChannels: apitypes.AlertChannels{PerHour: 60}}
	revision, err := named(ctx, db, channelsName, c)
	c.Revision = revision
	c.HasWebhookSecret = len(c.SealedSecret) > 0
	return c, err
}

// SetChannels changes where alerts go. An address or a key that is not given stays as it is.
func (s *Store) SetChannels(ctx context.Context, who audit.Actor, in apitypes.AlertChannels) (*Channels, error) {
	if err := Check(who.Viewer, "setAlertChannels"); err != nil {
		return nil, err
	}
	var m mistakes
	if err := m.within(&in); err != nil {
		return nil, err
	}
	_, err := s.Change(ctx, who, false, func(ctx context.Context, tx *Tx) error {
		old, err := channels(ctx, tx)
		if err != nil {
			return err
		}
		next := *old
		next.WebhookEnabled, next.SyslogEnabled, next.SyslogAddress, next.PerHour, next.Revision, next.LastError = in.WebhookEnabled, in.SyslogEnabled, in.SyslogAddress, in.PerHour, 0, ""
		if err := s.checkChannels(&next, in); err != nil {
			return err
		}
		shown := next.AlertChannels
		if in.WebhookUrl+in.WebhookSecret != "" {
			shown.WebhookSecret = "a new one"
		}
		return tx.change(ctx, channelsName, old.Revision, in.Revision, next, old.AlertChannels, shown)
	})
	if err != nil {
		return nil, err
	}
	return s.Channels(ctx)
}

func (s *Store) checkChannels(next *Channels, in apitypes.AlertChannels) (err error) {
	var m mistakes
	if in.WebhookUrl != "" {
		u, perr := url.Parse(in.WebhookUrl)
		if perr != nil || u.Scheme != "https" && u.Scheme != "http" || u.Host == "" {
			m.add("webhook_url", "is not an address such as https://chat.example.com/hook")
		} else {
			next.WebhookHost = u.Hostname()
			if next.SealedURL, err = s.seal(webhookUse, []byte(in.WebhookUrl)); err != nil {
				return err
			}
		}
	}
	if in.WebhookSecret != "" {
		if next.SealedSecret, err = s.seal(webhookUse, []byte(in.WebhookSecret)); err != nil {
			return err
		}
	}
	next.WebhookUrl, next.WebhookSecret, next.HasWebhookSecret = "", "", len(next.SealedSecret) > 0
	if in.WebhookEnabled && len(next.SealedURL) == 0 && len(m) == 0 {
		m.add("webhook_url", "is missing")
	}
	if in.SyslogEnabled || in.SyslogAddress != "" {
		u, perr := url.Parse(in.SyslogAddress)
		if perr != nil || u.Scheme != "udp" && u.Scheme != "tcp" || u.Port() == "" {
			m.add("syslog_address", "is not an address such as udp://syslog.example.com:514")
		}
	}
	return m.problem()
}

// SetASFile names the AS data in the folder of the published settings, or "" for none. The worker writes that file first.
func (tx *Tx) SetASFile(ctx context.Context, name string) error {
	if name != "" && !fileName.MatchString(name) {
		return apitypes.NotPossible("The name of the AS data is not a plain file name.", "Write it beside "+model.SettingsFile+".")
	}
	var old string
	if _, err := named(ctx, tx, asFileName, &old); err != nil || old == name {
		return err
	}
	tx.publish = true
	tx.sayFirst("The names of the AS numbers come from another file.")
	if err := tx.put(ctx, asFileName, name); err != nil {
		return err
	}
	return audit.Write(ctx, tx, audit.Entry{Who: tx.Who, Action: audit.Changed, Kind: asFileName, Name: "AS data", Before: map[string]any{"file": old}, After: map[string]any{"file": name}})
}

// Demo says whether the pages show the demo network.
func (s *Store) Demo(ctx context.Context) (on bool, err error) {
	_, err = named(ctx, s.db, demoName, &on)
	return on, err
}

// SetDemo switches between the demo network and the real one.
func (s *Store) SetDemo(ctx context.Context, who audit.Actor, on bool) error {
	if err := Check(who.Viewer, "setDemo"); err != nil {
		return err
	}
	_, err := s.Change(ctx, who, false, func(ctx context.Context, tx *Tx) error {
		if err := tx.put(ctx, demoName, on); err != nil {
			return err
		}
		return audit.Write(ctx, tx, audit.Entry{Who: who, Action: audit.Changed, Kind: demoName, Name: "demo network", After: map[string]any{"shown": on}})
	})
	return err
}
