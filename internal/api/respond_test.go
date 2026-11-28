package api_test

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/fstest"

	"github.com/obra/edition/internal/api"
)

func TestSPAHandlerPWACacheAndContentHeaders(t *testing.T) {
	spa := api.SPAHandler(fstest.MapFS{
		"index.html":           &fstest.MapFile{Data: []byte("<!doctype html>")},
		"sw.js":                &fstest.MapFile{Data: []byte("self.addEventListener('fetch',()=>{});")},
		"manifest.webmanifest": &fstest.MapFile{Data: []byte(`{"name":"Edition"}`)},
		"assets/app-123.js":    &fstest.MapFile{Data: []byte("console.log('ok')")},
	})

	cases := []struct {
		path      string
		wantCache string
		wantType  string
	}{
		{path: "/", wantCache: "no-cache"},
		{path: "/sw.js", wantCache: "no-cache"},
		{path: "/manifest.webmanifest", wantCache: "no-cache", wantType: "application/manifest+json"},
		{path: "/assets/app-123.js", wantCache: "public, max-age=31536000, immutable"},
	}

	for _, tc := range cases {
		t.Run(tc.path, func(t *testing.T) {
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodGet, tc.path, nil)
			spa.ServeHTTP(rec, req)
			if rec.Code != http.StatusOK {
				t.Fatalf("GET %s status = %d, want 200", tc.path, rec.Code)
			}
			if got := rec.Header().Get("Cache-Control"); got != tc.wantCache {
				t.Errorf("GET %s Cache-Control = %q, want %q", tc.path, got, tc.wantCache)
			}
			if tc.wantType != "" {
				if got := rec.Header().Get("Content-Type"); got != tc.wantType {
					t.Errorf("GET %s Content-Type = %q, want %q", tc.path, got, tc.wantType)
				}
			}
		})
	}
}
