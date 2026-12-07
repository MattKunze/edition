package version

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestVersionMatchesRepoFiles(t *testing.T) {
	root := filepath.Join("..", "..")

	raw, err := os.ReadFile(filepath.Join(root, "VERSION"))
	if err != nil {
		t.Fatalf("read VERSION: %v", err)
	}
	want := strings.TrimSpace(string(raw))
	if want == "" {
		t.Fatal("VERSION file is empty")
	}
	if Version != want {
		t.Fatalf("version.Version = %q, want %q from VERSION", Version, want)
	}

	var pkg struct {
		Version string `json:"version"`
	}
	pkgBytes, err := os.ReadFile(filepath.Join(root, "web", "package.json"))
	if err != nil {
		t.Fatalf("read web/package.json: %v", err)
	}
	if err := json.Unmarshal(pkgBytes, &pkg); err != nil {
		t.Fatalf("parse web/package.json: %v", err)
	}
	if pkg.Version != want {
		t.Fatalf("web/package.json version = %q, want %q", pkg.Version, want)
	}

	var lock struct {
		Version  string `json:"version"`
		Packages map[string]struct {
			Version string `json:"version"`
		} `json:"packages"`
	}
	lockBytes, err := os.ReadFile(filepath.Join(root, "web", "package-lock.json"))
	if err != nil {
		t.Fatalf("read web/package-lock.json: %v", err)
	}
	if err := json.Unmarshal(lockBytes, &lock); err != nil {
		t.Fatalf("parse web/package-lock.json: %v", err)
	}
	if lock.Version != want || lock.Packages[""].Version != want {
		t.Fatalf("web/package-lock.json version = (%q, %q), want %q", lock.Version, lock.Packages[""].Version, want)
	}
}

func TestFormatVersionString(t *testing.T) {
	if got := Format("2026.12.07", ""); got != "v2026.12.07" {
		t.Fatalf("Format(no commit) = %q, want %q", got, "v2026.12.07")
	}
	if got := Format("v2026.12.07", "abc1234"); got != "v2026.12.07 (abc1234)" {
		t.Fatalf("Format(v-prefixed + commit) = %q, want %q", got, "v2026.12.07 (abc1234)")
	}
	if got := Format("", ""); got != "vdev" {
		t.Fatalf("Format(empty) = %q, want %q", got, "vdev")
	}
}
