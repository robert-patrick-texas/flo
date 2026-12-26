package cli

import (
	"encoding/csv"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"io"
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
	Notes   []string // under a table: coverage, and what was left out. In JSON they are part of the answer
}

// Column has the name that JSON Lines and CSV use, and how a table shows its cells.
type Column struct {
	Name  string           // small letters and _
	Title string           // "": from Name
	Show  func(any) string // for rates and sizes. nil: as it is
}

// Print writes in the form that --output asks for. answer is what the API said: --output json prints it
// whole. The other forms print the table.
func (a *App) Print(answer any, t Table) error {
	switch a.format {
	case "table", "":
		return t.text(a.Out)
	case "json":
		if err := json.MarshalWrite(a.Out, answer, jsontext.WithIndent("  ")); err != nil {
			return err
		}
		_, err := fmt.Fprintln(a.Out)
		return err
	case "jsonl":
		return t.lines(a.Out)
	case "csv":
		return t.csv(a.Out)
	}
	return usage("--output is table, json, jsonl or csv, and not %q", a.format)
}

func (t Table) text(w io.Writer) error {
	lines := [][]string{make([]string, len(t.Columns))}
	for i, c := range t.Columns {
		lines[0][i] = strings.ToUpper(strings.ReplaceAll(c.Name, "_", " "))
		if c.Title != "" {
			lines[0][i] = c.Title
		}
	}
	for _, row := range t.Rows {
		line := make([]string, len(row))
		for i, v := range row {
			line[i] = safetext.Terminal(t.Columns[i].cell(v))
		}
		lines = append(lines, line)
	}
	width := make([]int, len(t.Columns))
	for _, line := range lines {
		for i, cell := range line {
			width[i] = max(width[i], utf8.RuneCountInString(cell))
		}
	}
	var b strings.Builder
	for n, line := range lines {
		for i, cell := range line {
			pad := strings.Repeat(" ", width[i]-utf8.RuneCountInString(cell))
			if n > 0 && isNumber(t.Rows[n-1][i]) || n == 0 && len(t.Rows) > 0 && isNumber(t.Rows[0][i]) {
				cell = pad + cell
			} else if i < len(line)-1 {
				cell += pad
			}
			if i > 0 {
				b.WriteString("  ")
			}
			b.WriteString(cell)
		}
		b.WriteByte('\n')
	}
	for i, note := range t.Notes {
		if i == 0 {
			b.WriteByte('\n')
		}
		b.WriteString(safetext.Terminal(note) + "\n")
	}
	_, err := io.WriteString(w, b.String())
	return err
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
		return v.UTC().Format(time.RFC3339)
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
