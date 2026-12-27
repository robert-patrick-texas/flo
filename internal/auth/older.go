package auth

import "strings"

// AfterOlder is for an older copy of the settings database that takes the place of the one in force, by flo restore or the way
// back of an update. The one in force answers with statements for the copy, so that nobody comes in who was shown the door:
// all sessions end, and a token that somebody ended stays ended. Nor does the demo come back for everybody. The audit of the copy says where it has a gap. The
// statements give the names of the accounts that cannot sign in now, and can with the copy.
func AfterOlder(reason string) string {
	return `SELECT format($f$DELETE FROM session;
UPDATE token SET deleted_at = now(), updated_at = now() WHERE deleted_at IS NULL AND token_hash = ANY (%L::bytea[]);
UPDATE setting SET value = COALESCE(%L::jsonb, 'false') WHERE name = 'demo';
INSERT INTO audit (actor, action, kind, name, reason) VALUES ('root', 'changed', 'settings', 'back to an older copy', %L);
SELECT sign_in FROM account WHERE disabled_at IS NULL AND deleted_at IS NULL AND sign_in = ANY (%L::text[]) ORDER BY sign_in COLLATE "C";$f$,
	(SELECT array_agg(token_hash) FROM token WHERE deleted_at IS NOT NULL), (SELECT value FROM setting WHERE name = 'demo'), '` + strings.ReplaceAll(reason, "'", "''") + `',
	(SELECT array_agg(sign_in) FROM (SELECT sign_in FROM account GROUP BY sign_in HAVING bool_and(disabled_at IS NOT NULL OR deleted_at IS NOT NULL)) a));`
}
