package flogen

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// Spec is one conversation that a scenario file names.
type Spec struct {
	From   string  `toml:"from"` // "S01 users 3", "DC1 servers 1", "CLOUD1 servers 1", "internet 5", "partner 1", "threat 1", "unknown 1"
	To     string  `toml:"to"`   // the same, or "multicast 1"
	Family int     `toml:"family"`
	Count  int     `toml:"count"` // so many of them, each one from the next host and second. 0: one
	App    string  `toml:"app"`   // a word of apps, such as "web". "": web
	Start  float64 `toml:"start"` // seconds from the start of the scenario
	Length float64 `toml:"length"`

	Bytes        uint64 `toml:"bytes"` // of the client. None: the file has the answer only
	Packets      uint64 `toml:"packets"`
	ReplyBytes   uint64 `toml:"reply_bytes"`
	ReplyPackets uint64 `toml:"reply_packets"`

	Via      []string `toml:"via"` // words of ways
	ReplyVia []string `toml:"reply_via"`
	Split    bool     `toml:"split"`
}

// talks makes the conversations of a spec, in IPv4 and in IPv6 when it names no family. from and last are the times of the
// scenario in ms.
func (n *Network) talks(s *Spec, from, last int64) ([]*Talk, error) {
	families := []int{0, 1}
	switch s.Family {
	case 0:
	case 4:
		families = families[:1]
	case 6:
		families = families[1:]
	default:
		return nil, fmt.Errorf("family must be 4 or 6, and not %d", s.Family)
	}
	possible := func(v volume) bool {
		return v.Packets == 0 && v.Bytes == 0 || v.Bytes >= 20*v.Packets && v.Bytes <= 9000*v.Packets && v.Packets > 0 && float64(v.Packets) >= s.Length
	}
	up, down := volume{s.Bytes, s.Packets}, volume{s.ReplyBytes, s.ReplyPackets}
	if !possible(up) || !possible(down) || up.Packets+down.Packets == 0 {
		return nil, fmt.Errorf("a flow from %q needs a packet for each second, and 20 to 9000 bytes for each packet", s.From)
	}
	count := max(1, s.Count)
	switch {
	case !(s.Start >= 0 && s.Length >= 0) || s.Count < 0:
		return nil, fmt.Errorf("start, length and count cannot be below 0")
	case s.Start+s.Length+float64(count-1) > float64(last-from)/1000: // before any is made: so this limits count too
		return nil, fmt.Errorf("it goes on past the end of the scenario")
	case s.Split && s.Packets < 2:
		return nil, fmt.Errorf("split needs 2 packets or more")
	}
	var out []*Talk
	for i := range count {
		for _, f := range families {
			t, err := n.talk(s, f, i)
			if err != nil {
				return nil, err
			}
			t.Start = from + int64(s.Start*1000) + int64(i)*1000
			out = append(out, t)
		}
	}
	return out, nil
}

func (n *Network) talk(s *Spec, family, i int) (*Talk, error) {
	client, err := n.find(s.From, family, i)
	if err != nil {
		return nil, err
	}
	server, err := n.find(s.To, family, i)
	if err != nil {
		return nil, err
	}
	if err := n.possible(client, server, s); err != nil {
		return nil, fmt.Errorf("from %q to %q: %w", s.From, s.To, err)
	}
	word := s.App
	if word == "" {
		word = "web"
	}
	a := appByWord(word)
	if a == nil {
		return nil, fmt.Errorf("there is no app %q", word)
	}
	t := a.talk(client, server, a.ports[0], uint16(firstClientPort+i%clientPorts), n.extras)
	t.Length, t.Up, t.Down = int64(s.Length*1000), volume{s.Bytes, s.Packets}, volume{s.ReplyBytes, s.ReplyPackets}
	t.Split = s.Split
	t.There.NAT, t.Back.NAT = i, i
	for _, w := range s.Via {
		if err := t.There.take(w, client, server); err != nil {
			return nil, err
		}
	}
	for _, w := range s.ReplyVia {
		if err := t.Back.take(w, server, client); err != nil {
			return nil, err
		}
	}
	if slices.Contains(s.Via, publishedWord) {
		t.There.Public, t.There.Server = n.published(server.at.home, family, i)
		t.Server = t.There.Server
		if client.at == nil { // the firewall translates the answer too. A client inside gets it directly
			t.Back.Public = t.There.Public
		}
	}
	return t, nil
}

// find reads the end of a spec: a place, the part of the network for a site, and the number of the host. plus counts on from it.
func (n *Network) find(text string, family, plus int) (*End, error) {
	w := strings.Fields(text)
	bad := fmt.Errorf("%q is no end of a flow: write \"S01 users 3\" or \"internet 5\"", text)
	if len(w) < 2 {
		return nil, bad
	}
	i, err := strconv.Atoi(w[len(w)-1])
	if err != nil || i < 1 {
		return nil, bad
	}
	i += plus - 1
	if len(w) == 3 {
		s, err := n.mustSite(w[0])
		if err != nil {
			return nil, err
		}
		if z := s.zones[w[1]]; z != nil && z[family].hosts > 0 && !s.translated(w[1]) {
			return n.end(z[family], i), nil
		}
		return nil, bad
	}
	one := map[string]*[2]*Zone{"partner": &n.partner, "threat": &n.threat, "watched": &n.watched, "unknown": &n.unknown, "multicast": &n.multicast}
	switch z := one[w[0]]; {
	case w[0] == "unknown" && len(n.Fields) == 0:
		return nil, fmt.Errorf("%q needs a field site: these people sit in the first one", text)
	case z != nil:
		return n.end(z[family], i), nil
	case w[0] == "internet":
		return n.end(n.outside[2*(i%(len(n.outside)/2))+family], i), nil
	case w[0] == "provider":
		return n.end(n.providers[2*(i%(len(n.providers)/2))+family], i), nil
	}
	return nil, bad
}
