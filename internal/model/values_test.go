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
