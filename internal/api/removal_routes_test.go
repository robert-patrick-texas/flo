package api

import (
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/jobs"
)

const removeDry = "/flows/remove?dry_run=true"

// TestWhatARemovalTakes: the answer counts whole days by UTC, and each summary by its own parts.
func TestWhatARemovalTakes(t *testing.T) {
	w := newWorld(t)
	w.carry(usual...)
	n, today := int64(len(usual)), w.clock.Now().UTC().Truncate(day)
	back := func(table string, days int) { // the rows of now once more, on an older day
		w.sql("INSERT INTO %[1]s SELECT * REPLACE (toDateTime(%[2]d) AS time) FROM %[1]s WHERE %[1]s.time >= %[3]d", table, today.AddDate(0, 0, -days).Add(5*time.Hour).Unix(), today.AddDate(0, 0, -1).Unix())
	}
	for _, days := range []int{3, 4, 40} {
		back("flow", days)
	}
	back("interface_1m", 40)
	back("interface_1h", 40)
	back("host_5m", 3)
	back("site_pair_1h", 3) // its month is not over by then, but in the first days of a month
	in := apitypes.FlowRemoval{Before: today.AddDate(0, 0, -2).Add(7 * time.Hour)}
	would := made[apitypes.FlowsRemoved](w.bench, w.admin, "POST", removeDry, in)
	at := func(days int) time.Time { return today.AddDate(0, 0, -days).Add(5 * time.Hour) }
	if !would.Before.Equal(today.AddDate(0, 0, -2)) || would.Days != 3 || would.Records != 3*n || !would.Oldest.Equal(at(40)) || !would.Newest.Equal(at(3)) || would.Summaries != nil || would.JobId != nil {
		t.Errorf("%+v", would)
	}
	in.Summaries = true
	would = made[apitypes.FlowsRemoved](w.bench, w.admin, "POST", removeDry, in)
	month := time.Date(would.Before.Year(), would.Before.Month(), 1, 0, 0, 0, 0, time.UTC)
	want := []apitypes.SummaryGone{{Table: "Interfaces by the minute", Before: would.Before}, {Table: "Interfaces by the hour", Before: month}, {Table: "Hosts by 5 minutes", Before: would.Before}}
	if at(3).Before(month) {
		want = slices.Insert(want, 2, apitypes.SummaryGone{Table: "Sites by the hour", Before: month})
	}
	if !slices.Equal(would.Summaries, want) {
		t.Errorf("%+v, want %+v", would.Summaries, want)
	}

	now := apitypes.FlowRemoval{Before: w.clock.Now()} // the day of now stays
	if all := made[apitypes.FlowsRemoved](w.bench, w.admin, "POST", removeDry, now); !all.Before.Equal(today) {
		t.Errorf("%+v", all)
	}
}

// TestFlowsThatAPersonRemoves: the job and the audit have the name of the person, and one job is there at a time. It needs no flow.
func TestFlowsThatAPersonRemoves(t *testing.T) {
	b := newBench(t)
	in := apitypes.FlowRemoval{Before: b.clock.Now().AddDate(0, 0, -2), Summaries: true}
	b.wants(b.admin, "POST", removeDry, apitypes.FlowRemoval{Before: b.clock.Now().Add(time.Hour)}, 400, "invalid")
	b.wants(b.admin, "POST", "/flows/remove", in, 400, "invalid") // no reason
	in.Reason = "   "
	b.wants(b.admin, "POST", "/flows/remove", in, 400, "invalid")
	in.Reason = "The disk is needed"
	for _, who := range []person{b.reader, b.operator} {
		b.wants(who, "POST", "/flows/remove", in, 403, "refused")
		b.wants(who, "POST", removeDry, in, 403, "refused")
	}
	b.wants(b.nobody, "POST", "/flows/remove", in, 401, "not_signed_in")
	if jobs := made[listOf[apitypes.Job]](b, b.admin, "GET", "/jobs?kind=remove-flows", nil); jobs.Total != 0 {
		t.Errorf("a refusal and a dry run made %d jobs", jobs.Total)
	}

	did := made[apitypes.FlowsRemoved](b, b.admin, "POST", "/flows/remove", in)
	if did.JobId == nil || !did.Before.Equal(in.Before.UTC().Truncate(day)) {
		t.Fatalf("%+v", did)
	}
	if job := made[apitypes.Job](b, b.admin, "GET", "/jobs/"+text(*did.JobId), nil); job.By != "Example admin" || job.State != "waiting" || job.Kind != jobs.RemoveFlows {
		t.Errorf("%+v", job)
	}
	var input jobs.Removal
	var raw []byte
	must(t, b.db.QueryRow(t.Context(), "SELECT input FROM job WHERE id = $1", *did.JobId).Scan(&raw))
	must(t, json.Unmarshal(raw, &input))
	if !input.Before.Equal(did.Before) || !input.Summaries {
		t.Errorf("flo-worker gets %+v", input)
	}
	audit := made[listOf[apitypes.AuditEntry]](b, b.admin, "GET", "/audit?kind=flows", nil)
	if audit.Total != 1 || audit.Items[0].Action != "deleted" || audit.Items[0].Reason != in.Reason || audit.Items[0].By != "Example admin" || audit.Items[0].Name != "Flow records before "+did.Before.Format(time.DateOnly) {
		t.Errorf("%+v", audit)
	}
	b.wants(b.admin, "POST", "/flows/remove", in, 409, "busy")
	_, err := b.db.Exec(t.Context(), "UPDATE job SET state = 'running', beat_at = now()")
	must(t, err)
	b.wants(b.admin, "POST", "/flows/remove", in, 409, "busy")
	made[apitypes.FlowsRemoved](b, b.admin, "POST", removeDry, in) // to look is always possible
	_, err = b.db.Exec(t.Context(), "UPDATE job SET state = 'done', ended_at = now()")
	must(t, err)
	if again := made[apitypes.FlowsRemoved](b, b.admin, "POST", "/flows/remove", in); again.JobId == nil || *again.JobId == *did.JobId {
		t.Errorf("%+v", again)
	}
}

// TestNoFlowsToRemove: a new flo has none, and that is no fault.
func TestNoFlowsToRemove(t *testing.T) {
	b := newBench(t)
	none := made[apitypes.FlowsRemoved](b, b.admin, "POST", removeDry, apitypes.FlowRemoval{Before: b.clock.Now(), Summaries: true})
	if none.Days != 0 || none.Records != 0 || none.Oldest != nil || none.Newest != nil || none.Summaries != nil || none.JobId != nil {
		t.Errorf("%+v", none)
	}
}
