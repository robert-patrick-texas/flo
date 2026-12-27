package setup

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robert-patrick-texas/flo/contract"
	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/audit"
	"github.com/robert-patrick-texas/flo/internal/auth"
	"github.com/robert-patrick-texas/flo/internal/chdb"
	"github.com/robert-patrick-texas/flo/internal/config"
	"github.com/robert-patrick-texas/flo/internal/migrate"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/numbers"
	"github.com/robert-patrick-texas/flo/internal/settings"
)

// Database is the name of the settings database, and of the role that owns its tables.
const Database = "flo"

// roles makes the role that owns the tables, and one for each service. Nobody signs in as flo. A service signs in as its
// system user, over the socket: so there is no password.
const roles = `DO $$ BEGIN
	IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'flo') THEN CREATE ROLE flo NOLOGIN; END IF;
	IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'flo-api') THEN CREATE ROLE "flo-api" LOGIN; END IF;
	IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'flo-worker') THEN CREATE ROLE "flo-worker" LOGIN; END IF;
END $$;
GRANT flo TO "flo-api", "flo-worker";`

// NewDatabase makes a settings database. The order of text never depends on the server: each query names its own.
func NewDatabase(name string) string {
	return "CREATE DATABASE " + name + " OWNER flo TEMPLATE template0 ENCODING 'UTF8' LOCALE_PROVIDER builtin BUILTIN_LOCALE 'C.UTF-8'"
}

// Port gives the port of PostgreSQL: it is another one than 5432 when that was taken at its installation.
func (h *Host) Port(ctx context.Context) (string, error) {
	out, err := h.Run(ctx, "pg_lsclusters", "-h")
	if err != nil {
		return "", err
	}
	for line := range strings.Lines(out) {
		if f := strings.Fields(line); len(f) > 3 && f[0] == Postgres && f[1] == "main" {
			return f[2], nil
		}
	}
	return "", fmt.Errorf("PostgreSQL %s has no cluster with the name main. Make one: pg_createcluster --start %s main", Postgres, Postgres)
}

// SQL runs statements as the owner of the PostgreSQL server, and gives the rows as text.
func (h *Host) SQL(ctx context.Context, database, sql string) (string, error) {
	port, err := h.Port(ctx)
	if err != nil {
		return "", err
	}
	return h.As(ctx, "postgres", sql, "psql", "-XqAt", "-v", "ON_ERROR_STOP=1", "-p", port, "-d", database)
}

// settingsDatabase makes the roles and the database.
func (h *Host) settingsDatabase(ctx context.Context, dir string, c *config.Config) error {
	if _, err := h.Run(ctx, "systemctl", "start", "postgresql"); err != nil {
		return err
	}
	if _, err := h.SQL(ctx, "postgres", roles); err != nil {
		return fmt.Errorf("the roles of the settings database cannot be made: %w", err)
	}
	there, err := h.SQL(ctx, "postgres", "SELECT count(*) FROM pg_database WHERE datname = '"+Database+"'")
	if err != nil {
		return err
	}
	if there == "0" {
		if _, err := h.SQL(ctx, "postgres", NewDatabase(Database)); err != nil {
			return fmt.Errorf("the settings database cannot be made: %w", err)
		}
		h.Out("made the settings database")
	}
	return h.rememberPort(ctx, dir, c)
}

// rememberPort writes the option postgres.connection when PostgreSQL has another port than the usual one.
func (h *Host) rememberPort(ctx context.Context, dir string, c *config.Config) error {
	port, err := h.Port(ctx)
	if err != nil {
		return err
	}
	parsed, err := pgx.ParseConfig(c.Text("postgres.connection"))
	if err != nil {
		return err
	}
	if fmt.Sprint(parsed.Port) == port {
		return nil
	}
	line := fmt.Sprintf(`connection = "host=/var/run/postgresql port=%s dbname=flo options='-c role=flo'"`, port)
	if c.From("postgres.connection") != "default" {
		return fmt.Errorf("PostgreSQL listens on port %s, and %s says another one. Correct it with flo config edit:\n  %s", port, c.From("postgres.connection"), line)
	}
	path := dir + "/config.toml"
	text, err := h.Read(path)
	if err != nil {
		return err
	}
	_, err = h.write(file{path, text + "\n# Written by flo setup: port 5432 was taken when PostgreSQL was installed.\n[postgres]\n" + line + "\n", "root:flo", 0o640})
	return err
}

// Admin is the first person who may sign in.
type Admin struct {
	SignIn   string `json:"sign_in"`
	Name     string `json:"name"`
	Password string `json:"password"`
}

// Task is what a program does for root as the user flo-worker: only that user and flo-api may open the settings database.
type Task struct {
	Admin *Admin `json:"admin,omitempty"` // to make, when there is no admin yet
	Raise bool   `json:"raise,omitempty"` // an older copy of the database was put back
}

// Result is what a Task found.
type Result struct {
	Files  []string `json:"files"`  // of the contract, that ran now
	Admins int      `json:"admins"` // who can sign in
	Did    string   `json:"did"`    // to the published settings
}

// Database runs a task in a process of its own, as flo-worker.
func (h *Host) Database(ctx context.Context, dir string, t Task) (*Result, error) {
	in, err := json.Marshal(t)
	if err != nil {
		return nil, err
	}
	program, err := os.Executable()
	if err != nil {
		return nil, err
	}
	out, err := h.As(ctx, "flo-worker", string(in), program, "--config", dir, "setup", "database")
	if err != nil {
		return nil, err
	}
	r := new(Result)
	return r, json.Unmarshal([]byte(out), r)
}

// Work does a task. It brings the tables to this release first.
func Work(ctx context.Context, c *config.Config, t Task) (*Result, error) {
	var db *pgxpool.Pool
	err := Wait(ctx, 20*time.Second, func() (err error) { // the server may have just started
		db, err = settings.Open(ctx, c.Text("postgres.connection"), "flo setup")
		return err
	})
	if err != nil {
		return nil, err
	}
	defer db.Close()
	r := new(Result)
	err = db.AcquireFunc(ctx, func(conn *pgxpool.Conn) (err error) {
		if r.Files, err = migrate.Postgres(ctx, conn.Conn(), contract.Postgres); err != nil || !t.Raise {
			return err
		}
		return raise(ctx, c, conn.Conn())
	})
	if err != nil {
		return nil, err
	}
	s := settings.New(db, settings.Options{Directory: c.Text("settings.directory")})
	if r.Did, err = s.Finish(ctx); err != nil {
		return nil, err
	}
	const admins = "SELECT count(*) FROM account WHERE role = 'admin' AND disabled_at IS NULL AND deleted_at IS NULL AND password_hash <> $1"
	if err := db.QueryRow(ctx, admins, settings.NoPassword).Scan(&r.Admins); err != nil || r.Admins > 0 || t.Admin == nil {
		return r, err
	}
	if err := firstAdmin(ctx, db, s, auth.New(db, func() auth.Limits { return auth.LimitsFrom(c) }), t.Admin); err != nil {
		return nil, err
	}
	r.Admins = 1
	return r, nil
}

func firstAdmin(ctx context.Context, db *pgxpool.Pool, s *settings.Store, a *auth.Auth, who *Admin) error {
	root := audit.Actor{Viewer: auth.Root, Reason: "flo setup"}
	var id int64
	// An earlier try may have stopped before the password.
	err := db.QueryRow(ctx, "SELECT id FROM account WHERE sign_in = $1 AND role = 'admin' AND password_hash = $2 AND deleted_at IS NULL", who.SignIn, settings.NoPassword).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		made, _, err := s.Accounts.Create(ctx, root, apitypes.AccountInput{SignIn: who.SignIn, Name: who.Name, Role: model.Admin, Enabled: true}, false)
		if err != nil {
			return err
		}
		id = made.Id
	} else if err != nil {
		return err
	}
	return a.SetPassword(ctx, root, id, apitypes.NewPassword{Password: who.Password})
}

// raise lifts the numbers above all that stored flows and the published settings use.
func raise(ctx context.Context, c *config.Config, db *pgx.Conn) error {
	o, err := chdb.OptionsFrom(c, false)
	if err != nil {
		return err
	}
	flows, err := chdb.Open(ctx, o)
	if err != nil {
		return fmt.Errorf("the numbers of the older copy cannot be raised above those of the stored flows: %w", err)
	}
	defer flows.Close()
	return numbers.Raise(ctx, db, flows, c.Text("settings.directory")+"/"+model.SettingsFile)
}
