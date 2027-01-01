// Package flogen makes the flows of a made-up network: sites, routers and conversations from a scenario file. It gives
// the settings that flo needs, what each router sends as NetFlow v9 and IPFIX, and the totals that flo must then show.
//
// Read it in this order: plan.go (the network), path.go (which routers a flow crosses), traffic.go and spec.go (the
// conversations), run.go (time), wire.go (packets), fault.go (what goes wrong on purpose).
package flogen

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/pelletier/go-toml/v2"
)

// Scenario is one file of testdata/scenarios.
type Scenario struct {
	Name    string    `toml:"-"` // of the file
	About   string    `toml:"about"`
	Seed    uint64    `toml:"seed"`
	From    time.Time `toml:"from"` // UTC, a whole minute
	Minutes int64     `toml:"minutes"`
	Clock   string    `toml:"clock"` // collector.clock that flod needs: "traffic", the default, or "system"
	Hosts   int       `toml:"hosts"` // how many of the busiest hosts the truth names

	Network Plan        `toml:"network"`
	Traffic Traffic     `toml:"traffic"`
	Flows   []Spec      `toml:"flow"`
	Routers []RouterSet `toml:"router"`
	Faults  []Fault     `toml:"fault"`
}

// Plan is the size of the network. The number of a field site decides what it has: see shapeOf.
type Plan struct {
	Centers  int    `toml:"centers"`  // DC1 and up
	Gateways int    `toml:"gateways"` // the first of them that lead to the Internet and to a cloud
	Sites    int    `toml:"sites"`    // S01 and up
	SiteList []int  `toml:"site_list"`
	LANs     []int  `toml:"lans"`    // of these field sites, the ones whose router measures both directions on its two LANs, and nothing on its tunnel and on its line to the Internet
	Behind   bool   `toml:"behind"`  // a DMZ and a VPN behind the firewall of each gateway: DMZ1 and VPN1 behind DC1
	Ways     bool   `toml:"ways"`    // several ways in: the data centers have one network of servers, CLOUD1 has an edge router at DC2 too, and POOL1 lies behind the firewalls of DC1 and DC2
	Tunnels  string `toml:"tunnels"` // VPNs, a zero trust service and a partner with encrypted tunnels: "right" or "wrong" (outer.go). "": none
	Extras   bool   `toml:"extras"`  // what no CSV file brings: address lists of providers, and a group and a rule that use them
}

// Traffic is made at random. Without a rate there are only the flows that the file names.
type Traffic struct {
	RecordsPerSecond int     `toml:"records_per_second"` // of all routers together, once the traffic flows
	Day              bool    `toml:"day"`                // the rate follows the hours: that is the mean
	IPv6             float64 `toml:"ipv6"`               // share of the conversations
	Bursts           []Burst `toml:"burst"`
}

// Burst is a time with a higher rate, in seconds from the start. Bursts follow one another.
type Burst struct {
	From             int64 `toml:"from"`
	To               int64 `toml:"to"`
	RecordsPerSecond int   `toml:"records_per_second"`
}

// RouterSet changes the export settings of one router.
type RouterSet struct {
	Name     string `toml:"name"`
	Active   int64  `toml:"active"`   // seconds. 0: 60
	Inactive int64  `toml:"inactive"` // seconds. 0: 15
	Full     bool   `toml:"full"`     // it reports a long flow with the next full minute after the active timeout, as Juniper routers do
	Domains  int    `toml:"domains"`  // observation domains, such as line cards. 0: 1
	Format   string `toml:"format"`   // "netflow-v9" or "ipfix". "": by the kind of router
}

// Load reads a scenario file.
func Load(path string) (*Scenario, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("the scenario cannot be read: %w", err)
	}
	s := new(Scenario)
	d := toml.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if err := d.Decode(s); err != nil {
		return nil, fmt.Errorf("%s has a mistake: %w", path, err)
	}
	base := filepath.Base(path)
	s.Name = base[:len(base)-len(filepath.Ext(base))]
	if err := s.check(); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return s, nil
}

// The limits follow the address plan, and the memory that a run may take.
const (
	maxSites   = 250
	maxCenters = 6
	maxMinutes = 31 * 24 * 60
	maxRate    = 1_000_000
	maxHosts   = 10_000
	maxDomains = 16
)

func (s *Scenario) check() error {
	if s.Clock == "" {
		s.Clock = "traffic"
	}
	if s.Hosts == 0 {
		s.Hosts = 20
	}
	p := &s.Network
	switch {
	case s.From.IsZero() || !s.From.Equal(s.From.Truncate(time.Minute)):
		return fmt.Errorf("from must be a whole minute, such as 2026-12-14T10:00:00Z")
	case s.From.Before(published):
		return fmt.Errorf("from must be %s or later: the settings begin then", published.Format(time.DateOnly))
	case s.Minutes < 1 || s.Minutes > maxMinutes:
		return fmt.Errorf("minutes must be 1 to %d", maxMinutes)
	case s.Clock != "traffic" && s.Clock != "system":
		return fmt.Errorf("clock must be traffic or system")
	case s.Hosts < 0 || s.Hosts > maxHosts:
		return fmt.Errorf("hosts must be 1 to %d", maxHosts)
	case p.Centers < 1 || p.Centers > maxCenters || p.Gateways < 1 || p.Gateways > p.Centers:
		return fmt.Errorf("the network needs 1 to %d centers, and 1 or more gateways among them", maxCenters)
	case p.Ways && (p.Centers < 2 || p.Centers > 3 || p.Gateways != p.Centers):
		return fmt.Errorf("ways needs 2 or 3 centers, and all of them gateways")
	case p.Tunnels != "" && p.Tunnels != tunnelsRight && p.Tunnels != tunnelsWrong:
		return fmt.Errorf("tunnels must be %s or %s, and not %q", tunnelsRight, tunnelsWrong, p.Tunnels)
	case p.Sites < 0 || p.Sites > maxSites:
		return fmt.Errorf("the network can have %d sites at most", maxSites)
	case s.Traffic.RecordsPerSecond < 0 || s.Traffic.RecordsPerSecond > maxRate:
		return fmt.Errorf("records_per_second can be %d at most", maxRate)
	case !(s.Traffic.IPv6 >= 0 && s.Traffic.IPv6 <= 1):
		return fmt.Errorf("ipv6 is a share from 0 to 1")
	}
	for i, n := range p.SiteList {
		if n < 1 || n > maxSites {
			return fmt.Errorf("site_list: %d is not a site number from 1 to %d", n, maxSites)
		}
		if slices.Contains(p.SiteList[:i], n) {
			return fmt.Errorf("site_list: %d is there twice", n)
		}
	}
	for _, n := range p.LANs {
		if !slices.Contains(p.SiteList, n) {
			return fmt.Errorf("lans: site_list does not have %d", n)
		}
	}
	free := int64(0)
	for _, b := range s.Traffic.Bursts {
		if b.From < free || b.To <= b.From || b.To > s.Minutes*60 || b.RecordsPerSecond <= s.Traffic.RecordsPerSecond || b.RecordsPerSecond > maxRate {
			return fmt.Errorf("a burst needs from and a later to, both inside the scenario. Its rate is above the usual one, and %d at most. It begins after the one before it", maxRate)
		}
		free = b.To
	}
	s.From = s.From.UTC()
	return nil
}

func (s *Scenario) to() time.Time { return s.From.Add(time.Duration(s.Minutes) * time.Minute) }

// Busiest is the highest rate of the scenario, in records a second.
func (s *Scenario) Busiest() int {
	r := s.Traffic.RecordsPerSecond
	if s.Traffic.Day {
		r = r * 9 / 5
	}
	for _, b := range s.Traffic.Bursts {
		r = max(r, b.RecordsPerSecond)
	}
	return r
}
