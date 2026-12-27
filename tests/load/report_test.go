//go:build load

package load

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"text/tabwriter"
	"time"
)

// table is a result: a person reads it in the output of the test, and a program in the file of FLO_LOAD_REPORT.
type table struct {
	Title   string   `json:"title"`
	Columns []string `json:"columns"`
	Rows    [][]any  `json:"rows"`
	Notes   []string `json:"notes,omitempty"` // what is too long for a column
}

func (r *table) add(values ...any) { r.Rows = append(r.Rows, values) }

// said holds the tables of all tests of this run.
var said struct {
	Machine []string `json:"machine"`
	Began   string   `json:"began"`
	Tables  []*table `json:"tables"`
}

// say prints a table with the machine, and writes the file new with all tables up to now.
func say(t *testing.T, r *table) {
	t.Helper()
	if said.Machine == nil {
		said.Machine, said.Began = machine(), time.Now().UTC().Format(time.RFC3339)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s\n%s\n\n", r.Title, strings.Join(said.Machine, "\n"))
	w := tabwriter.NewWriter(&b, 0, 0, 3, ' ', 0)
	fmt.Fprintln(w, strings.Join(r.Columns, "\t"))
	for _, row := range r.Rows {
		for i, v := range row {
			if i > 0 {
				fmt.Fprint(w, "\t")
			}
			fmt.Fprint(w, word(v))
		}
		fmt.Fprintln(w)
	}
	_ = w.Flush() // a string takes everything
	for _, n := range r.Notes {
		fmt.Fprintln(&b, n)
	}
	t.Log("\n" + b.String())
	said.Tables = append(said.Tables, r)
	if file := os.Getenv("FLO_LOAD_REPORT"); file != "" {
		text, err := json.MarshalIndent(said, "", "\t")
		if err == nil {
			err = os.WriteFile(file, append(text, '\n'), 0o644)
		}
		if err != nil {
			t.Error(err)
		}
	}
}

// word writes a number as a person reads it: 1,234,567 or 12.3.
func word(v any) string {
	switch x := v.(type) {
	case nil:
		return "not known"
	case float64:
		if x >= 1000 {
			return word(uint64(x))
		}
		return fmt.Sprintf("%.2f", x)
	case int:
		return word(uint64(max(0, x)))
	case uint64:
		s := fmt.Sprint(x)
		for i := len(s) - 3; i > 0; i -= 3 {
			s = s[:i] + "," + s[i:]
		}
		return s
	}
	return fmt.Sprint(v)
}

// machine says what the numbers were measured on, without the name of the host.
func machine() []string {
	disk := os.Getenv("FLO_LOAD_DISK")
	if disk == "" {
		disk = strings.Join(disks(), ", ") + ". FLO_LOAD_DISK can say it better"
	}
	return []string{
		fmt.Sprintf("Processor: %s, %d of them", first("/proc/cpuinfo", "model name"), runtime.NumCPU()),
		fmt.Sprintf("Memory: %d GB", kilobytes(first("/proc/meminfo", "MemTotal"))>>30),
		"Disk: " + disk,
		"Load average before the first result: " + strings.Join(strings.Fields(text("/proc/loadavg"))[:3], " "),
	}
}

// disks gives the disks of the host by their own words. A virtual disk says little.
func disks() (out []string) {
	files, _ := filepath.Glob("/sys/block/*/device/model") // the pattern is right
	for _, file := range files {
		folder := filepath.Dir(filepath.Dir(file))
		kind := "solid state"
		if text(filepath.Join(folder, "queue/rotational")) == "1" {
			kind = "says that it rotates"
		}
		out = append(out, fmt.Sprintf("%s (%s)", text(file), kind))
	}
	return out
}

// text is what a file holds, or "?".
func text(file string) string {
	b, err := os.ReadFile(file)
	if err != nil {
		return "?"
	}
	return strings.TrimSpace(string(b))
}

// first is the value of the first line that begins with a name, in a file such as /proc/meminfo.
func first(file, name string) string {
	for line := range strings.Lines(text(file)) {
		if key, value, ok := strings.Cut(line, ":"); ok && strings.TrimSpace(key) == name {
			return strings.TrimSpace(value)
		}
	}
	return "?"
}

// kilobytes turns "123 kB" into bytes.
func kilobytes(s string) (n uint64) {
	_, _ = fmt.Sscan(s, &n)
	return n << 10
}
