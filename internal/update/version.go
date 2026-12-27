package update

import (
	"cmp"
	"fmt"
	"regexp"
	"strconv"
)

// Version is that of a release: 1.2.3, or 1.2.3-rc.4 for a candidate, which is older than 1.2.3.
type Version struct {
	major, minor, patch int
	candidate           int // 0: a finished release
}

// The package has ~rc. for -rc., because that sorts before the finished release there. GitHub makes .rc. of it in the
// name of a file.
var versionText = regexp.MustCompile(`^v?(\d{1,6})\.(\d{1,6})\.(\d{1,6})(?:[-~.]rc\.([1-9]\d{0,5}))?$`)

// ParseVersion reads a version, a tag such as v1.2.3, or the version of a package.
func ParseVersion(text string) (Version, error) {
	m := versionText.FindStringSubmatch(text)
	if m == nil {
		return Version{}, fmt.Errorf("%q is not a version such as 1.2.3 or 1.2.3-rc.1", text)
	}
	n := func(i int) int { n, _ := strconv.Atoi(m[i]); return n } // digits, or "" for no candidate
	return Version{n(1), n(2), n(3), n(4)}, nil
}

func (v Version) String() string { return v.text("-rc.") }

// Package is the version as the package has it.
func (v Version) Package() string { return v.text("~rc.") }

// Tag is the name of the release in git.
func (v Version) Tag() string { return "v" + v.String() }

func (v Version) text(rc string) string {
	s := fmt.Sprintf("%d.%d.%d", v.major, v.minor, v.patch)
	if v.candidate > 0 {
		s += rc + strconv.Itoa(v.candidate)
	}
	return s
}

// Compare gives -1 when v is older than w, 0 when they are the same, and 1 when v is newer.
func (v Version) Compare(w Version) int {
	last := func(v Version) int { // a finished release comes after its candidates
		if v.candidate == 0 {
			return 1 << 30
		}
		return v.candidate
	}
	return cmp.Or(cmp.Compare(v.major, w.major), cmp.Compare(v.minor, w.minor), cmp.Compare(v.patch, w.patch), cmp.Compare(last(v), last(w)))
}
