package doctor

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/robert-patrick-texas/flo"
	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/client"
	"github.com/robert-patrick-texas/flo/internal/config"
	"github.com/robert-patrick-texas/flo/internal/control"
	"github.com/robert-patrick-texas/flo/internal/format"
	"github.com/robert-patrick-texas/flo/internal/setup"
)

// what each unit does, for the words when it does not run.
var units = []struct{ name, lost string }{
	{"flo-listen.socket", "No flow is received."},
	{"flod.service", "No flow is received."},
	{"flo-api.service", "There are no web pages, and no answers on the command line."},
	{"flo-worker.service", "Imports, discovery and alerts stand still, and the traffic of the enterprise servers is not counted."},
	{"clickhouse-server.service", "Flows wait in the spool, and no page has numbers."},
	{"postgresql@" + setup.Postgres + "-main.service", "Nobody can sign in or change anything."},
}

func services(ctx context.Context, s *Server) (out []Finding) {
	for _, u := range units {
		text, err := s.Host.Run(ctx, "systemctl", "show", "-p", "ActiveState,SubState,Result,UnitFileState", u.name)
		if err != nil {
			return append(out, Finding{"services", Unknown, fmt.Sprintf("systemd does not say how %s is: %v", u.name, err), ""}) // nor the others
		}
		p := properties(text)
		if p["ActiveState"] == "active" {
			continue
		}
		state := p["ActiveState"]
		if p["SubState"] == "auto-restart" {
			state = "failing, and systemd tries it again (" + p["Result"] + ")"
		}
		next := "sudo systemctl start " + u.name
		if p["UnitFileState"] == "disabled" { // flo setup turns each one on, as its last step
			next = "sudo flo setup"
		} else if p["ActiveState"] != "inactive" {
			next = "sudo journalctl -n 50 -u " + u.name
		}
		out = append(out, Finding{"services", Fault, fmt.Sprintf("%s is %s. %s", u.name, state, u.lost), next})
	}
	if len(out) == 0 {
		return one("services", OK, "flo and both databases run.", "")
	}
	return out
}

func properties(text string) map[string]string {
	p := map[string]string{}
	for line := range strings.Lines(text) {
		key, value, _ := strings.Cut(strings.TrimSpace(line), "=")
		p[key] = value
	}
	return p
}

// collector asks flod itself. It works while everything else is down.
func collector(ctx context.Context, s *Server) (out []Finding) {
	const name = "collector"
	st, err := s.Collector.Status(ctx)
	if err != nil {
		return one(name, Fault, err.Error(), "sudo journalctl -n 50 -u flod")
	}
	for _, f := range st.Faults {
		out = append(out, Finding{name, Warning, f, ""})
	}
	if st.Clock == "traffic" {
		out = append(out, Finding{name, Fault, `collector.clock is "traffic", which is for tests: one router with a wrong clock moves the time of all of them.`, "Take the option out with sudo flo config edit, and then: sudo systemctl restart flod"})
	}
	if st.Version != flo.Version() {
		out = append(out, Finding{name, Warning, fmt.Sprintf("flod %s runs, and %s is installed.", st.Version, flo.Version()), "sudo systemctl restart flod"})
	}
	if want := s.Config; want != nil && !sameAddresses(st.Listen, want.List("collector.listen")) {
		out = append(out, Finding{name, Fault, fmt.Sprintf("flod receives flows on %s, and collector.listen says %s.", strings.Join(st.Listen, " and "), strings.Join(want.List("collector.listen"), " and ")),
			"sudo flo setup opens the addresses of the options."})
	}
	if s.Config != nil {
		if err := setup.NotHere(s.Config); err != nil {
			out = append(out, Finding{name, Fault, err.Error() + ".", "Give the server this address, so that it stays after a restart (netplan). Or correct the option: sudo flo config edit"})
		}
	}
	switch {
	case st.Last.Time == 0:
		out = append(out, Finding{name, OK, "flod has started less than a minute ago.", ""})
	case st.Last.Packets+st.Last.Unknown == 0: // Packets has only those of registered routers
		out = append(out, Finding{name, Warning, fmt.Sprintf("No packet came in the last minute on %s.", strings.Join(st.Listen, " and ")),
			"Look at the export of a router, and at every firewall on the way (UDP). To see what reaches this server: sudo tcpdump -ni any udp port 2055 or udp port 4739"})
	case st.Last.Packets == 0:
		out = append(out, Finding{name, Warning, "Packets come, but only from senders that are not registered: their flows are not kept.", "Accept them on the page Routers."})
	default:
		out = append(out, Finding{name, OK, format.Plural(int64(st.Last.Packets), "packet") + " with " + format.Plural(int64(st.Last.Records), "flow record") + " came in the last minute.", ""})
	}
	return append(out, spool(st.Spool, s.Now)...)
}

// sameAddresses compares two lists, whatever their order is and however an address is written.
func sameAddresses(a, b []string) bool {
	plain := func(list []string) []string {
		out := slices.Clone(list)
		for i, x := range out {
			if at, err := netip.ParseAddrPort(x); err == nil {
				out[i] = netip.AddrPortFrom(at.Addr().Unmap(), at.Port()).String()
			}
		}
		slices.Sort(out)
		return out
	}
	return slices.Equal(plain(a), plain(b))
}

func spool(sp control.SpoolStatus, now time.Time) []Finding {
	share := 0.0
	if sp.Limit > 0 {
		share = float64(sp.Bytes) / float64(sp.Limit)
	}
	text := fmt.Sprintf("The spool holds %s, and is %.0f%% full.", format.Plural(int64(sp.Records), "flow"), share*100)
	why := " The flow database does not keep up, or does not answer."
	if sp.Hold != nil {
		why = fmt.Sprintf(" A correction of stored flows holds the delivery until %s UTC at the latest.", sp.Hold.Ends.UTC().Format("15:04"))
	}
	const next = "sudo flo spool status, and sudo systemctl status clickhouse-server"
	switch {
	case share >= 0.9:
		return one("spool", Fault, text+" When it is full, new flows are lost.", next)
	case share >= 0.5, sp.Records > 0 && !sp.Oldest.IsZero() && now.Sub(sp.Oldest) > 10*time.Minute:
		return one("spool", Warning, text+why, next)
	}
	return one("spool", OK, text, "")
}

// api asks for the state of the own network: the pages can show the demo now, and nobody may miss a fault for that.
func api(ctx context.Context, s *Server) (out []Finding) {
	const name = "flo-api"
	ctx, stop := context.WithTimeout(ctx, client.Quick)
	defer stop()
	var st apitypes.Status
	if err := s.API.Do(ctx, "GET", "/status?network=own", nil, &st); err != nil {
		state := Unknown
		if errors.Is(err, client.ErrAway) {
			state = Fault
		}
		return one(name, state, err.Error(), "sudo journalctl -n 50 -u flo-api")
	}
	for _, f := range st.Faults {
		switch {
		case strings.HasPrefix(f, aFullDisk): // the check of the disks says it
		case strings.HasPrefix(f, Shortened), strings.Contains(f, OverLimit):
			out = append(out, Finding{"disk", Fault, f, ""})
		default:
			out = append(out, Finding{name, Warning, f, ""})
		}
	}
	if st.AlertsOpen > 0 {
		out = append(out, Finding{"alerts", Warning, format.Plural(st.AlertsOpen, "open alert") + ".", "sudo flo alerts list"})
	}
	if len(out) == 0 {
		return one(name, OK, fmt.Sprintf("%d of %d routers report.", st.RoutersReporting, st.RoutersExpected), "")
	}
	return out
}

// Words of flo-api about the limits of the disk that are more than a warning. flo-api writes them with these, and flo doctor knows them again.
const (
	Shortened = "flo has shortened its summaries, because the limit of the disk left it no other way"
	OverLimit = " is over its limit, and nothing is left that flo may remove"
)

func disks(_ context.Context, s *Server) []Finding { return space(s.Host.Root, s.Config) }

const flowDisk = "/var/lib/clickhouse"

const aFullDisk = "The disk of /" // a folder follows. Other words about a disk name the flow database

// written are the folders where flo and the databases write, and what a full disk stops there.
var written = []struct{ option, path, lost string }{
	{"spool.directory", "", "Flows can wait, or get lost."},
	{"", flowDisk, "Flows can wait, or get lost."},
	{"settings.directory", "", "No change of the settings can be saved."},
	{"", "/var/lib/postgresql", "No change of the settings can be saved, and nobody can sign in."},
	{"query.export_directory", "", "No export can be written."},
}

// FullDisks says which disk has no space left for flo or a database.
func FullDisks(c *config.Config) (out []string) {
	for _, f := range space("/", c) {
		if f.State == Fault {
			out = append(out, f.Text)
		}
	}
	return out
}

var statfs = syscall.Statfs // a test has disks of its own

// space looks at the disks where flo and the databases write. A disk with several of their folders is one finding, and names the worst
// of what it stops.
func space(root string, c *config.Config) (out []Finding) {
	type disk struct {
		used    uint64
		look    uint64 // from here on it needs a look
		folders []string
		lost    string
	}
	found := map[syscall.Fsid]*disk{}
	var disks []*disk
	for _, w := range written {
		if w.option != "" {
			w.path = c.Text(w.option)
		}
		var d syscall.Statfs_t
		if err := statfs(filepath.Join(root, w.path), &d); err != nil || d.Blocks == 0 {
			continue // it is not there: another check says so
		}
		if found[d.Fsid] == nil {
			found[d.Fsid] = &disk{used: 100 - 100*d.Bavail/d.Blocks, look: 85, lost: w.lost}
			disks = append(disks, found[d.Fsid])
		}
		if w.path == flowDisk { // flo fills it up to its limit, and that is no fault. It is a percent over it before flo acts, and here the share is rounded up
			found[d.Fsid].look = max(found[d.Fsid].look, uint64(c.Int("retention.disk_percent"))+2)
		}
		found[d.Fsid].folders = append(found[d.Fsid].folders, w.path)
	}
	for _, d := range disks {
		state := diskState(d.used, d.look)
		text := fmt.Sprintf("The disk of %s is %d%% full.", strings.Join(d.folders, ", "), d.used)
		if state == Fault {
			text += " " + d.lost
		}
		if state != OK {
			out = append(out, Finding{"disk", state, text, "Make space on it, or give it more."})
		}
	}
	if len(out) == 0 {
		return one("disk", OK, "No disk is full.", "")
	}
	return out
}

// diskState warns from the share look on.
func diskState(percent, look uint64) State {
	switch {
	case percent >= 97:
		return Fault
	case percent >= look:
		return Warning
	}
	return OK
}
