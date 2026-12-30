package doctor

import (
	"slices"
	"strings"
	"syscall"
	"testing"
)

// One full disk with five folders is one finding, and flo-api says it too. Else it fills the line of flo check health alone.
func TestAFullDiskIsOneFinding(t *testing.T) {
	statfs = func(path string, d *syscall.Statfs_t) error {
		*d = syscall.Statfs_t{Blocks: 100, Bavail: 1}
		if strings.HasSuffix(path, "/postgresql") {
			d.Fsid.X__val[0], d.Bavail = 1, 10
		}
		return nil
	}
	t.Cleanup(func() { statfs = syscall.Statfs })
	p := newPatient(t)
	p.api.Faults = append(FullDisks(p.Config), "s14-wan-r01 is silent.")
	var got []string
	for _, f := range p.Quick(t.Context()) {
		if f.State != OK {
			got = append(got, f.Check+" "+f.Text)
		}
	}
	want := []string{"flo-api s14-wan-r01 is silent.", "disk The disk of /var/lib/flo/spool, /var/lib/clickhouse, /var/lib/flo/published, /var/lib/flo/export is 99% full. Flows can wait, or get lost.", "disk The disk of /var/lib/postgresql is 90% full."}
	if !slices.Equal(got, want) {
		t.Errorf("doctor says %q", got)
	}
}

// Flows do not use the disk of PostgreSQL.
func TestTheFullDiskOfPostgreSQL(t *testing.T) {
	statfs = func(path string, d *syscall.Statfs_t) error {
		*d = syscall.Statfs_t{Blocks: 100, Bavail: 50}
		if strings.HasSuffix(path, "/postgresql") {
			d.Fsid.X__val[0], d.Bavail = 1, 0
		}
		return nil
	}
	t.Cleanup(func() { statfs = syscall.Statfs })
	if got := FullDisks(newPatient(t).Config); len(got) != 1 || !strings.Contains(got[0], "/var/lib/postgresql is 100% full. No change") || strings.Contains(got[0], "Flows") {
		t.Errorf("%q", got)
	}
}

// flo fills the disk of the flow database up to its limit: that is no fault. Every other disk needs a look from 85% on.
func TestAFullDisk(t *testing.T) {
	flows, others := uint64(0), uint64(0)
	statfs = func(path string, d *syscall.Statfs_t) error {
		*d = syscall.Statfs_t{Blocks: 100, Bavail: 100 - others}
		if strings.HasSuffix(path, "/clickhouse") {
			d.Fsid.X__val[0], d.Bavail = 1, 100-flows
		}
		return nil
	}
	t.Cleanup(func() { statfs = syscall.Statfs })
	p := newPatient(t)
	for _, x := range []struct {
		limit         string
		flows, others uint64
		want          State
	}{{"70", 84, 84, OK}, {"70", 50, 85, Warning}, {"70", 85, 50, Warning}, {"90", 91, 50, OK}, {"90", 92, 50, Warning}, {"90", 50, 91, Warning}, {"95", 96, 50, OK}, {"95", 97, 50, Fault}, {"70", 50, 97, Fault}} {
		p.options("[retention]\ndisk_percent = " + x.limit + "\n")
		flows, others = x.flows, x.others
		if got := space("/", p.Config); len(got) != 1 || got[0].State != x.want {
			t.Errorf("%+v: %+v", x, got)
		}
	}
}

// A disk can be over its limit long before it is full. The two checks of the disk must not contradict each other.
func TestADiskOverItsLimitThatIsNotFull(t *testing.T) {
	statfs = func(_ string, d *syscall.Statfs_t) error { *d = syscall.Statfs_t{Blocks: 100, Bavail: 28}; return nil }
	t.Cleanup(func() { statfs = syscall.Statfs })
	p := newPatient(t)
	p.api.Faults = []string{"The disk of the flow database" + OverLimit + "."}
	if got := api(t.Context(), p.Server); len(got) != 1 || got[0].State != Fault || got[0].Check != "disk" {
		t.Errorf("%+v", got)
	}
	if got := disks(t.Context(), p.Server); len(got) != 1 || got[0].State != OK || got[0].Text != "No disk is full." {
		t.Errorf("%+v", got)
	}
}

// To reach the limit is no fault: flo holds what its disk allows.
func TestALimitThatIsReachedIsNoFault(t *testing.T) {
	p := newPatient(t)
	p.api.DiskDaysLeft = new(0.0)
	if f := api(t.Context(), p.Server); len(f) != 1 || f[0].State != OK {
		t.Errorf("%+v", f)
	}
}
