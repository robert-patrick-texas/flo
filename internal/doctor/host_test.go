package doctor

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/robert-patrick-texas/flo/internal/backup"
	"github.com/robert-patrick-texas/flo/internal/chdb"
	"github.com/robert-patrick-texas/flo/internal/setup"
	"github.com/robert-patrick-texas/flo/internal/testdb"
)

// PostgreSQL that hangs is what people ask the doctor about, so it must not hang too.
func TestASettingsDatabaseThatHangs(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := &setup.Host{Do: func(ctx context.Context, c *exec.Cmd) error {
			if c.Args[0] == "pg_lsclusters" {
				_, err := io.WriteString(c.Stdout, "19 main 5432 online")
				return err
			}
			<-ctx.Done()
			return ctx.Err()
		}}
		begin := time.Now()
		got := settingsDatabase(t.Context(), &Server{Host: h})
		if took := time.Since(begin); took > 15*time.Second || got[0].State != Fault || !strings.Contains(got[0].Text, "hangs") || strings.Contains(got[0].Next, "setup") {
			t.Errorf("after %s it says %+v", took, got)
		}
	})
}

// apt put an older flo over a newer one. flo setup cannot repair that.
func TestAFloThatIsOlderThanItsDatabase(t *testing.T) {
	p := newPatient(t)
	p.answers["pg_lsclusters"] = "19 main 5432 online"
	for changes, next := range map[string]string{"1": "sudo flo setup", "9999": setup.GoBack} {
		p.answers["runuser -u postgres"] = "19.1\n" + changes + "\n1"
		if f := settingsDatabase(t.Context(), p.Server); f[0].State != Fault || f[0].Next != next {
			t.Errorf("%s changes: %+v", changes, f[0])
		}
	}
}

// A backup that runs now has not failed yet.
func TestABackupThatRuns(t *testing.T) {
	p := newPatient(t)
	p.put(backup.Failed, p.Now.Add(-time.Minute))
	if f := lastBackup(t.Context(), p.Server); f[0].State != OK {
		t.Errorf("%+v", f)
	}
}

func TestNoCredentialForSNMP(t *testing.T) {
	p := newPatient(t)
	p.answers["pg_lsclusters"] = "19 main 5432 online"
	for answer, want := range map[string]int{"0": 0, "3": 1, "fails": 0} {
		p.answers["runuser -u postgres"] = answer
		if f := credential(t.Context(), p.Server); len(f) != want {
			t.Errorf("%s routers: %+v", answer, f)
		}
	}
}

func TestTheDemoIsNamed(t *testing.T) {
	p := newPatient(t)
	p.answers["pg_lsclusters"], p.answers["runuser -u postgres"] = "19 main 5432 online", "0"
	if f := demoNetwork(t.Context(), p.Server); f != nil {
		t.Errorf("without a demo: %+v", f)
	}
	p.answers["runuser -u postgres"] = "1"
	if f := demoNetwork(t.Context(), p.Server); len(f) != 1 || !strings.Contains(f[0].Next, "flo demo remove") {
		t.Errorf("one that nobody sees: %+v", f)
	}
	p.demo = true
	if f := demoNetwork(t.Context(), p.Server); len(f) != 1 || f[0].Next != "sudo flo demo off" {
		t.Errorf("one that everybody sees: %+v", f)
	}
}

// The flo setup of an older release gave fewer rights in ClickHouse. Without a word flo would then see no damaged part.
func TestARightThatIsMissing(t *testing.T) {
	flows := testdb.EmptyClickHouse(t)
	const user = "flo_test_doctor"
	do := func(sql string) {
		t.Helper()
		testdb.Must(t, chdb.Exec(t.Context(), flows, sql))
	}
	do("CREATE USER OR REPLACE " + user)
	defer do("DROP USER " + user)
	do("GRANT ALL ON " + user + ".* TO " + user)
	do("GRANT SELECT ON system.parts, SELECT ON system.disks, SELECT ON system.processes TO " + user)
	p := newPatient(t)
	p.options(fmt.Sprintf("[clickhouse]\naddress = %q\nuser = %q\npassword_file = \"\"\nread_user = %[2]q\nread_password_file = \"\"\ndatabase = %[2]q\n", os.Getenv("FLO_TEST_CLICKHOUSE"), user))
	defer do("DROP DATABASE IF EXISTS " + user + " SYNC")
	if f := flowDatabase(t.Context(), p.Server); f[0].State != Warning || !strings.Contains(f[0].Text, "What is missing: SELECT ON system.detached_parts.") || f[0].Next != "sudo flo setup --yes" {
		t.Errorf("%+v", f)
	}
	do("GRANT SELECT ON system.detached_parts TO " + user)
	if f := flowDatabase(t.Context(), p.Server); strings.Contains(f[0].Text, "missing") {
		t.Errorf("with the right: %+v", f)
	}
}
