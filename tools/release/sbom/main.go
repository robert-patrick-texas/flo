// Sbom lists what a built package of flo contains, in the form CycloneDX: the Go modules inside its programs, and the npm
// packages of its web pages. It reads the programs in the package itself, so that part says what is really there. For the
// pages it takes what npm needs without the tools. Some of that only builds them, so the list is too long and never short.
//
//	go run ./tools/release/sbom dist/flo_1.2.3_amd64.deb > dist/flo-sbom.cdx.json
package main

import (
	"archive/tar"
	"bytes"
	"cmp"
	"debug/buildinfo"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"strings"
	"time"
)

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "sbom: give the package, such as dist/flo_1.2.3_amd64.deb")
		os.Exit(2)
	}
	if err := write(os.Stdout, os.Args[1], "web/package-lock.json"); err != nil {
		fmt.Fprintln(os.Stderr, "sbom:", err)
		os.Exit(1)
	}
}

type bom struct {
	Format     string      `json:"bomFormat"`
	Spec       string      `json:"specVersion"`
	Version    int         `json:"version"`
	Metadata   metadata    `json:"metadata"`
	Components []component `json:"components"`
}

type metadata struct {
	Timestamp time.Time `json:"timestamp"`
	Component component `json:"component"`
}

type component struct {
	Type     string    `json:"type"`
	Ref      string    `json:"bom-ref"`
	Name     string    `json:"name"`
	Version  string    `json:"version"`
	Hashes   []hash    `json:"hashes,omitempty"`
	Licenses []license `json:"licenses,omitempty"`
	URL      string    `json:"purl"`
}

type hash struct {
	Algorithm string `json:"alg"`
	Content   string `json:"content"`
}

type license struct {
	Expression string `json:"expression"`
}

func write(out io.Writer, deb, lock string) error {
	version, err := exec.Command("dpkg-deb", "--field", deb, "Version").Output()
	if err != nil {
		return fmt.Errorf("%s cannot be read: %w", deb, err)
	}
	modules, built, err := goModules(deb)
	if err != nil {
		return err
	}
	packages, err := npmPackages(lock)
	if err != nil {
		return err
	}
	v := strings.ReplaceAll(strings.TrimSpace(string(version)), "~", "-")
	b := bom{Format: "CycloneDX", Spec: "1.6", Version: 1, Components: append(modules, packages...), Metadata: metadata{built, component{
		Type: "application", Name: "flo", Version: v, Licenses: []license{{"Apache-2.0"}}, URL: "pkg:github/robert-patrick-texas/flo@v" + v}}}
	b.Metadata.Component.Ref = b.Metadata.Component.URL
	slices.SortFunc(b.Components, func(a, b component) int { return cmp.Compare(a.URL, b.URL) })
	b.Components = slices.CompactFunc(b.Components, func(a, b component) bool { return a.URL == b.URL })
	e := json.NewEncoder(out)
	e.SetEscapeHTML(false)
	e.SetIndent("", "  ")
	return e.Encode(b)
}

// goModules reads what the Go compiler wrote into each program of the package, and when the package was made.
func goModules(deb string) (found []component, built time.Time, err error) {
	cmd := exec.Command("dpkg-deb", "--fsys-tarfile", deb)
	files, err := cmd.StdoutPipe()
	if err == nil {
		err = cmd.Start()
	}
	if err != nil {
		return nil, built, err
	}
	in := tar.NewReader(files)
	for {
		h, err := in.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, built, err
		}
		if h.ModTime.After(built) {
			built = h.ModTime.UTC()
		}
		if h.Typeflag != tar.TypeReg || !strings.HasPrefix(h.Name, "./opt/flo/bin/") {
			continue
		}
		program, err := io.ReadAll(in)
		if err != nil {
			return nil, built, err
		}
		info, err := buildinfo.Read(bytes.NewReader(program))
		if err != nil {
			return nil, built, fmt.Errorf("%s says nothing of its modules: %w", h.Name, err)
		}
		found = append(found, golang("std", strings.TrimPrefix(info.GoVersion, "go")))
		for _, m := range info.Deps {
			if m.Replace != nil {
				m = m.Replace
			}
			found = append(found, golang(m.Path, m.Version))
		}
	}
	if err := cmd.Wait(); err != nil {
		return nil, built, err
	}
	if len(found) == 0 {
		return nil, built, fmt.Errorf("%s has no program in /opt/flo/bin", deb)
	}
	return found, built, nil
}

func golang(path, version string) component {
	url := "pkg:golang/" + path + "@" + version
	return component{Type: "library", Ref: url, Name: path, Version: version, URL: url}
}

// inPages are packages that npm counts as tools, because a script or the build takes files out of them: the font and the
// map. Those files are in the pages.
var inPages = []string{"@fontsource-variable/overpass", "us-atlas"}

// npmPackages reads the lock file: what is no tool goes into the pages.
func npmPackages(lock string) (found []component, err error) {
	data, err := os.ReadFile(lock)
	if err != nil {
		return nil, err
	}
	var l struct {
		Packages map[string]struct {
			Version, License, Integrity string
			Dev, Optional               bool
		}
	}
	if err := json.Unmarshal(data, &l); err != nil {
		return nil, fmt.Errorf("%s: %w", lock, err)
	}
	for path, p := range l.Packages {
		_, name, _ := strings.Cut("/"+path, "/node_modules/")
		if i := strings.LastIndex(name, "/node_modules/"); i >= 0 { // a package inside another
			name = name[i+len("/node_modules/"):]
		}
		if name == "" || p.Optional || p.Dev && !slices.Contains(inPages, name) {
			continue
		}
		url := "pkg:npm/" + strings.Replace(name, "@", "%40", 1) + "@" + p.Version
		c := component{Type: "library", Ref: url, Name: name, Version: p.Version, URL: url}
		if p.License != "" {
			c.Licenses = []license{{p.License}}
		}
		if sum, ok := strings.CutPrefix(p.Integrity, "sha512-"); ok {
			raw, err := base64.StdEncoding.DecodeString(sum)
			if err != nil {
				return nil, fmt.Errorf("%s: the checksum of %s: %w", lock, name, err)
			}
			c.Hashes = []hash{{"SHA-512", hex.EncodeToString(raw)}}
		}
		found = append(found, c)
	}
	return found, nil
}
