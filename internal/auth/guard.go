package auth

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"math"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/format"
	"github.com/robert-patrick-texas/flo/internal/model"
)

const (
	forgotten   = 15 * time.Minute // the failures of an address begin again after this quiet time, as in vakr
	runEnds     = 24 * time.Hour   // those of a name only after this one: a right password ends them before
	ahead       = time.Minute      // a failure from later than this counts no more: the clock was ahead then
	maxFailures = 100_000          // rows of sign_in_failure
	anyName     = ""               // the row that counts for an address over all names
	timesNames  = 10               // an address may fail this many times as often over all names as one name may
)

// anyAddress is in the row that counts for a name over all addresses.
var anyAddress = netip.IPv6Unspecified()

// Waiting refuses a try that comes too early. The API sends After as Retry-After.
type Waiting struct {
	apitypes.Problem
	After time.Duration
}

// Unwrap gives the Problem that people read.
func (w Waiting) Unwrap() error { return w.Problem }

// nameKey is what stands for a sign-in name in the table of failures. People type a password there by mistake, so the text
// itself is never stored.
func nameKey(signIn string) string {
	sum := sha256.Sum256([]byte("flo sign-in\x00" + strings.ToLower(strings.TrimSpace(signIn))))
	return hex.EncodeToString(sum[:])
}

// from is the address that failures count for. Whoever has one IPv6 address has the whole /64.
func from(a netip.Addr) netip.Addr {
	a = model.PlainAddress(a)
	if !a.IsValid() {
		return netip.IPv4Unspecified()
	}
	if a.Is6() {
		return netip.PrefixFrom(a, 64).Masked().Addr()
	}
	return a
}

// waitAfter is 1 second after the first failures too many, and twice as long each time.
func waitAfter(failures, allowed int, longest time.Duration) time.Duration {
	if failures < allowed {
		return 0
	}
	return min(longest, time.Duration(math.Pow(2, float64(min(failures-allowed, 20))))*time.Second)
}

// trusts says whether an address may always try. It is the one that the request came from, and not its /64.
func (l Limits) trusts(address netip.Addr) bool {
	address = model.PlainAddress(address)
	return slices.ContainsFunc(l.Trusted, func(p netip.Prefix) bool { return p.Contains(address) })
}

// count notes a try as failed before the password is checked, so that many tries at once cannot slip through. cleared takes
// it back. It gives Waiting when the name, over all addresses, or the address, over all names, must wait. A trusted source is
// counted and never waits.
func (a *Auth) count(ctx context.Context, name string, address netip.Addr) error {
	l, now := a.limits(), a.now()
	trusted := l.trusts(address)
	return pgx.BeginFunc(ctx, a.db, func(tx pgx.Tx) error {
		for _, x := range []struct {
			name    string
			address netip.Addr
			allowed int
			quiet   time.Duration
		}{{anyName, from(address), l.WaitAfter * timesNames, forgotten}, {name, anyAddress, l.WaitAfter, runEnds}} { // always in this order, so that two never wait for each other
			var failures int
			var last time.Time
			err := tx.QueryRow(ctx, `INSERT INTO sign_in_failure (sign_in, address, failures, last_at) VALUES ($1, $2, 0, $3)
				ON CONFLICT (sign_in, address) DO UPDATE SET failures = CASE WHEN sign_in_failure.last_at BETWEEN $4 AND $5 THEN sign_in_failure.failures ELSE 0 END
				RETURNING failures, last_at`, x.name, x.address, now, now.Add(-x.quiet), now.Add(ahead)).Scan(&failures, &last)
			if err != nil {
				return err
			}
			if wait := waitAfter(failures, x.allowed, l.LongestWait) - max(0, now.Sub(last)); wait > 0 && failures > 0 && !trusted {
				seconds := int(math.Ceil(wait.Seconds()))
				return Waiting{After: wait, Problem: apitypes.Problem{Code: "too_many", Status: http.StatusTooManyRequests, Title: "Too many failed tries.", Next: "Try again in " + format.Plural(seconds, "second") + "."}}
			}
			if _, err := tx.Exec(ctx, "UPDATE sign_in_failure SET failures = failures + 1, last_at = $3 WHERE sign_in = $1 AND address = $2", x.name, x.address, now); err != nil {
				return err
			}
		}
		if a.tries.Add(1)%100 != 0 {
			return nil
		}
		_, err := tx.Exec(ctx, "DELETE FROM sign_in_failure WHERE last_at < $1 OR (sign_in, address) IN (SELECT sign_in, address FROM sign_in_failure ORDER BY last_at DESC OFFSET $2)", now.Add(-runEnds), maxFailures)
		return err
	})
}

// cleared forgets the failures of a name after its password was right.
func cleared(ctx context.Context, tx pgx.Tx, name string, address netip.Addr) error {
	if _, err := tx.Exec(ctx, "DELETE FROM sign_in_failure WHERE sign_in = $1", name); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, "UPDATE sign_in_failure SET failures = greatest(0, failures - 1) WHERE sign_in = $1 AND address = $2", anyName, from(address))
	return err
}
