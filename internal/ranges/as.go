package ranges

import (
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/gaissmai/bart"
)

// maxAS is the most rows of AS data that flo takes (contract/csv.md). A full table of the Internet has over a million.
const maxAS = 3_000_000

// maxASRow is the most bytes of one row, so a file that is not AS data cannot fill the memory.
const maxASRow = 64 << 10

// AS is the AS data: which AS number announces an address.
type AS struct{ table *bart.Table[uint32] }

// ReadAS reads the AS data file, as contract/csv.md describes it. One mistake refuses the whole file.
func ReadAS(path string) (*AS, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("the AS data cannot be read: %w", err)
	}
	defer f.Close()
	as, err := readAS(f, maxAS)
	if err != nil {
		return nil, fmt.Errorf("the AS data in %s cannot be used: %w", path, err)
	}
	return as, nil
}

// rowLimit ends a row that is too long before all of it is in memory.
type rowLimit struct {
	in   io.Reader
	left int
}

func (l *rowLimit) Read(p []byte) (int, error) {
	if l.left <= 0 {
		return 0, fmt.Errorf("a row is longer than %d KB", maxASRow>>10)
	}
	n, err := l.in.Read(p[:min(len(p), l.left)])
	l.left -= n
	return n, err
}

func readAS(in io.Reader, limit int) (*AS, error) {
	row := &rowLimit{in, maxASRow}
	r := csv.NewReader(row)
	r.Comment, r.ReuseRecord = '#', true
	head, err := r.Read()
	if err != nil {
		return nil, fmt.Errorf("the first line must name the columns: %w", err)
	}
	head[0] = strings.TrimPrefix(head[0], "\ufeff")
	prefix, number := slices.Index(head, "prefix"), slices.Index(head, "as")
	if prefix < 0 || number < 0 {
		return nil, errors.New("the first line must name the columns prefix and as")
	}
	as := &AS{table: new(bart.Table[uint32])}
	for n := 0; ; n++ {
		row.left = maxASRow
		f, err := r.Read()
		if errors.Is(err, io.EOF) {
			return as, nil
		}
		if err != nil {
			return nil, err // it names the line
		}
		if n == limit {
			return nil, fmt.Errorf("it has more than %d rows", limit)
		}
		line, _ := r.FieldPos(0)
		p, err := netip.ParsePrefix(f[prefix])
		if err != nil || p.Addr().Is4In6() { // flo looks an IPv4 address up as IPv4
			return nil, fmt.Errorf("line %d: %.50q is not a range such as 192.0.2.0/24", line, f[prefix])
		}
		v, err := strconv.ParseUint(f[number], 10, 32)
		if err != nil {
			return nil, fmt.Errorf("line %d: %.50q is not an AS number", line, f[number])
		}
		as.table.Insert(p, uint32(v))
	}
}
