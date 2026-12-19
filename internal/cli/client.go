package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Deterministic CLI exit codes.
const (
	ExitOK          = 0
	ExitRuntime     = 1
	ExitUsage       = 2
	ExitAuth        = 3
	ExitNotFound    = 4
	ExitUnreachable = 5
)

// usageError marks bad flags, missing arguments, and other local usage errors.
type usageError struct{ msg string }

func (e *usageError) Error() string { return e.msg }

func usageErrorf(format string, args ...any) error {
	return &usageError{msg: fmt.Sprintf(format, args...)}
}

type notFoundError struct{ msg string }

func (e *notFoundError) Error() string { return e.msg }

type authError struct{ msg string }

func (e *authError) Error() string { return e.msg }

type unreachableError struct{ err error }

func (e *unreachableError) Error() string { return e.err.Error() }
func (e *unreachableError) Unwrap() error { return e.err }

// APIError is a non-2xx HTTP response from the Edition API.
type APIError struct {
	Status  int
	Message string
}

func (e *APIError) Error() string { return e.Message }

// Client is a thin Edition HTTP API client with Bearer token support.
type Client struct {
	BaseURL string
	Token   string
	HTTP    *http.Client
}

func newClient(cfg serverConfig, timeout time.Duration) *Client {
	return &Client{
		BaseURL: strings.TrimRight(cfg.URL, "/"),
		Token:   cfg.Token,
		HTTP:    &http.Client{Timeout: timeout},
	}
}

func parseTimeout(raw string) (time.Duration, error) {
	if strings.TrimSpace(raw) == "" {
		return 30 * time.Second, nil
	}
	timeout, err := time.ParseDuration(strings.TrimSpace(raw))
	if err != nil || timeout <= 0 {
		return 0, usageErrorf("invalid --timeout %q: use a positive duration such as 30s", raw)
	}
	return timeout, nil
}

func (c *Client) endpoint(path string, query url.Values) string {
	endpoint := c.BaseURL + path
	if encoded := query.Encode(); encoded != "" {
		endpoint += "?" + encoded
	}
	return endpoint
}

// do sends one request and returns the response body. Non-2xx responses return
// *APIError; transport failures return *unreachableError.
func (c *Client) do(ctx context.Context, method, path string, query url.Values, body []byte, contentType string) ([]byte, error) {
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.endpoint(path, query), reader)
	if err != nil {
		return nil, usageErrorf("invalid server URL %q: %v", c.BaseURL, err)
	}
	req.Header.Set("Accept", "application/json")
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, &unreachableError{err: fmt.Errorf("cannot reach Edition at %s: %w", c.BaseURL, err)}
	}
	defer resp.Body.Close()
	payload, err := io.ReadAll(resp.Body)
	if err != nil {
		var netErr interface{ Timeout() bool }
		if errors.As(err, &netErr) && netErr.Timeout() {
			return nil, &unreachableError{err: fmt.Errorf("timeout reading response from %s: %w", c.BaseURL, err)}
		}
		return nil, fmt.Errorf("read response from %s: %w", c.BaseURL, err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		message := parseAPIMessage(payload)
		if message == "" {
			message = http.StatusText(resp.StatusCode)
		}
		return nil, &APIError{Status: resp.StatusCode, Message: message}
	}
	return payload, nil
}

func parseAPIMessage(payload []byte) string {
	trimmed := strings.TrimSpace(string(payload))
	if trimmed == "" {
		return ""
	}
	var envelope struct {
		Error string `json:"error"`
	}
	if err := json.Unmarshal([]byte(trimmed), &envelope); err == nil && strings.TrimSpace(envelope.Error) != "" {
		return strings.TrimSpace(envelope.Error)
	}
	return trimmed
}

func (c *Client) doJSON(ctx context.Context, method, path string, query url.Values, in any) ([]byte, error) {
	var body []byte
	contentType := ""
	if in != nil {
		var err error
		body, err = json.Marshal(in)
		if err != nil {
			return nil, fmt.Errorf("encode request: %w", err)
		}
		contentType = "application/json"
	}
	return c.do(ctx, method, path, query, body, contentType)
}

func exitCodeFor(err error) (int, int) {
	var apiErr *APIError
	if errors.As(err, &apiErr) {
		status := apiErr.Status
		switch {
		case status == http.StatusBadRequest || status == http.StatusConflict:
			return ExitUsage, status
		case status == http.StatusUnauthorized || status == http.StatusForbidden:
			return ExitAuth, status
		case status == http.StatusNotFound:
			return ExitNotFound, status
		default:
			return ExitRuntime, status
		}
	}
	var unreachable *unreachableError
	if errors.As(err, &unreachable) {
		return ExitUnreachable, 0
	}
	var usage *usageError
	if errors.As(err, &usage) {
		return ExitUsage, 0
	}
	var notFound *notFoundError
	if errors.As(err, &notFound) {
		return ExitNotFound, 0
	}
	var auth *authError
	if errors.As(err, &auth) {
		return ExitAuth, 0
	}
	return ExitRuntime, 0
}
