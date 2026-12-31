package imports

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/csv"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/settings"
)

type label struct {
	ID      int64
	Name    string
	Note    string
	Enabled bool
	Ranges  []string
}

// labels adds ranges to labels. In a whole file each label gets exactly the ranges of the file, and the ranges that go are free
// before another label takes them.
func (c *change) labels(ctx context.Context, list []model.ImportedLabel) error {
	if list == nil {
		return nil
	}
	have, err := all(ctx, c.tx, func(l *label) string { return model.Slug(l.Name) }, `SELECT l.id, l.name, l.note, l.disabled_at IS NULL, coalesce((SELECT array_agg(r.prefix::text ORDER BY r.prefix) FROM label_range r WHERE r.label_id = l.id), '{}')
		FROM label l WHERE l.deleted_at IS NULL`)
	if err != nil {
		return err
	}
	said, lines := map[string][]string{}, map[string]int{}
	var order []model.ImportedLabel // one for each label, with its first line
	for _, l := range list {
		slug := model.Slug(l.Label)
		if said[slug] == nil {
			order, lines[slug] = append(order, l), l.Line
		}
		said[slug] = append(said[slug], l.Prefix.String())
	}
	had := 0
	for _, l := range have {
		had += len(l.Ranges)
	}
	if c.choice.replace {
		if err := c.freeLabels(ctx, have, said, had); err != nil {
			return err
		}
	}
	for _, l := range order {
		if err := c.label(ctx, l, said[model.Slug(l.Label)], have[model.Slug(l.Label)]); err != nil {
			return err
		}
	}
	return nil
}

func (c *change) label(ctx context.Context, l model.ImportedLabel, ranges []string, old *label) error {
	in := apitypes.LabelInput{Name: l.Label, Ranges: ranges, Enabled: true}
	if old == nil {
		c.row(l.Line, l.Label, false, nil, values{"ranges": strings.Join(ranges, " ")})
		return c.try(ctx, l.Line, l.Label, func() error {
			_, _, err := c.store.Labels.CreateIn(ctx, c.tx, in)
			return err
		})
	}
	add := slices.DeleteFunc(slices.Clone(ranges), func(p string) bool { return slices.Contains(old.Ranges, p) })
	after := values{}
	if len(add) > 0 {
		after["ranges"], after["ranges added"] = strconv.Itoa(len(old.Ranges)+len(add)), strings.Join(add, " ")
	}
	c.row(l.Line, old.Name, true, values{"ranges": strconv.Itoa(len(old.Ranges))}, after)
	if len(add) == 0 {
		return nil
	}
	in.Name, in.Note, in.Enabled, in.Ranges = old.Name, old.Note, old.Enabled, append(slices.Clone(old.Ranges), add...)
	return c.try(ctx, l.Line, old.Name, func() error {
		_, err := c.store.Labels.UpdateIn(ctx, c.tx, old.ID, settings.Newest, in)
		return err
	})
}

// freeLabels takes away each range that a whole file does not give to its label, and each label that it does not name.
func (c *change) freeLabels(ctx context.Context, have map[string]*label, said map[string][]string, had int) error {
	n := 0
	for _, slug := range slices.Sorted(maps.Keys(have)) {
		l := have[slug]
		stay := slices.DeleteFunc(slices.Clone(l.Ranges), func(p string) bool { return !slices.Contains(said[slug], p) })
		if len(stay) == len(l.Ranges) && said[slug] != nil {
			continue
		}
		n += len(l.Ranges) - len(stay)
		gone := slices.DeleteFunc(slices.Clone(l.Ranges), func(p string) bool { return slices.Contains(stay, p) })
		c.removed("label "+l.Name, values{"ranges": strings.Join(gone, " ")})
		if err := c.try(ctx, 0, "label "+l.Name, func() (err error) {
			if said[slug] == nil {
				return c.store.Labels.DeleteIn(ctx, c.tx, l.ID, settings.Newest)
			}
			_, err = c.store.Labels.UpdateIn(ctx, c.tx, l.ID, settings.Newest, apitypes.LabelInput{Name: l.Name, Note: l.Note, Enabled: l.Enabled, Ranges: stay})
			return err
		}); err != nil {
			return err
		}
		l.Ranges = stay
	}
	c.tooMany(n, had, "ranges of labels")
	return nil
}

type server struct {
	ID            int64
	Name          string
	Protocol      int64
	PublicAddress string
	PublicPort    int64
	ServerAddress string
	ServerPort    int64
	SiteID        *int64
	Site          string
	From          time.Time // zero: no begin
	Source        string
	To            time.Time // zero: no end
}

func serverKey(protocol int64, public string, port int64) string {
	return fmt.Sprintf("%d/%s/%d", protocol, public, port)
}

func (s *server) input() apitypes.PublishedServerInput {
	return apitypes.PublishedServerInput{Name: s.Name, Protocol: s.Protocol, PublicAddress: s.PublicAddress, PublicPort: s.PublicPort, ServerAddress: s.ServerAddress, ServerPort: s.ServerPort, SiteId: s.SiteID, From: s.From, To: s.To}
}

// servers writes the servers behind the firewall. When a public port leads to another server now, the old mapping ends and a new
// one begins: older flows keep the older one.
func (c *change) servers(ctx context.Context, list []model.ImportedServer) error {
	if list == nil {
		return nil
	}
	have, err := all(ctx, c.tx, func(s *server) string { return serverKey(s.Protocol, s.PublicAddress, s.PublicPort) }, `SELECT p.id, p.name, p.protocol::bigint, host(p.public_address), p.public_port::bigint, host(p.server_address), p.server_port::bigint,
		p.site_id, coalesce(s.code, ''), coalesce(lower(p.valid), '0001-01-01Z'), p.source, coalesce(upper(p.valid), '0001-01-01Z') FROM published_server p LEFT JOIN site s ON s.id = p.site_id WHERE p.deleted_at IS NULL AND p.valid @> now()`)
	if err != nil {
		return err
	}
	sites, err := c.allSites(ctx, byCode)
	if err != nil {
		return err
	}
	named := map[string]bool{}
	for _, s := range list {
		key := serverKey(int64(s.Protocol), s.PublicAddress.String(), int64(s.PublicPort))
		named[key] = true
		if err := c.server(ctx, s, have[key], sites); err != nil {
			return err
		}
	}
	return c.leftOut(ctx, len(have), "published servers", func(yield func(gone) bool) {
		for key, s := range have {
			end := func(ctx context.Context, _ *settings.Tx, _, _ int64) error { return c.endServer(ctx, s, time.Now()) }
			if s.Source == c.from.kind && !named[key] && !yield(gone{"published server", s.Name, s.ID, end}) {
				return
			}
		}
	})
}

func (c *change) endServer(ctx context.Context, s *server, at time.Time) error {
	in := s.input()
	in.To = at.UTC().Truncate(time.Microsecond)
	_, err := c.store.PublishedServers.UpdateIn(ctx, c.tx, s.ID, settings.Newest, in)
	return err
}

func (c *change) server(ctx context.Context, s model.ImportedServer, old *server, sites map[string]*site) error {
	object := s.Name + " " + netip.AddrPortFrom(s.PublicAddress, s.PublicPort).String()
	want := server{Name: s.Name, Protocol: int64(s.Protocol), PublicAddress: s.PublicAddress.String(), PublicPort: int64(s.PublicPort), ServerAddress: s.ServerAddress.String(), ServerPort: int64(s.ServerPort), Site: s.Site, From: s.From}
	if s.Site != "" {
		at := sites[strings.ToUpper(s.Site)]
		if at == nil {
			c.mistake(s.Line, "site", "%q is not the code of a site", s.Site)
			return nil
		}
		want.SiteID, want.Site = &at.ID, at.Code
	}
	show := func(x *server) values {
		return values{"name": x.Name, "server": netip.AddrPortFrom(netip.MustParseAddr(x.ServerAddress), uint16(x.ServerPort)).String(), "site": x.Site}
	}
	before, after := values{}, show(&want)
	if old != nil {
		if s.Site == "" {
			want.SiteID, want.Site = old.SiteID, old.Site
		}
		before, after = differ(show(old), show(&want))
		if n := len(after); len(c.settle("published server", object, old.Source, before, after)) < n {
			after = values{} // half of a mapping is no mapping
		}
	}
	c.row(s.Line, object, old != nil, before, after)
	if len(after) == 0 {
		return nil
	}
	return c.try(ctx, s.Line, object, func() error {
		if old != nil && after["server"] == "" {
			want.From, want.To = old.From, old.To // a file knows neither
			_, err := c.store.PublishedServers.UpdateIn(ctx, c.tx, old.ID, settings.Newest, want.input())
			return err
		}
		if old != nil {
			if want.From.IsZero() || want.From.Before(old.From) {
				want.From = time.Now().UTC().Truncate(time.Microsecond)
			}
			if err := c.endServer(ctx, old, want.From); err != nil {
				return err
			}
		}
		_, _, err := c.store.PublishedServers.CreateIn(ctx, c.tx, want.input())
		return err
	})
}

// providers writes the published address lists. One that would lose too much waits: half a download looks like that.
func (c *change) providers(ctx context.Context, list []model.ImportedProvider) error {
	for _, p := range list {
		var had []netip.Prefix
		err := c.tx.QueryRow(ctx, "SELECT coalesce((SELECT prefixes FROM provider WHERE slug = $1 AND deleted_at IS NULL), '{}')", model.Slug(p.Name)).Scan(&had)
		if err != nil {
			return err
		}
		now, texts := make(map[netip.Prefix]bool, len(p.Prefixes)), make([]string, 0, len(p.Prefixes))
		for _, x := range p.Prefixes {
			if !now[x] {
				now[x], texts = true, append(texts, x.String())
			}
		}
		lost := 0
		for _, x := range had {
			if !now[x] {
				lost++
			}
		}
		before, after := differ(values{"ranges": strconv.Itoa(len(had))}, values{"ranges": strconv.Itoa(len(now))})
		if added := len(now) - len(had) + lost; added+lost > 0 {
			after["ranges added"], after["ranges removed"] = strconv.Itoa(added), strconv.Itoa(lost)
		}
		c.row(0, p.Name, len(had) > 0, before, after)
		c.tooMany(lost, len(had), "ranges of "+p.Name)
		if err := c.try(ctx, 0, p.Name, func() error {
			_, err := c.tx.PutProvider(ctx, c.from.source, p.Name, texts)
			return err
		}); err != nil {
			return err
		}
	}
	return nil
}

// asPrefix begins the name of the AS data beside the published settings. The rest comes from its content: the collector reads the
// data again only when the settings name another file.
const asPrefix = "as-data-"

// asData writes the file that the collector reads, and the names for the pages. A full table has over a million rows, so the plan
// has only their number.
func (c *change) asData(ctx context.Context, list []model.ASRange, folder string) error {
	if len(list) == 0 {
		return nil
	}
	var b bytes.Buffer
	w := csv.NewWriter(&b)
	_ = w.Write(model.CSVColumns["as-data"]) // a Buffer takes everything
	names := map[uint32]string{}
	for _, r := range list {
		_ = w.Write([]string{r.Prefix.String(), strconv.FormatUint(uint64(r.AS), 10), r.Name})
		if r.Name != "" {
			names[r.AS] = r.Name
		}
	}
	if w.Flush(); w.Error() != nil {
		return w.Error()
	}
	file := fmt.Sprintf("%s%x.csv", asPrefix, sha256.Sum256(b.Bytes()))
	var old string
	if err := c.tx.QueryRow(ctx, "SELECT coalesce((SELECT value #>> '{}' FROM setting WHERE name = 'as-file'), '')").Scan(&old); err != nil {
		return err
	}
	if old == file {
		c.plan.Same++
		return nil
	}
	before, err := asRanges(folder, old)
	if err != nil {
		return err
	}
	c.row(0, "AS data", old != "", values{"ranges": strconv.Itoa(before)}, values{"ranges": strconv.Itoa(len(list)), "names": strconv.Itoa(len(names))})
	c.tooMany(before-len(list), before, "ranges of the AS data")
	if c.dry {
		return nil
	}
	if err := model.WriteFile(filepath.Join(folder, file), b.Bytes(), 0o640); err != nil {
		return fmt.Errorf("the AS data cannot be written: %w", err)
	}
	if err := forgetAS(folder, file, old); err != nil {
		return err
	}
	if _, err := c.tx.Exec(ctx, "DELETE FROM as_name"); err != nil {
		return err
	}
	numbers := slices.Sorted(maps.Keys(names))
	if _, err := c.tx.CopyFrom(ctx, pgx.Identifier{"as_name"}, []string{"asn", "name"}, pgx.CopyFromSlice(len(numbers), func(i int) ([]any, error) {
		return []any{int64(numbers[i]), names[numbers[i]]}, nil
	})); err != nil {
		return err
	}
	return c.tx.SetASFile(ctx, file)
}

// asRanges counts the ranges of the AS data in use. Without the file the collector has none either.
func asRanges(folder, file string) (int, error) {
	content, err := os.ReadFile(filepath.Join(folder, file))
	if file == "" || errors.Is(err, fs.ErrNotExist) {
		return 0, nil
	}
	return max(0, bytes.Count(content, []byte("\n"))-1), err // the first line names the columns
}

// forgetAS removes the AS data that no settings name: neither the new ones nor those that the collector uses now.
func forgetAS(folder, file, old string) error {
	files, err := filepath.Glob(filepath.Join(folder, asPrefix+"*.csv"))
	if err != nil {
		return err
	}
	for _, path := range files {
		if name := filepath.Base(path); name != file && name != old {
			if err := os.Remove(filepath.Join(folder, asPrefix+strings.TrimPrefix(name, asPrefix))); err != nil {
				return err
			}
		}
	}
	return nil
}
