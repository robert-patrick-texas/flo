package settings

import (
	"bytes"
	"context"
	"io"
	"net"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
)

// breaking is a connection to PostgreSQL that breaks at a COMMIT. late: PostgreSQL has got it, and its answer is lost.
type breaking struct {
	net.Conn
	armed *atomic.Bool
	late  bool
	gone  bool
}

func (c *breaking) Write(p []byte) (int, error) {
	if bytes.Contains(p, []byte("commit")) && c.armed.CompareAndSwap(true, false) {
		if c.gone = true; !c.late {
			return 0, io.ErrClosedPipe
		}
	}
	return c.Conn.Write(p)
}

func (c *breaking) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p) // so it waits until PostgreSQL has done it
	if c.gone {
		return 0, io.ErrUnexpectedEOF
	}
	return n, err
}

// another gives the same store with connections of its own.
func (b *bench) another(change func(*pgxpool.Config)) *Store {
	b.t.Helper()
	c := b.db.Config().Copy()
	change(c)
	pool, err := pgxpool.NewWithConfig(b.ctx, c)
	must(b.t, err)
	b.t.Cleanup(pool.Close)
	return New(pool, b.o)
}

// The connection breaks at the COMMIT. flo looks how the change ended, and never says that a saved one was not saved.
func TestTheAnswerToTheCommitIsLost(t *testing.T) {
	b := newBench(t)
	b.site("S01")
	for code, late := range map[string]bool{"S02": true, "S03": false} {
		armed, away := new(atomic.Bool), new(atomic.Bool)
		s := b.another(func(c *pgxpool.Config) {
			dial := c.ConnConfig.DialFunc
			c.ConnConfig.DialFunc = func(ctx context.Context, network, address string) (net.Conn, error) {
				if away.Load() {
					return nil, io.ErrClosedPipe
				}
				conn, err := dial(ctx, network, address)
				return &breaking{Conn: conn, armed: armed, late: late}, err
			}
		})
		add := func(code string, gone bool) error {
			_, err := s.Change(b.ctx, b.admin, false, func(ctx context.Context, tx *Tx) error {
				armed.Store(true)
				away.Store(gone)
				_, _, err := s.Sites.CreateIn(ctx, tx, apitypes.SiteInput{Code: code, Name: "Example", Kind: "field", Enabled: true})
				return err
			})
			return err
		}
		err := add(code, false)
		if there := b.count("SELECT count(*) FROM site WHERE code = $1", code) == 1; there != late || (err == nil) != late {
			t.Errorf("%s was saved: %v, and the person is told: %v", code, there, err)
		}
		if err == nil && s.Current().Version != b.published().Version {
			t.Errorf("this program uses version %d, and the file has %d", s.Current().Version, b.published().Version)
		}
		onlySaved := func() {
			t.Helper()
			if file, saved := int(b.published().Version), b.count("SELECT max(version) FROM settings_version"); file > saved {
				t.Errorf("the collector gets version %d, and only %d is saved: it would count flows by settings that nobody has", file, saved)
			}
		}
		onlySaved()
		_, err = b.Finish(b.ctx)
		must(t, err)
		if err = add(code+"X", true); codeOf(err) != "database_away" || !strings.Contains(err.Error(), "not known") { // PostgreSQL does not come back
			t.Errorf("nobody can know how it ended, and the person is told: %v", err)
		}
		onlySaved()
		_, err = b.Finish(b.ctx)
		must(t, err)
	}
}

// A PostgreSQL that takes no changes, such as a standby after a failover, still opens dashboards and links.
func TestReadingNeedsNoWriting(t *testing.T) {
	b := newBench(t)
	must(t, b.RenewDashboards(b.ctx))
	link, err := b.CreateShare(b.ctx, b.operator, 0, apitypes.ShareInput{Page: "/explore"})
	must(t, err)
	page, err := b.Dashboards.List(b.ctx, b.readOnly, Filter{})
	must(t, err)
	s := b.another(func(c *pgxpool.Config) {
		c.AfterConnect = func(ctx context.Context, conn *pgx.Conn) error {
			_, err := conn.Exec(ctx, "SET default_transaction_read_only = on")
			return err
		}
	})
	if _, err := s.OpenShare(b.ctx, b.readOnly, link.Code); err != nil {
		t.Errorf("a link: %v", err)
	}
	if _, err := s.OpenDashboard(b.ctx, b.readOnly, page.Items[0].Id); err != nil {
		t.Errorf("a dashboard: %v", err)
	}
}
