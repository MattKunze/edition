package cli

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
)

func (r *commandRunner) runAuth(sub string, flags *parsedFlags) error {
	switch sub {
	case "status", "":
		return r.authStatus()
	case "configure":
		return r.authConfigure(flags)
	case "login":
		return r.authLogin(flags)
	default:
		return usageErrorf("unknown auth subcommand %q", sub)
	}
}

func (r *commandRunner) authStatus() error {
	timeout, err := parseTimeout(r.globals.Timeout)
	if err != nil {
		return err
	}
	cfg, err := resolveServer(r.env, r.globals)
	if err != nil {
		return err
	}
	client := newClient(cfg, timeout)
	raw, err := client.do(r.ctx, http.MethodGet, "/api/auth/status", nil, nil, "")
	if err != nil {
		return err
	}
	payload, err := decodeJSONPayload(raw)
	if err != nil {
		return err
	}
	merged, ok := payload.(map[string]any)
	if !ok {
		merged = map[string]any{"server": payload}
	}
	merged["url"] = cfg.URL
	merged["token_configured"] = cfg.Token != ""
	return r.emitValue(merged, true)
}

func (r *commandRunner) authConfigure(flags *parsedFlags) error {
	if err := requireNoExtraPositionals(flags, 0); err != nil {
		return err
	}
	url := strings.TrimSpace(r.globals.URL)
	token := strings.TrimSpace(r.globals.Token)

	if (url == "" || token == "") && r.env.StdinTTY() {
		reader := bufio.NewReader(r.env.Stdin)
		if url == "" {
			fmt.Fprint(r.env.Stderr, "Server URL: ")
			line, err := reader.ReadString('\n')
			if err != nil && strings.TrimSpace(line) == "" {
				return fmt.Errorf("read server URL: %w", err)
			}
			url = strings.TrimSpace(line)
		}
		if token == "" {
			fmt.Fprint(r.env.Stderr, "API token: ")
			line, err := reader.ReadString('\n')
			if err != nil && strings.TrimSpace(line) == "" {
				return fmt.Errorf("read API token: %w", err)
			}
			token = strings.TrimSpace(line)
		}
	}
	if url == "" {
		return usageErrorf("--url is required (or run on a TTY to prompt)")
	}
	if token == "" {
		return usageErrorf("--token is required (or run on a TTY to prompt)")
	}
	url = strings.TrimRight(url, "/")
	path, err := saveServerConfig(r.env, r.globals.Config, url, token)
	if err != nil {
		return err
	}
	return r.emitValue(map[string]any{
		"url":              url,
		"token_configured": true,
		"config_path":      path,
	}, true)
}

func (r *commandRunner) authLogin(flags *parsedFlags) error {
	if err := requireNoExtraPositionals(flags, 0); err != nil {
		return err
	}
	clientName := strings.TrimSpace(flags.values["client-name"])
	if clientName == "" {
		clientName = "edition-cli"
	}
	timeout, err := parseTimeout(r.globals.Timeout)
	if err != nil {
		return err
	}
	cfg, err := resolveServer(r.env, r.globals)
	if err != nil {
		return err
	}
	client := newClient(cfg, timeout)

	raw, err := client.doJSON(r.ctx, http.MethodPost, "/api/auth/device/start", nil, map[string]string{
		"client_name": clientName,
	})
	if err != nil {
		return err
	}
	var start struct {
		DeviceCode              string `json:"device_code"`
		UserCode                string `json:"user_code"`
		VerificationURI         string `json:"verification_uri"`
		VerificationURIComplete string `json:"verification_uri_complete"`
		ExpiresIn               int    `json:"expires_in"`
		Interval                int    `json:"interval"`
	}
	if err := json.Unmarshal(raw, &start); err != nil {
		return fmt.Errorf("decode device authorization response: %w", err)
	}
	verification := start.VerificationURIComplete
	if verification == "" {
		verification = start.VerificationURI
	}
	fmt.Fprintf(r.env.Stderr, "Open %s and enter code %s\n", verification, start.UserCode)

	interval := time.Duration(start.Interval) * time.Second
	if interval < time.Second {
		interval = time.Second
	}
	expiresIn := start.ExpiresIn
	if expiresIn <= 0 {
		expiresIn = 600
	}
	deadline := r.env.Now().Add(time.Duration(expiresIn) * time.Second)

	var accessToken string
	for {
		if r.env.Now().After(deadline) {
			return &authError{msg: "device login expired before approval"}
		}
		body, err := client.doJSON(r.ctx, http.MethodPost, "/api/auth/device/token", nil, map[string]string{
			"device_code": start.DeviceCode,
		})
		if err == nil {
			var token struct {
				AccessToken string `json:"access_token"`
			}
			if err := json.Unmarshal(body, &token); err != nil {
				return fmt.Errorf("decode device token response: %w", err)
			}
			if strings.TrimSpace(token.AccessToken) == "" {
				return fmt.Errorf("device login returned an empty token")
			}
			accessToken = token.AccessToken
			break
		}
		var apiErr *APIError
		if errors.As(err, &apiErr) && apiErr.Status == http.StatusBadRequest {
			switch strings.ToLower(strings.TrimSpace(apiErr.Message)) {
			case "authorization_pending":
				if sleepErr := r.env.Sleep(r.ctx, interval); sleepErr != nil {
					return sleepErr
				}
				continue
			case "slow_down":
				interval += 5 * time.Second
				if sleepErr := r.env.Sleep(r.ctx, interval); sleepErr != nil {
					return sleepErr
				}
				continue
			default:
				return &authError{msg: "device login failed: " + apiErr.Message}
			}
		}
		return err
	}

	path, err := saveServerConfig(r.env, r.globals.Config, cfg.URL, accessToken)
	if err != nil {
		return err
	}
	structured := r.globals.JSON || r.globals.NDJSON || !r.env.StdoutTTY()
	if !structured {
		fmt.Fprintf(r.env.Stdout, "Logged in to %s; token saved to %s\n", cfg.URL, path)
		return nil
	}
	return r.emitValue(map[string]any{
		"verification_uri":          start.VerificationURI,
		"verification_uri_complete": start.VerificationURIComplete,
		"user_code":                 start.UserCode,
		"expires_in":                start.ExpiresIn,
		"interval":                  start.Interval,
		"url":                       cfg.URL,
		"token_configured":          true,
		"config_path":               path,
		"saved":                     true,
	}, true)
}
