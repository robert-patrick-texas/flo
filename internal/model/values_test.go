package model

import (
	"net/netip"
	"testing"
	"time"
)

func TestValuesThatCanBeMissing(t *testing.T) {
	if OrNil("") != nil || OrNil(int64(0)) != nil || OrNil(time.Time{}) != nil || *OrNil("S01") != "S01" {
		t.Error("only an empty value is nil")
	}
	first := time.Unix(1000, 0)
	last := first.Add(time.Hour)
	for _, c := range []struct{ a, b, earlier, later time.Time }{{first, last, first, last}, {last, first, first, last}, {time.Time{}, last, last, last}, {last, time.Time{}, last, last}} {
		if e, l := Earlier(c.a, c.b), Later(c.a, c.b); !e.Equal(c.earlier) || !l.Equal(c.later) {
			t.Errorf("%v and %v: the first is %v and the last %v", c.a, c.b, e, l)
		}
	}
}

func TestPlainAddress(t *testing.T) {
	for in, want := range map[string]string{"::ffff:192.0.2.1": "192.0.2.1", "fe80::1%eth0": "fe80::1", "2001:db8::1": "2001:db8::1"} {
		if got := PlainAddress(netip.MustParseAddr(in)).String(); got != want {
			t.Errorf("%s is %s, want %s", in, got, want)
		}
	}
}

// TestPercentile95 leaves out exactly the highest twentieth.
func TestPercentile95(t *testing.T) {
	for n, want := range map[int]float64{1: 1, 19: 19, 20: 19, 21: 20, 100: 95, 101: 96} {
		var list []float64
		for i := range n {
			list = append(list, float64(n-i))
		}
		if got := Percentile95(list); *got != want {
			t.Errorf("of 1 to %d it gives %v, want %v", n, *got, want)
		}
	}
	if Percentile95(nil) != nil {
		t.Error("of nothing it gives a number")
	}
}

func TestMedian(t *testing.T) {
	if a, b := Median([]float64{9, 1, 2}), Median([]float64{8, 1, 2, 4}); a != 2 || b != 3 {
		t.Errorf("the middle of three is %v, and of four %v", a, b)
	}
}

func TestBoth(t *testing.T) {
	if Both(Row{In: new(1.0)}) != nil || Both(Row{Out: new(1.0)}) != nil || *Both(Row{In: new(1.0), Out: new(0.0)}) != 1 {
		t.Error("a sum with a direction that is not known is a number")
	}
}
