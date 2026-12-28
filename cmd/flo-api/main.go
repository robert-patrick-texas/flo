// Flo-api answers the web pages, the command line and other programs.
package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"sync"
	"time"

	"github.com/ClickHouse/ch-go/chpool"

	"github.com/robert-patrick-texas/flo/internal/alerts"
	"github.com/robert-patrick-texas/flo/internal/api"
	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/auth"
	"github.com/robert-patrick-texas/flo/internal/chdb"
	"github.com/robert-patrick-texas/flo/internal/config"
	"github.com/robert-patrick-texas/flo/internal/connect"
	"github.com/robert-patrick-texas/flo/internal/doctor"
	"github.com/robert-patrick-texas/flo/internal/imports"
	"github.com/robert-patrick-texas/flo/internal/query"
	"github.com/robert-patrick-texas/flo/internal/secret"
	"github.com/robert-patrick-texas/flo/internal/service"
	"github.com/robert-patrick-texas/flo/internal/settings"
)

func main() { service.Main("flo-api", run) }

func run(ctx context.Context, env *service.Env) error {
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	c := env.Config()
	db, err := settings.Open(ctx, c.Text("postgres.connection"), "flo-api")
	if err != nil {
		return err
	}
	defer db.Close()
	sealer, err := secret.NewSealer(c.Text("worker.public_key_file"))
	if err != nil {
		env.Log.Warn("no secret can be stored: run flo setup, which makes the keys", "error", err)
		sealer = nil
	}
	store := settings.New(db, settings.Options{Directory: c.Text("settings.directory"), Sealer: sealer, Keep: func() time.Duration { return env.Config().LongestKept() }, Zone: c.Zone()})
	if err := store.Refresh(ctx); err != nil {
		return fmt.Errorf("the settings cannot be read. flo setup makes the tables: %w", err)
	}
	// What follows writes. A database that takes no changes, such as a standby, still answers every question.
	if did, err := store.Finish(ctx); err != nil {
		env.Log.Error("the published settings may be old", "error", err)
	} else if did != "" {
		env.Log.Info(did)
	}
	if err := store.RenewDashboards(ctx); err != nil {
		env.Log.Error("the built-in dashboards stay as they were", "error", err)
	}
	flows, err := openFlows(ctx, env)
	if err != nil {
		return err
	}
	defer flows.Close()
	questions := query.New(query.Options{Pool: flows, Settings: store, Directory: store, Limits: func() query.Limits { return query.LimitsFrom(env.Config()) },
		Zone: func() *time.Location { return env.Config().Zone() }})
	would := func(ctx context.Context, in apitypes.AlertRuleInput) (int, string) { // an engine for one question: it remembers what was usual
		return alerts.New(alerts.Options{DB: db, Query: questions, Settings: store, Zone: func() *time.Location { return env.Config().Zone() }}).Would(ctx, in)
	}
	server, err := api.New(api.Options{DB: db, Flows: flows, Settings: store, Questions: questions, Config: env.Config, Log: env.Log,
		Auth:    auth.New(db, func() auth.Limits { return auth.LimitsFrom(env.Config()) }),
		Imports: imports.New(imports.Options{DB: db, Store: store, Folder: c.Text("settings.directory"), Stop: func() int { return env.Config().Int("worker.stop_percent") }, Files: connect.Files}),
		Alerts:  api.Alerts{List: alerts.List, Seen: alerts.Seen, Dress: alerts.Dress, Test: alerts.RequestTest, Would: would}, FullDisks: func() []string { return doctor.FullDisks(env.Config()) }})
	if err != nil {
		return err
	}
	if err := server.WithDemo(ctx); err != nil {
		return err
	}
	web, socket, err := listen(c)
	if err != nil {
		return err
	}
	var work sync.WaitGroup
	defer work.Wait()
	defer stop() // before the wait
	work.Go(func() { store.Run(ctx, env.Log) })
	work.Go(func() { server.Run(ctx) })
	env.Log.Info("flo-api answers", "address", web.Addr().String(), "socket", socket.Addr().String())
	env.Ready()
	return server.Serve(ctx, web, socket)
}

// listen opens the port for browsers and the socket for commands.
func listen(c *config.Config) (web, socket net.Listener, err error) {
	if web, err = net.Listen("tcp", c.Text("api.listen")); err != nil {
		return nil, nil, fmt.Errorf("flo-api cannot listen on %s (api.listen): %w", c.Text("api.listen"), err)
	}
	if socket, err = listenSocket(c.Text("api.socket")); err != nil {
		return nil, nil, errors.Join(err, web.Close())
	}
	return web, socket, nil
}

// openFlows makes the connections to the flow database. The first question opens one, so a database that is away stops nothing.
func openFlows(ctx context.Context, env *service.Env) (*chpool.Pool, error) {
	o, err := chdb.OptionsFrom(env.Config(), true)
	if err != nil {
		env.Log.Error("the flow database will refuse flo-api", "error", err)
	}
	o.Conns = int32(env.Config().Int("query.at_once")) + 8 // a few small questions need no place in the line
	return chdb.Open(ctx, o)
}

// listenSocket opens the socket for commands on this server. Everybody may connect: the kernel says who is root, and anybody
// else needs a token. A socket that a stopped flo-api left is taken away, and nothing else ever is.
func listenSocket(path string) (net.Listener, error) {
	info, err := os.Lstat(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return nil, fmt.Errorf("the socket of api.socket cannot be made: %w", err)
	case info.Mode().Type() != fs.ModeSocket:
		return nil, fmt.Errorf("%s is no socket: give another path in api.socket", path)
	default:
		if conn, err := net.DialTimeout("unix", path, time.Second); err == nil {
			_ = conn.Close()
			return nil, fmt.Errorf("another flo-api answers on %s: look at systemctl status flo-api", path)
		}
		if err := os.Remove(path); err != nil {
			return nil, err
		}
	}
	l, err := net.Listen("unix", path)
	if err != nil {
		return nil, fmt.Errorf("the socket of api.socket cannot be made: %w", err)
	}
	if err := os.Chmod(path, 0o666); err != nil {
		return nil, errors.Join(err, l.Close())
	}
	return l, nil
}
