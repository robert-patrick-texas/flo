package flogen

import (
	"encoding/json"
	"math"
	"os"
	"strconv"
	"strings"
	"testing"
)

// TestTheSitesStandOnLand holds the place of each site of the largest network against the outline that the web pages draw
// (web/src/lib/charts/us.json, in the projection of albers.ts beside it).
func TestTheSitesStandOnLand(t *testing.T) {
	raw, err := os.ReadFile("../../web/src/lib/charts/us.json")
	if err != nil {
		t.Fatal(err)
	}
	var us struct{ Land string }
	if err := json.Unmarshal(raw, &us); err != nil {
		t.Fatal(err)
	}
	var rings [][][2]float64
	for ring := range strings.SplitSeq(strings.TrimSuffix(us.Land, "Z"), "Z") {
		var r [][2]float64
		for point := range strings.SplitSeq(strings.TrimPrefix(ring, "M"), "L") {
			x, y, _ := strings.Cut(point, ",")
			r = append(r, [2]float64{coordinate(t, x), coordinate(t, y)})
		}
		rings = append(rings, r)
	}
	n := NewNetwork(Plan{Centers: maxCenters, Gateways: maxCenters, Sites: maxSites, Extras: true})
	var seen [][2]float64
	for i, row := range n.tables()["sites"] {
		x, y := albers(coordinate(t, row[4]), coordinate(t, row[5]))
		if !inside(rings, x, y) {
			t.Errorf("%s stands at %s, %s, and that is not on land", row[0], row[4], row[5])
		}
		for _, p := range seen {
			if d := math.Hypot(p[0]-x, p[1]-y); i < 46 && d < 30 { // the demo has 46: one mark must not hide another
				t.Errorf("%s stands %.0f points from another site", row[0], d)
			}
		}
		seen = append(seen, [2]float64{x, y})
	}
}

func coordinate(t *testing.T, text string) float64 {
	t.Helper()
	v, err := strconv.ParseFloat(text, 64)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// albers is the function project of albers.ts.
func albers(latitude, longitude float64) (x, y float64) {
	const rad = math.Pi / 180
	p := math.Sin(29.5 * rad)
	n := (p + math.Sin(45.5*rad)) / 2
	c := 1 + p*(2*n-p)
	raw := func(longitude, latitude float64) (float64, float64) {
		r, a := math.Sqrt(c-2*n*math.Sin(latitude*rad))/n, longitude*rad*n
		return r * math.Sin(a), math.Sqrt(c)/n - r*math.Cos(a)
	}
	x0, y0 := raw(-.6, 38.7)
	x, y = raw(longitude+96, latitude)
	return 487.5 + 1300*(x-x0), 305 - 1300*(y-y0)
}

// inside counts the edges that a line to the right crosses.
func inside(rings [][][2]float64, x, y float64) (in bool) {
	for _, r := range rings {
		for i, a := range r {
			b := r[(i+1)%len(r)]
			if (a[1] > y) != (b[1] > y) && x < a[0]+(y-a[1])/(b[1]-a[1])*(b[0]-a[0]) {
				in = !in
			}
		}
	}
	return in
}
