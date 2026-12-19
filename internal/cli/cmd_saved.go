package cli

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

func (r *commandRunner) runHealth(flags *parsedFlags) error {
	if err := requireNoExtraPositionals(flags, 0); err != nil {
		return err
	}
	client, err := r.client()
	if err != nil {
		return err
	}
	raw, err := client.do(r.ctx, http.MethodGet, "/api/health", nil, nil, "")
	if err != nil {
		return err
	}
	return r.emit(raw, true)
}

func (r *commandRunner) runSave(flags *parsedFlags) error {
	if len(flags.positionals) != 1 {
		return usageErrorf("save requires exactly one URL argument")
	}
	if err := requireNoExtraPositionals(flags, 1); err != nil {
		return err
	}
	target := strings.TrimSpace(flags.positionals[0])
	if target == "" {
		return usageErrorf("save requires a non-empty URL")
	}
	body := map[string]any{
		"url":       target,
		"saved_via": "cli",
		"wait":      !flags.bools["no-wait"],
	}
	if value, ok := flags.values["title"]; ok && strings.TrimSpace(value) != "" {
		body["title"] = value
	}
	if value, ok := flags.values["note"]; ok && strings.TrimSpace(value) != "" {
		body["note"] = value
	}
	if value, ok := flags.values["tags"]; ok {
		if tags := splitCSV(value); len(tags) > 0 {
			body["tags"] = tags
		}
	}
	if htmlPath, ok := flags.values["html-file"]; ok {
		content, err := readInputFile(r.env, htmlPath)
		if err != nil {
			return err
		}
		body["content_html"] = string(content)
	}
	client, err := r.client()
	if err != nil {
		return err
	}
	raw, err := client.doJSON(r.ctx, http.MethodPost, "/api/saved", nil, body)
	if err != nil {
		return err
	}
	return r.emit(raw, true)
}

func (r *commandRunner) runSaved(sub string, flags *parsedFlags) error {
	switch sub {
	case "list", "":
		return r.savedList(flags)
	case "update":
		return r.savedUpdate(flags)
	case "archive":
		return r.savedArchive(flags)
	case "delete":
		return r.savedDelete(flags)
	case "refetch":
		return r.savedRefetch(flags)
	default:
		return usageErrorf("unknown saved subcommand %q", sub)
	}
}

func (r *commandRunner) savedList(flags *parsedFlags) error {
	if err := requireNoExtraPositionals(flags, 0); err != nil {
		return err
	}
	client, err := r.client()
	if err != nil {
		return err
	}
	query := url.Values{}
	query.Set("scope", "saved")
	if value, ok := flags.values["filter"]; ok && value != "" {
		query.Set("filter", value)
	}
	if value, ok := flags.values["sort"]; ok && value != "" {
		query.Set("sort", value)
	}
	if value, ok := flags.values["limit"]; ok {
		query.Set("limit", value)
	}
	if value, ok := flags.values["cursor"]; ok && value != "" {
		query.Set("cursor", value)
	}
	raw, err := client.do(r.ctx, http.MethodGet, "/api/stream", query, nil, "")
	if err != nil {
		return err
	}
	return r.emit(raw, true)
}

func (r *commandRunner) savedUpdate(flags *parsedFlags) error {
	id, err := positionalID(flags, 0, "saved article id")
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
	if value, ok := flags.values["note"]; ok {
		body["note"] = value
	}
	if len(body) == 0 {
		return usageErrorf("saved update requires --title and/or --note")
	}
	client, err := r.client()
	if err != nil {
		return err
	}
	raw, err := client.doJSON(r.ctx, http.MethodPatch, "/api/saved/"+strconv.FormatInt(id, 10), nil, body)
	if err != nil {
		return err
	}
	return r.emit(raw, true)
}

func (r *commandRunner) savedArchive(flags *parsedFlags) error {
	ids, err := collectIDs(r.env, flags)
	if err != nil {
		return err
	}
	client, err := r.client()
	if err != nil {
		return err
	}
	raw, err := client.doJSON(r.ctx, http.MethodPost, "/api/articles/read-bulk", nil, map[string]any{
		"article_ids": ids,
		"is_read":     true,
	})
	if err != nil {
		return err
	}
	return r.emit(raw, true)
}

func (r *commandRunner) savedDelete(flags *parsedFlags) error {
	ids, err := collectIDs(r.env, flags)
	if err != nil {
		return err
	}
	if flags.bools["dry-run"] {
		return r.emitValue(map[string]any{
			"dry_run": true,
			"action":  "delete_saved",
			"ids":     ids,
		}, true)
	}
	client, err := r.client()
	if err != nil {
		return err
	}
	for _, id := range ids {
		if _, err := client.do(r.ctx, http.MethodDelete, "/api/saved/"+strconv.FormatInt(id, 10), nil, nil, ""); err != nil {
			return err
		}
	}
	return r.emitValue(map[string]any{"deleted": ids}, true)
}

func (r *commandRunner) savedRefetch(flags *parsedFlags) error {
	id, err := positionalID(flags, 0, "saved article id")
	if err != nil {
		return err
	}
	if err := requireNoExtraPositionals(flags, 1); err != nil {
		return err
	}
	client, err := r.client()
	if err != nil {
		return err
	}
	raw, err := client.do(r.ctx, http.MethodPost, "/api/saved/"+strconv.FormatInt(id, 10)+"/refetch", nil, nil, "")
	if err != nil {
		return err
	}
	return r.emit(raw, true)
}
