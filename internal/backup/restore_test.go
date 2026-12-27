package backup

import (
	"context"
	"fmt"
	"os/exec"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robert-patrick-texas/flo/internal/setup"
	"github.com/robert-patrick-texas/flo/internal/testdb"
)

// The copy that a restore brings ends what has ended in the database of now, goes on with a rebuild that changed records already, and
// names who gets something back.
func TestWhatEndedStaysEnded(t *testing.T) {
	now, older := testdb.Postgres(t), testdb.Postgres(t)
	server := now.Config().ConnConfig
	h := &setup.Host{Do: func(_ context.Context, cmd *exec.Cmd) error {
		if cmd.Args[0] == "pg_lsclusters" {
			_, err := fmt.Fprintf(cmd.Stdout, "19 main %d online", server.Port)
			return err
		}
		args := slices.Clone(cmd.Args[4:]) // runuser -u postgres --
		args[len(args)-1] = map[string]string{setup.Database: server.Database, setup.Arriving: older.Config().ConnConfig.Database}[args[len(args)-1]]
		mine := exec.CommandContext(t.Context(), args[0], append(args[1:], "-h", server.Host)...)
		mine.Stdin, mine.Stdout, mine.Stderr = cmd.Stdin, cmd.Stdout, cmd.Stderr
		return mine.Run()
	}}
	const people = `ALTER TABLE account ALTER password_changed_at SET DEFAULT '2026-12-01 00:00Z';
		INSERT INTO account (sign_in, name, role, password_hash, disabled_at, deleted_at) VALUES ('jsmith', 'Jo Smith', 'admin', 'x', NULL, NULL), ('left', 'Who Left', 'operator', 'x', %s, NULL), ('back', 'Was Here Before', 'operator', 'x', NULL, %[1]s),
			('lower', 'Has Less Now', 'admin', 'x', NULL, NULL), ('higher', 'Has More Now', 'read-only', 'x', NULL, NULL), ('leaked', 'New Password', 'operator', 'x', NULL, NULL);
		INSERT INTO token (kind, name, role, token_hash, expires_at, deleted_at) VALUES ('service', 'ended', 'admin', '\x01', now() + interval '1 day', %[1]s), ('service', 'in use', 'admin', '\x02', now() + interval '1 day', NULL);`
	for _, x := range []struct {
		db  *pgxpool.Pool
		sql string
	}{{now, fmt.Sprintf(people, "now()") + `INSERT INTO setting (name, value) VALUES ('demo', 'false');
		INSERT INTO account (sign_in, name, role, password_hash) VALUES ('back', 'Is Here Again', 'operator', 'x');
		UPDATE account SET role = 'operator' WHERE sign_in IN ('lower', 'higher');
		UPDATE account SET password_hash = 'y', password_changed_at = now() WHERE sign_in = 'leaked';
		INSERT INTO job (kind, state, created_at, created_by, input, kept) SELECT 'rebuild', x.state, x.at::timestamptz, (SELECT id FROM account WHERE sign_in = 'jsmith'), jsonb_build_object('reason', x.reason), x.kept FROM (VALUES ('running', '2026-12-26 09:00:00.123456Z', 'it''s half\n', '{"20261214": 7}'::jsonb),
			('waiting', '2026-12-25 09:00:00Z', 'in both', '{"20261213": 7}'), ('waiting', '2026-12-26 10:00:00Z', 'not begun', '{}'), ('done', '2026-12-26 08:00:00Z', 'done', '{"20261214": 7}')) x (state, at, reason, kept);`},
		{older, fmt.Sprintf(people, "NULL") + "INSERT INTO setting (name, value) VALUES ('demo', 'true');INSERT INTO session (token_hash, account_id, expires_at) SELECT 'cookie', min(id), now() + interval '1 day' FROM account;INSERT INTO job (kind, created_at, input) VALUES ('rebuild', '2026-12-25 09:00:00Z', '{\"reason\": \"in both\"}')"}} {
		if _, err := x.db.Exec(t.Context(), x.sql); err != nil {
			t.Fatal(err)
		}
	}
	r := &restoring{h: h, m: &Manifest{At: time.Date(2026, 12, 26, 1, 30, 0, 0, time.UTC)}}
	if err := r.keepEnded(t.Context()); err != nil {
		t.Fatal(err)
	}
	var got string
	if err := older.QueryRow(t.Context(), `SELECT concat_ws('; ', (SELECT count(*) FROM session), (SELECT string_agg(name, ', ') FROM token WHERE deleted_at IS NULL), (SELECT concat_ws(' ', actor, action, kind, name, reason) FROM audit), (SELECT 'demo ' || value::text FROM setting WHERE name = 'demo'))`).Scan(&got); err != nil {
		t.Fatal(err)
	}
	if want := "0; in use; root changed settings back to an older copy flo restore of the backup of 2026-12-26T01:30:00Z; demo false"; got != want {
		t.Errorf("the copy has %q, want %q", got, want)
	}
	if err := older.QueryRow(t.Context(), "SELECT string_agg(concat_ws(' ', state, input->>'reason', kept, actor, created_at AT TIME ZONE 'UTC'), '; ' ORDER BY id) FROM job").Scan(&got); err != nil {
		t.Fatal(err)
	}
	if want := `waiting in both {} 2026-12-25 09:00:00; waiting it's half\n {"20261214": 7} Jo Smith 2026-12-26 09:00:00.123456`; got != want {
		t.Errorf("the copy has the jobs %q, want %q", got, want)
	}
	if !slices.Equal(r.back, []string{"leaked", "left", "lower"}) {
		t.Errorf("these accounts get something back: %q", r.back)
	}
}
