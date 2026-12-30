package update

import (
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// Nobody goes back by hand to a version that does not know the form of the data. An update that did not end, or that fails, still goes back.
func TestNoWayBackToAnOlderForm(t *testing.T) {
	last, first := "0.2.9", newForm.String()
	releases := func(breaks string) *host {
		h := newHost(t, last)
		h.release(last, "", "")
		h.release(first, "", breaks)
		return h
	}
	h := releases("")
	if out := h.update(Request{}); out.Status != Updated {
		t.Fatalf("%+v", out)
	}
	before, record, ran := h.data, h.record(), len(h.ran)
	out := h.rollback()
	older, err := ParseVersion(last)
	must(t, err)
	for _, out := range []Outcome{out, h.update(Request{Version: &older})} {
		if out.Status != Refused || out.To != last {
			t.Errorf("%+v", out)
		}
		h.wantIn(out.Message, "no way back from flo "+first+" to "+last, "Nothing was changed", "Stay with "+first, "flo backup")
	}
	h.wantVersion(first)
	if h.data != before || !reflect.DeepEqual(h.record(), record) || slices.ContainsFunc(h.ran[ran:], func(c string) bool { return strings.HasPrefix(c, "apt-get") || strings.Contains(c, "stop") }) {
		t.Errorf("something changed: %q, %+v\n%s", h.data, h.record(), strings.Join(h.ran[ran:], "\n"))
	}
	// The next version goes back to this one.
	h.release("0.3.1", "", "")
	if out := h.update(Request{}); out.Status != Updated {
		t.Fatalf("%+v", out)
	}
	if out := h.rollback(); out.Status != RolledBack {
		t.Errorf("%+v", out)
	}
	h.wantVersion(first)

	h = releases("health")
	if out := h.update(Request{Unattended: true}); out.Status != Failed {
		t.Errorf("%+v", out)
	}
	h.wantVersion(last)

	h = releases("")
	h.cut("systemctl start flo-api", func() { h.update(Request{}) })
	if h.version != first {
		t.Fatalf("flo %s is installed", h.version)
	}
	if out := h.rollback(); out.Status != RolledBack {
		t.Errorf("%+v", out)
	}
	h.wantVersion(last)
}

// TestTheWayBackFromAnUpdateThatFailedAndStayed: there was no package of the older version, so flo stays with the new one, and says how to go
// back. That way is open, also when the package that a person brings is refused at first. After an update that passed it is not.
func TestTheWayBackFromAnUpdateThatFailedAndStayed(t *testing.T) {
	last, first := "0.2.9", newForm.String()
	for _, breaks := range []string{"migration", ""} {
		h := newHost(t, last)
		h.release(first, "", breaks)
		if out := h.update(Request{}); (out.Status == Failed) != (breaks != "") || h.record().Unfinished {
			t.Fatalf("%+v", out)
		}
		h.wantVersion(first)
		h.release(last, "", "")
		var given []string
		for _, file := range []string{"flo_" + last + "_amd64.deb", listFile, signatureFile} {
			h.write("brought/"+file, string(h.files["/get/v"+last+"/"+file]))
			given = append(given, filepath.Join(h.dir, "brought", file))
		}
		h.write("brought/damaged", "no signature")
		if _, err := h.updater().InstallFiles(t.Context(), Request{}, Files{given[0], given[1], filepath.Join(h.dir, "brought/damaged")}); err != nil {
			t.Fatal(err)
		}
		out, err := h.updater().InstallFiles(t.Context(), Request{}, Files{given[0], given[1], given[2]})
		must(t, err)
		want, says, version := RolledBack, "--rollback", last
		if breaks == "" {
			want, says, version = Refused, "no way back", first
		}
		if out.Status != Refused || !strings.Contains(out.Message, says) {
			t.Errorf("%+v", out)
		}
		if out := h.rollback(); out.Status != want {
			t.Errorf("want %s: %+v", want, out)
		}
		h.wantVersion(version)
	}
}
