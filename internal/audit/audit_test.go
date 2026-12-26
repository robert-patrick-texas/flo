package audit

import (
	"net/netip"
	"reflect"
	"strings"
	"testing"

	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/testdb"
)

func TestDiffKeepsWhatDiffers(t *testing.T) {
	type m = map[string]any
	for name, x := range map[string]struct{ before, after, b, a m }{
		"a change":         {m{"name": "S01", "kind": "field"}, m{"name": "S02", "kind": "field"}, m{"name": "S01"}, m{"name": "S02"}},
		"a list":           {m{"ranges": []any{"x"}}, m{"ranges": []any{"x", "y"}}, m{"ranges": []any{"x"}}, m{"ranges": []any{"x", "y"}}},
		"a new field":      {m{}, m{"note": "x"}, m{}, m{"note": "x"}},
		"a field gone":     {m{"note": "x"}, m{}, m{"note": "x"}, m{"note": nil}},
		"a new thing":      {nil, m{"name": "S01"}, nil, m{"name": "S01"}},
		"one that is gone": {m{"name": "S01"}, nil, m{"name": "S01"}, nil},
	} {
		if b, a := Diff(x.before, x.after); !reflect.DeepEqual(b, x.b) || !reflect.DeepEqual(a, x.a) {
			t.Errorf("%s: %v and %v, want %v and %v", name, b, a, x.b, x.a)
		}
	}
}

// Names and reasons come from outside. A long one is cut, and an address with a zone fits the column.
func TestWhatIsWritten(t *testing.T) {
	db := testdb.Postgres(t)
	who := Actor{Viewer: model.Viewer{Name: "root"}, Address: netip.MustParseAddr("fe80::1%eth0"), Reason: strings.Repeat("é", 600)}
	if err := Write(t.Context(), db, Entry{Who: who, Action: Created, Kind: "site", Name: "S01"}); err != nil {
		t.Fatal(err)
	}
	l, err := List(t.Context(), db, Filter{})
	if err != nil || l.Total != 1 {
		t.Fatalf("%+v, %v", l, err)
	}
	if e := l.Items[0]; len([]rune(e.Reason)) != maxText || e.Address != "fe80::1" || e.By != "root" || e.Before != nil || e.At.Location().String() != "UTC" {
		t.Errorf("the entry is %+v", e)
	}
	if _, err := List(t.Context(), db, Filter{Cursor: "x"}); err == nil {
		t.Error("a made-up cursor is taken")
	}
}
