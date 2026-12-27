package doctor

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/ClickHouse/ch-go"
	"github.com/ClickHouse/ch-go/proto"

	"github.com/robert-patrick-texas/flo"
	"github.com/robert-patrick-texas/flo/contract"
	"github.com/robert-patrick-texas/flo/internal/chdb"
	"github.com/robert-patrick-texas/flo/internal/config"
	"github.com/robert-patrick-texas/flo/internal/setup"
)

func system(ctx context.Context, s *Server) []Finding {
	if err := s.Host.Check(ctx, s.Config); err != nil {
		return one("server", Fault, err.Error(), "")
	}
	text, err := s.Host.Read("/proc/meminfo")
	var kb uint64
	if _, scanErr := fmt.Sscanf(text, "MemTotal: %d kB", &kb); err != nil || scanErr != nil {
		return one("server", Unknown, "The kernel does not say how much memory there is.", "")
	}
	const least = 16
	if gb := kb >> 20; gb < least-1 { // the kernel keeps some for itself
		return one("server", Warning, fmt.Sprintf("This server has %d GB of memory. Below %d GB, searches fail.", gb, least), "Give it more: 64 GB is right to begin.")
	}
	return one("server", OK, "Ubuntu 26.04, with a processor that ClickHouse can use.", "")
}

func buffer(_ context.Context, s *Server) []Finding {
	ok, command := s.Host.Buffer(s.Config)
	if !ok {
		return one("receive buffer", Warning, "The kernel allows a smaller receive buffer than collector.receive_buffer, so more flows are lost while flod restarts.",
			command+", also in /etc/sysctl.d. In a container, run it on the host of the container.")
	}
	return one("receive buffer", OK, "The kernel allows the receive buffer of the options.", "")
}

// flowDatabase signs in as both users. The version that runs must be the one that is installed.
func flowDatabase(ctx context.Context, s *Server) []Finding {
	const name = "flow database"
	var running string
	for _, read := range []bool{false, true} {
		o, err := chdb.OptionsFrom(s.Config, read)
		if err == nil {
			running, err = versionOf(ctx, o)
		}
		if err != nil {
			return one(name, Fault, fmt.Sprintf("The user %s cannot use the flow database: %v", o.User, err), "sudo flo setup puts its users and passwords right.")
		}
	}
	installed := s.Host.Package(ctx, "clickhouse-server")
	switch {
	case installed == "":
		return one(name, Warning, "ClickHouse "+running+" answers, and does not come from a package of this server. Nobody updates it.", "")
	case !strings.HasPrefix(installed, setup.ClickHouse+"."):
		return one(name, Warning, fmt.Sprintf("ClickHouse %s is installed, and flo %s was tested with %s.", installed, flo.Version(), setup.ClickHouse), "")
	case installed != running:
		return one(name, Fault, fmt.Sprintf("ClickHouse %s runs, and %s is installed: a fix is not in force.", running, installed), "sudo systemctl restart clickhouse-server. No flow is lost: they wait in the spool.")
	}
	return one(name, OK, "ClickHouse "+running+" runs, and both users can sign in.", "")
}

func versionOf(ctx context.Context, o chdb.Options) (version string, err error) {
	ctx, stop := context.WithTimeout(ctx, 10*time.Second)
	defer stop()
	o.Conns = 1
	pool, err := chdb.Open(ctx, o)
	if err != nil {
		return "", err
	}
	defer pool.Close()
	var v proto.ColStr
	err = pool.Do(ctx, ch.Query{Body: "SELECT version() AS v", Result: proto.Results{{Name: "v", Data: &v}}, OnResult: func(context.Context, proto.Block) error {
		if v.Rows() > 0 {
			version = strings.Clone(v.Row(0))
		}
		return nil
	}})
	return version, err
}

func settingsDatabase(ctx context.Context, s *Server) []Finding {
	const name = "settings database"
	// The version has the one of the package in it: 19.1 (Ubuntu 19.1-1.pgdg26.04+1).
	text, err := s.Host.SQL(ctx, setup.Database, "SHOW server_version; SELECT count(*) FROM migration; SELECT count(*) FROM account WHERE role = 'admin' AND disabled_at IS NULL AND deleted_at IS NULL")
	if err != nil {
		return one(name, Fault, "The settings database does not answer: "+err.Error(), "sudo flo setup")
	}
	rows := append(strings.Split(text, "\n"), "", "", "")
	files, err := fs.Glob(contract.Postgres, "postgres/*.sql")
	installed := s.Host.Package(ctx, "postgresql-"+setup.Postgres)
	switch {
	case err != nil:
		return one(name, Unknown, err.Error(), "")
	case rows[1] != fmt.Sprint(len(files)):
		return one(name, Fault, fmt.Sprintf("Its tables are of another release: %s of %d changes are in it.", rows[1], len(files)), "sudo flo setup")
	case rows[2] == "0":
		return one(name, Fault, "There is no admin, so nobody can change anything.", "sudo flo setup")
	case installed != "" && !strings.Contains(rows[0], installed):
		return one(name, Warning, fmt.Sprintf("PostgreSQL %s runs, and %s is installed: a fix is not in force.", rows[0], installed), "sudo systemctl restart postgresql")
	}
	return one(name, OK, "PostgreSQL "+rows[0]+" runs, with the tables of this release.", "")
}

// github is the way that flo self-update takes. A server without the Internet has none, and works all the same.
func github(ctx context.Context, s *Server) []Finding {
	const name = "way to GitHub"
	ctx, stop := context.WithTimeout(ctx, 15*time.Second)
	defer stop()
	err := reach(ctx, s.Config, "https://api.github.com/repos/"+s.Config.Text("update.repository")+"/releases?per_page=1")
	if err != nil {
		return one(name, Warning, "flo self-update cannot reach GitHub: "+err.Error(), "On a server without the Internet that is right: carry each release by hand. Else look at network.https_proxy and network.ca_file.")
	}
	return one(name, OK, "flo self-update can reach GitHub.", "")
}

func reach(ctx context.Context, c *config.Config, address string) error {
	t := &http.Transport{Proxy: func(r *http.Request) (*url.URL, error) { return proxy(c, r.URL.Hostname()) }}
	if file := c.Text("network.ca_file"); file != "" {
		pem, err := os.ReadFile(file)
		if err != nil {
			return err
		}
		roots, err := x509.SystemCertPool()
		if err != nil {
			return err
		}
		if !roots.AppendCertsFromPEM(pem) {
			return fmt.Errorf("%s holds no certificate (network.ca_file)", file)
		}
		t.TLSClientConfig = &tls.Config{RootCAs: roots}
	}
	defer t.CloseIdleConnections()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "flo") // no version and no name of the server: flo says nothing about itself
	resp, err := (&http.Client{Transport: t}).Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("it answered %s", resp.Status)
	}
	return nil
}

// proxy gives the proxy of the options, with its password.
func proxy(c *config.Config, host string) (*url.URL, error) {
	if c.Text("network.https_proxy") == "" || slices.Contains(c.List("network.no_proxy"), host) {
		return nil, nil
	}
	u, err := url.Parse(c.Text("network.https_proxy"))
	if err != nil {
		return nil, err
	}
	if file := c.Text("network.proxy_password_file"); file != "" {
		password, err := os.ReadFile(file)
		if err != nil {
			return nil, err
		}
		u.User = url.UserPassword(u.User.Username(), strings.TrimSpace(string(password)))
	}
	return u, nil
}
