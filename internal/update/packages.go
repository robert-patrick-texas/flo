package update

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// keepPackages is how many releases beside the installed one stay on the disk, for the way back without a network.
const keepPackages = 2

const (
	packages = "packages"
	incoming = ".incoming" // what is not verified yet
)

// packageName is the name on GitHub too: a ~, which the package has in its version, would become a dot there.
func packageName(v Version) string { return "flo_" + v.String() + "_amd64.deb" }

// bring is the command that gives flo the package of a version without GitHub. flo keeps it for the way back.
func bring(version string) string {
	return "sudo flo self-update --file flo_" + version + "_amd64.deb --sums " + listFile + " --sig " + signatureFile
}

var packageFile = regexp.MustCompile(`^flo_(.+)_amd64\.deb$`)

// versionOf reads the version from the name of a package.
func versionOf(path string) (Version, error) {
	name := filepath.Base(path)
	if m := packageFile.FindStringSubmatch(name); m != nil {
		return ParseVersion(m[1])
	}
	return Version{}, fmt.Errorf("%s is not the name of a package of flo, such as flo_1.2.3_amd64.deb", name)
}

func (u *Updater) packageFolder(v Version) string {
	return filepath.Join(u.Folder, packages, v.String())
}

func filesIn(folder string, v Version) Files {
	return Files{filepath.Join(folder, packageName(v)), filepath.Join(folder, listFile), filepath.Join(folder, signatureFile)}
}

// take puts the files of a release where only root can change them, verifies them there, and only then gives them their
// place. So what was verified is what is installed.
func (u *Updater) take(ctx context.Context, v Version, fill func(to Files) error) (Files, error) {
	staging := filepath.Join(u.Folder, packages, incoming)
	if err := os.RemoveAll(staging); err != nil { // what a kill left
		return Files{}, err
	}
	if err := os.MkdirAll(staging, 0o755); err != nil {
		return Files{}, err
	}
	defer os.RemoveAll(staging)
	files := filesIn(staging, v)
	if err := fill(files); err != nil {
		return Files{}, err
	}
	if err := u.verify(ctx, files); err != nil {
		return Files{}, notTrusted{v, err}
	}
	place := u.packageFolder(v)
	if err := os.RemoveAll(place); err != nil {
		return Files{}, err
	}
	if err := os.Rename(staging, place); err != nil {
		return Files{}, err
	}
	u.Say(fmt.Sprintf("Verified the signature and the checksum of %s.", v))
	return filesIn(place, v), nil
}

// notTrusted is a release that failed the check of its signature or its checksum.
type notTrusted struct {
	version Version
	why     error
}

func (n notTrusted) Error() string {
	return fmt.Sprintf("flo does not install %s: %v", n.version, n.why)
}
func (n notTrusted) Unwrap() error { return n.why }

func (u *Updater) download(ctx context.Context, r release) (Files, error) {
	u.Say(fmt.Sprintf("Downloading %s.", r.Version))
	return u.take(ctx, r.Version, func(to Files) error {
		for _, f := range []struct {
			to    string
			limit int64
		}{{to.List, maxList}, {to.Signature, maxList}, {to.Package, maxPackage}} {
			if err := u.github.download(ctx, r, filepath.Base(f.to), f.to, f.limit); err != nil {
				return err
			}
		}
		return nil
	})
}

// copyIn takes files that a person has brought.
func (u *Updater) copyIn(ctx context.Context, v Version, from Files) (Files, error) {
	return u.take(ctx, v, func(to Files) error {
		for _, f := range []struct {
			from, to string
			limit    int64
		}{{from.List, to.List, maxList}, {from.Signature, to.Signature, maxList}, {from.Package, to.Package, maxPackage}} {
			in, err := os.Open(f.from)
			if err != nil {
				return err
			}
			err = writeNew(f.to, in, f.limit)
			_ = in.Close() // it was only read
			if err != nil {
				return err
			}
		}
		return nil
	})
}

// kept gives the package of a version for the way back: from the disk, verified again, or from GitHub.
func (u *Updater) kept(ctx context.Context, v Version, all []release) (Files, error) {
	files := filesIn(u.packageFolder(v), v)
	var damaged error
	if _, err := os.Stat(files.Package); err == nil {
		if damaged = u.verify(ctx, files); damaged == nil {
			return files, nil
		}
		u.Say(fmt.Sprintf("The package of %s on the disk cannot be used: %v", v, damaged))
	}
	files, err := u.again(ctx, v, all)
	if err != nil && damaged != nil {
		err = fmt.Errorf("%w. A good one cannot be downloaded: %w", damaged, err)
	}
	return files, err
}

// again downloads the package of an older release.
func (u *Updater) again(ctx context.Context, v Version, all []release) (Files, error) {
	i := slices.IndexFunc(all, func(r release) bool { return r.Version == v })
	if i >= 0 {
		return u.download(ctx, all[i])
	}
	r, err := u.github.tagged(ctx, v)
	if err != nil {
		return Files{}, err
	}
	return u.download(ctx, r)
}

// prunePackages keeps the installed release, the one that it replaced, and then the newest of those before it.
func (u *Updater) prunePackages(installed, replaced Version) error {
	entries, err := os.ReadDir(filepath.Join(u.Folder, packages))
	if err != nil {
		return err
	}
	var others []Version
	for _, e := range entries {
		v, err := ParseVersion(e.Name())
		if err != nil || strings.HasPrefix(e.Name(), "v") {
			continue
		}
		if v.Compare(installed) > 0 && v != replaced { // it failed, or somebody went back from it
			err = os.RemoveAll(u.packageFolder(v))
		} else if v != installed {
			others = append(others, v)
		}
		if err != nil {
			return err
		}
	}
	slices.SortFunc(others, func(a, b Version) int {
		if (a == replaced) != (b == replaced) {
			return map[bool]int{true: -1, false: 1}[a == replaced]
		}
		return b.Compare(a)
	})
	for _, v := range others[min(keepPackages, len(others)):] {
		if err := os.RemoveAll(u.packageFolder(v)); err != nil {
			return err
		}
	}
	return nil
}
