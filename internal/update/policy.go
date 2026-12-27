package update

import (
	"fmt"
	"slices"
	"strings"
)

// Marker in the notes of a release keeps the timer from it, and from every newer one: a person must be there.
const Marker = "manual-update-required"

// Request is what the person, or the timer, asks for.
type Request struct {
	Channel    string   // stable or prerelease
	Hold       *Version // never past this one, unless a person names a version
	Version    *Version // this one, also an older one. nil: the newest
	IfNewer    bool     // with Version or files: only when it is newer
	Yes        bool     // nobody reads the question
	Unattended bool     // the timer: it asks nothing, and the rules are strict
}

// skip says why a version is not installed, or "" to go on. named is a version that a person gave.
func (r Request) skip(target, current Version, named bool, failed []string, all []release) (status, why string) {
	switch {
	case r.Unattended && r.Hold != nil && target.Compare(*r.Hold) > 0:
		return Skipped, fmt.Sprintf("%s is past update.hold_version, %s", target, r.Hold)
	case !named && target.Compare(current) <= 0:
		return UpToDate, fmt.Sprintf("%s is installed, and the newest release that the options allow is %s", current, target)
	case (r.IfNewer || r.Unattended) && target.Compare(current) <= 0:
		return UpToDate, fmt.Sprintf("%s is installed, and %s is not newer", current, target)
	case !r.Unattended:
		return "", ""
	case slices.Contains(failed, target.String()):
		return Skipped, fmt.Sprintf("%s failed before, or somebody went back from it. The timer waits for a newer release. To install it: flo self-update", target)
	}
	// An update to the newest release also takes the steps of those between.
	for _, between := range all {
		if between.Version.Compare(current) > 0 && between.Version.Compare(target) <= 0 && strings.Contains(between.Notes, Marker) {
			return Skipped, fmt.Sprintf("the notes of %s ask for a person. Read them, then run: flo self-update", between.Version)
		}
	}
	return "", ""
}

// waiting says which newer release the channel or the hold keeps from this server, or "".
func (r Request) waiting(chosen release, all []release) string {
	top, _ := newest(all, "prerelease", nil)
	switch {
	case r.Version != nil || top.Version.Compare(chosen.Version) <= 0:
		return ""
	case r.Hold != nil && top.Version.Compare(*r.Hold) > 0:
		return fmt.Sprintf(". %s is there, and update.hold_version %s keeps flo from it", top.Version, r.Hold)
	}
	return fmt.Sprintf(". %s is there for a trial, and the channel %s leaves it out", top.Version, r.Channel)
}
