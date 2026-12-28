package doctor

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"github.com/ClickHouse/ch-go"
	"github.com/ClickHouse/ch-go/proto"

	"github.com/robert-patrick-texas/flo"
	"github.com/robert-patrick-texas/flo/contract"
	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/backup"
	"github.com/robert-patrick-texas/flo/internal/chdb"
	"github.com/robert-patrick-texas/flo/internal/config"
	"github.com/robert-patrick-texas/flo/internal/demo"
	"github.com/robert-patrick-texas/flo/internal/network"
	"github.com/robert-patrick-texas/flo/internal/setup"
	"github.com/robert-patrick-texas/flo/internal/update"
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
	lacks, err := setup.LacksRights(ctx, s.Config)
	switch {
	case err != nil:
		return one(name, Unknown, "ClickHouse does not say what flo may do: "+err.Error(), "")
	case len(lacks) > 0:
		return one(name, Warning, "flo may not do all that it needs in ClickHouse. What is missing: "+strings.Join(lacks, ", ")+".", "sudo flo setup --yes")
	case installed == "":
		return one(name, Warning, "ClickHouse "+running+" answers, and does not come from a package of this server. Nobody updates it.", "")
	case !strings.HasPrefix(installed, setup.ClickHouse+"."):
		return one(name, Warning, fmt.Sprintf("ClickHouse %s is installed, and flo %s was tested with %s.", installed, flo.Version(), setup.ClickHouse), "")
	case installed != running:
		return one(name, Fault, fmt.Sprintf("ClickHouse %s runs, and %s is installed: a fix is not in force.", running, installed), "sudo systemctl restart clickhouse-server. No flow is lost: they wait in the spool.")
	}
	return one(name, OK, "ClickHouse "+running+" runs, and both users can sign in.", "")
}

// patience is how long a database may take to answer: people ask the doctor when one hangs.
const patience = 10 * time.Second

func versionOf(ctx context.Context, o chdb.Options) (version string, err error) {
	ctx, stop := context.WithTimeout(ctx, patience)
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
	ctx, stop := context.WithTimeout(ctx, patience)
	defer stop()
	// The version has the one of the package in it: 19.1 (Ubuntu 19.1-1.pgdg26.04+1).
	text, err := s.Host.SQL(ctx, setup.Database, "SHOW server_version; SELECT count(*) FROM migration; SELECT count(*) FROM account WHERE role = 'admin' AND disabled_at IS NULL AND deleted_at IS NULL")
	if ctx.Err() != nil {
		return one(name, Fault, fmt.Sprintf("The settings database runs and hangs: it gave no answer in %.0f seconds.", patience.Seconds()), "sudo journalctl -n 50 -u postgresql@"+setup.Postgres+"-main. When nothing there helps: sudo systemctl restart postgresql")
	}
	if err != nil {
		return one(name, Fault, "The settings database does not answer: "+err.Error(), "sudo flo setup")
	}
	rows := append(strings.Split(text, "\n"), "", "", "")
	files, err := fs.Glob(contract.Postgres, "postgres/*.sql")
	installed := s.Host.Package(ctx, "postgresql-"+setup.Postgres)
	switch {
	case err != nil:
		return one(name, Unknown, err.Error(), "")
	case setup.Behind(rows[1]) != "":
		return one(name, Fault, setup.Behind(rows[1]), setup.GoBack)
	case rows[1] != fmt.Sprint(len(files)):
		return one(name, Fault, fmt.Sprintf("Its tables are of another release: %s of %d changes are in it.", rows[1], len(files)), "sudo flo setup")
	case rows[2] == "0":
		return one(name, Fault, "There is no admin, so nobody can change anything.", "sudo flo setup")
	case installed != "" && !strings.Contains(rows[0], installed):
		return one(name, Warning, fmt.Sprintf("PostgreSQL %s runs, and %s is installed: a fix is not in force.", rows[0], installed), "sudo systemctl restart postgresql")
	}
	return one(name, OK, "PostgreSQL "+rows[0]+" runs, with the tables of this release.", "")
}

// lastBackup says when the last flo backup failed: at night nobody reads its error. One that began less than an hour ago may still run.
func lastBackup(_ context.Context, s *Server) []Finding {
	const name = "last backup"
	at, err := s.Host.Time(backup.Failed)
	if err != nil || s.Now.Sub(at) < time.Hour {
		return one(name, OK, "No flo backup has failed since the last good one.", "")
	}
	why, err := s.Host.Read(backup.Failed)
	if err != nil {
		return one(name, Unknown, err.Error(), "")
	}
	return one(name, Warning, fmt.Sprintf("The flo backup of %s failed: %s", at.In(s.Config.Zone()).Format("2006-01-02 15:04"), why), "Correct the cause, and run it again: sudo flo backup, with the folder that the nightly one has.")
}

// credential finds routers that wait for names by SNMP, and nothing can ask them. Then no interface gets a name or a suggested role.
func credential(ctx context.Context, s *Server) []Finding {
	ctx, stop := context.WithTimeout(ctx, patience)
	defer stop()
	n, err := s.Host.SQL(ctx, setup.Database, `SELECT count(*) FROM router WHERE interfaces_from = 'snmp' AND snmp_credential_id IS NULL AND state = 'accepted' AND deleted_at IS NULL
		AND NOT EXISTS (SELECT FROM setting WHERE name = 'snmp-default' AND value->>'id' IS NOT NULL)`)
	if err != nil || n == "0" { // the check of the settings database says what is wrong with it
		return nil
	}
	return one("SNMP", Warning, "flo should ask routers for their interfaces by SNMP, and has no credential for that. Routers without one: "+n+".", "Add one on the page Admin, SNMP credentials, and make it the default.")
}

// demoNetwork says what else nobody may know: that all people look at a made-up network, or that one lies on the disk and nobody sees it.
func demoNetwork(ctx context.Context, s *Server) []Finding {
	const name = "demo network"
	ctx, stop := context.WithTimeout(ctx, patience)
	defer stop()
	var v apitypes.Version
	if err := s.API.Do(ctx, http.MethodGet, "/version", nil, &v); err == nil && v.Demo {
		return one(name, OK, "Every page shows the demo network, and not your own.", "sudo flo demo off")
	}
	if there, err := s.Host.SQL(ctx, "postgres", "SELECT count(*) FROM pg_database WHERE datname = '"+demo.Database+"'"); err == nil && there == "1" {
		return one(name, OK, "The demo network takes space on the disk, and no page shows it. An update of flo turns it off.", "sudo flo demo shows it again, and sudo flo demo remove clears it.")
	}
	return nil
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
	web, err := network.Client(c)
	if err != nil {
		return err
	}
	defer web.CloseIdleConnections()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "flo") // no version and no name of the server: flo says nothing about itself
	resp, err := web.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("it answered %s", resp.Status)
	}
	return nil
}

// lastUpdate says when the last update did not end well. A failed night shows nowhere else. It is never a fault: an update asks for the
// health before it is finished, and would go back each time.
func lastUpdate(ctx context.Context, s *Server) []Finding {
	const name = "last update"
	last, err := update.ReadState(filepath.Join(s.Host.Root, update.Folder))
	why, next, _ := strings.Cut(last.Message, "\n")
	switch {
	case errors.Is(err, fs.ErrPermission):
		return nil // only root can read it
	case err != nil:
		return one(name, Unknown, err.Error(), "")
	case last.Unfinished:
		return one(name, Warning, "An update to flo "+last.To+" began and did not end.", "When none runs now: sudo flo self-update --rollback")
	case last.Result == update.Failed || last.Result == update.Refused:
		return one(name, Warning, "The update to flo "+last.To+" did not work. "+why, next)
	case !last.Unreached.IsZero() && s.Now.Sub(last.Unreached) > 2*day && s.Host.Active(ctx, "flo-update.timer"):
		return one(name, Warning, "The daily update of flo has reached no GitHub since "+s.date(last.Unreached)+".", "sudo flo self-update --check says why. To update by hand: sudo systemctl disable --now flo-update.timer")
	}
	return one(name, OK, "Nothing is left of an update.", "")
}
