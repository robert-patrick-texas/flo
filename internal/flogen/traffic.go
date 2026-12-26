package flogen

import (
	"math"
	"math/rand/v2"
)

// maker makes conversations at random. The same seed gives the same ones.
type maker struct {
	n       *Network
	t       Traffic
	rng     *rand.Rand
	last    int64 // end of the scenario in ms
	from    int64 // its start in s
	owed    float64
	weights int
	people  []*Site // the field sites. Large ones stand there more often
}

func newMaker(n *Network, s *Scenario) *maker {
	m := &maker{n: n, t: s.Traffic, rng: rand.New(rand.NewPCG(s.Seed, 0xf10)), last: lastEnd(s), from: s.From.Unix()}
	for i := range apps {
		m.weights += apps[i].weight
	}
	for _, f := range n.Fields {
		m.people = append(m.people, f)
		if f.core != nil {
			m.people = append(m.people, f, f, f)
		}
	}
	return m
}

// lastEnd is when the last packet of a flow passes: before the end, although later routers see it later.
func lastEnd(s *Scenario) int64 { return s.to().UnixMilli() - 1000 }

// rate is how many records the conversations of this second bring.
func (m *maker) rate(sec int64) float64 {
	r := float64(m.t.RecordsPerSecond)
	for _, b := range m.t.Bursts {
		if at := sec - m.from; at >= b.From && at < b.To {
			r = float64(b.RecordsPerSecond)
		}
	}
	if m.t.Day { // quiet at 3 at night and busy at 3 in the afternoon, UTC
		hour := float64(sec%86400) / 3600
		r *= 1 - 0.8*math.Cos((hour-3)/24*2*math.Pi)
	}
	return r
}

// second gives the conversations that begin in one second.
func (m *maker) second(sec int64, give func(*Leg)) {
	if m.t.RecordsPerSecond == 0 && len(m.t.Bursts) == 0 {
		return
	}
	for m.owed += m.rate(sec); m.owed > 0; {
		t := m.talk()
		t.Start = min(sec*1000+m.rng.Int64N(1000), m.last)
		for _, l := range m.n.legs(t, m.last) {
			m.owed -= float64(l.records())
			give(l)
		}
	}
}

func (m *maker) app() *app {
	i := m.rng.IntN(m.weights)
	for j := range apps {
		if i -= apps[j].weight; i < 0 {
			return &apps[j]
		}
	}
	return &apps[0]
}

func one[T any](m *maker, from []T) T { return from[m.rng.IntN(len(from))] }

// some gives a host of a zone. The first ones are the busiest.
func (m *maker) some(z *Zone) *End {
	return m.n.end(z, min(m.rng.IntN(max(1, z.hosts)), m.rng.IntN(max(1, z.hosts))))
}

func (m *maker) family() int { return b2i(m.rng.Float64() < m.t.IPv6) }

// talk makes one conversation, by who starts it.
func (m *maker) talk() *Talk {
	n, f := m.n, m.family()
	g := one(m, n.Centers[:n.gateways])
	kind := m.rng.IntN(100)
	if len(m.people) == 0 && kind < 80 {
		kind = 80 + kind%20
	}
	switch {
	case kind < 80:
		return m.person(f)
	case kind < 84: // one server to another
		return m.make([]string{"database", "backup", "files", "directory"}, m.some(one(m, n.Centers).zones["servers"][f]), []string{"center", "storage"})
	case kind < 88: // a server to the Internet
		from := one(m, n.Centers)
		return m.make([]string{"web"}, m.some(from.zones[one(m, []string{"servers", "public"})][f]), []string{"internet", "provider"})
	case kind < 92:
		return m.make([]string{"database", "web", "directory"}, m.some(one(m, n.Clouds).zones["servers"][f]), []string{"center", "field"})
	case kind < 97: // the Internet to a site with a line of its own, or to a published server
		t := m.make([]string{"web"}, m.some(m.outside(f)), nil)
		t.Port = 443
		if s := one(m, n.Fields); s.zones["public"] != nil {
			t.Server = m.some(s.zones["servers"][f])
			t.There.Direct, t.There.Public, t.Back.Direct = true, n.end(s.zones["public"][f], 0), true
			return t
		}
		public, server := n.published(g, f, m.rng.IntN(publishedServers))
		t.Server = server
		t.There.Public, t.There.Server, t.Back.Public = public, server, public
		t.There.Across = m.rng.IntN(10) == 0
		return t
	default: // a partner
		return m.make([]string{"web", "shell", "database"}, m.some(n.partner[f]), []string{"center"})
	}
}

func (m *maker) person(f int) *Talk {
	s := one(m, m.people)
	part := []string{"users", "users", "users", "users", "site", "servers", "contractors"}[m.rng.IntN(7)]
	a := m.app()
	if a.category == "Voice and video" {
		part = "voice"
	}
	from := m.some(s.zones[part][f])
	switch m.rng.IntN(400) {
	case 0:
		if n := m.n.unknown[f]; n.at != nil {
			from = m.some(n)
		}
	case 1: // a camera
		t := m.make([]string{"video"}, m.some(s.zones["servers"][f]), nil)
		t.Server, t.Down = m.some(m.n.multicast[f]), volume{}
		return t
	case 2: // a list that nobody should talk to
		t := m.make([]string{"web"}, from, nil)
		t.Server = m.some(one(m, []*Zone{m.n.threat[f], m.n.watched[f]}))
		return t
	case 3: // a published server by its public address, turned back at the firewall
		if s.edge != nil {
			t := m.make([]string{"web"}, from, nil)
			t.There.Public, t.There.Server = m.n.published(s.home, f, m.rng.IntN(publishedServers))
			t.Server = t.There.Server
			return t
		}
	}
	return m.finish(a, from, one(m, a.to))
}

// make makes a conversation with one of these apps to one of these places. No places: the caller sets the server.
func (m *maker) make(words []string, from *End, to []string) *Talk {
	a := appByWord(one(m, words))
	if to == nil {
		return m.finish(a, from, "")
	}
	return m.finish(a, from, one(m, to))
}

func (m *maker) finish(a *app, from *End, to string) *Talk {
	server := from
	if to != "" {
		server = m.server(a, from, to)
	}
	t := a.talk(from, server, one(m, a.ports), uint16(firstClientPort+m.rng.IntN(clientPorts)), m.n.extras)
	a.amounts(m.rng, t)
	t.There.NAT = m.rng.IntN(20)
	t.There.Second, t.Back.Second = m.rng.IntN(2) == 0, m.rng.IntN(2) == 0
	t.There.Inet2, t.Back.Inet2 = m.rng.IntN(2) == 0, m.rng.IntN(3) == 0
	t.There.OverIt = m.rng.IntN(10) == 0
	t.There.Backup = m.rng.IntN(5) == 0
	t.Back.Backup, t.Back.NAT = t.There.Backup, t.There.NAT
	if from.at != nil && from.at.edge != nil && shapeOf(from.at.number).line && from.at.Kind == 1 && m.rng.IntN(3) > 0 {
		t.There.Direct, t.Back.Direct = server.at == nil, server.at == nil
	}
	return t
}

func (m *maker) outside(f int) *Zone { return m.n.outside[2*m.rng.IntN(len(m.n.outside)/2)+f] }

// server finds the other end, by the words of apps.
func (m *maker) server(a *app, from *End, to string) *End {
	f, n := b2i(from.Address.Is6()), m.n
	switch to {
	case "internet":
		return m.some(m.outside(f))
	case "microsoft":
		return m.some(n.providers[f])
	case "provider":
		return m.some(n.providers[2+2*m.rng.IntN(len(n.providers)/2-1)+f])
	case "cloud":
		return m.some(one(m, n.Clouds).zones["servers"][f])
	case "storage":
		return m.other(from, one(m, n.Centers).zones["storage"][f])
	case "voice":
		s := one(m, m.people)
		if s.edge != nil && s != from.at {
			return m.some(s.zones["voice"][f])
		}
	case "site":
		if from.at != nil && from.at.edge != nil && from.at.Kind == 1 {
			return m.other(from, from.at.zones["servers"][f])
		}
	case "field":
		if len(m.people) > 0 {
			return m.some(one(m, m.people).zones["servers"][f])
		}
	}
	return m.other(from, one(m, n.Centers).zones["servers"][f])
}

// other gives a host that is not the one that asks.
func (m *maker) other(from *End, z *Zone) *End {
	for {
		if e := m.some(z); e != from {
			return e
		}
	}
}
