package fake

import (
	"cmp"
	"context"
	"encoding/csv"
	"fmt"
	"io"
	"math"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// Querier answers every query with made-up numbers that fit the question: the same question gives the same
// numbers, rows and rest add up to the total, and a selection makes them smaller. The numbers are not
// those of a truth file.
type Querier struct {
	S     *model.Settings
	Clock model.Clock
	Zone  *time.Location // in which a day begins
	// Gap leaves a tenth of the period without data, as after a silent router.
	Gap bool
}

const (
	bitsAtPeak = 19e9
	inShare    = 0.7
)

func (q Querier) info(t model.TimeRange, now time.Time) (model.Info, error) {
	from, to, err := model.Resolve(t, now, q.Zone)
	if err != nil {
		return model.Info{}, err
	}
	seconds := int64(to.Sub(from).Seconds())
	if q.Gap {
		seconds = seconds * 9 / 10
	}
	return model.Info{From: from.UTC(), To: to.UTC(), SecondsIn: seconds, SecondsOut: seconds, Newest: q.Clock.Now().Add(-40 * time.Second).UTC(), AgeSeconds: 40,
		Resolution: apitypes.InfoResolutionMinute, SettingsVersion: int64(q.S.Version), TookMs: 12, Coverage: q.Coverage(from, to)}, nil
}

// Coverage is complete, or has the gap.
func (q Querier) Coverage(from, to time.Time) model.Coverage {
	share := 1.0
	if !q.Gap {
		return model.Coverage{Status: apitypes.CoverageStatusComplete, Share: &share}
	}
	share = 0.9
	length := to.Sub(from)
	return model.Coverage{Status: apitypes.CoverageStatusIncomplete, Share: &share, Notes: []string{"The averages leave the gap out."},
		Silent: []apitypes.Silence{{Router: ref("router", 314, "s14-wan-r01"), Site: ref("site", 114, "S14"), From: from.Add(length * 4 / 10).UTC(), To: from.Add(length / 2).UTC()}}}
}

// check holds the terms and the text of a question against the rules, as the real one does.
func (q Querier) check(ctx context.Context, v model.Viewer, in model.Question, search string) error {
	parsed, err := q.Parse(ctx, v, search)
	if err != nil {
		return err
	}
	if len(parsed.Mistakes) > 0 {
		return apitypes.Problem{Code: "unknown_name", Status: 422, Title: parsed.Mistakes[0].Message, Next: "Correct the text in the search box."}
	}
	in.Terms = append(slices.Clone(in.Terms), parsed.Terms...)
	return v.Check(in)
}

func ref(kind string, id int64, name string) apitypes.Ref {
	return apitypes.Ref{Kind: kind, Id: strconv.FormatInt(id, 10), Name: name}
}

// Query makes an answer.
func (q Querier) Query(ctx context.Context, v model.Viewer, in model.Query) (*model.Answer, error) {
	question := model.Question{View: in.View, Terms: in.Selection, GroupBy: in.GroupBy, Whole: slices.Contains(in.GroupBy, "conversation")}
	if err := q.check(ctx, v, question, in.Search); err != nil {
		return nil, err
	}
	info, err := q.info(in.Time, model.Settled(q.Clock.Now()))
	if err != nil {
		return nil, err
	}
	limit := int(cmp.Or(in.Limit, 10))
	a := &model.Answer{Measure: cmp.Or(in.Measure, apitypes.MeasureBytes), Columns: in.GroupBy, Info: info}
	scale := bitsAtPeak * q.narrow(in.Selection, in.Search)
	if a.Measure == apitypes.MeasureBytes {
		scale *= float64(info.SecondsIn) / 8
	}
	if in.Compare.With != "" {
		a.Before = info
		a.Before.From, a.Before.To = info.From.AddDate(0, 0, -1), info.To.AddDate(0, 0, -1)
		a.Before.Coverage = Querier{}.Coverage(a.Before.From, a.Before.To)
	}
	if in.Measure == apitypes.MeasureHosts || in.Measure == apitypes.MeasureFlows {
		scale /= 1e6
	}
	points, step := q.shape(in, info, a)
	all := q.keys(in, limit)
	weights := 0.0
	for i := range all {
		weights += 1 / float64(i+2)
	}
	rest := sum{}
	total := sum{}
	for i, key := range all {
		v := scale / float64(i+2) / weights
		s := sum{in: math.Round(v * inShare), out: math.Round(v * (1 - inShare))}
		total.add(s)
		if in.Kind == apitypes.QueryKindCross || i < limit {
			a.Rows = append(a.Rows, s.row(key, in, points))
			continue
		}
		rest.add(s)
		a.Rest.Count++
	}
	a.Rest.Row = rest.row(nil, in, points)
	if len(all) == 0 {
		total = sum{in: math.Round(scale * inShare), out: math.Round(scale * (1 - inShare))}
	}
	a.Total = total.row(nil, in, points)
	if points != nil {
		a.Peak = apitypes.Peak{At: info.From.Add(time.Duration(len(points)/4) * step), Direction: apitypes.PeakDirectionIn, Value: total.in}
	}
	return a, nil
}

// shape gives the height of each point of a series, from 0 to 1. nil is a point without data.
func (q Querier) shape(in model.Query, info model.Info, a *model.Answer) ([]*float64, time.Duration) {
	if in.Kind != apitypes.QueryKindSeries {
		return nil, 0
	}
	length := info.To.Sub(info.From)
	step := max(time.Duration(in.Step)*time.Second, time.Minute)
	for length/step > 600 {
		step *= 5
	}
	n := max(1, int(length/step))
	a.Info.Step, a.Start, a.Points = int64(step.Seconds()), info.From, int64(n)
	points := make([]*float64, n)
	for i := range points {
		covered := 1.0
		if q.Gap && i >= n*4/10 && i < n/2 {
			a.Covered = append(a.Covered, new(float64))
			continue
		}
		a.Covered = append(a.Covered, &covered)
		h := 0.6 + 0.4*math.Sin(2*math.Pi*float64(i)/float64(n))
		points[i] = &h
	}
	return points, step
}

type sum struct{ in, out float64 }

func (s *sum) add(o sum) { s.in += o.in; s.out += o.out }

func (s sum) row(key []apitypes.Key, in model.Query, points []*float64) model.Row {
	r := model.Row{Key: key, In: &s.in, Out: &s.out, PointsIn: heights(points, s.in), PointsOut: heights(points, s.out)}
	if in.Compare.With != "" {
		beforeIn, beforeOut := math.Round(s.in*0.9), math.Round(s.out*1.1)
		r.BeforeIn, r.BeforeOut = &beforeIn, &beforeOut
	}
	if in.Trend {
		for i := range 40 {
			v := math.Round((s.in + s.out) * (0.6 + 0.4*math.Sin(float64(i)/6)))
			r.Trend = append(r.Trend, &v)
		}
	}
	return r
}

func heights(points []*float64, top float64) []*float64 {
	out := make([]*float64, len(points))
	for i, h := range points {
		if h != nil {
			v := math.Round(*h * top)
			out[i] = &v
		}
	}
	return slices.Clip(out)
}

// narrow makes the numbers smaller for each term, so that a page shows a change after a click.
func (q Querier) narrow(terms []model.Term, search string) float64 {
	share := 1.0
	for _, t := range terms {
		share *= min(1, 0.12*float64(len(t.Values)))
	}
	if search != "" {
		share *= 0.1
	}
	return share
}

// keys lists the values of the columns: each value for one column, mixed pairs for a ranking of several,
// and every pair of the first limit values for cross.
func (q Querier) keys(in model.Query, limit int) [][]apitypes.Key {
	var out [][]apitypes.Key
	for c, name := range in.GroupBy {
		values := q.values(name, in.Selection)
		if c == 0 {
			for _, v := range values {
				out = append(out, []apitypes.Key{v})
			}
			if in.Kind == apitypes.QueryKindCross {
				out = out[:min(limit, len(out))]
			}
			continue
		}
		if in.Kind != apitypes.QueryKindCross {
			for i := range out {
				out[i] = append(out[i], values[i*7%len(values)])
			}
			continue
		}
		var next [][]apitypes.Key
		for _, row := range out {
			for _, v := range values[:min(limit, len(values))] {
				next = append(next, append(slices.Clone(row), v))
			}
		}
		out = next
	}
	return out
}

// values lists what a field can be, or only what a term names.
func (q Querier) values(name string, terms []model.Term) []apitypes.Key {
	_, f, _ := model.FindField(name)
	all := q.valuesOf(f.Name)
	for _, t := range terms {
		if t.Field == name {
			some := slices.DeleteFunc(slices.Clone(all), func(k apitypes.Key) bool { return !slices.Contains(t.Values, k.Id) })
			if len(some) > 0 {
				return some
			}
		}
	}
	return all
}

func (q Querier) valuesOf(field string) []apitypes.Key {
	var out []apitypes.Key
	add := func(id uint32, name, detail string) {
		out = append(out, apitypes.Key{Id: strconv.Itoa(int(id)), Name: name, Detail: detail})
	}
	s := q.S
	switch field {
	case "site", "data_center":
		for _, x := range s.Sites {
			if field == "site" || x.Kind != model.FieldSite {
				add(x.ID, x.Code, x.Name)
			}
		}
	case "app":
		for _, x := range s.Categories {
			out = append(out, apitypes.Key{Id: strconv.Itoa(int(x.ID)), Name: x.Name, Slot: int64(x.Slot)})
		}
		add(uint32(model.Unclassified), "Unclassified", "")
	case "region":
		for _, x := range s.Regions {
			add(x.ID, x.Name, "")
		}
	case "organization":
		for _, x := range s.Organizations {
			add(x.ID, x.Name, x.Code)
		}
		add(0, "No organization", "")
	case "label":
		for _, x := range s.Labels {
			add(x.ID, x.Name, "")
		}
	case "group":
		for _, x := range s.Groups[:3] {
			add(x.ID, x.Name, "")
		}
	case "provider":
		for _, x := range s.Providers {
			add(x.Number, x.Name, "")
		}
	default:
		out = q.valuesOfRouters(field)
	}
	return out
}

func (q Querier) valuesOfRouters(field string) []apitypes.Key {
	var out []apitypes.Key
	add := func(id uint32, name, detail string) {
		out = append(out, apitypes.Key{Id: strconv.Itoa(int(id)), Name: name, Detail: detail})
	}
	switch field {
	case "router":
		for _, x := range q.S.Routers {
			add(x.ID, x.Name, "")
		}
	case "interface":
		for _, x := range q.S.Interfaces {
			add(x.ID, x.Name, x.Description)
		}
	case "circuit":
		for _, x := range q.S.Circuits {
			add(x.ID, x.Name, x.Carrier)
		}
	case "host":
		for i := range 60 {
			h := q.host(i)
			out = append(out, apitypes.Key{Id: h.Address, Name: h.Name, Detail: h.Site.Name})
		}
	default:
		out = plainValues(field)
	}
	return out
}

func plainValues(field string) []apitypes.Key {
	words := map[string]string{"scope": "private internet", "class": "internal internet extranet", "initiator": "near far unknown", "protocol": "6 17 1",
		"service": "tcp/443 udp/443 tcp/445 udp/53", "dscp": "0 46 34 18", "role": "hosts wan", "carrier": "Example-Carrier", "site_kind": "field data-center gateway",
		"weekday": "1 2 3 4 5 6 7", "hour": "0 1 2 3 4 5 6 7 8 9 10 11 12 13 14 15 16 17 18 19 20 21 22 23"}[field]
	if words == "" {
		words = "1 2 3 4 5 6 7 8"
	}
	var out []apitypes.Key
	for _, w := range strings.Fields(words) {
		out = append(out, apitypes.Key{Id: w, Name: w})
	}
	return out
}

// host is the n-th busiest enterprise host.
func (q Querier) host(n int) apitypes.FlowEnd {
	site := q.S.Sites[n%len(q.S.Sites)]
	address := netip.AddrFrom4([4]byte{198, 18, byte(n % len(q.S.Sites)), byte(10 + n)})
	return apitypes.FlowEnd{Address: address.String(), Name: fmt.Sprintf("%s-ws-%03d.example.com", strings.ToLower(site.Code), n+10), Port: 443, Scope: "private", Class: "internal",
		Site: ref("site", int64(site.ID), site.Code), Range: ref("range", 1000+int64(n), "")}
}

func outsideHost(n int) apitypes.FlowEnd {
	return apitypes.FlowEnd{Address: fmt.Sprintf("203.0.113.%d", 1+n%200), Port: 443, Scope: "internet", Class: "internet", AsNumber: 64500, AsName: "Example Cloud",
		Site: ref("site", int64(model.SiteOutside), "Outside"), Range: ref("range", 1301, "Microsoft 365")}
}

// Export writes the rows of a query as CSV. The other forms are left to the real one.
func (q Querier) Export(ctx context.Context, v model.Viewer, in apitypes.ExportRequest, w io.Writer) (int64, error) {
	a, err := q.Query(ctx, v, in.Query)
	if err != nil {
		return 0, err
	}
	out := csv.NewWriter(w)
	_ = out.Write(append(slices.Clone(a.Columns), "in", "out"))
	for _, r := range a.Rows {
		var line []string
		for _, k := range r.Key {
			line = append(line, k.Name)
		}
		_ = out.Write(append(line, fmt.Sprint(*r.In), fmt.Sprint(*r.Out)))
	}
	out.Flush()
	return int64(len(a.Rows)), out.Error()
}
