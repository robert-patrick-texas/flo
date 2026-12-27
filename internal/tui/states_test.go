package tui

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/mockapi"
)

// Every screen, in every state of the API, on the smallest window and on usual ones. text() holds each to its size.
func TestEveryScreenInEveryState(t *testing.T) {
	ways := map[string][]string{"overview": nil, "ranking": {"2"}, "conversations": {"3"}, "flows": {"4"}, "routers": {"5"}, "router": {"5", "enter"}, "interface": {"5", "enter", "enter"}, "host": {"3", "o"}, "alerts": {"6"}, "disabled": {"7"}}
	for state, words := range map[string]string{"partial": "", "empty": "", "failed": "The flow database does not answer.", "refused": "Your role cannot do this.", "signed-out": "You are not signed in."} {
		for name, keys := range ways {
			t.Run(state+"/"+name, func(t *testing.T) {
				t.Parallel()
				r := newRig(t, "", leastWidth, leastHeight)
				r.press(keys...)
				cmd := r.begin()
				r.wants("Loading")
				r.run(cmd)
				r.scene = "state=" + state
				r.run(r.begin())
				for _, size := range append([][2]int{{leastWidth, leastHeight}}, sizes...) {
					r.do(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
					r.wants(words)
				}
			})
		}
	}
}

func TestAGapIsSaidAndNeverZero(t *testing.T) {
	r := newRig(t, "state=partial", 120, 40)
	r.wants("! 90.0% covered: s14-wan-r01 silent Dec 26, 09:22 to 09:28 EST", "× no data", "××××")
	r.lacks("100% covered")
	r.press("i").wants("About these numbers", "The averages leave the gap out.")
	// The other period of a comparison counts too.
	r.press("esc", "2", "c").wants("Not sure")
}

// A list without rows is only "no traffic" when nothing is missing.
func TestAnEmptyList(t *testing.T) {
	r := newRig(t, "state=empty", 80, 24)
	r.press("2").wants("No traffic", "0 bps")
	r.press("5").wants("No router")
	r.press("6").wants("No open alert to show here")
}

func TestRoutersWithTroubleComeFirst(t *testing.T) {
	r := newRig(t, "", 120, 40)
	r.press("5")
	list, _ := got[apitypes.RouterList](r.Model, "rows")
	for name, h := range map[string]apitypes.RouterHealth{
		"s50-wan-r01": {State: apitypes.RouterHealthStateSilent, Last: &mockapi.Now},
		"s60-wan-r01": {State: apitypes.RouterHealthStateReporting, Lost: 0.021, Faults: []string{"It loses records."}, Last: &mockapi.Now},
		"s70-wan-r01": {State: apitypes.RouterHealthStateNever},
	} {
		i := slices.IndexFunc(list.Items, func(x apitypes.Router) bool { return x.Name == name })
		list.Items[i].Health = h
	}
	text := r.text()
	at := []int{strings.Index(text, "> ! s50-wan-r01"), strings.Index(text, "! s60-wan-r01"), strings.Index(text, "! s70-wan-r01"), strings.Index(text, "dc1-wan-r01")}
	if at[0] < 0 || !slices.IsSorted(at) {
		t.Errorf("%v:\n%s", at, text)
	}
	r.wants("! Nothing comes from it.", "2.1%")
	r.press("s").wants("Routers by name", ">   dc1-wan-r01")
	r.press("f", "s14", "enter").wants("Routers by name, with s14", ">   s14-wan-r01").lacks("dc1-wan-r01")
}

func TestAWindowThatIsTooSmall(t *testing.T) {
	r := newRig(t, "", 80, 24)
	r.do(tea.WindowSizeMsg{Width: 40, Height: 10})
	if got := r.View().Content; got != "Make the window larger. flo needs 60 by\n16, and this is 40 by 10." {
		t.Errorf("%q", got)
	}
	r.do(tea.WindowSizeMsg{}) // some terminals say nothing at first
	_ = r.View()
}

// Keys in any order, on any size and in any state, never stop the program or break the screen.
func TestAnyKeys(t *testing.T) {
	keys := []string{"1", "2", "3", "4", "5", "6", "7", "enter", "enter", "enter", "esc", "esc", "tab", "up", "down", "down", "left", "right", "pgdown", "end", "home", "o", "O", "g", "s", "c", "n", "b", "w", "a", "e", "f", "x", "X", "t", "d", "m", "i", "?", "space", "r", "/", "S01", "zz", "backspace"}
	scenes := []string{"", "", "state=partial", "state=empty", "state=failed", "state=refused", "role=read-only"}
	for seed := range uint64(12) {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			t.Parallel()
			pick := rand.New(rand.NewPCG(seed, 1))
			r := newRig(t, "", 80, 24)
			var pressed []string
			defer func() {
				if p := recover(); p != nil {
					t.Fatalf("%v after %q", p, pressed)
				}
			}()
			for range 150 {
				key := keys[pick.IntN(len(keys))]
				pressed = append(pressed, key)
				if pick.IntN(10) == 0 {
					r.scene = scenes[pick.IntN(len(scenes))]
					r.do(tea.WindowSizeMsg{Width: 60 + pick.IntN(100), Height: 16 + pick.IntN(40)})
				}
				r.press(key)
				if r.text(); t.Failed() {
					t.Fatalf("after %q", pressed[max(0, len(pressed)-20):])
				}
			}
			if !slices.Contains(pressed, "enter") {
				t.Error("no key was tried")
			}
		})
	}
}
