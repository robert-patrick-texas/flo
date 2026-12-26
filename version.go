// Package flo holds what every program of flo shares: the version.
package flo

import (
	_ "embed"
	"fmt"
	"runtime/debug"
	"strings"
)

//go:embed VERSION
var version string

// Version is the content of the file VERSION, the only place with the number.
func Version() string { return strings.TrimSpace(version) }

// VersionLine is what each program prints for --version, such as "flod 0.1.0 (1a2b3c4, go1.27.5)".
func VersionLine(program string) string {
	commit, goVersion := "no commit", "go"
	if info, ok := debug.ReadBuildInfo(); ok {
		goVersion = info.GoVersion
		for _, s := range info.Settings {
			if s.Key == "vcs.revision" && len(s.Value) >= 7 {
				commit = s.Value[:7]
			}
		}
	}
	return fmt.Sprintf("%s %s (%s, %s)", program, Version(), commit, goVersion)
}
