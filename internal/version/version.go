// Package version exposes Edition's release version and optional build commit.
package version

import "strings"

// Version is the current release version, overridable at build time via -ldflags.
var Version = "2026.12.07"

// Commit is an optional short Git SHA injected at build time via -ldflags.
var Commit = ""

// Format normalizes a version string with a single leading "v" and appends an
// optional short commit SHA in parentheses.
func Format(ver, commit string) string {
	v := strings.TrimSpace(ver)
	if v == "" {
		v = "dev"
	}
	if !strings.HasPrefix(v, "v") {
		v = "v" + v
	}
	c := strings.TrimSpace(commit)
	if c != "" {
		return v + " (" + c + ")"
	}
	return v
}

// String returns the formatted release version for CLI display.
func String() string {
	return Format(Version, Commit)
}
