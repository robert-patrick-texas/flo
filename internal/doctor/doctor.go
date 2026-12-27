// Package doctor looks at a server of flo and says what is wrong and what to do: the services, both databases, their
// nightly updates, the kernel and the way to GitHub. It changes nothing.
//
// Quick is the part that a monitoring system asks each minute, through package healthcheck. All is for a person.
package doctor

import (
	"context"
	"fmt"
	"io/fs"
	"time"

	"github.com/robert-patrick-texas/flo/internal/client"
	"github.com/robert-patrick-texas/flo/internal/config"
	"github.com/robert-patrick-texas/flo/internal/control"
	"github.com/robert-patrick-texas/flo/internal/setup"
)

// State says how bad a finding is.
type State string

const (
	OK      State = "ok"
	Warning State = "warning" // flo works, and somebody should look
	Fault   State = "fault"   // flows, pages or updates stop
	Unknown State = "unknown" // the check itself failed. It is never shown as ok
)

// Finding is what one check says.
type Finding struct {
	Check string `json:"check"`
	State State  `json:"state"`
	Text  string `json:"text"`
	Next  string `json:"next,omitempty"` // what to do
}

// Server is what the checks look at.
type Server struct {
	Host      *setup.Host
	Dir       string         // of config.toml
	Config    *config.Config // nil: it has a mistake, and Broken says which
	Broken    error
	Collector control.Collector
	API       *client.Client
	Now       time.Time
}

// Open prepares the checks of this server.
func Open(h *setup.Host, dir string) *Server {
	s := &Server{Host: h, Dir: dir, Collector: control.Dial(control.Socket), Now: time.Now()}
	if s.Config, s.Broken = config.Load(dir); s.Broken != nil {
		s.Config = nil
		return s
	}
	s.API = client.Socket(s.Config.Text("api.socket"))
	return s
}

type check func(context.Context, *Server) []Finding

// longest is the time for all quick checks together: a monitoring system gives up after 60 seconds.
const longest = 30 * time.Second

// Quick are the checks of each minute.
func (s *Server) Quick(ctx context.Context) []Finding {
	ctx, stop := context.WithTimeout(ctx, longest)
	defer stop()
	out := s.run(ctx, options, services, collector)
	if s.Config == nil { // the others need the options
		return out
	}
	return append(out, s.run(ctx, api, disks, lines, restartWaits, clock)...)
}

// All are the quick checks, and those that take longer.
func (s *Server) All(ctx context.Context) []Finding {
	out := s.Quick(ctx)
	if s.Config == nil {
		return out
	}
	return append(out, s.run(ctx, system, buffer, secrets, flowDatabase, settingsDatabase, nightlyUpdates, github)...)
}

func (s *Server) run(ctx context.Context, checks ...check) (out []Finding) {
	for _, c := range checks {
		out = append(out, c(ctx, s)...)
	}
	return out
}

func one(name string, state State, text, next string) []Finding {
	return []Finding{{name, state, text, next}}
}

// options says whether each service would start again.
func options(_ context.Context, s *Server) []Finding {
	const name = "settings"
	if s.Config == nil {
		return one(name, Fault, fmt.Sprintf("A service would not start again: the settings have a mistake.\n%v", s.Broken), "sudo flo config edit")
	}
	if err := setup.TrustedProxies(s.Config); err != nil {
		return one(name, Fault, err.Error(), "sudo flo config edit")
	}
	if s.Config.Text("collector.clock") == "traffic" {
		return one(name, Fault, `collector.clock is "traffic", which is for tests: one router with a wrong clock moves the time of all of them.`, "Take the option out with flo config edit.")
	}
	return one(name, OK, "The settings in "+s.Dir+" are right.", "")
}

// secrets are the files that hold passwords and keys. A file that everybody on the server can read is no secret.
func secrets(_ context.Context, s *Server) (out []Finding) {
	for _, key := range []string{"clickhouse.password_file", "clickhouse.read_password_file", "worker.secret_key_file"} {
		path := s.Config.Text(key)
		if path == "" {
			continue
		}
		mode, err := s.Host.Mode(path)
		switch {
		case err != nil:
			out = append(out, Finding{"secrets", Fault, fmt.Sprintf("%s (%s) cannot be read: %v", path, key, err), "Put it back with flo restore, or run flo setup, which makes a new one."})
		case mode&fs.ModePerm&0o007 != 0:
			out = append(out, Finding{"secrets", Fault, fmt.Sprintf("Everybody on this server can read %s.", path), "sudo chmod o= " + path})
		}
	}
	if len(out) == 0 {
		return one("secrets", OK, "The passwords and keys are there, and only flo reads them.", "")
	}
	return out
}
