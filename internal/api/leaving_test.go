package api

import (
	"slices"
	"strings"
	"testing"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/spool"
)

// TestARouterThatIsNotMeasuredAsTheSettingsSay: a router that reports what leaves it has a fault, until an interface asks for that. Then Data
// quality names the LAN that lacks a monitor and the interface that has one too many, as long as the settings still ask for it.
func TestARouterThatIsNotMeasuredAsTheSettingsSay(t *testing.T) {
	w := newWorld(t)
	w.measure(func(code string, _ int, m *model.RouterMinute) {
		if code == "S01" {
			m.Extra = 5
		}
	})
	ports := made[listOf[apitypes.Interface]](w.bench, w.admin, "GET", "/interfaces?router="+text(w.router["S01"]), nil).Items
	lan := ports[slices.IndexFunc(ports, func(x apitypes.Interface) bool { return x.Role == "hosts" })]
	line := ports[slices.IndexFunc(ports, func(x apitypes.Interface) bool { return x.Role != "hosts" })]
	state := model.RouterState{Router: uint32(w.router["S01"]), Format: "ipfix", First: w.end, Last: w.end, Egress: true, ArrivesToo: []uint32{uint32(line.Id)}, NotLeaving: []uint32{uint32(lan.Id)}}
	w.put(&spool.Batch{Number: 3, Collector: 1, Health: []model.Health{{Collector: model.CollectorMinute{Time: w.end.Unix(), Name: "flo01"}, States: []model.RouterState{state}}}})
	faults := func() (out []string) {
		for _, f := range made[listOf[apitypes.RouterFault]](w.bench, w.reader, "GET", "/quality/routers?last=1h", nil).Items {
			if f.Router.Name == "S01-r01" && f.Fault != "missing-field" {
				out = append(out, string(f.Fault)+": "+f.Detail)
			}
		}
		return out
	}
	is := func(what string, want ...string) {
		t.Helper()
		got := faults()
		if len(got) != len(want) {
			t.Errorf("%s: %q, want %q", what, got, want)
			return
		}
		for i := range want {
			if !strings.HasPrefix(got[i], want[i]) {
				t.Errorf("%s: %q, want %q", what, got[i], want[i])
			}
		}
	}
	report := func() int {
		return len(made[apitypes.RouterReport](w.bench, w.reader, "GET", "/routers/"+text(w.router["S01"])+"/report", nil).MeasuredLeaving)
	}
	is("nobody asks for what leaves", "egress-metering: ")
	if n := report(); n != 0 {
		t.Errorf("%d interfaces are measured where traffic leaves", n)
	}
	change := func(how apitypes.Measured) {
		t.Helper()
		made[apitypes.Effect](w.bench, w.admin, "POST", "/interfaces/roles", apitypes.RoleChange{Interfaces: []int64{line.Id}, Role: line.Role, Measured: how})
	}
	change("leaving")
	is("the line is measured where traffic leaves", "leaving-not-metered: It reports what arrives on "+lan.Name, "arrival-metered-too: What arrives on "+line.Name)
	if n := report(); n != 1 {
		t.Errorf("%d interfaces are measured where traffic leaves, want 1", n)
	}
	change("arriving")
	is("and as it arrives again", "egress-metering: ")
}

// TestARouterThatDoesNotSayTheDirection: where the settings ask for records of leaving traffic, that is the one thing to say of it, on Data quality and
// on its page, and no word about monitors.
func TestARouterThatDoesNotSayTheDirection(t *testing.T) {
	w := newWorld(t)
	w.measure(func(code string, _ int, m *model.RouterMinute) { m.Unmetered = code == "S01" })
	port := made[listOf[apitypes.Interface]](w.bench, w.admin, "GET", "/interfaces?router="+text(w.router["S01"]), nil).Items[0]
	made[apitypes.Effect](w.bench, w.admin, "POST", "/interfaces/roles", apitypes.RoleChange{Interfaces: []int64{port.Id}, Measured: "leaving"})
	state := model.RouterState{Router: uint32(w.router["S01"]), Format: "ipfix", First: w.end, Last: w.end, Undirected: true, Missing: []string{"DIRECTION", "TCP_FLAGS"}}
	w.put(&spool.Batch{Number: 3, Collector: 1, Health: []model.Health{{Collector: model.CollectorMinute{Time: w.end.Unix(), Name: "flo01"}, States: []model.RouterState{state}}}})
	const words = "It measures both directions, and its records do not say which one they are of. So its totals are wrong."
	got := []string{}
	for _, f := range made[listOf[apitypes.RouterFault]](w.bench, w.reader, "GET", "/quality/routers?last=1h", nil).Items {
		if f.Router.Name == "S01-r01" {
			got = append(got, string(f.Fault)+": "+f.Detail)
		}
	}
	if want := []string{"missing-field: " + words, "missing-field: It does not send TCP_FLAGS."}; !slices.Equal(got, want) {
		t.Errorf("Data quality says %q, want %q", got, want)
	}
	if own := made[apitypes.Router](w.bench, w.reader, "GET", "/routers/"+text(w.router["S01"]), nil).Health.Faults; !slices.Equal(own, []string{words}) {
		t.Errorf("the page of the router says %q", own)
	}
}
