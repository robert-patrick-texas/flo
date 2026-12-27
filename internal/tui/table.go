package tui

import (
	"fmt"
	"slices"
)

// column of a table. Its cells are plain text; look gives them a color.
type column struct {
	title string
	width int // 0: what is left. Only one column has it
	right bool
	spare bool // it goes when the window is too narrow, the last one first
	look  func(string) string
	cell  int // its place in a row
}

// table draws rows with one of them marked, and keeps that one in sight.
type table struct {
	cursor int
	active bool // the keys move in this one: its row has the mark
}

// move takes the keys that every list has.
func (t *table) move(key string, rows int) bool {
	step, ok := map[string]int{"up": -1, "k": -1, "down": 1, "j": 1, "pgup": -10, "pgdown": 10, "home": -rows, "end": rows}[key]
	if ok {
		t.cursor = max(0, min(t.at(rows)+step, rows-1))
	}
	return ok
}

// at is the marked row. The list can have become shorter.
func (t *table) at(rows int) int { return max(0, min(t.cursor, rows-1)) }

// heading is the title of a list, with the place of the mark when the list is longer than its room.
func (t *table) heading(title string, rows, room, w int) string {
	if rows <= room {
		return strong(left(title, w))
	}
	return strong(ends(title, fmt.Sprintf("%d of %d", t.at(rows)+1, rows), w))
}

// draw gives the titles of the columns, unless none has one, and then the rows that fit in h lines.
func (t *table) draw(columns []column, rows [][]string, w, h int) []string {
	var out, titles []string
	for _, c := range columns {
		titles = append(titles, c.title)
	}
	columns = fitted(columns, w)
	if slices.ContainsFunc(titles, func(t string) bool { return t != "" }) {
		out = append(out, faint(line(columns, titles, "  ", false)))
	}
	room := max(1, h-len(out))
	at := t.at(len(rows))
	first := max(0, min(at-room/2, len(rows)-room))
	for i := first; i < min(len(rows), first+room); i++ {
		if t.active && i == at {
			out = append(out, marked(line(columns, rows[i], "> ", false)))
			continue
		}
		out = append(out, line(columns, rows[i], "  ", true))
	}
	return out
}

// leastOpen is what the open column needs to be of use.
const leastOpen = 14

// fitted gives the open column the cells that the others leave, and takes spare columns out until that is enough.
func fitted(columns []column, w int) []column {
	columns = slices.Clone(columns)
	free := w - 2 - (len(columns) - 1)
	for i, c := range columns {
		columns[i].cell = i
		free -= c.width
	}
	open := slices.IndexFunc(columns, func(c column) bool { return c.width == 0 })
	for i := len(columns) - 1; i >= 0 && (free < 0 || open >= 0 && free < leastOpen); i-- {
		if columns[i].spare {
			free += columns[i].width + 1
			columns = slices.Delete(columns, i, i+1)
		}
	}
	for i := range columns {
		if columns[i].width == 0 {
			columns[i].width = max(1, free)
		}
	}
	return columns
}

func line(columns []column, cells []string, start string, looks bool) string {
	out := start
	for i, c := range columns {
		if i > 0 {
			out += " "
		}
		cell := left(cells[c.cell], c.width)
		if c.right {
			cell = right(cells[c.cell], c.width)
		}
		if looks && c.look != nil {
			cell = c.look(cell)
		}
		out += cell
	}
	return out
}
