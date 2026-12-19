package cli

import (
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"

	"github.com/obra/edition/internal/model"
)

func (r *commandRunner) runFeeds(sub string, flags *parsedFlags) error {
	switch sub {
	case "list", "":
		if err := requireNoExtraPositionals(flags, 0); err != nil {
			return err
		}
		client, err := r.client()
		if err != nil {
			return err
		}
		raw, err := client.do(r.ctx, http.MethodGet, "/api/feeds", nil, nil, "")
		if err != nil {
			return err
		}
		return r.emit(raw, true)
	case "discover":
		target, err := singlePositional(flags, "url")
		if err != nil {
			return err
		}
		client, err := r.client()
		if err != nil {
			return err
		}
		raw, err := client.doJSON(r.ctx, http.MethodPost, "/api/feeds/discover", nil, map[string]any{"url": target})
		if err != nil {
			return err
		}
		return r.emit(raw, true)
	case "add":
		target, err := singlePositional(flags, "url")
		if err != nil {
			return err
		}
		body := map[string]any{"url": target}
		if title, ok := flags.values["title"]; ok {
			body["title"] = title
		}
		if rawID, ok := flags.values["category-id"]; ok {
			id, err := strconv.ParseInt(rawID, 10, 64)
			if err != nil || id <= 0 {
				return usageErrorf("invalid --category-id %q", rawID)
			}
			body["category_id"] = id
		}
		client, err := r.client()
		if err != nil {
			return err
		}
		raw, err := client.doJSON(r.ctx, http.MethodPost, "/api/feeds", nil, body)
		if err != nil {
			return err
		}
		return r.emit(raw, true)
	case "update":
		id, err := positionalID(flags, 0, "feed id")
		if err != nil {
			return err
		}
		if err := requireNoExtraPositionals(flags, 1); err != nil {
			return err
		}
		body := map[string]any{}
		if value, ok := flags.values["title"]; ok {
			body["title"] = value
		}
		if value, ok := flags.values["feed-url"]; ok {
			body["url"] = value
		}
		if rawID, ok := flags.values["category-id"]; ok {
			catID, err := strconv.ParseInt(rawID, 10, 64)
			if err != nil || catID <= 0 {
				return usageErrorf("invalid --category-id %q", rawID)
			}
			body["category_id"] = catID
		}
		if value, ok := flags.values["category-name"]; ok {
			body["category_name"] = value
		}
		if flags.set("clear-category") {
			body["clear_category"] = flags.bools["clear-category"]
		}
		if value, ok := flags.values["paused"]; ok {
			paused, err := boolStringFlag(value)
			if err != nil {
				return err
			}
			body["paused"] = paused
		}
		client, err := r.client()
		if err != nil {
			return err
		}
		raw, err := client.doJSON(r.ctx, http.MethodPatch, "/api/feeds/"+strconv.FormatInt(id, 10), nil, body)
		if err != nil {
			return err
		}
		return r.emit(raw, true)
	case "delete":
		id, err := positionalID(flags, 0, "feed id")
		if err != nil {
			return err
		}
		if err := requireNoExtraPositionals(flags, 1); err != nil {
			return err
		}
		if flags.bools["dry-run"] {
			return r.emitValue(map[string]any{
				"dry_run": true,
				"action":  "delete_feed",
				"id":      id,
			}, true)
		}
		client, err := r.client()
		if err != nil {
			return err
		}
		if _, err := client.do(r.ctx, http.MethodDelete, "/api/feeds/"+strconv.FormatInt(id, 10), nil, nil, ""); err != nil {
			return err
		}
		return r.emitValue(map[string]any{"deleted": id}, true)
	case "opml-export":
		if err := requireNoExtraPositionals(flags, 0); err != nil {
			return err
		}
		client, err := r.client()
		if err != nil {
			return err
		}
		raw, err := client.do(r.ctx, http.MethodGet, "/api/feeds/opml", nil, nil, "")
		if err != nil {
			return err
		}
		if out := strings.TrimSpace(flags.values["out"]); out != "" {
			if err := os.WriteFile(out, raw, 0o644); err != nil {
				return fmt.Errorf("write OPML to %s: %w", out, err)
			}
			return r.emitValue(map[string]any{"out": out, "bytes": len(raw)}, true)
		}
		_, err = r.env.Stdout.Write(raw)
		return err
	case "opml-import":
		if err := requireNoExtraPositionals(flags, 1); err != nil {
			return err
		}
		var data []byte
		var err error
		if len(flags.positionals) == 1 {
			data, err = readInputFile(r.env, flags.positionals[0])
			if err != nil {
				return err
			}
		} else {
			if r.env.StdinTTY() {
				return usageErrorf("opml-import requires a file argument or piped stdin")
			}
			data, err = readInputFile(r.env, "-")
			if err != nil {
				return err
			}
		}
		if len(data) > model.MaxOPMLBytes {
			return usageErrorf("OPML exceeds the %d-byte input limit", model.MaxOPMLBytes)
		}
		client, err := r.client()
		if err != nil {
			return err
		}
		raw, err := client.do(r.ctx, http.MethodPost, "/api/feeds/opml", nil, data, "application/xml")
		if err != nil {
			return err
		}
		return r.emit(raw, true)
	default:
		return usageErrorf("unknown feeds subcommand %q", sub)
	}
}

func singlePositional(flags *parsedFlags, name string) (string, error) {
	if len(flags.positionals) != 1 {
		return "", usageErrorf("expected exactly one %s argument", name)
	}
	value := strings.TrimSpace(flags.positionals[0])
	if value == "" {
		return "", usageErrorf("%s argument must not be empty", name)
	}
	return value, nil
}

func (r *commandRunner) runTopics(sub string, flags *parsedFlags) error {
	switch sub {
	case "list", "":
		if err := requireNoExtraPositionals(flags, 0); err != nil {
			return err
		}
		client, err := r.client()
		if err != nil {
			return err
		}
		raw, err := client.do(r.ctx, http.MethodGet, "/api/topics", nil, nil, "")
		if err != nil {
			return err
		}
		return r.emit(raw, true)
	case "create", "preview":
		if err := requireNoExtraPositionals(flags, 0); err != nil {
			return err
		}
		name := strings.TrimSpace(flags.values["name"])
		prompt := strings.TrimSpace(flags.values["prompt"])
		if name == "" || prompt == "" {
			return usageErrorf("topics %s requires --name and --prompt", sub)
		}
		path := "/api/topics"
		if sub == "preview" {
			path = "/api/topics/preview"
		}
		client, err := r.client()
		if err != nil {
			return err
		}
		raw, err := client.doJSON(r.ctx, http.MethodPost, path, nil, map[string]any{
			"name":   name,
			"prompt": prompt,
		})
		if err != nil {
			return err
		}
		return r.emit(raw, true)
	case "update":
		id, err := positionalID(flags, 0, "topic id")
		if err != nil {
			return err
		}
		if err := requireNoExtraPositionals(flags, 1); err != nil {
			return err
		}
		body := map[string]any{}
		if value, ok := flags.values["name"]; ok {
			body["name"] = value
		}
		if value, ok := flags.values["prompt"]; ok {
			body["prompt"] = value
		}
		if len(body) == 0 {
			return usageErrorf("topics update requires --name and/or --prompt")
		}
		client, err := r.client()
		if err != nil {
			return err
		}
		raw, err := client.doJSON(r.ctx, http.MethodPatch, "/api/topics/"+strconv.FormatInt(id, 10), nil, body)
		if err != nil {
			return err
		}
		return r.emit(raw, true)
	case "delete":
		id, err := positionalID(flags, 0, "topic id")
		if err != nil {
			return err
		}
		if err := requireNoExtraPositionals(flags, 1); err != nil {
			return err
		}
		if flags.bools["dry-run"] {
			return r.emitValue(map[string]any{
				"dry_run": true,
				"action":  "delete_topic",
				"id":      id,
			}, true)
		}
		client, err := r.client()
		if err != nil {
			return err
		}
		if _, err := client.do(r.ctx, http.MethodDelete, "/api/topics/"+strconv.FormatInt(id, 10), nil, nil, ""); err != nil {
			return err
		}
		return r.emitValue(map[string]any{"deleted": id}, true)
	default:
		return usageErrorf("unknown topics subcommand %q", sub)
	}
}

func (r *commandRunner) runPrompts(sub string, flags *parsedFlags) error {
	switch sub {
	case "list", "":
		if err := requireNoExtraPositionals(flags, 0); err != nil {
			return err
		}
		client, err := r.client()
		if err != nil {
			return err
		}
		raw, err := client.do(r.ctx, http.MethodGet, "/api/settings/prompts", nil, nil, "")
		if err != nil {
			return err
		}
		return r.emit(raw, true)
	case "get":
		key := ""
		if len(flags.positionals) > 0 {
			key = strings.TrimSpace(flags.positionals[0])
		}
		if key == "" {
			return usageErrorf("prompts get requires a prompt key")
		}
		if err := requireNoExtraPositionals(flags, 1); err != nil {
			return err
		}
		client, err := r.client()
		if err != nil {
			return err
		}
		raw, err := client.do(r.ctx, http.MethodGet, "/api/settings/prompts", nil, nil, "")
		if err != nil {
			return err
		}
		payload, err := decodeJSONPayload(raw)
		if err != nil {
			return err
		}
		envelope, _ := payload.(map[string]any)
		prompts, _ := envelope["prompts"].([]any)
		for _, item := range prompts {
			m, ok := item.(map[string]any)
			if !ok {
				continue
			}
			if name, _ := m["key"].(string); name == key {
				return r.emitValue(m, true)
			}
		}
		return &notFoundError{msg: fmt.Sprintf("prompt %q not found", key)}
	case "set":
		key := ""
		if len(flags.positionals) > 0 {
			key = strings.TrimSpace(flags.positionals[0])
		}
		if key == "" {
			return usageErrorf("prompts set requires a prompt key")
		}
		if err := requireNoExtraPositionals(flags, 1); err != nil {
			return err
		}
		prompt, hasPrompt := flags.values["prompt"]
		file, hasFile := flags.values["file"]
		if hasPrompt == hasFile {
			return usageErrorf("prompts set requires exactly one of --prompt or --file")
		}
		if hasFile {
			data, err := readInputFile(r.env, file)
			if err != nil {
				return err
			}
			prompt = string(data)
		}
		client, err := r.client()
		if err != nil {
			return err
		}
		raw, err := client.doJSON(r.ctx, http.MethodPut, "/api/settings/prompts/"+url.PathEscape(key), nil, map[string]any{
			"prompt": prompt,
		})
		if err != nil {
			return err
		}
		return r.emit(raw, true)
	case "reset":
		key := ""
		if len(flags.positionals) > 0 {
			key = strings.TrimSpace(flags.positionals[0])
		}
		if key == "" {
			return usageErrorf("prompts reset requires a prompt key")
		}
		if err := requireNoExtraPositionals(flags, 1); err != nil {
			return err
		}
		client, err := r.client()
		if err != nil {
			return err
		}
		raw, err := client.do(r.ctx, http.MethodDelete, "/api/settings/prompts/"+url.PathEscape(key), nil, nil, "")
		if err != nil {
			return err
		}
		return r.emit(raw, true)
	default:
		return usageErrorf("unknown prompts subcommand %q", sub)
	}
}
