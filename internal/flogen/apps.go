package flogen

import "math/rand/v2"

// app is a kind of conversation. The name of its category is said here, and a test holds it against the rules.
type app struct {
	word     string // in a scenario file
	category string
	protocol uint8
	ports    []uint16
	dscp     uint8
	weight   int // how often a person starts one
	to       []string
	up, down int64 // bytes in the middle of the range
	seconds  int64 // length, likewise
	size     int64 // bytes of a full packet
}

// The words in "to" are the cases of (*maker).server.
var apps = []app{
	{"web", "Web browsing", 6, []uint16{443, 443, 443, 80, 8443}, 0, 30, []string{"internet", "internet", "internet", "provider", "cloud", "center"}, 6_000, 250_000, 12, 1400},
	{"microsoft", "Microsoft 365", 6, []uint16{443}, 0, 14, []string{"microsoft"}, 40_000, 400_000, 45, 1400},
	{"voice", "Voice and video", 17, []uint16{16384, 20000, 24000, 32000}, 46, 8, []string{"voice"}, 1_500_000, 1_500_000, 150, 200},
	{"video", "Voice and video", 17, []uint16{16500, 20002}, 34, 3, []string{"voice", "center"}, 30_000_000, 30_000_000, 240, 1100},
	{"names", "Directory and names", 17, []uint16{53, 53, 53, 123}, 0, 22, []string{"center"}, 80, 220, 0, 220},
	{"directory", "Directory and names", 6, []uint16{88, 389, 636, 135}, 0, 7, []string{"center"}, 3_000, 9_000, 2, 1400},
	{"files", "File services", 6, []uint16{445, 445, 2049}, 0, 7, []string{"center", "site", "site"}, 200_000, 9_000_000, 60, 1400},
	{"mail", "Mail", 6, []uint16{587, 993, 25}, 0, 4, []string{"center"}, 60_000, 120_000, 5, 1400},
	{"database", "Databases", 6, []uint16{1433, 5432, 1521}, 0, 4, []string{"center", "cloud"}, 15_000, 300_000, 40, 1400},
	{"shell", "Remote access", 6, []uint16{22, 3389}, 0, 3, []string{"center", "site"}, 90_000, 900_000, 300, 900},
	{"backup", "Backup", 6, []uint16{13724, 10050}, 8, 1, []string{"storage"}, 400_000_000, 2_000_000, 400, 1400},
	{"control", "Network control", 17, []uint16{161, 514}, 16, 3, []string{"center"}, 400, 700, 0, 400},
	{"ping", "Network control", 1, []uint16{0}, 0, 2, []string{"center", "internet"}, 400, 400, 4, 100},
	{"printing", "Unclassified", 6, []uint16{9100, 6100}, 0, 4, []string{"site", "center"}, 300_000, 4_000, 8, 1400},
	{"odd", "Unclassified", 6, []uint16{4444}, 0, 0, []string{"site"}, 20_000, 60_000, 30, 900}, // nobody starts one, but a scenario that names it
}

func appByWord(word string) *app {
	for i := range apps {
		if apps[i].word == word {
			return &apps[i]
		}
	}
	return nil
}

func (a *app) talk(client, server *End, port, clientPort uint16, extras bool) *Talk {
	t := &Talk{Client: client, Server: server, Port: port, ClientPort: clientPort, Protocol: a.protocol, DSCP: a.dscp, App: a.category}
	switch {
	case a.protocol == icmp4 && client.Address.Is6():
		t.Protocol = icmp6
	case a.protocol == tcp:
		t.upFlags, t.downFlags = 0x1b, 0x1b // SYN, PSH, ACK and FIN
	}
	// Without the list of its addresses, nothing tells Microsoft 365 from another web site.
	if extras && server.Provider == "Microsoft 365" && port == 443 {
		t.App = "Microsoft 365"
	} else if a.category == "Microsoft 365" {
		t.App = "Web browsing"
	}
	return t
}

// amounts draws the size and the length of a conversation: most are small, and a few are many times larger.
func (a *app) amounts(rng *rand.Rand, t *Talk) {
	times := 0.2 + rng.ExpFloat64()
	if rng.IntN(50) == 0 {
		times *= 8
	}
	t.Length = int64(float64(a.seconds*1000)*(0.2+rng.ExpFloat64())) + rng.Int64N(400)
	t.Length = min(t.Length, 2*3600*1000)
	t.Up, t.Down = a.volume(rng, a.up, times, t.Length), a.volume(rng, a.down, times, t.Length)
}

func (a *app) volume(rng *rand.Rand, middle int64, times float64, length int64) volume {
	bytes := max(64, int64(float64(middle)*times)+rng.Int64N(97))
	packets := max(1, bytes/a.size, length/500) // two packets a second at least, so that no record is empty
	return volume{uint64(max(bytes, 52*packets)), uint64(packets)}
}
