package demo

import (
	"context"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/audit"
	"github.com/robert-patrick-texas/flo/internal/flogen"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/settings"
)

// publicNames are the servers that package flogen publishes at both gateways, in IPv4 and in IPv6.
var publicNames = strings.NewReplacer("Published server 1,", "Partner portal,", "Published server 2,", "Web shop,", "Published server 3,", "Mail gateway,", "Published server 4,", "Remote access,",
	"Published server 5,", "Software updates,", "Published server 6,", "Careers site,", "Published server 7,", "Video meetings,", "Published server 8,", "Customer portal,")

// at is an entry of a made-up server: some hosts of a site, by the function of their range. Their numbers are those of a scenario of package flogen.
type at struct {
	sites, function string
	host            int    // from 1 on. 0: the whole range
	entry           string // what stands after the address, as at flo servers add
	four, six       bool
}

// The functions of the ranges.
const inServers, inStorage, inPublic = "servers", "storage", "servers with a public address"

func both(sites string, host int, entry string) at {
	return at{sites, inServers, host, entry, true, true}
}
func only4(sites string, host int) at { return at{sites, inServers, host, "", true, false} }

// madeUp are the servers that somebody typed in flo. Partner portal and the others of publicNames come from a file.
var madeUp = []struct {
	name, note string
	at         []at
}{
	{"Payroll", "Ask the finance team before a change", []at{both("DC1 DC2", 10, "tcp 443 8000-8100")}},
	{"Directory and DNS", "Every site needs it", []at{both("DC1 DC2 DC3", 9, "")}},
	{"Backup", "Runs at night", []at{{"DC1 DC2 DC3 DC4", inStorage, 0, "", true, false}}},
	{"Software updates", "", []at{only4("DC1", 5)}}, // it has a public address from the file
	{"Design archive", "Grows each day", []at{only4("DC1", 12)}},
	{"Intranet", "", []at{both("DC1 DC3", 13, "tcp 80 443")}},
	{"Order system", "", []at{both("DC1 DC2 DC3", 14, "")}},
	{"Warehouse", "", []at{both("DC2", 15, "")}},
	{"Human resources", "", []at{both("DC1", 16, "")}},
	{"Purchasing", "", []at{both("DC2", 17, "")}},
	{"Reports", "", []at{both("DC3", 18, "")}},
	{"Document store", "", []at{both("DC1 DC3", 19, "")}},
	{"Time recording", "", []at{both("DC2", 20, "")}},
	{"Print service", "", []at{both("DC1", 21, "")}},
	{"License server", "", []at{both("DC3", 22, "")}},
	{"Telephone exchange", "", []at{both("DC1 DC2", 23, "")}},
	{"Monitoring", "", []at{both("DC3", 24, "")}},
	{"Customer database", "", []at{both("DC1 DC2", 25, "")}},
	{"Test systems", "", []at{both("DC3", 26, ""), both("DC3", 27, ""), both("DC3", 28, "")}},
	{"Open data", "No NAT: it is public at its own address", []at{{"DC1", inPublic, 1, "public", true, true}}},
	{"Public DNS", "", []at{{"DC1 DC2", inPublic, 2, "public", false, true}}},
	{"File transfer", "", []at{{"DC2", inPublic, 3, "public", true, true}}},
	{"File server S01", "", []at{both("S01", 3, "")}},
	{"File server S03", "", []at{both("S03", 3, "")}},
	{"File server S08", "", []at{both("S08", 3, "")}},
	{"File server S12", "", []at{both("S12", 3, "")}},
	{"File server S17", "", []at{both("S17", 3, "")}},
	{"File server S20", "", []at{both("S20", 2, "")}},
	{"File server S27", "", []at{both("S27", 3, "")}},
	{"File server S31", "", []at{both("S31", 3, "")}},
	{"File server S40", "", []at{both("S40", 3, "")}},
	{"Door control S05", "", []at{{"S05", "Internet line", 1, "", true, true}}}, // the Internet comes to it by the line of this site, and nobody said so
}

// enterpriseServers names servers of the made-up network. A server is there with its name, so what a file brought gets more addresses.
func enterpriseServers(ctx context.Context, _ *pgxpool.Pool, store *settings.Store) error {
	have := map[string]apitypes.EnterpriseServer{}
	all, _, err := store.EveryServer(ctx)
	if err != nil {
		return err
	}
	for _, x := range all {
		have[x.Name] = x
	}
	now := store.Current()
	for _, s := range madeUp {
		in := apitypes.EnterpriseServerInput{Name: s.name, Note: s.note, Entries: []apitypes.ServerEntryInput{}}
		for _, e := range have[s.name].Entries {
			in.Entries = append(in.Entries, settings.Typed(e))
		}
		for _, a := range s.at {
			for _, place := range a.places(now) {
				e, err := settings.ReadEntry(place + " " + a.entry)
				if err != nil {
					return fmt.Errorf("the server %s: %w", s.name, err)
				}
				in.Entries = append(in.Entries, e)
			}
		}
		if len(in.Entries) == 0 {
			continue // a smaller network has no such site
		}
		if old, there := have[s.name]; there {
			_, _, err = store.EnterpriseServers.Update(ctx, audit.System, old.Id, old.Revision, in, false)
		} else {
			_, _, err = store.EnterpriseServers.Create(ctx, audit.System, in, false)
		}
		if err != nil {
			return fmt.Errorf("the server %s: %w", s.name, err)
		}
	}
	return nil
}

// places gives the addresses of an entry in the network that is there.
func (a at) places(now *model.Settings) (out []string) {
	codes := map[uint32]string{}
	for _, s := range now.Sites {
		codes[s.ID] = s.Code
	}
	for _, site := range strings.Fields(a.sites) {
		for i := range now.Ranges {
			r := &now.Ranges[i]
			if codes[r.Site] != site || r.Function != a.function || r.Prefix.Addr().Is4() && !a.four || r.Prefix.Addr().Is6() && !a.six {
				continue
			}
			if a.host == 0 {
				out = append(out, r.Prefix.String())
				continue
			}
			out = append(out, flogen.Host(r.Prefix, a.host-1).String())
		}
	}
	return out
}
