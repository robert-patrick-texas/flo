package update

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// GitHub is where the releases are.
const GitHub = "https://api.github.com"

// What is read has a limit, and what takes longer is given up.
const (
	maxAnswer  = 8 << 20
	maxPackage = 1 << 30
	maxList    = 1 << 20
	askLimit   = time.Minute
	loadLimit  = 30 * time.Minute
)

// release is one on GitHub.
type release struct {
	Version Version
	Preview bool
	Notes   string
	files   map[string]string // the address of each file
}

// github reads the releases of one repository. Nothing that it gives is trusted before the signature is checked.
type github struct {
	api, repository string
	http            *http.Client
	zone            *time.Location
}

var repositoryName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]*/[A-Za-z0-9._-]+$`)

var errNoRelease = errors.New("there is no such release")

// recent gives the 30 newest releases. A draft, and a tag that is no version, are left out.
func (g *github) recent(ctx context.Context) ([]release, error) {
	var items []item
	if err := g.ask(ctx, "/releases?per_page=30", &items); err != nil {
		return nil, err
	}
	var out []release
	for _, i := range items {
		if r, ok := i.release(); ok {
			out = append(out, r)
		}
	}
	return out, nil
}

// tagged gives one release, also an old one.
func (g *github) tagged(ctx context.Context, v Version) (release, error) {
	var i item
	if err := g.ask(ctx, "/releases/tags/"+v.Tag(), &i); err != nil {
		return release{}, fmt.Errorf("version %s: %w", v, err)
	}
	r, ok := i.release()
	if !ok || r.Version != v {
		return release{}, fmt.Errorf("version %s: %w", v, errNoRelease)
	}
	return r, nil
}

type item struct {
	Tag        string `json:"tag_name"`
	Draft      bool   `json:"draft"`
	Prerelease bool   `json:"prerelease"`
	Body       string `json:"body"`
	Assets     []struct {
		Name string `json:"name"`
		URL  string `json:"browser_download_url"`
	} `json:"assets"`
}

func (i item) release() (release, bool) {
	v, err := ParseVersion(i.Tag)
	if err != nil || i.Draft {
		return release{}, false
	}
	r := release{Version: v, Preview: i.Prerelease || v.candidate > 0, Notes: i.Body, files: map[string]string{}}
	for _, a := range i.Assets {
		if strings.HasPrefix(a.URL, "https://") {
			r.files[a.Name] = a.URL
		}
	}
	return r, true
}

func (g *github) ask(ctx context.Context, path string, out any) error {
	if !repositoryName.MatchString(g.repository) {
		return fmt.Errorf("the option update.repository is %q: write it as owner/name", g.repository)
	}
	ctx, stop := context.WithTimeout(ctx, askLimit)
	defer stop()
	resp, err := g.get(ctx, g.api+"/repos/"+g.repository+path, "application/vnd.github+json")
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusNotFound:
		return errNoRelease
	case resp.Header.Get("X-RateLimit-Remaining") == "0" && (resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusTooManyRequests):
		return fmt.Errorf("GitHub answers this address no more until %s: it counts the questions of all servers behind one address. Try again then, or install from files with --file", g.resets(resp))
	case resp.StatusCode != http.StatusOK:
		return fmt.Errorf("GitHub answered %s", resp.Status)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxAnswer+1))
	if err == nil && len(data) > maxAnswer {
		err = fmt.Errorf("it is larger than %d MB", maxAnswer>>20)
	}
	if err == nil {
		err = json.Unmarshal(data, out)
	}
	if err != nil {
		return fmt.Errorf("the answer of GitHub cannot be read: %w", err)
	}
	return nil
}

func (g *github) resets(resp *http.Response) string {
	at, err := strconv.ParseInt(resp.Header.Get("X-RateLimit-Reset"), 10, 64)
	if err != nil {
		return "about an hour from now"
	}
	return time.Unix(at, 0).In(g.zone).Format("15:04 MST")
}

func (g *github) get(ctx context.Context, url, accept string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", accept)
	req.Header.Set("User-Agent", "flo-self-update")
	resp, err := g.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("GitHub cannot be reached. Behind a proxy, set network.https_proxy, and network.ca_file for a company certificate: %w", err)
	}
	return resp, nil
}

// notOnGitHub is each character that GitHub replaces with a dot in the name of a file, such as the ~ of a candidate.
var notOnGitHub = regexp.MustCompile(`[^A-Za-z0-9._-]`)

// download writes one file of a release to a new file.
func (g *github) download(ctx context.Context, r release, name, to string, limit int64) error {
	url := r.files[name]
	if url == "" {
		url = r.files[notOnGitHub.ReplaceAllString(name, ".")]
	}
	if url == "" {
		return fmt.Errorf("release %s has no file %s", r.Version, name)
	}
	ctx, stop := context.WithTimeout(ctx, loadLimit)
	defer stop()
	resp, err := g.get(ctx, url, "application/octet-stream")
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s: GitHub answered %s", name, resp.Status)
	}
	return writeNew(to, resp.Body, limit)
}

// writeNew writes a file that is not there yet, and refuses more than limit bytes.
func writeNew(path string, from io.Reader, limit int64) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	n, err := io.Copy(f, io.LimitReader(from, limit+1))
	if err == nil && n > limit {
		err = fmt.Errorf("it is larger than %d MB", limit>>20)
	}
	if err = errors.Join(err, f.Sync(), f.Close()); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	return nil
}

// newest gives the newest release that the channel and the hold allow.
func newest(all []release, channel string, hold *Version) (release, bool) {
	allowed := slices.DeleteFunc(slices.Clone(all), func(r release) bool {
		return (channel == "stable" && r.Preview) || (hold != nil && r.Version.Compare(*hold) > 0)
	})
	if len(allowed) == 0 {
		return release{}, false
	}
	return slices.MaxFunc(allowed, func(a, b release) int { return a.Version.Compare(b.Version) }), true
}

// excerpt is the begin of the notes, for the end of an update.
func excerpt(notes string) string {
	var lines []string
	for line := range strings.Lines(notes) {
		if line = strings.TrimSpace(line); line != "" {
			lines = append(lines, line)
		}
	}
	if len(lines) > 12 {
		lines = append(lines[:12], "...")
	}
	return strings.Join(lines, "\n")
}
