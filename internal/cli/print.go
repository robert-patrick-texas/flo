package cli

import (
	"encoding/csv"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/robert-patrick-texas/flo/internal/safetext"
)

// Table is what a command shows. A cell is text, a number, true or false, a time, or nil for "not known".
type Table struct {
	Columns []Column
	Rows    [][]any
	Upright bool     // for one thing with many facts: each column is a line. JSON Lines and CSV stay as they are
	Notes   []string // coverage, faults, and what was left out. In JSON they are part of the answer
}

// Column has the name that JSON Lines and CSV use, and how a table shows its cells.
type Column struct {
	Name  string           // small letters and _
	Title string           // "": from Name
	Show  func(any) string // for rates and sizes. nil: as it is
	Data  bool             // only in JSON Lines and CSV, such as the ID beside a name
}

// setFormat takes --output before a command runs. So a wrong form never stops a command that has done its work.
func (a *App) setFormat(form string) error {
	if !slices.Contains([]string{"table", "json", "jsonl", "csv"}, form) {
		return errors.New("must be table, json, jsonl or csv")
	}
	a.format = form
	return nil
}

// people says that a person reads the output, and no program.
func (a *App) people() bool { return a.format == "table" || a.format == "" }

// Say prints what a command did, when that is all it has to print.
func (a *App) Say(text string) error {
	if a.people() {
		_, err := fmt.Fprintln(a.Out, safetext.Terminal(text))
		return err
	}
	return a.Print(map[string]string{"message": text}, Table{Columns: []Column{{Name: "message"}}, Rows: [][]any{{text}}})
}

const demoNote = "This belongs to the demo network."

// Print writes in the form that --output asks for. answer is what the API said: --output json prints it
// whole. The other forms print the table. JSON Lines and CSV have no place for the notes: they go to standard error.
func (a *App) Print(answer any, t Table) error {
	if len(t.Rows) == 0 && len(t.Notes) == 0 { // before the note about the demo: that alone does not say it
		t.Notes = []string{"There is none."}
	}
	demo := a.api != nil && a.api.Demo()
	if demo && !slices.Contains(t.Notes, demoNote) { // an answer to a question says it by itself
		t.Notes = append(slices.Clip(t.Notes), demoNote)
	}
	var write func(io.Writer) error
	switch a.format {
	case "json":
		if err := json.MarshalWrite(a.Out, answer, jsontext.WithIndent("  ")); err != nil {
			return err
		}
		if _, err := fmt.Fprintln(a.Out); err != nil || !demo {
			return err
		}
		_, err := fmt.Fprintln(a.Err, demoNote)
		return err
	case "jsonl":
		write = t.lines
	case "csv":
		write = t.csv
	default:
		return a.show(t)
	}
	if err := write(a.Out); err != nil {
		return err
	}
	_, err := io.WriteString(a.Err, t.notes())
	return err
}

// show prints a table for a person. The clock of the reader can be in another zone, so the zone of the times stands there.
func (a *App) show(t Table) error {
	if a.tz != nil && t.holdsTimes() && !strings.Contains(t.notes(), a.tz.String()) {
		t.Notes = append(slices.Clip(t.Notes), "Times are in "+a.tz.String()+".")
	}
	return t.text(a.Out)
}

// holdsTimes says that a person sees a time without its zone. A column without Show writes UTC, with its Z.
func (t Table) holdsTimes() bool {
	return slices.ContainsFunc(t.Rows, func(row []any) bool {
		for i, v := range row {
			if _, ok := v.(time.Time); ok && t.Columns[i].Show != nil && !t.Columns[i].Data {
				return true
			}
		}
		return false
	})
}

func (t Table) notes() string {
	var b strings.Builder
	for _, note := range t.Notes {
		b.WriteString(safetext.Terminal(note) + "\n")
	}
	return b.String()
}

func (t Table) text(w io.Writer) error {
	t = t.shown()
	var b strings.Builder
	switch {
	case t.Upright:
		t.upright(&b)
	case len(t.Rows) > 0 || len(t.Notes) == 0: // titles above nothing say less than a note
		t.flat(&b)
	}
	if len(t.Notes) > 0 {
		if b.Len() > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(t.notes())
	}
	_, err := io.WriteString(w, b.String())
	return err
}

// shown leaves out the columns that only a program reads.
func (t Table) shown() Table {
	out := t
	out.Columns, out.Rows = nil, make([][]any, len(t.Rows))
	for i, c := range t.Columns {
		if c.Data {
			continue
		}
		out.Columns = append(out.Columns, c)
		for n, row := range t.Rows {
			out.Rows[n] = append(out.Rows[n], row[i])
		}
	}
	return out
}

func (t Table) upright(b *strings.Builder) {
	width := 0
	for _, c := range t.Columns {
		width = max(width, utf8.RuneCountInString(c.title()))
	}
	for n, row := range t.Rows {
		if n > 0 {
			b.WriteByte('\n')
		}
		for i, v := range row {
			line := fmt.Sprintf("%-*s  %s", width, t.Columns[i].title(), safetext.Line(t.Columns[i].cell(v)))
			b.WriteString(strings.TrimRight(line, " ") + "\n")
		}
	}
}

func (t Table) flat(b *strings.Builder) {
	lines := [][]string{make([]string, len(t.Columns))}
	for i, c := range t.Columns {
		lines[0][i] = c.title()
	}
	for _, row := range t.Rows {
		line := make([]string, len(row))
		for i, v := range row {
			line[i] = safetext.Line(t.Columns[i].cell(v))
		}
		lines = append(lines, line)
	}
	width := make([]int, len(t.Columns))
	for _, line := range lines {
		for i, cell := range line {
			width[i] = max(width[i], utf8.RuneCountInString(cell))
		}
	}
	for n, line := range lines {
		var l strings.Builder
		for i, cell := range line {
			pad := strings.Repeat(" ", width[i]-utf8.RuneCountInString(cell))
			if n > 0 && isNumber(t.Rows[n-1][i]) || n == 0 && t.holdsNumbers(i) {
				cell = pad + cell
			} else if i < len(line)-1 {
				cell += pad
			}
			if i > 0 {
				l.WriteString("  ")
			}
			l.WriteString(cell)
		}
		b.WriteString(strings.TrimRight(l.String(), " ") + "\n")
	}
}

// holdsNumbers says that the title of a column stands at the right, above its numbers. A number that is not known says nothing.
func (t Table) holdsNumbers(column int) bool {
	return slices.ContainsFunc(t.Rows, func(row []any) bool { return isNumber(row[column]) })
}

func (c Column) title() string {
	if c.Title != "" {
		return c.Title
	}
	return strings.ToUpper(strings.ReplaceAll(c.Name, "_", " "))
}

func (c Column) cell(v any) string {
	if v == nil {
		return "-"
	}
	if c.Show != nil {
		return c.Show(v)
	}
	return plain(v)
}

func plain(v any) string {
	switch v := v.(type) {
	case nil:
		return ""
	case string:
		return v
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	case time.Time:
		return v.UTC().Format(time.RFC3339Nano) // as in JSON
	}
	return fmt.Sprint(v)
}

func isNumber(v any) bool {
	switch v.(type) {
	case int, int64, uint64, float64:
		return true
	}
	return false
}

func (t Table) lines(w io.Writer) error {
	out := jsontext.NewEncoder(w)
	for _, row := range t.Rows {
		if err := out.WriteToken(jsontext.BeginObject); err != nil {
			return err
		}
		for i, v := range row {
			if err := out.WriteToken(jsontext.String(t.Columns[i].Name)); err != nil {
				return err
			}
			if err := json.MarshalEncode(out, v); err != nil {
				return err
			}
		}
		if err := out.WriteToken(jsontext.EndObject); err != nil {
			return err
		}
	}
	return nil
}

func (t Table) csv(w io.Writer) error {
	out := csv.NewWriter(w)
	head := make([]string, len(t.Columns))
	for i, c := range t.Columns {
		head[i] = c.Name
	}
	if err := out.Write(head); err != nil {
		return err
	}
	for _, row := range t.Rows {
		line := make([]string, len(row))
		for i, v := range row {
			line[i] = plain(v)
			if _, text := v.(string); text {
				line[i] = safetext.Cell(line[i])
			}
		}
		if err := out.Write(line); err != nil {
			return err
		}
	}
	out.Flush()
	return out.Error()
}
