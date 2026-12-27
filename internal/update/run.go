package update

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// Command is another program that an update runs. It is a list of arguments, and never text for a shell.
type Command struct {
	Args  []string
	In    io.Reader
	Out   io.Writer // nil: what it prints comes back as text
	Limit time.Duration
}

// Run runs a command. A test has one of its own, that leaves the host alone. The error of a program that ended with a code
// has the method ExitCode.
type Run func(ctx context.Context, c Command) (string, error)

// environment is all that the other programs get. With CLICKHOUSE_USER set, the package of ClickHouse would give its files
// to that user. needrestart would restart the services in the middle of the update.
var environment = []string{"PATH=/usr/sbin:/usr/bin:/sbin:/bin", "HOME=/root", "LC_ALL=C.UTF-8", "DEBIAN_FRONTEND=noninteractive", "NEEDRESTART_SUSPEND=1"}

// maxSaid is how much of the output is kept: its end, where the reason for a failure stands.
const maxSaid = 1 << 20

// Exec runs a command on this server.
func Exec(ctx context.Context, c Command) (string, error) {
	ctx, stop := context.WithTimeout(ctx, c.Limit)
	defer stop()
	cmd := exec.CommandContext(ctx, c.Args[0], c.Args[1:]...)
	cmd.Dir, cmd.Env, cmd.Stdin = "/", environment, c.In
	// A group of its own: Ctrl-C at the terminal must not end apt in the middle of its work.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = 5 * time.Second
	said, faults := new(tail), new(tail)
	cmd.Stdout, cmd.Stderr = said, faults
	if c.Out != nil {
		cmd.Stdout = c.Out
	}
	err := cmd.Run()
	if errors.Is(err, exec.ErrWaitDelay) {
		err = nil // it ended well, and something that it started goes on and holds its output
	}
	if ctx.Err() != nil {
		err = fmt.Errorf("it was stopped after %s: %w", c.Limit, ctx.Err())
	}
	if err != nil {
		return said.String(), fmt.Errorf("%s: %w%s", filepath.Base(c.Args[0]), err, lastLines(faults.String()+said.String(), 8))
	}
	return said.String(), nil
}

// exitCode gives the code that a program ended with, or -1 when it did not run to its end.
func exitCode(err error) int {
	var ended interface{ ExitCode() int }
	if err == nil {
		return 0
	}
	if errors.As(err, &ended) {
		return ended.ExitCode()
	}
	return -1
}

// maxReason is how much of the output an error repeats: it goes to the screen and into the record.
const maxReason = 4000

// lastLines gives the end of a text, each line indented.
func lastLines(text string, n int) string {
	text = strings.TrimSpace(text)
	text = strings.ToValidUTF8(text[max(0, len(text)-maxReason):], "")
	lines := strings.Split(text, "\n")
	if lines[0] == "" {
		return ""
	}
	return "\n  " + strings.Join(lines[max(0, len(lines)-n):], "\n  ")
}

// tail keeps the last megabyte that is written to it. The buffer has a name: embedded, its ReadFrom would take the whole
// output past Write.
type tail struct{ kept bytes.Buffer }

func (t *tail) String() string { return t.kept.String() }

func (t *tail) Write(p []byte) (int, error) {
	if over := t.kept.Len() + len(p) - maxSaid; over > 0 {
		t.kept.Next(min(over, t.kept.Len()))
	}
	n := len(p)
	if n > maxSaid {
		p = p[n-maxSaid:]
	}
	_, err := t.kept.Write(p)
	return n, err
}
