package doctor

import (
	"context"
	"io"
	"os/exec"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/robert-patrick-texas/flo/internal/backup"
	"github.com/robert-patrick-texas/flo/internal/setup"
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
