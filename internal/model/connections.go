package model

import (
	"net/netip"
	"slices"
	"time"

	"github.com/robert-patrick-texas/flo/internal/tunnels"
)

// Connection is a VPN, a zero trust service or a partner (D-81): one inside, and one tunnel or several.
type Connection struct {
	ID      uint32         `json:"id"`
	Name    string         `json:"name"`
	Kind    string         `json:"kind"`             // ConnectionVPN, ConnectionZeroTrust or ConnectionPartner
	Site    uint32         `json:"site,omitempty"`   // the inside: a site that lies behind a firewall. 0: Ranges says it
	Ranges  []netip.Prefix `json:"ranges,omitempty"` // the inside, as for a partner
	Hides   bool           `json:"hides,omitempty"`  // many people stand behind one address inside
	Tunnels []Tunnel       `json:"tunnels"`          // in the order in which they were typed
	Changed time.Time      `json:"changed,omitzero"` // since then every record was counted by its tunnels as they are. Zero: not known
}

// The kinds of a connection, by who is at the other end.
const (
	ConnectionVPN       = "vpn"        // each person, at any address
	ConnectionZeroTrust = "zero-trust" // the cloud of a provider
	ConnectionPartner   = "partner"    // the gateway of the partner
)

// Tunnel is one way by which the encrypted traffic of a connection goes. Its number stands in tunnel_5m and tunnel_1h.
type Tunnel struct {
	ID       uint32         `json:"id"`
	Outside  []netip.Addr   `json:"outside"`            // of the gateway or the connector here, as the Internet sees them
	Other    []netip.Prefix `json:"other,omitempty"`    // the other end. Empty, and no Provider: anybody
	Provider uint32         `json:"provider,omitempty"` // Provider.Number: the other end is on this list too. 0: on none
	EndsAt   uint32         `json:"ends_at,omitempty"`  // the site of the gateway. 0: not said
	Use      string         `json:"use"`                // TunnelAny, TunnelMain or TunnelBackup
	Ports    []tunnels.Port `json:"ports,omitempty"`    // of the gateway, beside those that flo knows
}

// What a tunnel is for, beside the others of its connection.
const (
	TunnelAny    = "any" // the nearest one, or a shared load
	TunnelMain   = "main"
	TunnelBackup = "backup"
)

// Tunnels gives the rule which tunnel a flow record outside the firewall belongs to. The error is a tunnels.Conflict when two would take the
// same records: whoever saves a connection refuses that.
func (s *Settings) Tunnels() (*tunnels.Table, error) {
	var list []tunnels.Tunnel
	for _, c := range s.Connections {
		for _, x := range c.Tunnels {
			t := tunnels.Tunnel{Number: x.ID, Outside: x.Outside, Other: x.Other, Anybody: len(x.Other) == 0 && x.Provider == 0, Ports: x.Ports}
			if i := slices.IndexFunc(s.Providers, func(p Provider) bool { return p.Number == x.Provider }); i >= 0 {
				t.Listed = s.Providers[i].Prefixes
			}
			list = append(list, t)
		}
	}
	return tunnels.New(list)
}

// Limits gives the numbers by which flo judges routers and tunnels.
func (s *Settings) Limits() Limits { return LimitsOf(s.CheckLimits) }
