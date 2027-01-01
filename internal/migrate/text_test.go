package migrate_test

import (
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/testdb"
)

// No order depends on the server's language: every text column in an index sorts by its bytes.
func TestTextInAnIndexHasTheCollationC(t *testing.T) {
	t.Parallel()
	pool := testdb.Postgres(t)
	rows, err := pool.Query(t.Context(), `
		SELECT i.indexrelid::regclass::text FROM pg_index i
		JOIN pg_class c ON c.oid = i.indrelid AND c.relnamespace = 'public'::regnamespace, unnest(i.indcollation) AS used
		WHERE used <> 0 AND used NOT IN (SELECT oid FROM pg_collation WHERE collname = 'C')`)
	if err != nil {
		t.Fatal(err)
	}
	if bad, err := pgx.CollectRows(rows, pgx.RowTo[string]); err != nil || len(bad) > 0 {
		t.Errorf("these indexes sort by the language of the server: %v (%v)", bad, err)
	}
}

// The lists of words in PostgreSQL are those of the model.
func TestPostgresHasTheSameWords(t *testing.T) {
	t.Parallel()
	pool := testdb.Postgres(t)
	role := func(i uint8) ([]byte, error) { return model.Role(i).MarshalText() }
	kind := func(i uint8) ([]byte, error) { return model.SiteKind(i).MarshalText() }
	for name, word := range map[string]func(uint8) ([]byte, error){"interface_role_check": role, "site_kind_check": kind} {
		var check string
		if err := pool.QueryRow(t.Context(), "SELECT pg_get_constraintdef(oid) FROM pg_constraint WHERE conname = $1", name).Scan(&check); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		for i := uint8(1); ; i++ {
			text, err := word(i)
			if err != nil {
				break // the list ends here
			}
			if !strings.Contains(check, "'"+string(text)+"'") {
				t.Errorf("%s does not allow %s", name, text)
			}
		}
	}
}
