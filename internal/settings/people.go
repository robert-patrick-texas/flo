package settings

import (
	"context"
	"regexp"
	"slices"
	"strings"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// NoPassword is the hash of an account that nobody gave a password yet. No password fits it.
const NoPassword = "!"

var signIn = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,63}$`)

// otherAdmins is a condition: there is another admin beside x who can sign in.
const otherAdmins = "SELECT EXISTS (SELECT FROM account WHERE id <> $1 AND role = 'admin' AND disabled_at IS NULL AND deleted_at IS NULL AND password_hash <> '" + NoPassword + "')"

// openSessions counts the sessions of the account x.
const openSessions = "(SELECT count(*) FROM session o WHERE o.account_id = x.id AND o.expires_at > now())"

func (s *Store) people() {
	s.Accounts = &Set[apitypes.AccountInput, apitypes.Account]{s: s, kind: "account", op: "Account", table: "account",
		fields: storedFields + ", x.sign_in, x.name, x.role, x.last_sign_in, " + openSessions + " AS sessions, (SELECT count(*) FROM token t WHERE t.created_by = x.id AND t.deleted_at IS NULL AND t.expires_at > now()) AS tokens",
		order:  "x.sign_in", find: "concat_ws(' ', x.sign_in, x.name)",
		sorts:   map[string]string{"name": natural("x.name"), "role": natural("x.role"), "last_sign_in": "x.last_sign_in", "sessions": openSessions},
		filters: map[string]string{"role": "x.role = @role"},
		taken:   map[string]string{"account_sign_in_key": "sign_in"},
		check:   checkAccount,
		columns: func(in *apitypes.AccountInput) map[string]any {
			return map[string]any{"sign_in": in.SignIn, "name": in.Name, "role": string(in.Role)}
		},
		first: map[string]any{"password_hash": NoPassword},
		after: func(ctx context.Context, tx *Tx, id int64, old *apitypes.Account, in *apitypes.AccountInput) error {
			if old == nil || in.Enabled {
				return nil // a new role holds from the next request on: each one reads it
			}
			_, err := tx.Exec(ctx, "DELETE FROM session WHERE account_id = $1", id)
			return err
		},
		removes: func(ctx context.Context, tx *Tx, id int64, old *apitypes.Account) error {
			if id == tx.Who.Account {
				return errSelf
			}
			if old.Role == model.Admin && old.Enabled {
				if err := tx.keepAdmin(ctx, id); err != nil {
					return err
				}
			}
			if err := tx.warnTokens(ctx, old); err != nil {
				return err
			}
			for _, table := range []string{"dashboard", "investigation"} { // they pass to whoever removes the person, or to another admin
				if _, err := tx.Exec(ctx, "UPDATE "+table+` SET owner_id = coalesce($2, (SELECT min(a.id) FROM account a WHERE a.id <> $1 AND a.role = 'admin' AND a.disabled_at IS NULL AND a.deleted_at IS NULL), owner_id)
					WHERE owner_id = $1 AND deleted_at IS NULL`, id, tx.Who.ID()); err != nil {
					return err
				}
			}
			_, err := tx.Exec(ctx, "DELETE FROM session WHERE account_id = $1", id)
			return err
		}}
}

var errSelf = apitypes.NotPossible("Nobody can disable or delete their own account, or take the role admin from it.", "Ask another admin.")

func checkAccount(ctx context.Context, tx *Tx, old *apitypes.Account, in *apitypes.AccountInput) error {
	var m mistakes
	in.SignIn = strings.ToLower(strings.TrimSpace(in.SignIn))
	if !signIn.MatchString(in.SignIn) {
		m.add("sign_in", "has 1 to 64 small letters, digits, dots and dashes, and begins with a letter or a digit")
	}
	m.line("name", &in.Name, 1)
	if !slices.Contains([]apitypes.AccountRole{model.ReadOnly, model.Operator, model.Admin}, in.Role) {
		m.add("role", "is read-only, operator or admin")
	}
	if err := m.problem(); err != nil || old == nil {
		return err
	}
	if old.Enabled && !in.Enabled || old.Role == model.Admin && in.Role != model.Admin {
		if err := tx.warnTokens(ctx, old); err != nil {
			return err
		}
	}
	if old.Role == model.Admin && old.Enabled && (in.Role != model.Admin || !in.Enabled) {
		return tx.keepAdmin(ctx, old.Id)
	}
	if old.Id == tx.Who.Account && old.Enabled && !in.Enabled {
		return errSelf
	}
	return nil
}

// warnTokens names the tokens that a person made. A token belongs to no account, so it works on without the person, and
// whoever has its secret keeps its role, also when the person has a lower one now.
func (tx *Tx) warnTokens(ctx context.Context, person *apitypes.Account) error {
	names, err := list[string](ctx, tx, "SELECT to_jsonb(name) FROM token WHERE created_by = $1 AND deleted_at IS NULL AND expires_at > now()", person.Id)
	if err == nil && len(names) > 0 {
		tx.Warn("Tokens that %s made still work: %s. End those that nobody else needs.", person.Name, refsOf(names))
	}
	return err
}

// keepAdmin refuses what would leave nobody who can change anything. All changes wait for one lock, so two admins cannot
// remove each other at the same moment.
func (tx *Tx) keepAdmin(ctx context.Context, id int64) error {
	if id == tx.Who.Account {
		return errSelf
	}
	var others bool
	if err := tx.QueryRow(ctx, otherAdmins, id).Scan(&others); err != nil {
		return err
	}
	if !others {
		return apitypes.NotPossible("This would leave no admin who can sign in.", "Give someone else the role admin and a password first.")
	}
	return nil
}
