package discover

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/robert-patrick-texas/flo/internal/settings"
	"github.com/robert-patrick-texas/flo/internal/snmp"
)

// target is a router that flo may ask, and what the last question gave.
type target struct {
	ID       int64
	Name     string
	Address  netip.Addr // where to ask
	Source   string     // of its interfaces
	Created  time.Time
	Edited   time.Time // the router or its credential
	Good     time.Time // the last good answer. Zero: none yet
	Asked    time.Time // zero: never
	Failures int
	Problem  string
	// Addressed says that it told addresses at some time: an answer without any then means that it has none.
	Addressed bool

	Credential                          int64 // 0: none
	Disabled                            bool
	Version, User, Level, Auth, Privacy string
	Secrets                             []byte
}

// The default credential is for routers that name SNMP as their source, as in package settings.
const targetSQL = `SELECT r.id, r.name, coalesce(r.snmp_address, r.address), r.interfaces_from, r.created_at, greatest(r.updated_at, c.updated_at),
	coalesce(r.discovered_at, 'epoch'), coalesce(a.at, 'epoch'), coalesce(a.failures, 0), coalesce(r.discover_error, ''), coalesce(a.addressed, false),
	coalesce(c.id, 0), c.disabled_at IS NOT NULL, coalesce(c.version, ''), coalesce(c.user_name, ''), coalesce(c.level, ''), coalesce(c.auth_protocol, ''), coalesce(c.priv_protocol, ''), c.secrets
	FROM router r LEFT JOIN router_asked a ON a.router_id = r.id
	LEFT JOIN snmp_credential c ON c.deleted_at IS NULL AND c.id = coalesce(r.snmp_credential_id,
		CASE WHEN r.interfaces_from = 'snmp' THEN (SELECT (d.value->>'id')::bigint FROM setting d WHERE d.name = 'snmp-default') END)
	WHERE r.deleted_at IS NULL AND r.state = 'accepted' AND `

func (s *Service) targets(ctx context.Context, where string, args ...any) ([]target, error) {
	rows, err := s.o.DB.Query(ctx, targetSQL+where+" ORDER BY r.id", args...)
	if err != nil {
		return nil, fmt.Errorf("the routers cannot be read: %w", err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowToStructByPos[target])
	if err != nil {
		return nil, fmt.Errorf("the routers cannot be read: %w", err)
	}
	for i := range out {
		for _, t := range []*time.Time{&out[i].Good, &out[i].Asked} {
			if t.Unix() == 0 {
				*t = time.Time{}
			}
		}
	}
	return out, nil
}

// how says how to ask the router, or what a person must do first.
func (s *Service) how(t *target) (snmp.Router, error) {
	switch {
	case t.Credential == 0:
		return snmp.Router{}, errors.New("no SNMP credential yet, so flo does not ask this router. Add one, or choose another source for its interfaces")
	case t.Disabled:
		return snmp.Router{}, errors.New("its SNMP credential is disabled, so flo does not ask this router. Enable it, or choose another one")
	case s.o.Opener == nil:
		return snmp.Router{}, errors.New("flo-worker cannot open the SNMP credential, because its key is missing. Run flo setup on the server")
	}
	hidden, err := settings.OpenSNMP(s.o.Opener, t.Secrets)
	if err != nil {
		return snmp.Router{}, fmt.Errorf("the SNMP credential cannot be used: %w", err)
	}
	return snmp.Router{Address: t.Address, Port: s.o.Port(t.Address), Timeout: s.o.Config().Duration("snmp.timeout"),
		Credential: snmp.Credential{Version: t.Version, User: t.User, Level: t.Level, AuthProtocol: t.Auth, PrivProtocol: t.Privacy,
			Community: hidden.Community, AuthSecret: hidden.Auth, PrivSecret: hidden.Priv}}, nil
}
