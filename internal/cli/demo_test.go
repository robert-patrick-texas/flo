package cli

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/setup"
)

// TestTheDemoNeverDropsTheRealSettings, and it drops nothing that another command fills now: when the options give the real settings the name of the demo, no command runs. Else each of the two
// steps drops the database of the demo, and no other.
func TestTheDemoNeverDropsTheRealSettings(t *testing.T) {
	for _, x := range []struct {
		connection string
		works      bool
	}{{"host=/var/run/postgresql dbname=flo", true}, {"host=/var/run/postgresql dbname=flo_demo", false}, {"postgresql:///?host=/var/run/postgresql&dbname=flo_demo", false}} {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "config.toml"), []byte("clickhouse.password_file = \"\"\npostgres.connection = \""+x.connection+"\"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		var ran, sql []string
		a := &App{ConfigDir: dir, Err: new(bytes.Buffer)}
		h := &setup.Host{Out: func(string) {}, Do: func(_ context.Context, c *exec.Cmd) error {
			ran = append(ran, strings.Join(c.Args, " "))
			if slices.Contains(c.Args, "runuser") { // the first one still works
				for _, second := range []func(context.Context, *setup.Host) error{a.fillDemo, a.dropDemo} {
					if err := second(t.Context(), nil); err == nil || !strings.Contains(err.Error(), "wait until") {
						t.Errorf("a second command at the same time: %v", err)
					}
				}
			}
			if slices.Contains(c.Args, "pg_lsclusters") {
				_, err := c.Stdout.Write([]byte(setup.Postgres + " main 5432 online postgres /data /log\n"))
				return err
			}
			if slices.Contains(c.Args, "psql") {
				var in bytes.Buffer
				_, err := in.ReadFrom(c.Stdin)
				sql = append(sql, in.String())
				return err
			}
			return nil
		}}
		for step, do := range map[string]func(context.Context, *setup.Host) error{"filling": a.fillDemo, "removing": a.dropDemo} {
			ran, sql = nil, nil
			err := do(t.Context(), h)
			if x.works && (err != nil || !slices.Contains(sql, "DROP DATABASE IF EXISTS flo_demo WITH (FORCE)")) {
				t.Errorf("%s with %s: %v, %q", step, x.connection, err, sql)
			}
			if !x.works && (err == nil || !strings.Contains(err.Error(), "postgres.connection") || len(ran) > 0) {
				t.Errorf("%s with %s: %v, and these ran: %q", step, x.connection, err, ran)
			}
		}
	}
}

// TestADemoThatIsCutOffLeavesNothing: an SSH connection breaks while flo fills the demo. That ends the program that fills, and flo removes
// what is there: else some hundred MB stay on the disk of the real flows, and nothing names them.
func TestADemoThatIsCutOffLeavesNothing(t *testing.T) {
	if signal.Ignored(syscall.SIGHUP) {
		t.Skip("this test runs under nohup")
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "config.toml"), []byte("clickhouse.password_file = \"\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var did []string
	h := &setup.Host{Out: func(string) {}, Do: func(ctx context.Context, c *exec.Cmd) error {
		switch {
		case slices.Contains(c.Args, "--clear"):
			did = append(did, "clear")
		case slices.Contains(c.Args, "fill"):
			did = append(did, "fill")
			if err := syscall.Kill(os.Getpid(), syscall.SIGHUP); err != nil {
				return err
			}
			select {
			case <-ctx.Done():
			case <-time.After(10 * time.Second):
				t.Error("flo does not hear that the terminal is gone")
			}
			return errors.New("signal: hangup")
		case slices.Contains(c.Args, "pg_lsclusters"):
			_, err := c.Stdout.Write([]byte(setup.Postgres + " main 5432 online postgres /data /log\n"))
			return err
		case slices.Contains(c.Args, "psql"):
			var in bytes.Buffer
			_, err := in.ReadFrom(c.Stdin)
			did = append(did, strings.Fields(in.String())[0])
			return errors.Join(err, ctx.Err())
		}
		return ctx.Err()
	}}
	a := &App{ConfigDir: dir, Err: new(bytes.Buffer)}
	if err := a.fillDemo(t.Context(), h); err == nil || !strings.Contains(err.Error(), "is not there") || strings.Contains(err.Error(), "still on the disk") {
		t.Errorf("a demo that was cut off: %v", err)
	}
	if want := []string{"DROP", "CREATE", "fill", "clear", "DROP"}; !slices.Equal(did, want) {
		t.Errorf("flo did %q, want %q", did, want)
	}
}
