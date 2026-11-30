package site_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os/exec"
	"strings"
	"testing"

	"golang.org/x/net/html"
)

// Exercise the shipped pages under a project prefix: a link that happens to
// work at localhost's root can strand a reader or agent on a project site.
func TestPublishedReadingAndInstallPaths(t *testing.T) {
	out := t.TempDir()
	cmd := exec.Command("go", "run", "./cmd/edition-site", "-out", out)
	cmd.Dir = ".."
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build the public site: %v\n%s", err, output)
	}
	mux := http.NewServeMux()
	mux.Handle("/edition/", http.StripPrefix("/edition/", http.FileServer(http.Dir(out))))
	server := httptest.NewServer(mux)
	defer server.Close()

	for _, page := range []string{"/edition/", "/edition/setup/"} {
		t.Run(page, func(t *testing.T) {
			res, err := http.Get(server.URL + page)
			if err != nil {
				t.Fatal(err)
			}
			defer res.Body.Close()
			doc, err := html.Parse(res.Body)
			if err != nil {
				t.Fatal(err)
			}
			ids := map[string]bool{}
			links := map[string]bool{}
			var fragments []string
			h1 := 0
			for node := range doc.Descendants() {
				if node.Type != html.ElementNode {
					continue
				}
				if node.Data == "h1" {
					h1++
				}
				if node.Data == "script" {
					t.Error("the public reading and installation paths must work without scripts")
				}
				if node.Data == "img" && attr(node, "alt") == "" {
					t.Errorf("image lacks an alternative: %s", attr(node, "src"))
				}
				if id := attr(node, "id"); id != "" {
					if ids[id] {
						t.Errorf("duplicate id %q", id)
					}
					ids[id] = true
				}
				for _, key := range []string{"href", "src"} {
					raw := attr(node, key)
					if raw == "" {
						continue
					}
					u, err := res.Request.URL.Parse(raw)
					if err != nil {
						t.Fatalf("invalid URL %q: %v", raw, err)
					}
					if u.Host != res.Request.URL.Host {
						continue
					}
					if u.Path == page && u.Fragment != "" {
						fragments = append(fragments, u.Fragment)
					}
					if node.Data == "a" {
						links[u.Path] = true
					}
					checkResource(t, u)
				}
			}
			if h1 != 1 {
				t.Errorf("expected one page title, got %d", h1)
			}
			for _, id := range fragments {
				if !ids[id] {
					t.Errorf("link to missing section #%s", id)
				}
			}
			want := []string{"/edition/llms.txt"}
			if page == "/edition/" {
				want = append(want, "/edition/setup/")
				for _, name := range []string{"desktop", "reader-open", "custom-topics", "manage-feeds", "saved", "mobile"} {
					want = append(want, "/edition/media/edition-"+name+".png")
				}
			} else {
				want = append(want, "/edition/", "/edition/docs/setup.md")
			}
			for _, path := range want {
				if !links[path] {
					t.Errorf("no link to %s", path)
				}
			}
		})
	}
	t.Run("agent runbook", func(t *testing.T) {
		res, err := http.Get(server.URL + "/edition/llms.txt")
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		body, err := io.ReadAll(res.Body)
		if err != nil {
			t.Fatal(err)
		}
		for _, step := range []string{"git clone https://github.com/obra/edition.git", "127.0.0.1:${EDITION_PORT:-8080}:8080", "up -d --build", "/api/health", "(docs/setup.md)"} {
			if !strings.Contains(string(body), step) {
				t.Errorf("published agent runbook missing %q", step)
			}
		}
	})
}

func attr(node *html.Node, key string) string {
	for _, a := range node.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}

func checkResource(t *testing.T, u *url.URL) {
	t.Helper()
	res, err := http.Head(u.String())
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Errorf("%s returned %s", u.RequestURI(), res.Status)
	}
	if strings.HasSuffix(u.Path, "/llms.txt") && !strings.HasPrefix(res.Header.Get("Content-Type"), "text/plain") {
		t.Errorf("%s is not a plain-text agent guide", u.Path)
	}
}
