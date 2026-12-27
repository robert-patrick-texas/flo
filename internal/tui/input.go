package tui

import (
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
)

// maxTyped is what the API takes as a search text.
const maxTyped = 500

// input is one line to type in.
type input struct {
	text []rune
	at   int // place of the cursor
}

func (i *input) value() string { return string(i.text) }

func (i *input) set(s string) {
	i.text = []rune(s)
	i.at = len(i.text)
}

func (i *input) insert(s string) {
	more := []rune(clean(s))
	more = more[:min(len(more), max(0, maxTyped-len(i.text)))]
	i.text = slices.Insert(i.text, i.at, more...)
	i.at += len(more)
}

// take changes the line, and says whether its text is another one now.
func (i *input) take(msg tea.Msg) bool {
	before := i.value()
	switch msg := msg.(type) {
	case tea.PasteMsg:
		i.insert(strings.TrimSpace(msg.Content))
	case tea.KeyPressMsg:
		switch msg.String() {
		case "left":
			i.at = max(0, i.at-1)
		case "right":
			i.at = min(len(i.text), i.at+1)
		case "home", "ctrl+a":
			i.at = 0
		case "end", "ctrl+e":
			i.at = len(i.text)
		case "backspace":
			i.remove(i.at-1, i.at)
		case "delete":
			i.remove(i.at, i.at+1)
		case "ctrl+u":
			i.remove(0, i.at)
		case "ctrl+w":
			start := strings.LastIndex(strings.TrimRight(string(i.text[:i.at]), " "), " ") + 1
			i.remove(len([]rune(string(i.text[:i.at])[:start])), i.at)
		default:
			i.insert(msg.Text)
		}
	}
	return i.value() != before
}

func (i *input) remove(from, to int) {
	from, to = max(0, from), min(len(i.text), to)
	if from < to {
		i.text = slices.Delete(i.text, from, to)
		i.at = from
	}
}

// draw shows the end of a long text, and the cursor.
func (i *input) draw(w int) string {
	first := max(0, i.at-w+4)
	shown := append(slices.Clone(i.text[first:]), ' ')
	at := i.at - first
	return "> " + string(shown[:at]) + marked(string(shown[at])) + cut(string(shown[at+1:]), w-3-at)
}
