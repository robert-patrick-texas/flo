package chstore

import (
	"testing"

	"github.com/robert-patrick-texas/flo/internal/testdb"
)

// TestTheDaysThatAnOlderVersionRemoved: they stand in the new list too, once each. An update can fail after the tables have changed, and then
// the older version goes on for weeks and removes more. So each start of flod looks. The last day of a year ends with the next year.
func TestTheDaysThatAnOlderVersionRemoved(t *testing.T) {
	t.Parallel()
	db, o := database(t)
	start := func() {
		t.Helper()
		if _, err := newStore(t, o).Highest(t.Context(), 1, 1); err != nil {
			t.Fatal(err)
		}
	}
	start()
	testdb.Must(t, execute(t, db, "INSERT INTO removed_part VALUES ('flow', 20261213, '2026-12-14', '2026-12-26 09:00:00', 'person'), ('site_pair_1m', 20261214, '2026-12-15', '2026-12-26 09:00:00', 'limit')"))
	testdb.Must(t, execute(t, db, "INSERT INTO removed_day VALUES ('2026-12-13', '2026-12-26 09:00:00', 71), ('2026-12-14', '2026-12-26 10:00:00', 71), ('2026-12-31', '2027-01-09 10:00:00', 72)"))
	start()
	start()
	const want = "[(20261213,'2026-12-14 00:00:00','2026-12-26 09:00:00','person'),(20261214,'2026-12-15 00:00:00','2026-12-26 10:00:00','limit'),(20261231,'2027-01-01 00:00:00','2027-01-09 10:00:00','limit')]"
	if got := testdb.Text(t, db, "SELECT toString(groupArray(tuple(partition, until, removed, why))) AS n FROM (SELECT * FROM removed_part WHERE table = 'flow' ORDER BY partition)"); got != want {
		t.Errorf("the list has %s", got)
	}
}
