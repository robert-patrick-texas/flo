package update

import (
	"strings"
	"testing"
	"time"
)

// With CLICKHOUSE_USER set, the package of ClickHouse would give its files to that user.
func TestOtherProgramsGetACleanEnvironment(t *testing.T) {
	t.Setenv("CLICKHOUSE_USER", "flo")
	t.Setenv("PGPASSWORD", "not-a-real-one")
	said, err := Exec(t.Context(), Command{Args: []string{"env"}, Limit: time.Minute})
	must(t, err)
	if strings.Contains(said, "CLICKHOUSE") || strings.Contains(said, "PGPASSWORD") || !strings.Contains(said, "NEEDRESTART_SUSPEND=1") {
		t.Errorf("the environment is:\n%s", said)
	}
}

func TestAProgramThatFails(t *testing.T) {
	_, err := Exec(t.Context(), Command{Args: []string{"sh", "-c", "echo one; echo the reason >&2; exit 7"}, Limit: time.Minute})
	if exitCode(err) != 7 || !strings.Contains(err.Error(), "the reason") {
		t.Errorf("code %d: %v", exitCode(err), err)
	}
	if _, err := Exec(t.Context(), Command{Args: []string{"/no/such/program"}, Limit: time.Minute}); err == nil || exitCode(err) != -1 {
		t.Errorf("a program that is not there: %v", err)
	}
}

// The limit ends the program with all that it started.
func TestAProgramThatHangs(t *testing.T) {
	began := time.Now()
	_, err := Exec(t.Context(), Command{Args: []string{"sh", "-c", "sleep 60 & sleep 60"}, Limit: 100 * time.Millisecond})
	if err == nil || !strings.Contains(err.Error(), "stopped after 100ms") || time.Since(began) > 30*time.Second {
		t.Errorf("after %s: %v", time.Since(began), err)
	}
}
