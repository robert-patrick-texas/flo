package connect

import (
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/robert-patrick-texas/flo/internal/model"
)

// maxRow is the most bytes of one row (contract/csv.md).
const maxRow = 64 << 10

var errRow = fmt.Errorf("is longer than %d KB", maxRow>>10)

// sheet reads a CSV of one kind, as contract/csv.md describes it: the first line names the columns, in any order.
type sheet struct {
	in    *csv.Reader
	limit *limited // of one row: it ends one that is too long before all of it is in memory
	place []int    // of each column of model.CSVColumns. -1: the file does not have it
	row   []string
	line  int
}

func openSheet(in io.Reader, kind string) (*sheet, error) {
	limit := &limited{in, maxRow, errRow}
	s := &sheet{in: csv.NewReader(limit), limit: limit}
	s.in.Comment, s.in.ReuseRecord = '#', true
	columns := model.CSVColumns[kind]
	head, err := s.in.Read()
	if err != nil {
		return nil, fmt.Errorf("the first line must name the columns %s", strings.Join(columns, ", "))
	}
	head[0] = strings.TrimPrefix(head[0], "\ufeff")
	for i, h := range head {
		if h = strings.TrimSpace(h); !slices.Contains(columns, h) { // a typing mistake would else lose the column
			return nil, fmt.Errorf("column %d of the first line has a name that flo does not know: use %s", i+1, strings.Join(columns, ", "))
		}
		if slices.Contains(head[:i], h) {
			return nil, fmt.Errorf("the first line names the column %s twice: keep one", h)
		}
		head[i] = h
	}
	for i, c := range columns {
		s.place = append(s.place, slices.Index(head, c))
		if s.place[i] < 0 && i < model.CSVNeeded[kind] {
			return nil, fmt.Errorf("the column %s is missing: the first line must name it", c)
		}
	}
	return s, nil
}

// next goes to the next row, and gives false at the end.
func (s *sheet) next() (bool, error) {
	s.limit.left = maxRow
	row, err := s.in.Read()
	if errors.Is(err, io.EOF) {
		return false, nil
	}
	if errors.Is(err, errRow) {
		return false, fmt.Errorf("the row after line %d %w", max(s.line, 1), err)
	}
	if err != nil {
		return false, err // it names the line
	}
	s.row = row
	s.line, _ = s.in.FieldPos(0)
	return true, nil
}

// cell gives a column by its place in model.CSVColumns. The apostrophe that flo writes before = + - @ goes off again.
func (s *sheet) cell(column int) string {
	if s.place[column] < 0 {
		return ""
	}
	text := strings.TrimSpace(s.row[s.place[column]])
	if len(text) > 1 && text[0] == '\'' && strings.ContainsRune("=+-@", rune(text[1])) {
		return text[1:]
	}
	return text
}
