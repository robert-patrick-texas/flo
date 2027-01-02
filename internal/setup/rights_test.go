package setup

import (
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/robert-patrick-texas/flo/internal/chdb"
	"github.com/robert-patrick-texas/flo/internal/testdb"
)

// An installation of before has the users that its own flo setup wrote. The update gives them what this release needs, with the same
// passwords, and starts nothing.
func TestTheRightsAfterAnUpdate(t *testing.T) {
	t.Parallel()
	m, c := newMachine(t), options(t, "")
	m.answers["systemctl is-active"] = "inactive"
	if err := m.FlowRights(t.Context(), c); err != nil || m.Exists(usersFile) || m.Exists("/etc/flo/clickhouse.password") {
		t.Fatalf("before flo setup it made users (%v)", err)
	}
	m.put("/etc/flo/clickhouse.password", "secret-one\n")
	m.put("/etc/flo/clickhouse-read.password", "secret-two\n")
	want := clickhouseUsers(c, "secret-one", "secret-two")
	const right = "                <query>GRANT SELECT ON system.detached_parts</query>\n"
	before := strings.Replace(want, right, "", 1)
	if before == want {
		t.Fatalf("flo setup does not give this right:\n%s", want)
	}
	m.put(usersFile, before)
	if err := m.FlowRights(t.Context(), c); err != nil || m.text(usersFile) != want {
		t.Errorf("after the update (%v):\n%s", err, m.text(usersFile))
	}
	if started := m.commands("start"); len(started) > 0 {
		t.Errorf("it ran %q", started)
	}
}

func TestLacksRights(t *testing.T) {
	t.Parallel()
	flows := testdb.EmptyClickHouse(t)
	name := testdb.Reach(t, flows).Database
	do := func(sql string) {
		t.Helper()
		testdb.Must(t, chdb.Exec(t.Context(), flows, sql))
	}
	do("CREATE USER " + name)
	defer do("DROP USER " + name)
	do("CREATE USER " + name + "_read")
	defer do("DROP USER " + name + "_read")
	do("GRANT SELECT ON " + name + ".* TO " + name + "_read")
	do("GRANT ALL ON " + name + ".* TO " + name)
	do("GRANT SELECT ON system.parts, SELECT ON system.disks, SELECT ON system.processes TO " + name) // what an older flo setup gave
	c := options(t, "[clickhouse]\naddress = \""+os.Getenv("FLO_TEST_CLICKHOUSE")+"\"\nuser = \""+name+"\"\npassword_file = \"\"\nread_user = \""+name+"_read\"\nread_password_file = \"\"\ndatabase = \""+name+"\"\n")
	expect := func(want ...string) {
		t.Helper()
		if lacks, err := LacksRights(t.Context(), c); err != nil || !slices.Equal(lacks, want) {
			t.Errorf("it lacks %q (%v), not %q", lacks, err, want)
		}
	}
	expect("SELECT ON system.detached_parts", "SELECT ON system.parts for "+name+"_read")
	do("GRANT SELECT ON system.detached_parts TO " + name)
	expect("SELECT ON system.parts for " + name + "_read")
	do("GRANT SELECT ON system.parts TO " + name + "_read")
	expect()
}
