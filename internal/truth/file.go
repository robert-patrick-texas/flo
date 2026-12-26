package truth

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"slices"

	"github.com/robert-patrick-texas/flo/internal/model"
)

// Write saves a truth file.
func Write(path string, t *model.Truth) error {
	data, err := json.MarshalIndent(t, "", " ")
	if err != nil {
		return err
	}
	return model.WriteFile(path, append(data, '\n'), 0o644)
}

// Read loads one.
func Read(path string) (*model.Truth, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("the truth file cannot be read: %w", err)
	}
	t := new(model.Truth)
	if err := json.Unmarshal(data, t); err != nil {
		return nil, fmt.Errorf("%s is not a truth file: %w", path, err)
	}
	return t, nil
}

// MustShow is what the total has to be in flo: the truth without what the scenario took away on purpose.
func MustShow(t *model.Truth) model.Amount {
	a := t.Total
	for _, s := range t.Sent {
		a.Bytes -= s.Missing.Bytes
		a.Packets -= s.Missing.Packets
		a.Flows -= s.Missing.Flows
	}
	return a
}

// Differences names every total in which got is not the truth, in words. Sent and Expect are left out. Minutes may
// differ by one byte and one packet for each record that touches the minute (model.MinuteAmount), so by slack in all.
func Differences(want, got *model.Truth, slack uint64) []string {
	d := differ{}
	d.amount("total", want.Total, got.Total)
	d.amount("outside", want.Outside, got.Outside)
	amounts(&d, "site pair", want.SitePairs, got.SitePairs)
	amounts(&d, "application", want.Applications, got.Applications)
	both(&d, "site", want.Sites, got.Sites)
	both(&d, "interface", want.Interfaces, got.Interfaces)
	both(&d, "organization", want.Organizations, got.Organizations)
	both(&d, "group", want.Groups, got.Groups)
	both(&d, "provider", want.Providers, got.Providers)
	both(&d, "host", want.Hosts, got.Hosts)
	d.minutes(want.Minutes, got.Minutes, slack)
	return d
}

type differ []string

func (d *differ) amount(what string, want, got model.Amount) {
	if want != got {
		*d = append(*d, fmt.Sprintf("%s: %+v, and the truth is %+v", what, got, want))
	}
}

func amounts(d *differ, what string, want, got map[string]model.Amount) {
	for _, k := range keys(want, got) {
		d.amount(what+" "+k, want[k], got[k])
	}
}

func both(d *differ, what string, want, got map[string]model.InOut) {
	for _, k := range keys(want, got) {
		d.amount(what+" "+k+", in", want[k].In, got[k].In)
		d.amount(what+" "+k+", out", want[k].Out, got[k].Out)
	}
}

func keys[V any](a, b map[string]V) []string {
	all := maps.Clone(a)
	if all == nil {
		all = map[string]V{}
	}
	maps.Copy(all, b)
	return slices.Sorted(maps.Keys(all))
}

func (d *differ) minutes(want, got []model.MinuteAmount, slack uint64) {
	have := map[int64]model.Amount{}
	for _, m := range got {
		have[m.Time.Unix()] = m.Amount
	}
	for _, m := range want {
		h := have[m.Time.Unix()]
		delete(have, m.Time.Unix())
		if m.Amount.Flows != h.Flows || apart(m.Amount.Bytes, h.Bytes) > slack || apart(m.Amount.Packets, h.Packets) > slack {
			d.amount("minute "+m.Time.Format("15:04"), m.Amount, h)
		}
	}
	for t, a := range have {
		if apart(a.Bytes, 0) > slack {
			d.amount(fmt.Sprintf("minute %d, which has no traffic", t), model.Amount{}, a)
		}
	}
}

func apart(a, b uint64) uint64 { return max(a, b) - min(a, b) }
