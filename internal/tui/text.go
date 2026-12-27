package tui

import (
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/robert-patrick-texas/flo/internal/safetext"
)

// The looks. A color never says a thing alone: a word or a sign goes with it. With NO_COLOR, Bubble Tea takes the colors out.
var (
	strong = look(lipgloss.NewStyle().Bold(true))
	faint  = look(lipgloss.NewStyle().Faint(true))
	marked = look(lipgloss.NewStyle().Reverse(true))
	alarm  = look(lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Red))
	blue   = look(lipgloss.NewStyle().Foreground(lipgloss.Blue))
	cyan   = look(lipgloss.NewStyle().Foreground(lipgloss.Cyan))
)

func look(s lipgloss.Style) func(string) string {
	return func(text string) string {
		if text == "" {
			return ""
		}
		return s.Render(text)
	}
}

// clean makes a text from outside safe for one line of the screen.
func clean(s string) string {
	return safetext.Terminal(strings.ReplaceAll(s, "\n", " "))
}

// cut makes a text w cells wide at most, and ends it with … when something is gone. It takes plain text, without looks.
func cut(s string, w int) string {
	s = clean(s)
	if lipgloss.Width(s) <= w {
		return s
	}
	kept, used := strings.Builder{}, 0
	for _, r := range s {
		n := lipgloss.Width(string(r))
		if used+n > w-1 {
			break
		}
		kept.WriteRune(r)
		used += n
	}
	if w > 0 {
		kept.WriteString("…")
	}
	return kept.String()
}

// left and right make a text exactly w cells wide.
func left(s string, w int) string {
	s = cut(s, w)
	return s + strings.Repeat(" ", max(0, w-lipgloss.Width(s)))
}

func right(s string, w int) string {
	s = cut(s, w)
	return strings.Repeat(" ", max(0, w-lipgloss.Width(s))) + s
}

// wide fills a line that can have looks up to w cells.
func wide(s string, w int) string {
	return s + strings.Repeat(" ", max(0, w-lipgloss.Width(s)))
}

// wrap breaks a text between words into lines of w cells at most.
func wrap(s string, w int) []string {
	var out []string
	for part := range strings.SplitSeq(s, "\n") {
		line := ""
		for _, word := range strings.Fields(clean(part)) {
			switch {
			case line == "":
				line = word
			case lipgloss.Width(line)+1+lipgloss.Width(word) <= w:
				line += " " + word
			default:
				out = append(out, cut(line, w))
				line = word
			}
		}
		out = append(out, cut(line, w))
	}
	return out
}

const gap = "  "

// beside sets blocks next to each other. widths has the width of each one.
func beside(widths []int, blocks ...[]string) []string {
	high := 0
	for _, b := range blocks {
		high = max(high, len(b))
	}
	out := make([]string, high)
	for y := range out {
		for i, b := range blocks {
			line := ""
			if y < len(b) {
				line = b[y]
			}
			if i > 0 {
				out[y] += gap
			}
			out[y] += wide(line, widths[i])
		}
	}
	return out
}

// split shares w cells among n blocks with a gap between them.
func split(w, n int) []int {
	free := w - (n-1)*len(gap)
	out := make([]int, n)
	for i := range out {
		out[i] = free / n
		if i < free%n {
			out[i]++
		}
	}
	return out
}

// ends sets one text at the left end of a line and one at the right. The right one stays whole when both don't fit.
func ends(a, b string, w int) string {
	if b == "" {
		return left(a, w)
	}
	return left(a, w-lipgloss.Width(b)-1) + " " + b
}
