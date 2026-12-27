// Package auth says who is asking: people with a password and a session, programs with a token, and wall screens. The
// accounts themselves are in package settings. The rules are those of vakr: Argon2id, 15 characters or more, no rule about
// which characters, and a growing wait after failed tries.
package auth

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	_ "embed"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode"

	"golang.org/x/crypto/argon2"
	"golang.org/x/text/unicode/norm"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
)

const (
	maxPassword  = 256
	checksAtOnce = 4               // x-limits of signIn: each one takes 64 MB and tens of milliseconds
	checkWait    = 2 * time.Second // how long one more waits for its turn, before 429
)

// cost is what one hash takes. It stands in each hash, so a later release can raise it.
type cost struct {
	memory  uint32 // KB
	passes  uint32
	threads uint8
}

// usual is the second choice of RFC 9106, as in vakr.
var usual = cost{memory: 64 << 10, passes: 3, threads: 4}

// passwords hashes and checks, a few at once.
type passwords struct {
	cost  cost
	slots chan struct{}
	wait  time.Duration
	dummy string // a hash that no password fits: an unknown name takes as long as a known one
}

func newPasswords(c cost) *passwords {
	p := &passwords{cost: c, slots: make(chan struct{}, checksAtOnce), wait: checkWait}
	p.dummy = p.hash(rand.Text())
	return p
}

var errBusy = apitypes.Problem{Code: "too_many", Status: http.StatusTooManyRequests, Title: "Too many people sign in at this moment.", Next: "Try again in a few seconds."}

// turn waits for one of the slots. Call the function that it gives when the work is done.
func (p *passwords) turn(ctx context.Context) (func(), error) {
	wait := time.NewTimer(p.wait)
	defer wait.Stop()
	select {
	case p.slots <- struct{}{}:
		return func() { <-p.slots }, nil
	case <-wait.C:
		return nil, errBusy
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// prepared gives the bytes to hash: a letter with an accent has two forms, and a keyboard may send either.
func prepared(password string) []byte { return []byte(norm.NFKC.String(password)) }

func (p *passwords) hash(password string) string {
	salt := make([]byte, 16)
	_, _ = rand.Read(salt) // it never fails
	key := argon2.IDKey(prepared(password), salt, p.cost.passes, p.cost.memory, p.cost.threads, 32)
	b64 := base64.RawStdEncoding
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s", argon2.Version, p.cost.memory, p.cost.passes, p.cost.threads, b64.EncodeToString(salt), b64.EncodeToString(key))
}

var errHash = errors.New("the stored password hash is damaged: set the password again")

// fits checks a password against a stored hash, and says whether the hash is of an older cost.
func (p *passwords) fits(stored, password string) (ok, old bool, err error) {
	parts := strings.Split(stored, "$")
	var version int
	var c cost
	if len(parts) != 6 || parts[1] != "argon2id" {
		return false, false, errHash
	}
	if _, err := fmt.Sscanf(parts[2]+" "+parts[3], "v=%d m=%d,t=%d,p=%d", &version, &c.memory, &c.passes, &c.threads); err != nil || version != argon2.Version {
		return false, false, errHash
	}
	salt, err1 := base64.RawStdEncoding.DecodeString(parts[4])
	want, err2 := base64.RawStdEncoding.DecodeString(parts[5])
	if err1 != nil || err2 != nil || len(want) < 16 || c.memory > 1<<20 || c.passes < 1 || c.passes > 20 || c.threads < 1 {
		return false, false, errHash
	}
	got := argon2.IDKey(prepared(password), salt, c.passes, c.memory, c.threads, uint32(len(want)))
	return subtle.ConstantTimeCompare(got, want) == 1, c != p.cost, nil
}

//go:embed common.txt
var commonList string

var common = strings.Fields(commonList)

// weak says what is wrong with a new password, or nothing. It never repeats the password.
func weak(password, signIn string, least int) []string {
	text := string(prepared(password))
	letters := []rune(text)
	var found []string
	if len(letters) < least {
		found = append(found, fmt.Sprintf("has at least %d characters", least))
	}
	if len(letters) > maxPassword {
		found = append(found, fmt.Sprintf("has at most %d characters", maxPassword))
	}
	if slices.ContainsFunc(letters, unicode.IsControl) {
		found = append(found, "holds no control characters")
	}
	lower := strings.ToLower(text)
	if lower == strings.ToLower(signIn) {
		found = append(found, "is not the sign-in name")
	}
	if slices.Contains(common, lower) || repeats(lower) || runs(lower) {
		found = append(found, "is not a common one, such as one word again and again, or keys in a row")
	}
	return found
}

// repeats finds passwordpassword and aaaaaaaaaaaaaaa.
func repeats(s string) bool {
	for n := 1; n <= len(s)/2; n++ {
		if part := s[:n]; strings.HasPrefix(strings.Repeat(part, len(s)/n+1), s) && (n <= 4 || slices.Contains(common, part)) {
			return true
		}
	}
	return false
}

// runs finds 123456789012345 and qwertyuiopasdfgh.
func runs(s string) bool {
	for _, row := range []string{"01234567890123456789", "98765432109876543210", "abcdefghijklmnopqrstuvwxyz", "zyxwvutsrqponmlkjihgfedcba", "qwertyuiopasdfghjklzxcvbnm", "1qaz2wsx3edc4rfv5tgb6yhn"} {
		if len(s) >= 8 && strings.Contains(row+row, s) {
			return true
		}
	}
	return false
}

// NewPassword refuses a weak password before anybody types it twice. least is the option auth.password_length.
func NewPassword(password, signIn string, least int) error {
	return refuseWeak("password", password, signIn, least)
}

func refuseWeak(field, password, signIn string, least int) error {
	found := weak(password, signIn, least)
	if len(found) == 0 {
		return nil
	}
	fields := make([]apitypes.FieldProblem, len(found))
	for i, f := range found {
		fields[i] = apitypes.FieldProblem{Field: field, Message: "A password " + f + "."}
	}
	return apitypes.Invalid("The new password is not strong enough.", "Take several words that do not belong together.", fields...)
}
