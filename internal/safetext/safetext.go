// Package safetext makes names from outside harmless: from routers, DNS, and imported files.
package safetext

import (
	"strings"
	"unicode"
)

// Cell is for CSV. A spreadsheet runs a cell that begins with = as a formula, so an apostrophe goes before
// it. Give it only text, never a number.
func Cell(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}

// Terminal is for a screen. It replaces control characters, which could change the screen of the reader, and those that turn the
// direction of text, which could show a name in another order. A tab becomes a space.
func Terminal(s string) string {
	return strings.Map(func(r rune) rune {
		if r == '\t' {
			return ' '
		}
		if unicode.IsControl(r) && r != '\n' || unicode.Is(unicode.Bidi_Control, r) {
			return unicode.ReplacementChar
		}
		return r
	}, s)
}

// Line is Terminal for a cell of a table, a line or a question. A line break in a name from a router would look like a row of its own.
func Line(s string) string { return Terminal(strings.ReplaceAll(s, "\n", " ")) }
