package tunnels

import (
	"context"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/format"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/tunnels"
)

// wrapWords is how people call each way of wrapping.
var wrapWords = map[tunnels.Wrap]string{tunnels.ESP: "ESP", tunnels.ESPInUDP: "ESP in UDP", tunnels.UDP: "UDP tunnel", tunnels.TLS: "TLS", tunnels.Control: "IKE"}

// said writes what flo says of one connection.
type said struct {
	r   *report
	c   *model.Connection
	x   *apitypes.ConnectionCompared
	in  insideOf
	out *traffic
}

func (s *said) say(fit apitypes.ConnectionComparedFit, text, next string) {
	s.x.Fit, s.x.Text, s.x.Next = fit, text, next
}

// unknown says why the two sides cannot be held against each other, where that is so. Then the outside is null, and flo never calls it too little.
func (s *said) unknown() bool {
	r, c := s.r, s.c
	home := r.site(c.Site)
	sites := func(ids []uint32) string {
		var codes []string
		for _, id := range ids {
			if code := r.codeOf(id); code != "" {
				codes = append(codes, code)
			}
		}
		if len(codes) == 0 {
			return ""
		}
		return " at " + format.Some(codes, 3)
	}
	outside, inside, blind := r.outsideOf(c), r.insideRouters(c), r.blind(c)
	switch {
	case r.counting || !r.period.from.Before(r.period.to):
		s.say("not-counted", "flo has not counted this time yet.", "Look again in a few minutes.")
	case c.Site != 0 && (home == nil || home.Deleted || len(home.Gateways) == 0):
		s.say("not-measured", "The site inside is gone, or it lies behind no firewall any more.", "Say here again what comes out inside.")
	case r.period.from.Before(r.since(c).Truncate(r.period.of)):
		s.say("not-measured", "flo counts the outside only since "+r.begin(r.since(c))+".", "Choose a shorter period.")
	case !s.in.known:
		s.say("not-measured", "flo does not know the inside of this time. "+s.in.why, "Choose a shorter period.")
	case len(outside) == 0 || len(blind) > 0:
		s.say("not-measured", "No router outside the firewall"+sites(blind)+" sends flows to flo.", "Give the interface of the Internet router the role outside.")
	case len(silent(outside, r.seen)) > 0:
		s.say("not-measured", "A router outside did not send all the time: "+r.routers(silent(outside, r.seen))+".", "See Data quality, or choose a time without the gap.")
	case len(silent(inside, r.seen)) > 0:
		s.say("not-measured", "A router inside did not send all the time: "+r.routers(silent(inside, r.seen))+".", "See Data quality, or choose a time without the gap.")
	default:
		return false
	}
	s.notJudged()
	return true
}

// notJudged ends an answer that says nothing of the outside.
func (s *said) notJudged() {
	for _, t := range s.c.Tunnels {
		s.x.Tunnels = append(s.x.Tunnels, apitypes.TunnelCompared{Tunnel: int64(t.ID), Last: s.r.lastOf(t.ID)})
	}
	s.x.Findings = append(s.x.Findings, s.r.elsewhereOf(s.c)...)
}

// unsure says that the two do not fit, and that flo knows a reason which is no fault of the connection: other traffic at that address, or a router inside
// whose flows are missing.
func (s *said) unsure(ctx context.Context, v verdict) (bool, error) {
	switch part := s.in.coverage; v.fit {
	case "less":
		if s.c.Kind == model.ConnectionVPN {
			return false, nil
		}
		hidden, err := s.r.hidden(ctx, s.c, v.low-s.out.both().bytes)
		if !hidden || err != nil {
			return false, err
		}
		s.say("not-apart", "That address carries other traffic too, so the outside is not known.", "Type the other end of the tunnel, or its port.")
	case "more":
		if part.Share != nil && *part.Share >= enough {
			return false, nil
		}
		text := "A part of the inside is missing."
		if len(part.Silent) > 0 {
			var names []string
			for _, x := range part.Silent {
				if !slices.Contains(names, x.Router.Name) {
					names = append(names, x.Router.Name)
				}
			}
			text = "A router inside did not send all the time: " + format.Some(names, 3) + "."
		}
		s.say("not-measured", text, "See Data quality, or choose a time without the gap.")
	default:
		return false, nil
	}
	s.notJudged()
	return true, nil
}

func (r *report) routers(ids []uint32) string {
	var names []string
	for _, x := range r.now.Routers {
		for _, id := range ids {
			if x.ID == id {
				names = append(names, x.Name)
			}
		}
	}
	return format.Some(names, 3)
}

// judged says whether the two fit, with what flo measured and expected.
func (s *said) judged(v verdict) {
	bytes := func(b float64) string { return format.Amount(b, apitypes.MeasureBytes) }
	outside, inside := bytes(v.outside), s.in.both()
	good := "Good: " + bytes(v.low) + " to " + bytes(v.high) + "."
	switch {
	case v.fit == "less":
		least := v.low / (1 - float64(s.r.now.Limits().Of(model.LimitTunnelUnder))/100) // without the margin
		s.say("less", format.Percent(1-v.outside/least)+" is missing outside: flo saw "+outside+". "+good, "Is there a second gateway address, or another port? Or a router outside that does not send?")
	case v.fit == "more":
		next := "What the firewall handles alone crosses no router inside."
		if s.c.Kind == model.ConnectionZeroTrust {
			next += " A provider that ends connections itself sends other packets inside, so the two can differ more."
		}
		s.say("more", "More goes through the gateway than comes out inside: flo saw "+outside+". "+good, next)
	case inside.packets == 0:
		s.say("fits", "Nothing came out inside in this time.", "")
	default:
		s.say("fits", "Outside "+outside+". "+good+s.adds((v.outside-inside.bytes)/inside.packets), "")
	}
}

// adds says what the tunnels add to a packet inside, and how they wrap it. The margin lets the outside be smaller than the inside: then only how.
func (s *said) adds(bytes float64) string {
	how := s.wrapped()
	if bytes < 0 && how == "" {
		return ""
	}
	if bytes < 0 {
		return " Encrypted as " + how + "."
	}
	who := "The tunnel adds "
	if len(s.c.Tunnels) > 1 {
		who = "The tunnels add "
	}
	return " " + who + strings.TrimSuffix(format.Plural(int64(math.Round(bytes)), "byte")+" to a packet on average: "+how, ": ") + "."
}

// wrapped names the ways of wrapping, with their shares where there are several. IKE is small and says nothing of the traffic.
func (s *said) wrapped() string {
	var names []string
	sum := 0.0
	for _, w := range tunnels.Wraps {
		if w != tunnels.Control {
			sum += s.out.wraps[w].bytes
		}
	}
	for _, w := range tunnels.Wraps {
		if b := s.out.wraps[w].bytes; w != tunnels.Control && b >= sum/200 && b > 0 {
			names = append(names, wrapWords[w]+" "+format.Percent(b/sum))
		}
	}
	if len(names) == 1 {
		return strings.TrimSuffix(names[0], names[0][strings.LastIndex(names[0], " "):])
	}
	return strings.Join(names, ", ")
}

// sinceText writes a moment behind a sentence.
func (r *report) sinceText(at *time.Time) string {
	if at == nil {
		return ""
	}
	return ", since " + r.moment(*at)
}

// moment writes the time alone only for today, and beside a period of a day at most. Else a person takes it for another day.
func (r *report) moment(at time.Time) string {
	zone := r.Questions.Zone()
	if r.period.seconds() <= day.Seconds() && sameDay(at.In(zone), r.Questions.Now().In(zone)) {
		return at.In(zone).Format("15:04")
	}
	return at.In(zone).Format("Jan 2, 15:04")
}

// begin writes the moment from which on flo has something: the day, with the time where the period ends in it.
func (r *report) begin(at time.Time) string {
	if zone := r.Questions.Zone(); sameDay(at.In(zone), r.period.to.Add(-1).In(zone)) {
		return r.moment(at)
	}
	return r.day(at)
}

func (r *report) day(at time.Time) string { return at.In(r.Questions.Zone()).Format("Jan 2") }

func sameDay(a, b time.Time) bool { return a.Year() == b.Year() && a.YearDay() == b.YearDay() }
