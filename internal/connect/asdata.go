package connect

import (
	"bufio"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"strconv"
	"strings"
	"unicode"

	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/settings"
)

const (
	// maxAS is the most rows of AS data that flo takes (contract/csv.md).
	maxAS = 3_000_000
	// maxASName is the most bytes of the name of an AS.
	maxASName = 200
)

// ReadAS reads AS data: the CSV of contract/csv.md, or the file of iptoasn.com as it comes. README.md has the
// licenses of the free sources.
func ReadAS(in io.Reader) (*model.Import, error) {
	b := bufio.NewReader(in)
	head, _ := b.Peek(512)
	line, _, _ := strings.Cut(string(head), "\n")
	read := readASSheet
	if strings.Count(line, "\t") >= 4 {
		read = readIPtoASN
	}
	as := &asRows{names: map[uint32]string{}, most: maxAS}
	if err := read(b, as); err != nil {
		return nil, fmt.Errorf("the AS data cannot be used: %w", err)
	}
	if len(as.rows) == 0 {
		return nil, errors.New("the AS data has no row: is it the right file?")
	}
	return &model.Import{AS: as.rows}, nil
}

// asRows collects the rows. Each AS has one name, which its rows share: a full table has a million rows.
type asRows struct {
	rows  []model.ASRange
	names map[uint32]string
	most  int
}

func (r *asRows) add(as uint32, name string, prefixes ...netip.Prefix) error {
	if len(r.rows)+len(prefixes) > r.most {
		return fmt.Errorf("it has more than %d rows", r.most)
	}
	known, ok := r.names[as]
	if !ok || known == "" && name != "" {
		known = cleanName(name)
		r.names[as] = known
	}
	for _, p := range prefixes {
		r.rows = append(r.rows, model.ASRange{Prefix: p, AS: as, Name: known})
	}
	return nil
}

func cleanName(name string) string {
	name = strings.ToValidUTF8(strings.Clone(name[:min(len(name), maxASName)]), "")
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if !settings.OneLine(string(r)) {
			return unicode.ReplacementChar
		}
		return r
	}, name))
}

func readASSheet(in io.Reader, out *asRows) error {
	rows, err := openSheet(in, "as-data")
	if err != nil {
		return err
	}
	for {
		more, err := rows.next()
		if err != nil || !more {
			return err
		}
		p, err := prefixOf(rows.cell(0))
		if err != nil {
			return fmt.Errorf("line %d: the prefix %w", rows.line, err)
		}
		as, err := strconv.ParseUint(rows.cell(1), 10, 32)
		if err != nil {
			return fmt.Errorf("line %d: the column as has no AS number", rows.line)
		}
		if err := out.add(uint32(as), rows.cell(2), p); err != nil {
			return err
		}
	}
}

// readIPtoASN reads lines with the first and the last address, the AS number, the country and the name, with tabs between.
func readIPtoASN(in io.Reader, out *asRows) error {
	lines := bufio.NewScanner(in)
	for n := 1; lines.Scan(); n++ {
		f := strings.SplitN(lines.Text(), "\t", 5)
		if len(f) < 5 {
			return fmt.Errorf("line %d does not have five fields", n)
		}
		as, err := strconv.ParseUint(f[2], 10, 32)
		if err != nil {
			return fmt.Errorf("line %d has no AS number", n)
		}
		if as == 0 {
			continue // nobody announces these addresses
		}
		prefixes, err := settings.ParseRange(f[0] + "-" + f[1])
		if err != nil {
			return fmt.Errorf("line %d has no range of addresses", n)
		}
		if err := out.add(uint32(as), f[4], prefixes...); err != nil {
			return err
		}
	}
	return lines.Err()
}

// WriteAS writes the file that the collector reads beside the published settings (Settings.ASFile). It takes AS data in
// either form, so flo-worker always writes it with this.
func WriteAS(out io.Writer, rows []model.ASRange) error {
	w := csv.NewWriter(out)
	if err := w.Write(model.CSVColumns["as-data"][:2]); err != nil {
		return err
	}
	for _, r := range rows {
		if err := w.Write([]string{r.Prefix.String(), strconv.FormatUint(uint64(r.AS), 10)}); err != nil {
			return err
		}
	}
	w.Flush()
	return w.Error()
}
