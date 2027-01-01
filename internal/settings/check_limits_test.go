package settings

import (
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/audit"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// TestEachLimitOfTheChecks: an admin changes each number, and both services judge by it without a restart. Then the number that flo came with comes back.
func TestEachLimitOfTheChecks(t *testing.T) {
	b := newBench(t)
	worker := New(b.db, Options{Directory: t.TempDir()}) // flo-worker has a store of its own
	revision := int64(0)
	set := func(key string, value *int64) {
		t.Helper()
		out, err := b.SetCheckLimits(b.ctx, b.admin, revision, apitypes.CheckLimitsInput{Items: []apitypes.CheckLimitInput{{Key: key, Value: value}}})
		must(t, err)
		if out.Revision != revision+1 {
			t.Errorf("%s: the revision is %d after %d", key, out.Revision, revision)
		}
		revision = out.Revision
	}
	for _, x := range (model.Limits{}).List() {
		want := x.Shipped + 1
		if want > x.High {
			want = x.Shipped - 1
		}
		for _, value := range []*int64{&want, nil} {
			set(x.Key, value)
			if value == nil {
				want = x.Shipped
			}
			must(t, worker.Refresh(b.ctx))
			for name, s := range map[string]*Store{"flo-api": b.Store, "flo-worker": worker} {
				if got := s.Current().Limits().Of(model.LimitKey(x.Key)); got != want {
					t.Errorf("%s judges by %s %d, want %d", name, x.Key, got, want)
				}
			}
		}
	}
	if n := b.count("SELECT count(*) FROM check_limit WHERE value IS NOT NULL"); n != 0 {
		t.Errorf("%d numbers are stored, and each is the one that flo came with", n)
	}
	if n, want := b.count("SELECT count(*) FROM audit WHERE kind = 'check-limit' AND before ? 'value' AND after ? 'value'"), 2*len((model.Limits{}).List()); n != want {
		t.Errorf("the audit has %d lines, want %d", n, want)
	}
}

// TestLimitsThatCannotBe: nothing of such a request is kept.
func TestLimitsThatCannotBe(t *testing.T) {
	b := newBench(t)
	set := func(revision int64, items ...apitypes.CheckLimitInput) error {
		_, err := b.SetCheckLimits(b.ctx, b.admin, revision, apitypes.CheckLimitsInput{Items: items})
		return err
	}
	wants := func(what, code string, err error) {
		t.Helper()
		if got := codeOf(err); got != code {
			t.Errorf("%s: %q, want %q", what, got, code)
		}
	}
	of := func(key model.LimitKey, value int64) apitypes.CheckLimitInput {
		return apitypes.CheckLimitInput{Key: string(key), Value: &value}
	}
	wants("the lowest above the highest", "not_possible", set(0, of(model.LimitESPLow, 78)))
	wants("a number out of its range, beside a good one", "invalid", set(0, of(model.LimitRouterDays, 9), of(model.LimitBytesLow, 40)))
	wants("a name that is none", "invalid", set(0, of("made-up", 9)))
	wants("one of them twice", "invalid", set(0, of(model.LimitRouterDays, 9), of(model.LimitRouterDays, 8)))
	if got := b.Current().Limits().Changed(); len(got) != 0 {
		t.Errorf("a refused request changed %v", got)
	}
	must(t, set(0, of(model.LimitESPLow, 78), of(model.LimitESPHigh, 90)))
	wants("a change by somebody who has not seen the last one", "wrong_revision", set(0, of(model.LimitRouterDays, 9)))
	version := b.Current().Version
	must(t, set(2, of(model.LimitESPLow, 78)))
	if b.Current().Version != version {
		t.Error("the same number again made a new version")
	}
}

// interfaceActions are those that say how interfaces count and are measured, and by which limits flo checks that.
func interfaceActions(b *bench) map[string]func(audit.Actor) error {
	return map[string]func(audit.Actor) error{
		"setCheckLimits": func(who audit.Actor) error {
			_, err := b.SetCheckLimits(b.ctx, who, 0, apitypes.CheckLimitsInput{})
			return err
		},
		"setRoles": func(who audit.Actor) error {
			_, err := b.SetRoles(b.ctx, who, apitypes.RoleChange{Role: "wan"}, true)
			return err
		},
		"setMeasured": func(who audit.Actor) error {
			_, err := b.SetMeasured(b.ctx, who, apitypes.MeasuredChange{Measured: "leaving"}, time.Time{}, true)
			return err
		},
	}
}
