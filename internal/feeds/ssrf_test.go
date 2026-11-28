package feeds

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestSafeHTTPClientBlocksSSRFAndRedirects(t *testing.T) {
	t.Run("blocks IPv4 loopback", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
		}))
		defer srv.Close()

		client := NewSafeHTTPClient(2*time.Second, false)
		defer client.CloseIdleConnections()

		res, err := client.Get(srv.URL)
		if res != nil {
			res.Body.Close()
		}
		if err == nil {
			t.Fatalf("GET %s succeeded, want a blocked error", srv.URL)
		}
		if !strings.Contains(err.Error(), "blocked") {
			t.Fatalf("GET %s error = %v, want an error containing %q", srv.URL, err, "blocked")
		}
	})

	t.Run("blocks IPv6 loopback", func(t *testing.T) {
		ln, err := net.Listen("tcp6", "[::1]:0")
		if err != nil {
			t.Skipf("IPv6 loopback is unavailable: %v", err)
		}
		srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
		}))
		srv.Listener.Close()
		srv.Listener = ln
		srv.Start()
		defer srv.Close()

		client := NewSafeHTTPClient(2*time.Second, false)
		defer client.CloseIdleConnections()

		res, err := client.Get(srv.URL)
		if res != nil {
			res.Body.Close()
		}
		if err == nil {
			t.Fatalf("GET %s succeeded, want a blocked error", srv.URL)
		}
		if !strings.Contains(err.Error(), "blocked") {
			t.Fatalf("GET %s error = %v, want an error containing %q", srv.URL, err, "blocked")
		}
	})

	t.Run("blocks cloud metadata address", func(t *testing.T) {
		client := NewSafeHTTPClient(2*time.Second, false)
		defer client.CloseIdleConnections()

		res, err := client.Get("http://169.254.169.254/")
		if res != nil {
			res.Body.Close()
		}
		if err == nil {
			t.Fatal("GET http://169.254.169.254/ succeeded, want a blocked error")
		}
		if !strings.Contains(err.Error(), "blocked") {
			t.Fatalf("GET http://169.254.169.254/ error = %v, want an error containing %q", err, "blocked")
		}
	})

	t.Run("blocks redirect to loopback before dialing", func(t *testing.T) {
		var srv *httptest.Server
		srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/target" {
				w.WriteHeader(http.StatusOK)
				return
			}
			port := srv.Listener.Addr().(*net.TCPAddr).Port
			http.Redirect(w, r, "http://127.0.0.1:"+strconv.Itoa(port)+"/target", http.StatusFound)
		}))
		defer srv.Close()

		client := NewSafeHTTPClient(2*time.Second, false)
		defer client.CloseIdleConnections()
		tr := client.Transport.(*http.Transport)
		localAddr := srv.Listener.Addr().String()
		tr.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, network, localAddr)
		}

		port := srv.Listener.Addr().(*net.TCPAddr).Port
		startURL := "http://public.example:" + strconv.Itoa(port) + "/"
		res, err := client.Get(startURL)
		if res != nil {
			res.Body.Close()
		}
		if err == nil {
			t.Fatalf("GET %s succeeded, want a blocked redirect error", startURL)
		}
		if !strings.Contains(err.Error(), "blocked") {
			t.Fatalf("GET %s error = %v, want an error containing %q", startURL, err, "blocked")
		}
	})

	t.Run("allows loopback when private addresses are allowed", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
		}))
		defer srv.Close()

		client := NewSafeHTTPClient(2*time.Second, true)
		defer client.CloseIdleConnections()

		res, err := client.Get(srv.URL)
		if err != nil {
			t.Fatalf("GET %s with allowPrivate=true: %v", srv.URL, err)
		}
		defer res.Body.Close()
		if res.StatusCode != http.StatusOK {
			t.Fatalf("GET %s status = %d, want %d", srv.URL, res.StatusCode, http.StatusOK)
		}
	})
}
