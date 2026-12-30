package query

import (
	"testing"

	"github.com/robert-patrick-texas/flo/internal/testdb"
)

// TestASmallQuestionLooksAtNoParts: that look takes ten times as long as the question itself. A question of Rows needs it.
func TestASmallQuestionLooksAtNoParts(t *testing.T) {
	q := querier(database(t), settings())
	looked := func() bool { q.memory.turn.Lock(); defer q.memory.turn.Unlock(); return q.memory.grew != nil }
	const sql = "SELECT count() AS N FROM removed_part"
	if rows, err := Small[struct{ N int }](t.Context(), q, sql, &Args{}); err != nil || len(rows) != 1 || rows[0].N != 0 || looked() {
		t.Errorf("%v, %v, looked %v", rows, err, looked())
	}
	_, err := Rows[struct{ N int }](t.Context(), q, reader, sql, &Args{})
	if testdb.Must(t, err); !looked() {
		t.Error("a question of Rows did not look, so this test says nothing")
	}
}
