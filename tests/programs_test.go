// Package tests holds the tests of whole programs. e2e and load need a tag, and all of flo.
package tests

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo"
	"github.com/robert-patrick-texas/flo/internal/testdb"
)

func build(t *testing.T) (bin string) {
	t.Helper()
	_ = os.Getenv("FLO_TEST_NOW") // never from Go's cache: see the Makefile
	bin = t.TempDir()
	if out, err := exec.CommandContext(t.Context(), "go", "build", "-o", bin, "../cmd/...").CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	return bin
}

func TestTheProgramsStartAndStop(t *testing.T) {
	bin := build(t)
	for _, name := range []string{"flo", "flod", "flo-api", "flo-worker", "flogen"} {
		out, err := exec.CommandContext(t.Context(), filepath.Join(bin, name), "--version").Output()
		if err != nil || !strings.HasPrefix(string(out), name+" "+flo.Version()+" ") {
			t.Errorf("%s --version: %q, %v", name, out, err)
		}
	}
	stopCleanly(t, filepath.Join(bin, "flod"), "")
}

// TestTheServicesWithSettings starts the two services that need the settings database. No flow database answers them either.
func TestTheServicesWithSettings(t *testing.T) {
	db := testdb.Postgres(t).Config().ConnConfig
	bin := build(t)
	for _, name := range []string{"flo-api", "flo-worker"} {
		stopCleanly(t, filepath.Join(bin, name), fmt.Sprintf("[postgres]\nconnection = \"host=%s dbname=%s\"\n[api]\nlisten = \"127.0.0.1:0\"\nsocket = %q\n", db.Host, db.Database, filepath.Join(t.TempDir(), "api.sock")))
	}
}

// stopCleanly starts a service, waits until it tells systemd that it is ready, reloads it and stops it.
func stopCleanly(t *testing.T, program, more string) {
	t.Helper()
	dir := t.TempDir()
	socket := filepath.Join(dir, "notify")
	ready, err := listenReady(socket)
	if err != nil {
		t.Fatal(err)
	}
	defer ready.Close()
	// Ports and folders of its own: the usual ones are for a server. No flow database answers: flod collects without one.
	options := fmt.Sprintf("[collector]\nlisten = [\"127.0.0.1:0\"]\ndirectory = %q\n[settings]\ndirectory = %q\n[spool]\ndirectory = %q\n[clickhouse]\naddress = \"127.0.0.1:1\"\n", filepath.Join(dir, "collector"), dir, filepath.Join(dir, "spool")) + more
	if err := os.WriteFile(filepath.Join(dir, "config.toml"), []byte(options), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), program, "-config", dir)
	cmd.Env = append(os.Environ(), "NOTIFY_SOCKET="+socket)
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	word := make([]byte, 64)
	if err := ready.SetReadDeadline(time.Now().Add(20 * time.Second)); err != nil {
		t.Fatal(err)
	}
	if n, err := ready.Read(word); err != nil || string(word[:n]) != "READY=1" {
		t.Errorf("%s said %q, %v", program, word[:n], err)
	}
	for _, s := range []syscall.Signal{syscall.SIGHUP, syscall.SIGTERM} {
		if err := cmd.Process.Signal(s); err != nil {
			t.Fatal(err)
		}
	}
	if err := cmd.Wait(); err != nil {
		t.Errorf("%s did not stop cleanly: %v", program, err)
	}
}
