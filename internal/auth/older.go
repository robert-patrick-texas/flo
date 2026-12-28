package auth

import "strings"

// AfterOlder is for an older copy of the settings database that takes the place of the one in force, by flo restore or the way
// back of an update. The one in force answers with statements for the copy, so that nobody comes in who was shown the door:
// all sessions end, and a token that somebody ended stays ended. Nor does the demo come back for everybody. The audit of the
// copy says where it has a gap. A rebuild that changed records already goes on in the copy, or their totals would stay wrong for
// good. The number of the account that began it may be somebody else's there, so only the name comes along. The statements give
// the names of the accounts that get something back with the copy: the right to sign in, a higher role, or the password from
// before a change.
func AfterOlder(reason string) string {
	return `SELECT format($f$DELETE FROM session;
UPDATE token SET deleted_at = now(), updated_at = now() WHERE deleted_at IS NULL AND token_hash = ANY (%L::bytea[]);
UPDATE setting SET value = COALESCE(%L::jsonb, 'false') WHERE name = 'demo';
INSERT INTO audit (actor, action, kind, name, reason) VALUES ('root', 'changed', 'settings', 'back to an older copy', %L);
INSERT INTO job (kind, input, kept, created_at, actor) SELECT 'rebuild', input, kept, created_at, actor FROM jsonb_to_recordset(%L) n (input jsonb, kept jsonb, created_at timestamptz, actor text)
	WHERE NOT EXISTS (SELECT FROM job o WHERE o.kind = 'rebuild' AND o.created_at = n.created_at AND o.state IN ('waiting', 'running'));
SELECT sign_in FROM account o WHERE disabled_at IS NULL AND deleted_at IS NULL AND NOT EXISTS (SELECT FROM jsonb_to_recordset(%L) n (sign_in text, role text, password_changed_at timestamptz)
	WHERE n.sign_in = o.sign_in AND n.password_changed_at = o.password_changed_at AND (n.role = o.role OR n.role = 'admin' OR o.role = 'read-only')) ORDER BY sign_in COLLATE "C";$f$,
	(SELECT array_agg(token_hash) FROM token WHERE deleted_at IS NOT NULL), (SELECT value FROM setting WHERE name = 'demo'), '` + strings.ReplaceAll(reason, "'", "''") + `',
	(SELECT coalesce(jsonb_agg(jsonb_build_object('input', j.input, 'kept', j.kept, 'created_at', j.created_at, 'actor', coalesce(a.name, j.actor)) ORDER BY j.id), '[]') FROM job j LEFT JOIN account a ON a.id = j.created_by
		WHERE j.kind = 'rebuild' AND j.state IN ('waiting', 'running') AND j.kept <> '{}'),
	(SELECT coalesce(jsonb_agg(jsonb_build_object('sign_in', sign_in, 'role', role, 'password_changed_at', password_changed_at)), '[]') FROM account WHERE disabled_at IS NULL AND deleted_at IS NULL));`
}
