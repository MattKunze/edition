package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestRateLimiterSlidingWindow(t *testing.T) {
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	limiter := NewRateLimiter(3, time.Minute, WithClock(func() time.Time { return now }))

	for i := 0; i < 3; i++ {
		allowed, _ := limiter.Allow("client")
		if !allowed {
			t.Fatalf("attempt %d denied, want allowed", i+1)
		}
	}

	allowed, retry := limiter.Allow("client")
	if allowed {
		t.Fatal("fourth attempt allowed, want denied")
	}
	if retry != time.Minute {
		t.Fatalf("retryAfter = %v, want %v", retry, time.Minute)
	}

	// A denied attempt does not count toward the window, so the oldest
	// recorded attempt continues to govern the retry delay.
	now = now.Add(20 * time.Second)
	allowed, retry = limiter.Allow("client")
	if allowed {
		t.Fatal("attempt at +20s allowed, want denied")
	}
	if retry != 40*time.Second {
		t.Fatalf("retryAfter = %v, want %v", retry, 40*time.Second)
	}

	// Partially expired hits are dropped individually rather than all at once.
	now = now.Add(41 * time.Second) // +61s: every original hit has expired.
	allowed, _ = limiter.Allow("client")
	if !allowed {
		t.Fatal("attempt after the window allowed = false, want true")
	}

	// The sliding window keeps the hit from +61s onward.
	now = now.Add(30 * time.Second)
	for i := 0; i < 2; i++ {
		if allowed, _ := limiter.Allow("client"); !allowed {
			t.Fatalf("refill attempt %d denied", i+1)
		}
	}
	allowed, retry = limiter.Allow("client")
	if allowed || retry != 30*time.Second {
		t.Fatalf("allowed/retryAfter = %v/%v, want false/%v", allowed, retry, 30*time.Second)
	}
}

func TestRateLimiterPartialExpiry(t *testing.T) {
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	limiter := NewRateLimiter(3, time.Minute, WithClock(func() time.Time { return now }))

	for i := 0; i < 3; i++ {
		limiter.Allow("client")
		now = now.Add(10 * time.Second)
	}

	// At +30s all three hits are inside [now-1m, now].
	if allowed, _ := limiter.Allow("client"); allowed {
		t.Fatal("attempt at +30s allowed, want denied")
	}

	// At +61s the hit at 0s has expired but the hits at 10s and 20s remain.
	now = time.Date(2026, 12, 1, 12, 1, 1, 0, time.UTC)
	if allowed, _ := limiter.Allow("client"); !allowed {
		t.Fatal("attempt at +61s denied, want allowed once one hit expired")
	}
	allowed, retry := limiter.Allow("client")
	if allowed {
		t.Fatal("attempt at +61s after refill allowed, want denied")
	}
	if retry != 9*time.Second {
		t.Fatalf("retryAfter = %v, want %v", retry, 9*time.Second)
	}
}

func TestRateLimiterRetryAfterRoundsUp(t *testing.T) {
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	limiter := NewRateLimiter(1, 1500*time.Millisecond, WithClock(func() time.Time { return now }))

	if allowed, _ := limiter.Allow("client"); !allowed {
		t.Fatal("first attempt denied, want allowed")
	}
	allowed, retry := limiter.Allow("client")
	if allowed || retry != 2*time.Second {
		t.Fatalf("allowed/retryAfter = %v/%v, want false/%v", allowed, retry, 2*time.Second)
	}

	now = now.Add(750 * time.Millisecond)
	allowed, retry = limiter.Allow("client")
	if allowed || retry != time.Second {
		t.Fatalf("sub-second remainder allowed/retryAfter = %v/%v, want false/%v", allowed, retry, time.Second)
	}
}

func TestRateLimiterKeysAreIndependent(t *testing.T) {
	limiter := NewRateLimiter(1, time.Minute)
	if allowed, _ := limiter.Allow("a"); !allowed {
		t.Fatal("first key denied")
	}
	if allowed, _ := limiter.Allow("a"); allowed {
		t.Fatal("second attempt for same key allowed")
	}
	if allowed, _ := limiter.Allow("b"); !allowed {
		t.Fatal("second key denied, want independent bucket")
	}
}

func TestRateLimiterConcurrentAccess(t *testing.T) {
	const (
		limit      = 7
		goroutines = 100
	)
	limiter := NewRateLimiter(limit, time.Minute, WithClock(func() time.Time {
		return time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	}))

	var allowedCount atomic.Int64
	var deniedCount atomic.Int64
	var wg sync.WaitGroup
	for i := 0; i < goroutines; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			allowed, retry := limiter.Allow("shared")
			if allowed {
				allowedCount.Add(1)
				return
			}
			if retry < time.Second {
				t.Errorf("retryAfter = %v, want at least 1s", retry)
			}
			deniedCount.Add(1)
		}()
	}
	wg.Wait()

	if got := allowedCount.Load(); got != limit {
		t.Fatalf("allowed = %d, want exactly %d", got, limit)
	}
	if got := deniedCount.Load(); got != goroutines-limit {
		t.Fatalf("denied = %d, want %d", got, goroutines-limit)
	}

	var wg2 sync.WaitGroup
	for i := 0; i < goroutines; i++ {
		wg2.Add(1)
		go func(i int) {
			defer wg2.Done()
			if allowed, _ := limiter.Allow(string(rune('a' + i%26))); !allowed {
				t.Errorf("independent key %d denied", i)
			}
		}(i)
	}
	wg2.Wait()
}

func TestRateLimiterPrunesExpiredKeys(t *testing.T) {
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	limiter := NewRateLimiter(1, time.Minute, WithClock(func() time.Time { return now }))

	for i := 0; i <= defaultRateLimiterMaxKeys; i++ {
		key := string(rune(i)) + "-key"
		if allowed, _ := limiter.Allow(key); !allowed {
			t.Fatalf("key %d denied", i)
		}
		if i == defaultRateLimiterMaxKeys {
			if _, ok := limiter.hits[key]; !ok {
				t.Fatal("current key was evicted by its own prune")
			}
		}
	}
	if got := len(limiter.hits); got != defaultRateLimiterMaxKeys {
		t.Fatalf("tracked keys = %d, want hard bound %d", got, defaultRateLimiterMaxKeys)
	}

	now = now.Add(2 * time.Minute)
	if allowed, _ := limiter.Allow("fresh"); !allowed {
		t.Fatal("fresh key denied")
	}
	if got := len(limiter.hits); got != 1 {
		t.Fatalf("tracked keys after prune = %d, want 1", got)
	}
	if _, ok := limiter.hits["fresh"]; !ok {
		t.Fatal("fresh key missing after prune")
	}
}

func TestRateLimitClientIP(t *testing.T) {
	tests := []struct {
		name       string
		remoteAddr string
		xff        string
		want       string
	}{
		{
			name:       "loopback parses from the right",
			remoteAddr: "127.0.0.1:54321",
			xff:        "203.0.113.7, 10.1.2.3",
			want:       "10.1.2.3",
		},
		{
			name:       "ipv6 loopback trusts forwarded for",
			remoteAddr: "[::1]:54321",
			xff:        "198.51.100.9",
			want:       "198.51.100.9",
		},
		{
			name:       "docker bridge gateway trusts forwarded for",
			remoteAddr: "172.17.0.1:41234",
			xff:        "203.0.113.50",
			want:       "203.0.113.50",
		},
		{
			name:       "RFC1918 LAN peer ignores forwarded for",
			remoteAddr: "10.0.0.5:1234",
			xff:        "203.0.113.51, 10.0.0.5",
			want:       "10.0.0.5",
		},
		{
			name:       "192.168 LAN peer cannot spoof forwarded for",
			remoteAddr: "192.168.1.50:5555",
			xff:        "1.2.3.4",
			want:       "192.168.1.50",
		},
		{
			name:       "ten dot LAN peer cannot spoof forwarded for",
			remoteAddr: "10.1.2.3:5555",
			xff:        "1.2.3.4",
			want:       "10.1.2.3",
		},
		{
			name:       "docker bridge extracts right-most untrusted hop",
			remoteAddr: "172.17.0.1:41234",
			xff:        "1.2.3.4, 100.64.0.9",
			want:       "100.64.0.9",
		},
		{
			name:       "loopback skips trailing trusted proxy hop",
			remoteAddr: "127.0.0.1:1234",
			xff:        "100.64.0.9, 127.0.0.1",
			want:       "100.64.0.9",
		},
		{
			name:       "docker bridge skips trailing docker hop",
			remoteAddr: "172.17.0.1:1234",
			xff:        "100.64.0.9, 172.18.0.2",
			want:       "100.64.0.9",
		},
		{
			name:       "public peer ignores forwarded for",
			remoteAddr: "203.0.113.5:443",
			xff:        "198.51.100.1",
			want:       "203.0.113.5",
		},
		{
			name:       "public peer cannot spoof loopback",
			remoteAddr: "8.8.8.8:443",
			xff:        "127.0.0.1",
			want:       "8.8.8.8",
		},
		{
			name:       "loopback without port still trusts forwarded for",
			remoteAddr: "127.0.0.1",
			xff:        "203.0.113.8",
			want:       "203.0.113.8",
		},
		{
			name:       "loopback without forwarded for returns peer",
			remoteAddr: "127.0.0.1:1234",
			want:       "127.0.0.1",
		},
		{
			name:       "invalid forwarded entry falls through to next",
			remoteAddr: "127.0.0.1:1234",
			xff:        "not-an-ip, 203.0.113.9",
			want:       "203.0.113.9",
		},
		{
			name:       "all invalid forwarded entries fall back to peer",
			remoteAddr: "127.0.0.1:1234",
			xff:        "unknown, also-unknown",
			want:       "127.0.0.1",
		},
		{
			name:       "public ipv6 peer ignores forwarded for",
			remoteAddr: "[2001:db8::1]:443",
			xff:        "203.0.113.10",
			want:       "2001:db8::1",
		},
		{
			name:       "ipv4 mapped ipv6 loopback trusts forwarded for",
			remoteAddr: "[::ffff:127.0.0.1]:1234",
			xff:        "203.0.113.11",
			want:       "203.0.113.11",
		},
		{
			name:       "xff entry with port is parsed",
			remoteAddr: "127.0.0.1:1234",
			xff:        "1.2.3.4, 203.0.113.20:54321",
			want:       "203.0.113.20",
		},
		{
			name:       "malformed rightmost xff hop does not fall back to earlier client hop",
			remoteAddr: "127.0.0.1:1234",
			xff:        "1.2.3.4, garbage-hop",
			want:       "127.0.0.1",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/api/auth/login", nil)
			req.RemoteAddr = tc.remoteAddr
			if tc.xff != "" {
				req.Header.Set("X-Forwarded-For", tc.xff)
			}
			if got := ClientIP(req); got != tc.want {
				t.Fatalf("ClientIP = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestRateLimitWriteRateLimited(t *testing.T) {
	tests := []struct {
		name       string
		retryAfter time.Duration
		wantHeader string
	}{
		{name: "sub-second minimum", retryAfter: 100 * time.Millisecond, wantHeader: "1"},
		{name: "rounds up", retryAfter: 1500 * time.Millisecond, wantHeader: "2"},
		{name: "whole seconds", retryAfter: 5 * time.Second, wantHeader: "5"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rr := httptest.NewRecorder()
			WriteRateLimited(rr, tc.retryAfter)

			if rr.Code != http.StatusTooManyRequests {
				t.Fatalf("status = %d, want %d", rr.Code, http.StatusTooManyRequests)
			}
			if got := rr.Header().Get("Retry-After"); got != tc.wantHeader {
				t.Fatalf("Retry-After = %q, want %q", got, tc.wantHeader)
			}
			var body struct {
				Error string `json:"error"`
			}
			if err := json.Unmarshal(rr.Body.Bytes(), &body); err != nil {
				t.Fatalf("decode body %q: %v", rr.Body.String(), err)
			}
			if body.Error != "too many requests" {
				t.Fatalf("error = %q, want %q", body.Error, "too many requests")
			}
		})
	}
}
