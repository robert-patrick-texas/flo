package imports

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"math"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/settings"
)

// The limits of POST /imports in the contract.
const (
	MaxFile     = 32 << 20
	maxMistakes = 1000
)

// readers has one function for each CSV file. AS data is not here: a full table has more rows than an import takes.
var readers = map[string]func(*data, *row){
	"sites": siteRow, "routers": routerRow, "interfaces": interfaceRow, "circuits": circuitRow, "ranges": rangeRow,
	"organizations": organizationRow, "labels": labelRow, "published-servers": serverRow, "servers": namedServerRow, "connections": connectionRow, "hosts": hostRow,
}

// readCSV reads a file. What is wrong is in Mistakes, each with its line.
func readCSV(kind string, content []byte) *data {
	d := new(data)
	bad := func(line int, field, format string, args ...any) { d.mistake(line, field, format, args...) }
	content = bytes.TrimPrefix(content, []byte("\ufeff"))
	if len(content) > MaxFile {
		bad(0, "", "the file has %d MB, and flo takes %d: cut it into parts", len(content)>>20, MaxFile>>20)
		return d
	}
	if !utf8.Valid(content) {
		bad(1+bytes.Count(content[:firstBad(content)], []byte("\n")), "", "is not UTF-8: save the file as CSV UTF-8")
		return d
	}
	in := csv.NewReader(bytes.NewReader(content))
	in.Comment, in.FieldsPerRecord, in.ReuseRecord = '#', -1, true
	head, err := in.Read()
	if err != nil {
		line, text := place(err)
		if errors.Is(err, io.EOF) {
			line, text = 1, "the file is empty: its first line names the columns, such as "+strings.Join(model.CSVColumns[kind], ",")
		}
		bad(line, "", "%s", text)
		return d
	}
	columns := d.columns(kind, head)
	if len(d.Mistakes) > 0 {
		return d
	}
	seen := map[string]int{}
	for rows := 0; len(d.Mistakes) < maxMistakes; rows++ {
		cells, err := in.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			line, text := place(err)
			bad(line, "", "%s", text)
			break // what follows a broken quote is not the table any more
		}
		line, _ := in.FieldPos(0)
		if rows == settings.MaxEntries {
			bad(line, "", "the file has more than %d rows: cut it into parts", settings.MaxEntries)
			break
		}
		if len(cells) != len(columns) {
			bad(line, "", "has %d fields, and the first line has %d. A field with a comma in it needs quotes", len(cells), len(columns))
			continue
		}
		readers[kind](d, &row{d: d, line: line, columns: columns, cells: cells, seen: seen})
	}
	return d
}

func firstBad(b []byte) int {
	for i := 0; i < len(b); {
		r, n := utf8.DecodeRune(b[i:])
		if r == utf8.RuneError && n == 1 {
			return i
		}
		i += n
	}
	return len(b)
}

func place(err error) (int, string) {
	if p, ok := errors.AsType[*csv.ParseError](err); ok {
		return p.StartLine, "is not CSV: " + p.Err.Error()
	}
	return 0, "cannot be read: " + err.Error()
}

func (d *data) mistake(line int, field, format string, args ...any) {
	if len(d.Mistakes) < maxMistakes {
		d.Mistakes = append(d.Mistakes, apitypes.FieldProblem{Line: int64(line), Field: field, Message: fmt.Sprintf(format, args...)})
	}
}

// columns checks the first line, and gives the place of each column.
func (d *data) columns(kind string, head []string) map[string]int {
	known, at := model.CSVColumns[kind], map[string]int{}
	for i, name := range head {
		name = strings.ToLower(strings.TrimSpace(name))
		if _, twice := at[name]; twice {
			d.mistake(1, name, "names a column twice")
		}
		if !slices.Contains(known, name) {
			d.mistake(1, name, "is not a column of %s. The columns are %s", kind, strings.Join(known, ", "))
		}
		at[name] = i
	}
	for _, name := range known[:model.CSVNeeded[kind]] {
		if _, there := at[name]; !there {
			d.mistake(1, name, "is missing in the first line")
		}
	}
	return at
}

// row is one line of a file. Its methods read a cell, and write down what is wrong with it.
type row struct {
	d       *data
	line    int
	columns map[string]int
	cells   []string
	seen    map[string]int // key to the line that has it
}

func (r *row) bad(column, format string, args ...any) { r.d.mistake(r.line, column, format, args...) }

// text gives a cell. "" is "not said". flo puts an apostrophe before a text that a spreadsheet would run, and before one that would
// make the line a comment, and takes it off here.
func (r *row) text(column string) string {
	i, there := r.columns[column]
	if !there {
		return ""
	}
	s := strings.TrimSpace(r.cells[i])
	if len(s) > 1 && s[0] == '\'' && strings.IndexByte("=+-@\t\r#", s[1]) >= 0 {
		s = s[1:]
	}
	return strings.Clone(s) // the reader uses its memory again
}

func (r *row) needed(column string) string {
	s := r.text(column)
	if s == "" {
		r.bad(column, "is missing")
	}
	return s
}

// once refuses a second row about the same thing. It says whether this one is the first.
func (r *row) once(column string, parts ...string) bool {
	key := column + "\x00" + strings.ToLower(strings.Join(parts, "\x00")) // a router may have its address as its name
	if first, twice := r.seen[key]; twice {
		r.bad(column, "%s is in line %d too: keep one of the two", strings.Join(parts, " "), first)
		return false
	}
	r.seen[key] = r.line
	return true
}

func (r *row) address(column string) netip.Addr {
	s := r.text(column)
	if s == "" {
		return netip.Addr{}
	}
	a, err := netip.ParseAddr(s)
	if err != nil || a.Zone() != "" {
		r.bad(column, "%q is not an address, such as 192.0.2.1", s)
		return netip.Addr{}
	}
	return a.Unmap()
}

func (r *row) number(column string, most uint64) uint64 {
	s := r.text(column)
	if s == "" {
		return 0
	}
	n, err := strconv.ParseUint(s, 10, 64)
	if err != nil || n > most {
		r.bad(column, "%q is not a whole number up to %d", s, most)
		return 0
	}
	return n
}

// rate reads bits a second as the form of a circuit does: 100M, 1.5 Gbps or a number.
func (r *row) rate(column string) uint64 {
	s := r.text(column)
	if s == "" {
		return 0
	}
	digits := strings.ToLower(s)
	for _, second := range []string{"bps", "bit/s", "b/s"} {
		digits = strings.TrimSuffix(digits, second)
	}
	unit := 1.0
	for i, letter := range []string{"k", "m", "g", "t"} {
		if number, has := strings.CutSuffix(digits, letter); has {
			unit, digits = math.Pow(1000, float64(i+1)), number
			break
		}
	}
	n, err := strconv.ParseFloat(strings.TrimSpace(digits), 64)
	if err != nil || !(n*unit >= 1 && n*unit <= 1e15) {
		r.bad(column, "%q is not a rate in bits a second, such as 100M or 1G", s)
		return 0
	}
	return uint64(math.Round(n * unit))
}

func (r *row) yes(column string) *bool {
	var v bool
	switch s := r.text(column); strings.ToLower(s) {
	case "":
		return nil
	case "yes":
		v = true
	case "no":
	default:
		r.bad(column, "%q is not yes or no", s)
		return nil
	}
	return &v
}

func (r *row) degrees(column string, most float64) *float64 {
	s := r.text(column)
	if s == "" {
		return nil
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || !(math.Abs(v) <= most) {
		r.bad(column, "%q is not a number of degrees from -%g to %g", s, most, most)
		return nil
	}
	return &v
}

// list gives the parts between semicolons.
func (r *row) list(column string) (out []string) {
	for _, s := range strings.Split(r.text(column), ";") {
		if s = strings.TrimSpace(s); s != "" {
			out = append(out, s)
		}
	}
	return out
}
