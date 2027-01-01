package main

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The package of this test holds a real program: a small one that is built for it.
func TestTheListOfAPackage(t *testing.T) {
	for _, tool := range []string{"dpkg-deb", "go"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip("needs " + tool)
		}
	}
	_ = os.Getenv("FLO_TEST_NOW") // never from Go's cache: see the Makefile
	dir := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		if out, err := exec.Command(args[0], args[1:]...).CombinedOutput(); err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
	}
	for _, d := range []string{"p/DEBIAN", "p/opt/flo/bin"} {
		if err := os.MkdirAll(filepath.Join(dir, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	control := "Package: flo\nVersion: 1.2.3~rc.1\nArchitecture: amd64\nMaintainer: Example <admin@example.com>\nDescription: test\n"
	if err := os.WriteFile(filepath.Join(dir, "p/DEBIAN/control"), []byte(control), 0o644); err != nil {
		t.Fatal(err)
	}
	run("go", "build", "-o", filepath.Join(dir, "p/opt/flo/bin/configdocs"), "../../configdocs")
	run("dpkg-deb", "--build", "--root-owner-group", filepath.Join(dir, "p"), filepath.Join(dir, "flo.deb"))

	var out bytes.Buffer
	if err := write(&out, filepath.Join(dir, "flo.deb"), "../../../web/package-lock.json"); err != nil {
		t.Fatal(err)
	}
	var b bom
	if err := json.Unmarshal(out.Bytes(), &b); err != nil {
		t.Fatal(err)
	}
	if b.Metadata.Component.Version != "1.2.3-rc.1" || b.Metadata.Timestamp.IsZero() {
		t.Errorf("the head is %+v", b.Metadata)
	}
	has := func(begin string) bool {
		return slices.ContainsFunc(b.Components, func(c component) bool { return strings.HasPrefix(c.URL, begin) })
	}
	for _, want := range []string{"pkg:golang/std@1.", "pkg:golang/github.com/pelletier/go-toml/v2@v2.", "pkg:npm/svelte@", "pkg:npm/%40sveltejs/kit@", "pkg:npm/us-atlas@"} {
		if !has(want) {
			t.Errorf("%s is missing", want)
		}
	}
	for _, tool := range []string{"pkg:npm/vitest@", "pkg:npm/eslint@", "pkg:golang/github.com/jackc/pgx"} {
		if has(tool) {
			t.Errorf("%s is on the list, and is not in the package", tool)
		}
	}
	for _, c := range b.Components {
		if c.Version == "" || strings.HasPrefix(c.URL, "pkg:npm/") && (len(c.Licenses) == 0 || len(c.Hashes) == 0) {
			t.Errorf("not whole: %+v", c)
		}
	}
	if err := write(&out, filepath.Join(dir, "missing.deb"), "../../../web/package-lock.json"); err == nil {
		t.Error("a package that is not there gives a list")
	}
}
