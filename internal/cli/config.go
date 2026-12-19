package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const defaultServerURL = "http://127.0.0.1:8080"

// serverConfig is the resolved Edition server URL, token, and config path.
type serverConfig struct {
	URL        string
	Token      string
	ConfigPath string
}

type configFile struct {
	URL   string `json:"url"`
	Token string `json:"token"`
}

func resolveConfigPath(env Env, flagConfig string) (string, error) {
	if trimmed := strings.TrimSpace(flagConfig); trimmed != "" {
		return trimmed, nil
	}
	if xdg := strings.TrimSpace(env.Getenv("XDG_CONFIG_HOME")); xdg != "" {
		return filepath.Join(xdg, "edition", "config.json"), nil
	}
	home, err := env.HomeDir()
	if err != nil {
		return "", fmt.Errorf("resolve home directory: %w", err)
	}
	if strings.TrimSpace(home) == "" {
		return "", errors.New("resolve home directory: empty home path")
	}
	return filepath.Join(home, ".config", "edition", "config.json"), nil
}

func loadConfigFile(path string) (configFile, error) {
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return configFile{}, nil
	}
	if err != nil {
		return configFile{}, fmt.Errorf("read config %s: %w", path, err)
	}
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" {
		return configFile{}, nil
	}
	var cfg configFile
	if err := json.Unmarshal([]byte(trimmed), &cfg); err != nil {
		return configFile{}, fmt.Errorf("parse config %s: %w", path, err)
	}
	return cfg, nil
}

// resolveServer resolves URL and token in priority order: flags, environment,
// config file, then the default localhost URL.
func resolveServer(env Env, globals globalFlags) (serverConfig, error) {
	path, err := resolveConfigPath(env, globals.Config)
	if err != nil {
		return serverConfig{}, err
	}
	fileCfg, err := loadConfigFile(path)
	if err != nil {
		return serverConfig{}, err
	}

	url := strings.TrimSpace(globals.URL)
	if url == "" {
		url = strings.TrimSpace(env.Getenv("EDITION_URL"))
	}
	if url == "" {
		url = strings.TrimSpace(fileCfg.URL)
	}
	if url == "" {
		url = defaultServerURL
	}
	url = strings.TrimRight(url, "/")

	token := ""
	if globals.set("token") {
		token = strings.TrimSpace(globals.Token)
	} else if envToken := strings.TrimSpace(env.Getenv("EDITION_API_TOKEN")); envToken != "" {
		token = envToken
	} else {
		token = strings.TrimSpace(fileCfg.Token)
	}

	return serverConfig{URL: url, Token: token, ConfigPath: path}, nil
}

// saveServerConfig writes {"url","token"} to the resolved config path with
// 0600 permissions.
func saveServerConfig(env Env, flagConfig, url, token string) (string, error) {
	path, err := resolveConfigPath(env, flagConfig)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return "", fmt.Errorf("create config directory: %w", err)
	}
	raw, err := json.Marshal(configFile{URL: strings.TrimSpace(url), Token: strings.TrimSpace(token)})
	if err != nil {
		return "", fmt.Errorf("encode config: %w", err)
	}
	raw = append(raw, '\n')
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		return "", fmt.Errorf("write config %s: %w", path, err)
	}
	if err := os.Chmod(path, 0o600); err != nil {
		return "", fmt.Errorf("chmod config %s: %w", path, err)
	}
	return path, nil
}
