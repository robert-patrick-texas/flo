package settings

import (
	"slices"
	"strconv"
	"testing"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/audit"
)

func refNamesOf(refs []apitypes.Ref) []string {
	out := []string{}
	for _, r := range refs {
		out = append(out, r.Kind+" "+r.Name)
	}
	slices.Sort(out)
	return out
}

// viewed is a world in which views select an application, a tag, a group and a label.
type viewed struct {
	*bench
	tag, other *apitypes.Tag
	label      *apitypes.Label
	group      *apitypes.Group
	app        *apitypes.Category
	busy       *apitypes.AlertRule
}

func newViewed(t *testing.T) *viewed {
	t.Helper()
	b := newBench(t)
	tag, _, err := b.Tags.Create(b.ctx, b.operator, apitypes.TagInput{Name: "Migration", Enabled: true, Rules: []apitypes.RuleTests{{Protocols: []int64{6}, Ports: []string{"443"}}}}, false)
	must(t, err)
	other, _, err := b.Tags.Create(b.ctx, b.operator, apitypes.TagInput{Name: "Other", Enabled: true, Rules: []apitypes.RuleTests{{Protocols: []int64{6}, Ports: []string{"80"}}}}, false)
	must(t, err)
	label, _, err := b.Labels.Create(b.ctx, b.operator, apitypes.LabelInput{Name: "Lab", Ranges: []string{"198.18.1.0/28"}, Enabled: true}, false)
	must(t, err)
	group, _, err := b.Groups.Create(b.ctx, b.operator, apitypes.GroupInput{Name: "Labs", Includes: apitypes.GroupMembers{Labels: []int64{label.Id}}, Enabled: true}, false)
	must(t, err)
	app, _, err := b.Categories.Create(b.ctx, b.operator, apitypes.CategoryInput{Name: "Made up", Slot: 0, Enabled: true, Rules: []apitypes.RuleTests{{Protocols: []int64{6}, Ports: []string{"4444"}}}}, false)
	must(t, err)
	selects := func(field string, id int64) apitypes.Focus {
		return apitypes.Focus{Selection: []apitypes.Term{{Field: field, Values: []string{"1", strconv.FormatInt(id, 10)}}}}
	}
	rule := func(who audit.Actor, name string, f apitypes.Focus) *apitypes.AlertRule {
		r, _, err := b.AlertRules.Create(b.ctx, who, apitypes.AlertRuleInput{Name: name, Kind: "traffic", Severity: "warning", Content: apitypes.RuleContent{Focus: f, Over: 1}, Enabled: true}, false)
		must(t, err)
		return r
	}
	board := func(who audit.Actor, name string, shared bool, page, panel apitypes.Focus) {
		_, _, err := b.Dashboards.Create(b.ctx, who, apitypes.DashboardInput{Name: name, Shared: shared, Enabled: true, Content: apitypes.DashboardContent{Focus: page,
			Panels: []apitypes.Panel{{Id: "p1", Title: "Traffic", Visual: "area", Width: 12, Height: 4, OwnFocus: true, Query: apitypes.Query{Selection: panel.Selection}}}}}, false)
		must(t, err)
	}
	busy := rule(b.operator, "Migration is busy", selects("tag", tag.Id))
	both := selects("near.label", label.Id)
	both.Selection = append(both.Selection, apitypes.Term{Field: "class", Values: []string{"threat"}})
	rule(b.operator, "Threat at the lab", both)
	board(b.operator, "Mine", false, apitypes.Focus{}, selects("tag", tag.Id))
	board(b.operator, "Everybody's", true, selects("group", group.Id), selects("app", app.Id))
	return &viewed{b, tag, other, label, group, app, busy}
}

// TestAViewNamesWhatItSelects: an application, a tag, a group and a label say which alert rules and dashboards select them, and none of the
// four goes while one does. Nobody reads of a view that he may not see.
func TestAViewNamesWhatItSelects(t *testing.T) {
	b := newViewed(t)
	tag, other, label, group, app := b.tag, b.other, b.label, b.group, b.app
	uses := func(who audit.Actor) map[string][]string {
		x, err := b.Tags.Get(b.ctx, who, tag.Id)
		must(t, err)
		y, err := b.Labels.Get(b.ctx, who, label.Id)
		must(t, err)
		z, err := b.Groups.Get(b.ctx, who, group.Id)
		must(t, err)
		q, err := b.Categories.Get(b.ctx, who, app.Id)
		must(t, err)
		o, err := b.Tags.Get(b.ctx, who, other.Id)
		must(t, err)
		return map[string][]string{"tag": refNamesOf(x.UsedBy), "label": refNamesOf(y.UsedBy), "group": refNamesOf(z.UsedBy), "app": refNamesOf(q.UsedBy), "other": refNamesOf(o.UsedBy)}
	}
	everybody := []string{"dashboard Everybody's"}
	for name, x := range map[string]struct {
		who        audit.Actor
		tag, label []string
	}{
		"operator":  {b.operator, []string{"alert_rule Migration is busy", "dashboard Mine"}, []string{"alert_rule Threat at the lab", "group Labs"}},
		"admin":     {b.admin, []string{"alert_rule Migration is busy", "dashboard Mine"}, []string{"alert_rule Threat at the lab", "group Labs"}},
		"read-only": {b.readOnly, []string{"alert_rule Migration is busy"}, []string{"group Labs"}},
	} {
		got := uses(x.who)
		if !slices.Equal(got["tag"], x.tag) || !slices.Equal(got["label"], x.label) || !slices.Equal(got["group"], everybody) || !slices.Equal(got["app"], everybody) || len(got["other"]) != 0 {
			t.Errorf("%s reads %v", name, got)
		}
	}
	for what, err := range map[string]error{"tag": b.Tags.Delete(b.ctx, b.admin, tag.Id, tag.Revision), "label": b.Labels.Delete(b.ctx, b.admin, label.Id, label.Revision),
		"group": b.Groups.Delete(b.ctx, b.admin, group.Id, group.Revision), "app": b.Categories.Delete(b.ctx, b.admin, app.Id, app.Revision)} {
		if codeOf(err) != "in_use" {
			t.Errorf("deleting the %s that a view selects gives %v", what, err)
		}
	}
	must(t, b.Tags.Delete(b.ctx, b.admin, other.Id, other.Revision))
	must(t, b.AlertRules.Delete(b.ctx, b.admin, b.busy.Id, b.busy.Revision))
	if x, err := b.Tags.Get(b.ctx, b.admin, tag.Id); err != nil || !slices.Equal(refNamesOf(x.UsedBy), []string{"dashboard Mine"}) {
		t.Errorf("without the rule the tag has %+v, %v", x, err)
	}
}
