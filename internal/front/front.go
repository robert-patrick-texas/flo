// Package front fits the one front page of the web app to where it stands: at the root of an address, or below a path of a site
// that has other things too, such as https://example.com/flo/. And it makes the content policy of the page.
package front

import (
	"crypto/sha256"
	"encoding/base64"
	"regexp"
	"strings"
)

// Header is where a proxy says the path. It takes the path off before it sends the request on.
const Header = "X-Forwarded-Prefix"

var (
	// The path goes into a script of the page, so nothing fits that could end a text or a tag there.
	path = regexp.MustCompile(`^(/[A-Za-z0-9][A-Za-z0-9._~-]{0,63}){1,8}$`)
	// What the build writes: the addresses in the tags, those that the script loads, and the root itself.
	address = regexp.MustCompile(`((?:href|src)="|import\(")/`)
	root    = regexp.MustCompile(`\bbase: ""`)
	inline  = regexp.MustCompile(`(?s)<script>(.*?)</script>`)
)

// Path reads the header. "": the root, also when the text is no path.
func Path(header string) string {
	if p := strings.TrimRight(strings.TrimSpace(header), "/"); path.MatchString(p) {
		return p
	}
	return ""
}

// Below gives the page for the path. All else of the app finds its files from there, and asks the page for the path.
func Below(page []byte, path string) []byte {
	if path == "" {
		return page
	}
	page = address.ReplaceAll(page, []byte("${1}"+path+"/"))
	return root.ReplaceAll(page, []byte(`base: "`+path+`"`))
}

// Hashes names the scripts that stand in the page, as a content policy wants them.
func Hashes(page []byte) (all []string) {
	for _, m := range inline.FindAllSubmatch(page, -1) {
		sum := sha256.Sum256(m[1])
		all = append(all, "sha256-"+base64.StdEncoding.EncodeToString(sum[:]))
	}
	return all
}

// Policy lets a page load only what flo itself gives, and run only its own scripts. hashes are those of the scripts that
// stand in the front page. web/e2e/open.ts tests the pages with the same policy.
func Policy(hashes []string) string {
	scripts := "script-src 'self'"
	for _, h := range hashes {
		scripts += " '" + h + "'"
	}
	return strings.Join([]string{"default-src 'self'", scripts, "style-src 'self'", "img-src 'self' data:", "font-src 'self'", "connect-src 'self'", "object-src 'none'",
		"base-uri 'none'", "form-action 'self'", "frame-ancestors 'none'"}, "; ")
}
