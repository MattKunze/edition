package api

import (
	"math"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// defaultRateLimiterMaxKeys bounds the per-client map: once exceeded, expired
// keys are evicted so memory stays bounded under unique-client floods.
const defaultRateLimiterMaxKeys = 1024

// RateLimiterOption configures a RateLimiter built by NewRateLimiter.
type RateLimiterOption func(*RateLimiter)

// WithClock overrides the clock used for window bookkeeping, making unit tests
// deterministic.
func WithClock(clock func() time.Time) RateLimiterOption {
	return func(l *RateLimiter) {
		if clock != nil {
			l.now = clock
		}
	}
}

// RateLimiter is a thread-safe sliding-window limiter keyed by client identity
// (normally an IP address).
type RateLimiter struct {
	mu      sync.Mutex
	limit   int
	window  time.Duration
	maxKeys int
	now     func() time.Time
	hits    map[string][]time.Time
}

// NewRateLimiter builds a limiter allowing limit requests per key in any
// window-sized interval.
func NewRateLimiter(limit int, window time.Duration, opts ...RateLimiterOption) *RateLimiter {
	l := &RateLimiter{
		limit:   limit,
		window:  window,
		maxKeys: defaultRateLimiterMaxKeys,
		now:     time.Now,
		hits:    make(map[string][]time.Time),
	}
	for _, opt := range opts {
		opt(l)
	}
	return l
}

// Allow records an attempt for key and reports whether it is within the
// sliding window. When denied, retryAfter is the positive whole-second wait
// until the oldest recorded attempt leaves the window.
func (l *RateLimiter) Allow(key string) (bool, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()

	if l.limit <= 0 {
		return true, 0
	}

	now := l.now()
	cutoff := now.Add(-l.window)
	hits := filterHits(l.hits[key], cutoff)

	if len(hits) >= l.limit {
		l.hits[key] = hits
		return false, time.Duration(ceilSeconds(hits[0].Add(l.window).Sub(now))) * time.Second
	}

	l.hits[key] = append(hits, now)
	if len(l.hits) > l.maxKeys {
		l.prune(cutoff, key)
	}
	return true, 0
}

// prune drops expired timestamps from every key and deletes keys with none
// left. If a unique-key flood leaves more than maxKeys live entries, arbitrary
// keys other than keep are evicted so memory stays bounded. The lock is held
// by the caller.
func (l *RateLimiter) prune(cutoff time.Time, keep string) {
	for key, hits := range l.hits {
		kept := filterHits(hits, cutoff)
		if len(kept) == 0 {
			delete(l.hits, key)
			continue
		}
		l.hits[key] = kept
	}
	for key := range l.hits {
		if len(l.hits) <= l.maxKeys {
			break
		}
		if key != keep {
			delete(l.hits, key)
		}
	}
}

// filterHits returns the timestamps inside the window [cutoff, now].
func filterHits(hits []time.Time, cutoff time.Time) []time.Time {
	kept := hits[:0]
	for _, at := range hits {
		if !at.Before(cutoff) {
			kept = append(kept, at)
		}
	}
	return kept
}

// ceilSeconds rounds d up to whole seconds, never returning less than one.
func ceilSeconds(d time.Duration) int {
	seconds := int(math.Ceil(d.Seconds()))
	if seconds < 1 {
		seconds = 1
	}
	return seconds
}

// WriteRateLimited answers 429 Too Many Requests with a Retry-After header in
// whole seconds.
func WriteRateLimited(w http.ResponseWriter, retryAfter time.Duration) {
	w.Header().Set("Retry-After", strconv.Itoa(ceilSeconds(retryAfter)))
	WriteError(w, http.StatusTooManyRequests, "too many requests")
}

// trustedProxyNet is the Docker bridge range (RFC 1918 172.16.0.0/12). Only
// loopback and container-bridge peers may supply X-Forwarded-For; LAN clients
// keep their own bucket so they cannot choose it.
var trustedProxyNet = &net.IPNet{IP: net.IP{172, 16, 0, 0}, Mask: net.CIDRMask(12, 32)}

// isTrustedProxyIP reports whether ip may set X-Forwarded-For for this server.
func isTrustedProxyIP(ip net.IP) bool {
	return ip != nil && (ip.IsLoopback() || trustedProxyNet.Contains(ip))
}

func parseHopIP(raw string) net.IP {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	if host, _, err := net.SplitHostPort(raw); err == nil {
		raw = host
	}
	if strings.HasPrefix(raw, "[") && strings.HasSuffix(raw, "]") {
		raw = raw[1 : len(raw)-1]
	}
	return net.ParseIP(raw)
}

// forwardedClientIP returns the right-most X-Forwarded-For entry that is not
// itself a trusted proxy. Entries are appended left to right, so a client can
// prepend a spoofed address but cannot change the hop appended by the proxy.
// If the right-most non-empty hop is malformed, parsing stops so we never fall
// back to an attacker-chosen earlier hop.
func forwardedClientIP(header string) net.IP {
	entries := strings.Split(header, ",")
	for i := len(entries) - 1; i >= 0; i-- {
		entry := strings.TrimSpace(entries[i])
		if entry == "" {
			continue
		}
		ip := parseHopIP(entry)
		if ip == nil {
			return nil
		}
		if isTrustedProxyIP(ip) {
			continue
		}
		return ip
	}
	return nil
}

// ClientIP returns the address used to bucket rate limits. Forwarded headers
// are trusted only when the direct peer is loopback or a Docker bridge
// gateway; any other peer's X-Forwarded-For is ignored so clients cannot
// choose their own bucket.
func ClientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	host = strings.TrimSpace(host)

	peer := net.ParseIP(host)
	if peer == nil && strings.HasPrefix(host, "[") && strings.HasSuffix(host, "]") {
		peer = net.ParseIP(host[1 : len(host)-1])
	}
	if isTrustedProxyIP(peer) {
		if ip := forwardedClientIP(r.Header.Get("X-Forwarded-For")); ip != nil {
			return ip.String()
		}
	}
	if peer != nil {
		return peer.String()
	}
	return host
}
