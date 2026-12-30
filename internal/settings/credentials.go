package settings

import (
	"context"
	"encoding/json"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/secret"
)

// SNMPSecret is what a credential hides. Only flo-worker can open it.
type SNMPSecret struct {
	Community string `json:"community,omitempty"`
	Auth      string `json:"auth,omitempty"`
	Priv      string `json:"priv,omitempty"`
}

const snmpUse = "snmp"

// OpenSNMP opens the column snmp_credential.secrets.
func OpenSNMP(o *secret.Opener, sealed []byte) (*SNMPSecret, error) {
	plain, err := o.Open(snmpUse, sealed)
	if err != nil {
		return nil, err
	}
	s := new(SNMPSecret)
	return s, json.Unmarshal(plain, s)
}

// seal hides a secret. use says what it is for.
func (s *Store) seal(use string, plain []byte) ([]byte, error) {
	if s.o.Sealer == nil {
		return nil, apitypes.NotPossible("flo cannot keep a secret yet: its public key is missing.", "Run flo setup on the server. It makes worker.public_key_file.")
	}
	return s.o.Sealer.Seal(use, plain)
}

const (
	defaultCredential = "snmp-default" // in the table setting
	defaultID         = "(SELECT (d.value->>'id')::bigint FROM setting d WHERE d.name = '" + defaultCredential + "')"
)

// CredentialOf is SQL that gives the credential to ask a router with: its own, or the default one when SNMP is the source of its
// interfaces. router is the row, such as r.
func CredentialOf(router string) string {
	return "coalesce(" + router + ".snmp_credential_id, CASE WHEN " + router + ".interfaces_from = 'snmp' THEN " + defaultID + " END)"
}

// routersOf is a condition: the router o is asked with the credential.
func routersOf(id string) string { return "o.state = 'accepted' AND " + CredentialOf("o") + " = " + id }

// routersAsked counts the routers that are asked with the credential x.
var routersAsked = "(SELECT count(*) FROM router o WHERE o.deleted_at IS NULL AND " + routersOf("x.id") + ")"

func (s *Store) credentials() *Set[apitypes.SnmpCredentialInput, apitypes.SnmpCredential] {
	return &Set[apitypes.SnmpCredentialInput, apitypes.SnmpCredential]{s: s, kind: "snmp_credential", word: "credential", op: "SnmpCredential", table: "snmp_credential",
		fields: storedFields + ", x.name, x.version, x.user_name, x.level, x.auth_protocol, x.priv_protocol, coalesce(" + defaultID + ` = x.id, false) AS default,
			` + routersAsked + ` AS routers`,
		order: "x.name", find: "concat_ws(' ', x.name, x.user_name)",
		sorts:  map[string]string{"name": natural("x.name"), "version": natural("x.version"), "routers": routersAsked, "updated_at": "x.updated_at"},
		uses:   used("router", "router", "name", routersOf("{id}")),
		taken:  map[string]string{"snmp_credential_name_key": "name"},
		secret: func(in *apitypes.SnmpCredentialInput) bool { return in.Community+in.AuthSecret+in.PrivSecret != "" },
		check:  checkCredential,
		columns: func(in *apitypes.SnmpCredentialInput) map[string]any {
			return map[string]any{"name": in.Name, "version": string(in.Version), "user_name": model.OrNil(in.UserName), "level": model.OrNil(string(in.Level)),
				"auth_protocol": model.OrNil(string(in.AuthProtocol)), "priv_protocol": model.OrNil(string(in.PrivProtocol))}
		},
		seals: func(in *apitypes.SnmpCredentialInput) (string, []byte, error) {
			plain, err := json.Marshal(SNMPSecret{in.Community, in.AuthSecret, in.PrivSecret})
			return snmpUse, plain, err
		},
		after: func(ctx context.Context, tx *Tx, id int64, old *apitypes.SnmpCredential, in *apitypes.SnmpCredentialInput) error {
			if in.Default {
				return tx.put(ctx, defaultCredential, map[string]int64{"id": id})
			}
			if old != nil && old.Default {
				return tx.put(ctx, defaultCredential, map[string]int64{})
			}
			return nil
		},
		removes: func(ctx context.Context, tx *Tx, _ int64, old *apitypes.SnmpCredential) error {
			if !old.Default {
				return nil
			}
			return tx.put(ctx, defaultCredential, map[string]int64{})
		},
	}
}

// checkCredential wants all the secrets of the level together: flo-api cannot open the stored ones, so it cannot change one of two.
func checkCredential(_ context.Context, tx *Tx, old *apitypes.SnmpCredential, in *apitypes.SnmpCredentialInput) error {
	var m mistakes
	m.line("name", &in.Name, 1)
	if old != nil && old.Enabled && !in.Enabled && old.Routers > 0 {
		tx.Warn("%s this credential, and flo asks none of them while it is disabled.", many(int(old.Routers), "router uses", "routers use"))
	}
	needAuth, needPriv := false, false
	switch in.Version {
	case "v2c":
		in.UserName, in.Level, in.AuthProtocol, in.PrivProtocol, in.AuthSecret, in.PrivSecret = "", "", "", "", "", ""
	case "v3":
		in.Community = ""
		m.text("user_name", &in.UserName, 1)
		needAuth, needPriv = in.Level != "noAuthNoPriv", in.Level == "authPriv"
		if in.Level == "" {
			m.add("level", "is missing")
		}
		if needAuth && in.AuthProtocol == "" {
			m.add("auth_protocol", "is missing")
		}
		if needPriv && in.PrivProtocol == "" {
			m.add("priv_protocol", "is missing")
		}
	default:
		m.add("version", "is v2c or v3")
	}
	fresh := old == nil || string(old.Version) != string(in.Version) || string(old.Level) != string(in.Level) || in.Community+in.AuthSecret+in.PrivSecret != ""
	if fresh {
		if in.Version == "v2c" && in.Community == "" {
			m.add("community", "is missing")
		}
		if needAuth && len(in.AuthSecret) < 8 {
			m.add("auth_secret", "is missing, or shorter than 8 characters. Give both secrets together")
		}
		if needPriv && len(in.PrivSecret) < 8 {
			m.add("priv_secret", "is missing, or shorter than 8 characters. Give both secrets together")
		}
	}
	return m.problem()
}
