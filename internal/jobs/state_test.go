package jobs

import (
	"fmt"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/robert-patrick-texas/flo/internal/testdb"
)

// TestWhatMendsACorrection: a good correction takes the warning about a failed one away only when it did all that the failed one would have
// done. The interfaces 101 and 102 are of one router, 201 of another one at the same site, and nobody knows 999.
func TestWhatMendsACorrection(t *testing.T) {
	t.Parallel()
	db := testdb.Postgres(t)
	_, err := db.Exec(t.Context(), `INSERT INTO site (id, code, name) OVERRIDING SYSTEM VALUE VALUES (1, 'S01', 'S01');
		INSERT INTO router (id, name, address, site_id, state) OVERRIDING SYSTEM VALUE VALUES (1, 's01-wan-r01', '192.0.2.1', 1, 'accepted'), (2, 's01-wan-r02', '192.0.2.2', 1, 'accepted');
		INSERT INTO interface (id, router_id, name) OVERRIDING SYSTEM VALUE VALUES (101, 1, 'Gi1'), (102, 1, 'Gi2'), (201, 2, 'Gi1')`)
	must(t, err)
	kinds := []string{"category", "tag", "tag-add", "tag-remove", "role", "range", "site"}
	type try struct {
		failed string
		good   []string
		mended bool
	}
	tries := []try{
		{`"kind": "category"`, []string{`"kind": "category", "id": 5`}, true},
		{`"kind": "tag-add", "id": 101, "match": "site:S01"`, []string{`"kind": "tag-add", "id": 101, "match": "site:S02"`}, false},
		{`"kind": "role", "id": 101`, []string{`"kind": "role", "interfaces": null`}, true},
		{`"kind": "role", "id": 0, "interfaces": []`, []string{`"kind": "role"`}, true},
		{`"kind": "role"`, []string{`"kind": "role", "interfaces": [101, 102, 201]`}, false},
		{`"kind": "role", "interfaces": [101, 102]`, []string{`"kind": "role", "id": 102`}, true},
		{`"kind": "role", "id": 102`, []string{`"kind": "role", "interfaces": [201, 101]`}, true},
		{`"kind": "role", "interfaces": [101, 201]`, []string{`"kind": "role", "id": 101`}, false},
		{`"kind": "role", "interfaces": [101, 201]`, []string{`"kind": "role", "id": 101`, `"kind": "role", "id": 201`}, true},
		{`"kind": "role", "id": 101`, []string{`"kind": "role", "id": 201`}, false},
		{`"kind": "role", "interfaces": [101, 999]`, []string{`"kind": "role", "interfaces": [101, 201]`}, false},
		{`"kind": "role", "interfaces": [101, 999]`, []string{`"kind": "role", "interfaces": [101, 999]`}, true},
		{`"kind": "role", "id": 101`, []string{`"kind": "site", "id": 1`, `"kind": "category"`}, false},
	}
	for _, failed := range kinds {
		for _, good := range kinds {
			tries = append(tries, try{fmt.Sprintf(`"kind": %q, "id": 101`, failed), []string{fmt.Sprintf(`"kind": %q, "id": 101`, good)}, failed == good})
		}
		if failed != "category" {
			tries = append(tries, try{fmt.Sprintf(`"kind": %q, "id": 101`, failed), []string{fmt.Sprintf(`"kind": %q, "id": 201`, failed)}, false})
		}
	}
	const add = `INSERT INTO job (kind, state, input, ended_at) VALUES ('rebuild', $1, $2::jsonb || '{"from": "2026-12-14T10:00:00Z", "to": "2026-12-14T11:00:00Z"}', now() - $3 * interval '1 minute')`
	for _, x := range tries {
		_, err := db.Exec(t.Context(), "DELETE FROM job")
		must(t, err)
		_, err = db.Exec(t.Context(), add, "failed", "{"+x.failed+"}", 10)
		must(t, err)
		for i, good := range x.good {
			_, err = db.Exec(t.Context(), add, "done", "{"+good+"}", 9-i)
			must(t, err)
		}
		said, err := Failed(t.Context(), db)
		must(t, err)
		if (said == "") != x.mended {
			t.Errorf("%s failed, and %s is good: %q", x.failed, strings.Join(x.good, " and "), said)
		}
	}
}

// TestTheStatusLooksInterfacesUp by their key: a person waits for this, and each failed correction would read all of them.
func TestTheStatusLooksInterfacesUp(t *testing.T) {
	t.Parallel()
	db := testdb.Postgres(t)
	_, err := db.Exec(t.Context(), `INSERT INTO site (id, code, name) OVERRIDING SYSTEM VALUE VALUES (1, 'S01', 'S01');
		INSERT INTO router (id, name, address, site_id, state) OVERRIDING SYSTEM VALUE SELECT r, 'r' || r, '198.18.0.0'::inet + r, 1, 'accepted' FROM generate_series(1, 2000) r;
		INSERT INTO interface (router_id, name) SELECT r, 'Gi' || i FROM generate_series(1, 2000) r, generate_series(1, 10) i;
		INSERT INTO job (kind, state, input, ended_at) SELECT 'rebuild', 'failed', '{"kind": "role", "interfaces": [101, 201], "from": "2026-12-14T10:00:00Z", "to": "2026-12-14T11:00:00Z"}', now() FROM generate_series(1, 5);
		ANALYZE interface, job`)
	must(t, err)
	rows, err := db.Query(t.Context(), "EXPLAIN SELECT FROM job j WHERE "+Unmended)
	must(t, err)
	plan, err := pgx.CollectRows(rows, pgx.RowTo[string])
	must(t, err)
	if text := strings.Join(plan, "\n"); !strings.Contains(text, "on interface") || strings.Contains(text, "Seq Scan on interface") {
		t.Errorf("it reads the whole table:\n%s", text)
	}
}

// TestTheWarningSaysWhichCorrection has to run again: the end is never before that of the job, or the new one would mend nothing. Everybody
// reads this, and what a person typed as the reason is for the audit alone.
func TestTheWarningSaysWhichCorrection(t *testing.T) {
	t.Parallel()
	db := testdb.Postgres(t)
	for _, x := range []struct{ input, says string }{
		{`{"kind": "role", "interfaces": [101, 201], "from": "2026-12-14T10:00:00Z", "to": "2026-12-14T11:00:37.25Z", "reason": "New interface numbers on s01-wan-r01"}`,
			"role, 2026-12-14T10:00:00Z to 2026-12-14T11:00:38Z, New interface numbers on s01-wan-r01."},
		{`{"kind": "tag-add", "id": 101, "match": "address:192.0.2.5", "from": "2026-12-14T04:00:00-06:00", "to": "2026-12-14T11:00:00Z", "reason": "Case 1234"}`,
			"tag-add, 2026-12-14T10:00:00Z to 2026-12-14T11:00:00Z, as the audit has it."},
	} {
		_, err := db.Exec(t.Context(), "DELETE FROM job")
		must(t, err)
		var id int64
		must(t, db.QueryRow(t.Context(), "INSERT INTO job (kind, state, input, error, ended_at) VALUES ('rebuild', 'failed', $1, 'The flow database gave no answer.', now()) RETURNING id", x.input).Scan(&id))
		said, err := Failed(t.Context(), db)
		must(t, err)
		if want := fmt.Sprintf("The correction of stored flows failed (job %d), so totals can be wrong. Start the same one again: %s The flow database gave no answer.", id, x.says); said != want {
			t.Errorf("%s\nwant %s", said, want)
		}
	}
}
