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
)

func TestTheProgramsStartAndStop(t *testing.T) {
	bin := t.TempDir()
	if out, err := exec.CommandContext(t.Context(), "go", "build", "-o", bin, "../cmd/...").CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	for _, name := range []string{"flo", "flod", "flo-api", "flo-worker", "flogen"} {
		out, err := exec.CommandContext(t.Context(), filepath.Join(bin, name), "--version").Output()
		if err != nil || !strings.HasPrefix(string(out), name+" "+flo.Version()+" ") {
			t.Errorf("%s --version: %q, %v", name, out, err)
		}
	}
	for _, name := range []string{"flod", "flo-api", "flo-worker"} {
		stopCleanly(t, filepath.Join(bin, name))
	}
}

// stopCleanly starts a service, waits until it tells systemd that it is ready, reloads it and stops it.
func stopCleanly(t *testing.T, program string) {
	t.Helper()
	dir := t.TempDir()
	socket := filepath.Join(dir, "notify")
	ready, err := listenReady(socket)
	if err != nil {
		t.Fatal(err)
	}
	defer ready.Close()
	// Ports and folders of its own: the usual ones are for a server. No flow database answers: flod collects without one.
	options := fmt.Sprintf("[collector]\nlisten = [\"127.0.0.1:0\"]\ndirectory = %q\n[settings]\ndirectory = %q\n[spool]\ndirectory = %q\n[clickhouse]\naddress = \"127.0.0.1:1\"\n", filepath.Join(dir, "collector"), dir, filepath.Join(dir, "spool"))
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
