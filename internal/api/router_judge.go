package api

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/format"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// Here stands how First week judges a router. It says what the faults of today say, in a few words and under eight heads.

// What flo asks of the timeouts of a router. With a tenth more, a router that looks for old flows now and then is still right.
const (
	activeAsked = 60 * time.Second
	idleAsked   = 15 * time.Second
)

func tooLong(is, asked time.Duration) bool { return is > asked+asked/10 }

// finding is one thing that a check has to say.
type finding struct {
	text, next string
	lines      apitypes.RouterLines
}

// check puts one together. What is to fix comes before what is not known, and that before good.
func check(id apitypes.RouterCheckId, good string, unknown *finding, wrong []finding) apitypes.RouterCheck {
	switch {
	case len(wrong) > 0:
		out := apitypes.RouterCheck{Id: id, State: "fix"}
		var texts, next, xe, junos []string
		for _, f := range wrong {
			if texts = append(texts, f.text); !slices.Contains(next, f.next) {
				next = append(next, f.next)
			}
			if f.lines != (apitypes.RouterLines{}) && !slices.Contains(xe, f.lines.IosXe) {
				xe, junos = append(xe, f.lines.IosXe), append(junos, f.lines.Junos)
			}
		}
		out.Text, out.Next = strings.Join(texts, ". "), strings.Join(next, " ")
		out.Lines = apitypes.RouterLines{IosXe: strings.Join(xe, "\n"), Junos: strings.Join(junos, "\n")}
		return out
	case unknown != nil:
		return apitypes.RouterCheck{Id: id, State: "unknown", Text: unknown.text, Next: unknown.next, Lines: unknown.lines}
	}
	return apitypes.RouterCheck{Id: id, State: "good", Text: good}
}

// checks gives the eight checks of a router, in the order of the page.
func (at *lookedAt) checks(r *model.Router, since, now time.Time) apitypes.RouterChecks {
	m := at.seen[r.ID]
	isNew := m == nil && at.fresh
	if m == nil {
		m = &measured{}
	}
	out := apitypes.RouterChecks{AcceptedAt: since, Day: max(0, int64(now.Sub(since)/day)) + 1}
	young := out.Day <= at.limits.Of(model.LimitRouterDays)
	wrong := map[apitypes.RouterCheckId][]finding{}
	for _, f := range at.faults[r.ID] {
		if id, x := at.finding(r, m, &f); x != nil {
			wrong[id] = append(wrong[id], *x)
		}
	}
	quiet := (*finding)(nil) // why a check knows nothing
	switch {
	case isNew:
		quiet = &finding{text: "Not measured yet", next: "Look again in a minute."}
	case m.Last == 0:
		quiet = &finding{text: "Nothing came in the past hour"}
	}
	sends := quiet
	if _, ever := at.states[r.ID]; !isNew && !ever && !young && m.Last == 0 { // a file named it, and nobody has turned it on
		delete(wrong, "sends")
		sends = &finding{"Nothing came yet", "Look at the router and at the way to flo.", typed["look"]}
	}
	out.Checks = []apitypes.RouterCheck{check("sends", "Sends now", sends, wrong["sends"]), at.fields(r, wrong["fields"]), at.timeouts(r), check("clock", "Right", quiet, wrong["clock"]),
		check("loss", lossWords(m), quiet, wrong["loss"]), at.roles(r, quiet, wrong["roles"]), at.countedOnce(r, since, quiet, wrong["counted-once"]), at.bytes[r.ID].judge(at.limits.Of(model.LimitBytesLow), at.limits.Of(model.LimitBytesHigh))}
	out.Shown = young || toFix(out)
	return out
}

// lossWords ends with a sentence of its own when the router names no sampling: the page shows it beside Good.
func lossWords(m *measured) string {
	words := "Nothing is lost"
	if m.LostAll > 0 {
		words = format.Percent(m.LostAll) + " is lost"
	}
	if m.Sampling == 0 {
		words += ". The router names no sampling"
	}
	return words
}

// finding puts a fault of today under its check, in a few words. nil: another check says it better.
func (at *lookedAt) finding(r *model.Router, m *measured, f *apitypes.RouterFault) (apitypes.RouterCheckId, *finding) {
	x := &finding{next: f.Detail + " " + f.Next}
	switch f.Fault {
	case "silent":
		if m.reports(at.until) {
			return "", nil // it sends again
		}
		x.text, x.next, x.lines = strings.TrimSuffix(f.Detail, "."), f.Next, typed["look"]
		if m.Last == 0 {
			x.text = "Nothing came in the past hour"
		}
		return "sends", x
	case "copies":
		x.text = "Packets come twice"
		return "sends", x
	case "missing-field":
		missing := at.learned[r.ID].Missing
		if m.Undirected && strings.Contains(f.Detail, "both directions") {
			missing = []string{"DIRECTION"}
		} else if m.Undirected {
			missing = at.learned[r.ID].besides("DIRECTION")
		}
		var words []string
		for _, field := range missing {
			words = append(words, cmp.Or(wantedFields[field].word, field))
		}
		x.text, x.lines = "No "+format.Some(words, 2), fieldLines(missing)
		return "fields", x
	case "clock":
		x.text, x.lines = "The clock is "+offWords(time.Duration(m.ClockMs)*time.Millisecond), typed["clock"]
		return "clock", x
	case "bad-times":
		x.text, x.lines = "Some times cannot be right", typed["clock"]
		return "clock", x
	case "sampled":
		x.text, x.lines = "One packet in "+format.Count(float64(m.Sampling)), typed["sampling"]
		return "loss", x
	case "losing":
		x.text = format.Percent(m.LostAll) + " is lost"
		return "loss", x
	case "no-addresses":
		x.text = "Addresses are missing"
		return "counted-once", x
	case "arrival-not-metered", "egress-metering", "leaving-not-metered", "arrival-metered-too":
		return "roles", at.ofMonitors(r, m, f.Fault, x)
	}
	x.text = strings.TrimSuffix(f.Detail, ".")
	return "sends", x
}

// ofMonitors says of a fault of the monitors what is wrong and what to type. nil: the proposals mend it, or another fault says it better.
func (at *lookedAt) ofMonitors(r *model.Router, m *measured, kind apitypes.RouterFaultFault, x *finding) *finding {
	const noArrival = "The router reports traffic of a LAN or a cloud only as it leaves, so none of it counts. Give each such interface a monitor with input."
	deaf, proposed := at.metered.deaf[r.ID], at.proposals[r.ID] > 0
	switch kind {
	case "arrival-not-metered":
		mute := slices.ContainsFunc(at.faults[r.ID], func(f apitypes.RouterFault) bool { return f.Fault == "leaving-not-metered" })
		if mute || proposed && !deaf {
			return nil // the other fault names the LAN, or the proposals mend it
		}
		x.text, x.lines = "Not measured as it arrives", typed["input"]
		switch {
		case m.Leaves:
			x.text = "Not measured as flo is told"
		case deaf:
			x.next = noArrival // and not "where its traffic leaves", as the fault says: flo advises against that here
		}
	case "egress-metering":
		switch {
		case deaf && m.Unmetered, !deaf && proposed:
			return nil // the fault above says it, or the router measures so on purpose
		case deaf:
			x.text, x.next, x.lines = "Not measured as it arrives", noArrival, typed["input"]
		default:
			x.text, x.lines = "Also measured as it leaves", typed["no-output"]
		}
	case "leaving-not-metered":
		x.text, x.lines = "A LAN is not measured as traffic leaves", typed["output"]
	case "arrival-metered-too":
		x.text, x.lines = "Also measured as it arrives", typed["no-input"]
	}
	return x
}

func (at *lookedAt) fields(r *model.Router, wrong []finding) apitypes.RouterCheck {
	var unknown *finding
	if _, there := at.states[r.ID]; !there {
		unknown = &finding{text: "No template yet", next: "flo reads the fields from the first template of the router."}
	}
	return check("fields", "No field is missing", unknown, wrong)
}

func (at *lookedAt) timeouts(r *model.Router) apitypes.RouterCheck {
	t := at.states[r.ID]
	active, idle := time.Duration(t.Active)*time.Millisecond, time.Duration(t.Idle)*time.Millisecond
	var wrong []finding
	if tooLong(active, activeAsked) {
		wrong = append(wrong, finding{format.Length(active) + ", not 60 seconds", "Long flows arrive late. Set the active timeout to 60 seconds.", typed["timeouts"]})
	}
	if tooLong(idle, idleAsked) {
		f := finding{text: "Inactive " + format.Length(idle) + ", not 15", next: "Set the inactive timeout to 15 seconds."}
		if len(wrong) == 0 {
			f.lines = typed["timeouts"]
		}
		wrong = append(wrong, f)
	}
	var unknown *finding
	switch {
	case active == 0:
		unknown = &finding{text: "No long flow yet", next: "flo sees the active timeout when a transfer runs for some minutes."}
	case idle == 0:
		unknown = &finding{text: "No inactive timeout seen yet", next: "flo sees it from flows that end."}
	}
	return check("timeouts", format.Count(active.Seconds())+" and "+format.Count(idle.Seconds())+" seconds", unknown, wrong)
}

// roles says whether each interface with traffic has a role, and is measured where flo waits for it.
func (at *lookedAt) roles(r *model.Router, quiet *finding, faults []finding) apitypes.RouterCheck {
	var wrong []finding
	if n := at.metered.bare[r.ID]; n > 0 {
		wrong = append(wrong, finding{text: format.Plural(n, "interface") + " without a role", next: "Without a role, the traffic of an interface is in no total. Give each one its role."})
	}
	if n := at.proposals[r.ID]; n > 0 {
		wrong = append(wrong, finding{text: format.Plural(n, "proposal"), next: "The router measures " + format.Plural(n, "interface") + " in another way than flo is told. Confirm where they are measured."})
	}
	if quiet == nil && !at.metered.busy[r.ID] {
		quiet = &finding{text: "No traffic in the past hour"}
	}
	return check("roles", "Each interface has a role", quiet, append(wrong, faults...))
}

func (at *lookedAt) countedOnce(r *model.Router, since time.Time, quiet *finding, wrong []finding) apitypes.RouterCheck {
	mine := 0
	for _, f := range at.once.Items {
		if f.Kind == "nowhere" && !model.Role(roleNumber(string(f.Role))).Entry() {
			continue // what comes over the WAN should have counted where it entered: at the routers of its source
		}
		if idOf(f.Router) == r.ID {
			mine++
			wrong = append(wrong, finding{text: format.Percent(f.Share) + map[string]string{"twice": " counts twice on ", "nowhere": " counts nowhere on "}[string(f.Kind)] + f.Interface.Name, next: f.Text + " " + f.Next})
		}
	}
	switch {
	case quiet != nil:
	case at.once.From == nil || since.After(*at.once.From):
		quiet = &finding{text: "Not looked at yet", next: "flo looks at a sample of the conversations each hour."}
	case mine == 0 && at.once.Total > int64(len(at.once.Items)):
		quiet = &finding{text: "Too many findings elsewhere", next: "Mend those on Data quality first."}
	}
	return check("counted-once", "No mistake among the conversations that began and ended in this hour", quiet, wrong)
}
