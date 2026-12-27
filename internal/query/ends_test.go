package query

import (
	"io"
	"testing"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// TestNotThisHost leaves out one host and names nothing else that chooses the near end.
func TestNotThisHost(t *testing.T) {
	p, s := database(t), settings()
	store(t, p, counted([]talk{between(s, "198.18.1.10", "198.18.2.10", at(13, 0), 1000), between(s, "198.18.1.11", "198.18.2.10", at(13, 0), 70)}))
	healthy(t, p, at(8, 0), at(15, 0), nil)
	q := querier(p, s)
	for _, v := range []model.Viewer{operator, reader} {
		for _, by := range [][]string{nil, {"near.host"}, {"app"}} {
			in := model.Query{View: "counted", Kind: "ranking", GroupBy: by, Search: "-198.18.1.10", Time: lastHours(6)}
			if by == nil {
				in.Kind = "total"
			}
			if a, err := q.Query(t.Context(), v, in); err != nil || both(a.Total) != [2]uint64{0, 70} {
				t.Errorf("%s by %v: %+v %v", v.Role, by, a, err)
			}
		}
	}
	flows := model.FlowQuery{View: "counted", Search: "-198.18.1.10", Time: lastHours(6)}
	if page, err := q.Flows(t.Context(), reader, flows); err != nil || len(page.Items) != 1 {
		t.Errorf("flows: %+v %v", page, err)
	}
	if n, _, err := q.Export(t.Context(), reader, apitypes.ExportRequest{Format: "csv", Flows: flows}, io.Discard); err != nil || n != 1 {
		t.Errorf("export: %d %v", n, err)
	}
}

// TestTheSiteSeenOutside: an outer packet of the tunnel of S02 passes the Internet edge router of DC1. It belongs to S02,
// from the summary and from the records.
func TestTheSiteSeenOutside(t *testing.T) {
	p, s := database(t), settings()
	s.Ranges = append(s.Ranges, model.Range{Number: 1600, Prefix: prefix("192.0.2.0/28"), Since: begin.AddDate(-1, 0, 0), Site: s02, Scope: model.ScopeRegisteredRaw, Class: model.ClassInternal})
	f := between(s, "192.0.2.2", "198.51.100.1", at(13, 0), 13120).flows()[0]
	f.Router, f.InIf, f.OutIf, f.InRole, f.Mark = edge, 1, 2, model.RoleOutside, model.Outside
	store(t, p, []model.Flow{f})
	healthy(t, p, at(8, 0), at(15, 0), nil)
	q := querier(p, s)
	for _, by := range [][]string{{"near.site"}, {"near.site", "protocol"}} {
		a := ask(t, q, model.Query{View: "outside", Kind: "ranking", GroupBy: by, Time: lastHours(6)})
		if len(a.Rows) != 1 || a.Rows[0].Key[0].Name != "S02" || both(a.Rows[0]) != [2]uint64{0, 13120} {
			t.Errorf("by %v from %s: %+v", by, a.Info.Resolution, a.Rows)
		}
	}
	for _, more := range [][]model.Term{nil, {is("protocol", "6")}} {
		a := ask(t, q, model.Query{View: "outside", Kind: "total", Selection: append(more, is("site", "102")), Time: lastHours(6)})
		if both(a.Total) != [2]uint64{0, 13120} || a.Info.Coverage.Status != "complete" {
			t.Errorf("S02 from %s: %v, %+v", a.Info.Resolution, both(a.Total), a.Info.Coverage)
		}
	}
	// Neither end is outside, and only the records know that.
	for _, by := range []string{"app", "protocol"} {
		a := ask(t, q, model.Query{View: "outside", Kind: "ranking", GroupBy: []string{by}, Selection: []model.Term{is("scope", "internet")}, Time: lastHours(6)})
		if both(a.Total) != [2]uint64{} {
			t.Errorf("with an end outside, by %s from %s: %v", by, a.Info.Resolution, both(a.Total))
		}
	}
	// The addresses of S01 are translated: nobody knows its part of what is seen there.
	if a := ask(t, q, model.Query{View: "outside", Kind: "total", Selection: []model.Term{is("site", "101")}, Time: lastHours(6)}); a.Total.Out != nil || a.Info.Coverage.Status != "none" {
		t.Errorf("S01: %+v, %+v", a.Total, a.Info.Coverage)
	}
}

// TestBothEndsOutside: a provider sends to a public address that the settings do not have yet. The summary outside knows
// the provider and the AS number of the destination only.
func TestBothEndsOutside(t *testing.T) {
	for view, change := range map[apitypes.QueryView]func(*model.Flow){
		"counted": func(f *model.Flow) { f.Router, f.InIf, f.InRole = inside, 2, model.RoleFirewall },
		"outside": func(f *model.Flow) { f.Router, f.InIf, f.InRole, f.Mark = edge, 1, model.RoleOutside, model.Outside },
	} {
		t.Run(string(view), func(t *testing.T) {
			p, s := database(t), settings()
			f := between(s, "198.18.1.10", "203.0.113.200", at(13, 1), 5000).flows()[0]
			from := hostOf(s, ip("203.0.113.5"))
			f.Src, f.SrcFacts, f.DstFacts.AS = from.addr, from.Facts, 64502
			change(&f)
			store(t, p, []model.Flow{f})
			healthy(t, p, at(8, 0), at(15, 0), nil)
			q := querier(p, s)
			for _, c := range []struct {
				term model.Term
				want [2]uint64
			}{{is("provider", "1301"), [2]uint64{0, 5000}}, {is("as", "64501"), [2]uint64{0, 5000}}, {is("far.as", "64501"), [2]uint64{5000, 0}}, {is("far.scope", "internet"), [2]uint64{0, 5000}}} {
				for _, by := range []string{"app", "protocol", "near.provider", "far.as"} {
					a := ask(t, q, model.Query{View: view, Kind: "ranking", GroupBy: []string{by}, Selection: []model.Term{c.term}, Time: lastHours(6)})
					if both(a.Total) != c.want {
						t.Errorf("%v by %s from %s: %v, want %v", c.term, by, a.Info.Resolution, both(a.Total), c.want)
					}
					if by == "near.provider" && c.want[1] > 0 && (len(a.Rows) != 1 || a.Rows[0].Key[0].Id != "1301") {
						t.Errorf("%v from %s: %+v", c.term, a.Info.Resolution, a.Rows)
					}
				}
			}
			// Without such traffic in the period, the summary answers.
			a := ask(t, q, model.Query{View: view, Kind: "total", Selection: []model.Term{is("as", "64501")}, Time: model.TimeRange{From: at(9, 0), To: at(12, 0)}})
			if a.Info.Resolution != "5-minutes" {
				t.Errorf("from %s", a.Info.Resolution)
			}
		})
	}
}
