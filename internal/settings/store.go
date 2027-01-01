// Package settings keeps everything that people define, in PostgreSQL, and publishes the part that the collector and
// the query layer need as one file with a version. Each change is checked, logged and published in one transaction
// under one lock, so versions never cross. A dry run does the same and keeps nothing.
//
// Each kind of thing is a Set: Labels, Sites, Routers. Change takes several changes at once, for an import.
package settings

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"path/filepath"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/secret"
)

// Options is what a Store needs.
type Options struct {
	Directory string               // settings.directory
	Sealer    *secret.Sealer       // nil: a secret is refused, with the reason
	Keep      func() time.Duration // how long an ended range stays: retention.hour_days, or longer
	Zone      *time.Location       // time.zone: the last day of a range ends at its midnight. nil: UTC
}

// Store is safe for several goroutines.
type Store struct {
	db      *pgxpool.Pool
	o       Options
	current atomic.Pointer[model.Settings]
	views   *views // of the settings in force
	servers serverCache

	Regions           *Set[apitypes.RegionInput, apitypes.Region]
	Sites             *Set[apitypes.SiteInput, apitypes.Site]
	Locations         *Set[apitypes.LocationInput, apitypes.Location]
	Organizations     *Set[apitypes.OrganizationInput, apitypes.Organization]
	Routers           *Set[apitypes.RouterInput, apitypes.Router]
	Interfaces        *Set[apitypes.InterfaceInput, apitypes.Interface]
	Circuits          *Set[apitypes.CircuitInput, apitypes.Circuit]
	Credentials       *Set[apitypes.SnmpCredentialInput, apitypes.SnmpCredential]
	Labels            *Set[apitypes.LabelInput, apitypes.Label]
	Groups            *Set[apitypes.GroupInput, apitypes.Group]
	Categories        *Set[apitypes.CategoryInput, apitypes.Category]
	Tags              *Set[apitypes.TagInput, apitypes.Tag]
	Providers         *Set[apitypes.ProviderInput, apitypes.Provider]
	Entries           *Set[apitypes.RangeEntryInput, apitypes.RangeEntry]
	Watched           *Set[apitypes.WatchRangeInput, apitypes.WatchRange]
	EnterpriseServers *Set[apitypes.EnterpriseServerInput, apitypes.EnterpriseServer]
	PublishedServers  *Set[apitypes.PublishedServerInput, apitypes.PublishedServer] // imports write them. A person changes a public address with its server
	GivenNames        *Set[apitypes.HostNameInput, apitypes.HostName]               // creates, changes and deletes one
	Names             *Set[apitypes.HostNameInput, apitypes.HostName]               // lists these and the looked-up ones
	Conflicts         *Set[apitypes.ConflictChoice, apitypes.Conflict]
	Sources           *Set[apitypes.SourceInput, apitypes.Source]
	Dashboards        *Set[apitypes.DashboardInput, apitypes.Dashboard]
	AlertRules        *Set[apitypes.AlertRuleInput, apitypes.AlertRule]
	Accounts          *Set[apitypes.AccountInput, apitypes.Account]
	Investigations    *Set[apitypes.InvestigationInput, apitypes.Investigation]
	Connections       *Set[apitypes.ConnectionInput, apitypes.Connection]
}

// New makes a store. Call Refresh or Run before Current.
func New(db *pgxpool.Pool, o Options) *Store {
	if o.Keep == nil {
		o.Keep = func() time.Duration { return 400 * 24 * time.Hour }
	}
	if o.Zone == nil {
		o.Zone = time.UTC
	}
	s := &Store{db: db, o: o}
	s.current.Store(&model.Settings{Format: model.SettingsFormat})
	s.views = viewsOf(s)
	s.places()
	s.network()
	s.definitions()
	s.addresses()
	s.names()
	s.boards()
	s.people()
	s.Connections = s.connections()
	return s
}

// Current gives the settings in force. Nobody changes what it returns.
func (s *Store) Current() *model.Settings { return s.current.Load() }

func (s *Store) file() string { return filepath.Join(s.o.Directory, model.SettingsFile) }

// use puts settings in force in this process, and never older ones than there are.
func (s *Store) use(n *model.Settings) {
	for {
		old := s.current.Load()
		if n.Version <= old.Version || s.current.CompareAndSwap(old, n) {
			return
		}
	}
}

// Refresh loads the newest version when another program published it.
func (s *Store) Refresh(ctx context.Context) error {
	_, err := s.newest(ctx, s.db)
	return err
}

// Run keeps Current new until ctx ends. A database that is away changes nothing: the settings in force stay.
func (s *Store) Run(ctx context.Context, log *slog.Logger) {
	const every = 2 * time.Second // as flod looks at the file
	tick := time.NewTicker(every)
	defer tick.Stop()
	failed := false
	for {
		err := s.Refresh(ctx)
		if err != nil && !failed && ctx.Err() == nil {
			log.Warn("the newest settings cannot be read, so the ones in force stay", "error", err)
		}
		failed = err != nil
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

type querier interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
	QueryRow(context.Context, string, ...any) pgx.Row
}

// newest gives the settings of the newest version, and puts them in force here.
func (s *Store) newest(ctx context.Context, db querier) (*model.Settings, error) {
	var version uint32
	if err := db.QueryRow(ctx, "SELECT coalesce(max(version), 0) FROM settings_version").Scan(&version); err != nil {
		return nil, fmt.Errorf("the settings database does not answer: %w", err)
	}
	if now := s.Current(); version == now.Version || version == 0 {
		return now, nil
	}
	n, err := readVersion(ctx, db, version)
	if err != nil {
		return nil, err
	}
	s.use(n)
	return n, nil
}

// readVersion reads one published version.
func readVersion(ctx context.Context, db querier, version uint32) (*model.Settings, error) {
	raw, err := stored(ctx, db, "file", version)
	if err != nil {
		return nil, err
	}
	n := new(model.Settings)
	if err := json.Unmarshal(raw, n); err != nil {
		return nil, fmt.Errorf("the settings of version %d are damaged: %w", version, err)
	}
	return n, nil
}

var errPruned = apitypes.NotPossible("This version is too old to go back to.", "Only the last 50 versions keep their content. Choose a newer one.")

// stored gives the unpacked column file or source of a version.
func stored(ctx context.Context, db querier, column string, version uint32) ([]byte, error) {
	var packed []byte
	err := db.QueryRow(ctx, "SELECT "+column+" FROM settings_version WHERE version = $1", version).Scan(&packed)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, apitypes.NotFound("version")
	}
	if err != nil {
		return nil, err
	}
	if packed == nil {
		return nil, errPruned
	}
	return unpack(packed)
}

// maxUnpacked is more than 500 routers and 200,000 ranges need.
const maxUnpacked = 512 << 20

func pack(raw []byte) ([]byte, error) {
	var b bytes.Buffer
	z := gzip.NewWriter(&b)
	_, werr := z.Write(raw)
	err := errors.Join(werr, z.Close())
	return b.Bytes(), err
}

func unpack(packed []byte) ([]byte, error) {
	z, err := gzip.NewReader(bytes.NewReader(packed))
	if err != nil {
		return nil, err
	}
	raw, err := io.ReadAll(io.LimitReader(z, maxUnpacked+1))
	if err == nil && len(raw) > maxUnpacked {
		err = errors.New("the stored settings are larger than flo reads")
	}
	return raw, err
}
