package tui

import (
	"fmt"
	"testing"
)

var sizes = [][2]int{{80, 24}, {120, 40}, {200, 60}}

// Each screen as text, at three sizes. The files in testdata are read by people: look at them after a change.
func TestScreens(t *testing.T) {
	for _, s := range []struct {
		name string
		keys []string
	}{
		{"overview", nil},
		{"ranking", []string{"2"}},
		{"ranking-compared", []string{"2", "c"}},
		{"conversations", []string{"3"}},
		{"flows", []string{"4"}},
		{"routers", []string{"5"}},
		{"router", []string{"5", "enter"}},
		{"interface", []string{"5", "enter", "enter"}},
		{"host", []string{"3", "o"}},
		{"alerts", []string{"6"}},
		{"disabled", []string{"7"}},
		{"help", []string{"?"}},
		{"search", []string{"/", "S01 fooo", "enter"}},
	} {
		for _, size := range sizes {
			t.Run(fmt.Sprintf("%s-%dx%d", s.name, size[0], size[1]), func(t *testing.T) {
				t.Parallel()
				r := newRig(t, "", size[0], size[1])
				r.press(s.keys...)
				r.same(fmt.Sprintf("%s-%dx%d", s.name, size[0], size[1]))
			})
		}
	}
}
