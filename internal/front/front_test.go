package front

import (
	"strings"
	"testing"
)

const built = `<link rel="icon" href="/favicon.svg"><script src="/themes/theme.js" data-key="flo.theme"></script>
<link href="/_app/immutable/entry/start.js" rel="modulepreload"><a href="#content">
<script>
	{
		__sveltekit_x = {
			base: "",
			version: "dev"
		};
		import("/_app/immutable/entry/start.js").then(async () => await import("/_app/immutable/entry/app.js"));
	}
</script>`

func TestBelow(t *testing.T) {
	if got := string(Below([]byte(built), "")); got != built {
		t.Errorf("at the root the page changed: %s", got)
	}
	got := string(Below([]byte(built), "/tools/flo"))
	for _, want := range []string{`href="/tools/flo/favicon.svg"`, `src="/tools/flo/themes/theme.js"`, `href="/tools/flo/_app/immutable/entry/start.js"`, `import("/tools/flo/_app/immutable/entry/start.js")`,
		`import("/tools/flo/_app/immutable/entry/app.js")`, `base: "/tools/flo",`, `href="#content"`} {
		if !strings.Contains(got, want) {
			t.Errorf("%s is missing in %s", want, got)
		}
	}
	if strings.Contains(got, `"/_app`) || strings.Contains(got, `"/themes`) {
		t.Errorf("an address stays at the root: %s", got)
	}
	a, b := Hashes([]byte(built)), Hashes([]byte(got))
	if len(a) != 1 || len(b) != 1 || a[0] == b[0] {
		t.Errorf("the scripts are %v and %v, want one each, and not the same", a, b)
	}
}

// TestPath: the text goes into a script of the page.
func TestPath(t *testing.T) {
	for header, want := range map[string]string{
		"": "", "/": "", "/flo": "/flo", "/flo/": "/flo", " /tools/flo-2.x_y~z ": "/tools/flo-2.x_y~z",
		"flo": "", "//example.net": "", "/flo//x": "", "/../x": "", "/flo/..": "", `/flo"`: "", "/flo'": "", "/flo<script>": "", "/flo\n/x": "", "/a b": "", "/flo, /other": "", `/$1`: "", `/a\u0022`: "",
		"/" + strings.Repeat("a", 65): "", strings.Repeat("/a", 9): "",
	} {
		if got := Path(header); got != want {
			t.Errorf("%q is %q, want %q", header, got, want)
		}
	}
}
