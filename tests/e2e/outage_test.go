//go:build e2e

package e2e

import (
	"cmp"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/model"
)

// server does something to the ClickHouse of the tests. make e2e names its container. No other test runs at the same time.
func server(t *testing.T, action string) {
	t.Helper()
	container := os.Getenv("FLO_TEST_CONTAINER")
	if container == "" {
		t.Fatal("FLO_TEST_CONTAINER names no container of ClickHouse that this test may stop: run make e2e")
	}
	if out, err := exec.Command("docker", action, container).CombinedOutput(); err != nil {
		t.Fatalf("docker %s: %v: %s", action, err, out)
	}
}

// back reads the truth, and waits until the flow database answers again: the old connections are gone.
func (p *played) back(t *testing.T) {
	t.Helper()
	p.read(t)
	for deadline := time.Now().Add(time.Minute); ; {
		_, err := p.query.Query(t.Context(), viewer, model.Query{Kind: "total", View: "counted", Measure: "bytes", Time: model.TimeRange{From: p.truth.From, To: p.truth.To}})
		if err == nil {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal(err)
		}
	}
}

// TestPT05Outage is PT-05. ClickHouse stops for ten minutes (FLO_TEST_OUTAGE) while flows come, and flod starts again in that
// time. Nothing is lost, nothing counts twice, and every site is complete.
func TestPT05Outage(t *testing.T) {
	outage, err := time.ParseDuration(cmp.Or(os.Getenv("FLO_TEST_OUTAGE"), "10m"))
	if err != nil {
		t.Fatal(err)
	}
	p := newPlay(t, "case-outage")
	flod := p.start(t, nil)
	sent := make(chan error, 1)
	go func() { sent <- p.send(t.Context(), flod.Address) }()
	time.Sleep(3 * time.Second) // some batches are stored, and some are on their way
	server(t, "kill")
	began := time.Now()
	if err := <-sent; err != nil {
		t.Fatal(err)
	}
	flod.Stop(t)
	time.Sleep(outage - time.Since(began))
	flod = p.start(t, nil)
	server(t, "start")
	drain(t, flod)
	p.back(t)
	p.equal(t)
	p.complete(t)
}

// A file of the spool loses its end. The flows are gone, and each answer about that time says so.
func TestADamagedFileOfTheSpool(t *testing.T) {
	p := newPlay(t, "case-outage")
	flod := p.start(t, nil)
	server(t, "pause")
	err := p.send(t.Context(), flod.Address)
	flod.Stop(t)
	server(t, "unpause")
	if err != nil {
		t.Fatal(err)
	}
	files, err := filepath.Glob(filepath.Join(p.dir, "spool", "*.batch"))
	if err != nil || len(files) < 3 {
		t.Fatalf("%d batches wait: %v", len(files), err)
	}
	file := files[len(files)/2]
	info, err := os.Stat(file)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(file, info.Size()/2); err != nil {
		t.Fatal(err)
	}
	drain(t, p.start(t, nil))
	p.back(t)
	short := 0
	for _, m := range p.truth.Minutes {
		a, err := p.query.Query(t.Context(), viewer, model.Query{Kind: "total", View: "counted", Measure: "bytes", Time: model.TimeRange{From: m.Time, To: m.Time.Add(time.Minute)}})
		if err != nil {
			t.Fatal(err)
		}
		if got := *a.Total.In + *a.Total.Out; got+float64(m.Amount.Flows) < float64(m.Amount.Bytes) { // each flow may round once
			short++
			if a.Info.Coverage.Status == "complete" {
				t.Errorf("%s has %.0f of %d bytes, and the answer says %s", m.Time.Format(time.TimeOnly), got, m.Amount.Bytes, said(&a.Info.Coverage))
			}
		}
	}
	if short == 0 || short > 5 {
		t.Errorf("%d minutes lack flows: that is not one file", short)
	}
}
