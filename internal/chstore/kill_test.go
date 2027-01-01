package chstore

import (
	"bufio"
	"fmt"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/spool"
	"github.com/robert-patrick-texas/flo/internal/spread/madeup"
	"github.com/robert-patrick-texas/flo/internal/testdb"
)

const eachPut = 500

// TestWriterProcess is not a test. TestKills starts this program again with it: it puts flows into a spool and stores
// them until it is killed. The file "puts" says which Put began and which one ended.
func TestWriterProcess(t *testing.T) {
	t.Parallel()
	dir := os.Getenv("FLO_TEST_WRITER")
	if dir == "" {
		t.Skip("only TestKills starts this")
	}
	o := Options{Name: "main", Keep: keepAll, Clock: testClock(midnight)}
	o.Address, o.Database, o.User = os.Getenv("FLO_TEST_CLICKHOUSE"), os.Getenv("FLO_TEST_DATABASE"), "default"
	s, err := spool.Open(t.Context(), spoolOptions(dir, New(o)))
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = s.Run(t.Context()) }()
	puts, err := os.OpenFile(filepath.Join(dir, "puts"), os.O_CREATE|os.O_APPEND|os.O_RDWR, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	next := uint32(1)
	for i := range began(t, puts.Name()) {
		next = max(next, i+1)
	}
	for i := next; ; i++ {
		fmt.Fprintf(puts, "%d began\n", i)
		flows := madeup.Flows(uint64(i), eachPut, midnight)
		for j := range flows {
			flows[j].Domain = i
		}
		if err := s.Put(t.Context(), flows); err != nil {
			t.Fatal(err)
		}
		fmt.Fprintf(puts, "%d ended\n", i)
		time.Sleep(time.Duration(rand.IntN(40)) * time.Millisecond)
	}
}

// began gives each Put, and whether it ended.
func began(t *testing.T, file string) map[uint32]bool {
	f, err := os.Open(file)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	out := map[uint32]bool{}
	for lines := bufio.NewScanner(f); lines.Scan(); {
		number, word, _ := strings.Cut(lines.Text(), " ")
		n, err := strconv.ParseUint(number, 10, 32)
		if err != nil {
			t.Fatal(err)
		}
		out[uint32(n)] = word == "ended"
	}
	return out
}

// The writer is killed with SIGKILL at random moments, and starts again each time. Every Put that ended is stored once,
// one that was cut off is stored whole or not at all, and every row of every summary equals the records.
// FLO_TEST_KILLS sets how many kills: 10 without it.
func TestKills(t *testing.T) {
	t.Parallel()
	db, o := database(t)
	kills, dir := 10, t.TempDir()
	if n, err := strconv.Atoi(os.Getenv("FLO_TEST_KILLS")); err == nil {
		kills = n
	}
	for range kills {
		c := exec.Command(os.Args[0], "-test.run=^TestWriterProcess$")
		c.Env = append(os.Environ(), "FLO_TEST_WRITER="+dir, "FLO_TEST_DATABASE="+o.Database)
		if err := c.Start(); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Duration(300+rand.IntN(900)) * time.Millisecond) // a random moment is the point here
		if err := c.Process.Kill(); err != nil {
			t.Fatalf("the writer ended by itself: %v", err)
		}
		_ = c.Wait() // "signal: killed"
	}
	s, err := spool.Open(t.Context(), spoolOptions(dir, newStore(t, o)))
	if err != nil {
		t.Fatal(err)
	}
	stop := runSpool(t, s)
	if err := s.Drain(t.Context()); err != nil {
		t.Fatal(err)
	}
	stop()
	stored := map[string]string{}
	for _, put := range strings.Fields(testdb.Text(t, db, "SELECT concat(toString(domain), '=', toString(count()), ' ') AS n FROM flow GROUP BY domain")) {
		number, n, _ := strings.Cut(put, "=")
		stored[number] = n
	}
	ended, cut := 0, 0
	for i, whole := range began(t, filepath.Join(dir, "puts")) {
		n := stored[fmt.Sprint(i)]
		if n != fmt.Sprint(eachPut) && (whole || n != "") {
			t.Errorf("put %d (ended: %v) has %q flows, want %d", i, whole, n, eachPut)
		}
		if whole {
			ended++
		} else {
			cut++
		}
	}
	if ended < kills {
		t.Errorf("only %d puts ended before %d kills: the test proves too little", ended, kills)
	}
	checkSummaries(t, db)
	t.Logf("%d kills: %d puts ended and %d were cut off", kills, ended, cut)
}
