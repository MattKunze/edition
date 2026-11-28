package feeds

import (
	"fmt"
	"net"
	"net/http"
	"strings"
	"syscall"
	"time"
)

// NewSafeHTTPClient returns an HTTP client that guards against SSRF. Unless
// allowPrivate is true, connections to loopback, private, link-local,
// unspecified, and multicast addresses are refused at dial time. Redirects are
// re-checked before each hop is dialed.
func NewSafeHTTPClient(timeout time.Duration, allowPrivate bool) *http.Client {
	dialer := &net.Dialer{
		Control: func(network, address string, _ syscall.RawConn) error {
			host, _, err := net.SplitHostPort(address)
			if err != nil {
				return fmt.Errorf("blocked address %s", address)
			}
			ip := net.ParseIP(stripIPv6Zone(host))
			if ip == nil {
				return fmt.Errorf("blocked address %s", address)
			}
			if !allowPrivate && isBlockedIP(ip) {
				return fmt.Errorf("blocked address %s", ip)
			}
			return nil
		},
	}

	return &http.Client{
		Timeout:   timeout,
		Transport: &http.Transport{DialContext: dialer.DialContext},
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 10 {
				return fmt.Errorf("stopped after 10 redirects")
			}
			if scheme := strings.ToLower(req.URL.Scheme); scheme != "http" && scheme != "https" {
				return fmt.Errorf("redirect to unsupported scheme %q", req.URL.Scheme)
			}
			if !allowPrivate {
				if ip := net.ParseIP(stripIPv6Zone(req.URL.Hostname())); ip != nil && isBlockedIP(ip) {
					return fmt.Errorf("blocked redirect to %s", ip)
				}
			}
			return nil
		},
	}
}

func isBlockedIP(ip net.IP) bool {
	return ip.IsLoopback() ||
		ip.IsPrivate() ||
		ip.IsLinkLocalUnicast() ||
		ip.IsLinkLocalMulticast() ||
		ip.IsUnspecified() ||
		ip.IsMulticast()
}

// stripIPv6Zone turns "fe80::1%eth0" into "fe80::1" so ParseIP accepts it.
func stripIPv6Zone(host string) string {
	if i := strings.LastIndex(host, "%"); i >= 0 {
		return host[:i]
	}
	return host
}
