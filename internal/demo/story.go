package demo

import (
	"fmt"
	"math"
	"slices"
	"time"

	"github.com/robert-patrick-texas/flo/internal/flogen"
)

// story says what happens in the made-up network, hour by hour. An hour depends on nothing but its time and the start of the
// demo, so it can be made again at any time, and it is the same.
type story struct {
	begin time.Time      // the first hour, UTC
	zone  *time.Location // people work by its clock
	rate  int            // records a second in the busiest time of a working day
	plan  flogen.Plan
}

// network is the size of the demo: 40 field sites, 4 data centers and 2 clouds, with some 60 routers.
var network = flogen.Plan{Centers: 4, Gateways: 2, Sites: 40, Extras: true, Tunnels: "wrong"}

const busiest = 60 // records a second

// atWork is the share of the busiest rate at each hour of a working day. Evening and night belong to a few people.
var atWork = [24]float64{.12, .10, .10, .10, .12, .18, .32, .58, .85, .97, 1, .96, .84, .92, 1, .98, .90, .70, .48, .36, .30, .24, .18, .14}

// load gives the share at a time. Between two hours it goes evenly from one to the next.
func (s *story) load(at time.Time) float64 {
	at = at.In(s.zone)
	h := float64(at.Hour()) + float64(at.Minute())/60
	i := int(h)
	share := atWork[i] + (h-float64(i))*(atWork[(i+1)%24]-atWork[i])
	if day := at.Weekday(); day == time.Saturday || day == time.Sunday {
		share = .10 + .18*share
	}
	return share * (1 + .06*math.Sin(float64(at.Unix()/600))) // no two days are quite the same
}

const step = 10 * 60 // seconds: how often the rate changes

// hour gives the scenario of one hour that begins at a time.
func (s *story) hour(from time.Time) *flogen.Scenario {
	n := int(3600 / step)
	rates := make([]int, n)
	for i := range rates {
		rates[i] = max(1, int(float64(s.rate)*s.load(from.Add(time.Duration(i)*step*time.Second))))
	}
	base := slices.Min(rates)
	x := &flogen.Scenario{Name: "demo", Seed: uint64(from.Unix()), From: from, Minutes: 60, Clock: "traffic", Hosts: 1, Network: s.plan,
		Traffic: flogen.Traffic{RecordsPerSecond: base, IPv6: .2}}
	for i, r := range rates {
		if r > base {
			x.Traffic.Bursts = append(x.Traffic.Bursts, flogen.Burst{From: int64(i * step), To: int64((i + 1) * step), RecordsPerSecond: r})
		}
	}
	x.Flows = slices.Concat(s.backups(from), s.busyHost(from), s.growing(from), s.copying(), s.newServer(from), s.asksEverybody(from), s.threat(), s.oddPort(from), s.remote(from))
	return x
}

// bulk is one long transfer from one end to another, in Mbit/s.
func bulk(from, to, app string, start, length, mbps float64) flogen.Spec {
	bytes := uint64(mbps * 125_000 * length)
	return flogen.Spec{From: from, To: to, Family: 4, App: app, Start: start, Length: length, Bytes: bytes, Packets: bytes / 1400, ReplyBytes: bytes / 40, ReplyPackets: bytes / 40 / 60}
}

// backups run at night: each site has an hour of its own, between 22 and 4.
func (s *story) backups(from time.Time) (out []flogen.Spec) {
	for i := 1; i <= s.plan.Sites; i++ {
		if (22+i%6)%24 == from.In(s.zone).Hour() {
			out = append(out, bulk(fmt.Sprintf("S%02d servers 1", i), fmt.Sprintf("DC%d storage 1", 1+i%s.plan.Centers), "backup", float64(40*(i%9)), float64(2900+60*(i%5)), float64(14+3*(i%9))))
		}
	}
	return out
}

const busySite = "S03"

// busyHost is one person at S03 who sends files to a cloud. Every third day it is far too much.
func (s *story) busyHost(from time.Time) []flogen.Spec {
	at, mbps := from.In(s.zone), 9.0
	if at.YearDay()%3 == 0 && at.Hour() >= 13 && at.Hour() < 17 {
		mbps = 75
	}
	return []flogen.Spec{bulk(busySite+" users 7", "provider 2", "web", 30, 3500, mbps)}
}

const growingSite = "S20"

// growing is the traffic of one site, which grows each day until its circuit is nearly full.
func (s *story) growing(from time.Time) []flogen.Spec {
	days := min(24, max(0, from.Sub(s.begin).Hours()/24))
	if s.load(from) < .4 {
		return nil
	}
	return []flogen.Spec{bulk("DC1 servers 12", growingSite+" servers 2", "files", 20, 3500, 14+3*days)}
}

const narrowSite = "S27"

// copying never ends, and nearly fills the narrow circuit of one site. So there is always an open alert that everybody may see: a wall and
// a read-only account show none about the ranges of alertRules.
func (s *story) copying() []flogen.Spec {
	return []flogen.Spec{bulk("DC1 servers 5", narrowSite+" servers 3", "files", 0, 3599, 21)}
}

// hasNew says that the new server is there.
func (s *story) hasNew(at time.Time) bool { return !at.Before(s.begin.AddDate(0, 0, 8)) }

// newServer is a place on the Internet that nobody asked before the ninth day. From then on only a server at S05 does: see spare.
func (s *story) newServer(from time.Time) (out []flogen.Spec) {
	if !s.hasNew(from) {
		return nil
	}
	return []flogen.Spec{bulk("S05 servers 3", newPlace, "web", 200, 900, 2)}
}

// asksEverybody is a host at S12 that tries many others, one after the other, every third hour.
func (s *story) asksEverybody(from time.Time) (out []flogen.Spec) {
	if from.Unix()/3600%3 != 0 {
		return nil
	}
	for i := range 240 {
		app := "files"
		if i%3 == 0 {
			app = "shell"
		}
		out = append(out, flogen.Spec{From: "S12 users 9", To: fmt.Sprintf("S%02d users %d", 13+i%(s.plan.Sites-12), 1+i%100), Family: 4, App: app, Start: float64(300 + 4*i), Bytes: 120, Packets: 2})
	}
	return out
}

// oddPort is a person at S17 whose computer talks to one at S31 by a port that nobody else uses, in the hours of work.
func (s *story) oddPort(from time.Time) []flogen.Spec {
	if s.load(from) < .4 {
		return nil
	}
	return []flogen.Spec{{From: "S17 users 6", To: "S31 users 11", Family: 4, App: "odd", Start: 1200, Length: 50, Bytes: 40_000, Packets: 60, ReplyBytes: 900_000, ReplyPackets: 800}}
}

// threat is a host at S08 that calls an address on the threat list every ten minutes. The firewall stops it: see blocked.
func (s *story) threat() (out []flogen.Spec) {
	for i := range 6 {
		out = append(out, flogen.Spec{From: "S08 users 22", To: "threat 1", Family: 4, App: "web", Start: float64(100 + i*600), Length: 2, Bytes: 1800, Packets: 9})
	}
	return out
}

// remote are the people on the two VPNs and on the zero trust service, and the partner. Outside, the Internet routers see them encrypted. The page VPN and
// partners finds what is wrong with three of the four: see the plan "wrong" of package flogen, and mainDown.
func (s *story) remote(from time.Time) (out []flogen.Spec) {
	hour := from.In(s.zone).Hour()
	share := s.load(from)
	add := func(from, to, app string, start, length, mbps float64) {
		f := bulk(from, to, app, start, length, mbps*(.4+.6*share))
		f.Bytes, f.ReplyBytes, f.Packets, f.ReplyPackets = f.ReplyBytes, f.Bytes, f.ReplyPackets, f.Packets // they receive more than they send
		out = append(out, f)
	}
	for _, x := range []struct {
		from, to, app string
		people        int // at the busiest time
		mbps          float64
	}{{"VPN1 users", "DC1 servers 4", "web", 8, 6}, {"VPN2 users", "DC2 servers 6", "files", 8, 5}, {"ACCESS users", "DC1 servers 8", "web", 4, 4}, {"ACCESS-WEST users", "DC2 servers 9", "web", 2, 4}} {
		for i := range max(2, int(math.Round(share*float64(x.people)))) {
			add(fmt.Sprintf("%s %d", x.from, 1+(hour*x.people+i)%100), x.to, x.app, float64(15+20*i), 3400, x.mbps) // others come each hour
		}
	}
	for i := range 6 { // in pieces, so that a tunnel that fails shows at once
		add("partner 1", "DC1 servers 3", "database", float64(5+600*i), 590, 7)
	}
	return out
}

// mainDown says when the main tunnel of the partner is down: each day from 02:14 on. Its backup carries the traffic then.
func (s *story) mainDown(ms int64) bool {
	at := time.UnixMilli(ms).In(s.zone)
	return at.Hour()*60+at.Minute() >= 2*60+14
}
