package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strings"
)

var bulkyFieldNames = map[string]struct{}{
	"content_html":   {},
	"extracted_html": {},
	"content_text":   {},
	"extracted_text": {},
	"preview_html":   {},
	"overview_html":  {},
	"summary_html":   {},
}

func decodeJSONPayload(raw []byte) (any, error) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" {
		return map[string]any{"ok": true}, nil
	}
	var value any
	if err := json.Unmarshal([]byte(trimmed), &value); err != nil {
		return nil, fmt.Errorf("decode server response: %w", err)
	}
	return value, nil
}

// emitPayload writes one API response in the requested output format.
func emitPayload(env Env, globals globalFlags, raw []byte, compact bool) error {
	payload, err := decodeJSONPayload(raw)
	if err != nil {
		return err
	}
	return emitValue(env, globals, payload, compact)
}

// emitValue applies compacting and field projection, then emits JSON, NDJSON,
// or human-rendered text.
func emitValue(env Env, globals globalFlags, value any, compact bool) error {
	if compact && !globals.Full {
		value = stripBulkyFields(value)
	}
	if len(globals.Fields) > 0 {
		value = projectFields(value, globals.Fields)
	}
	structured := globals.JSON || globals.NDJSON || !env.StdoutTTY()
	if structured {
		if globals.NDJSON {
			return writeNDJSON(env.Stdout, value)
		}
		return writeJSONLine(env.Stdout, value)
	}
	rendered, err := renderHuman(value)
	if err != nil {
		return err
	}
	_, err = io.WriteString(env.Stdout, rendered)
	return err
}

func writeJSONLine(w io.Writer, value any) error {
	encoded, err := json.Marshal(value)
	if err != nil {
		return fmt.Errorf("encode output: %w", err)
	}
	_, err = fmt.Fprintf(w, "%s\n", encoded)
	return err
}

func writeNDJSON(w io.Writer, value any) error {
	switch v := value.(type) {
	case map[string]any:
		if items, ok := v["items"].([]any); ok {
			return writeNDJSONArray(w, items)
		}
		return writeJSONLine(w, v)
	case []any:
		return writeNDJSONArray(w, v)
	default:
		return writeJSONLine(w, v)
	}
}

func writeNDJSONArray(w io.Writer, items []any) error {
	for _, item := range items {
		if err := writeJSONLine(w, item); err != nil {
			return err
		}
	}
	return nil
}

func stripBulkyFields(value any) any {
	switch v := value.(type) {
	case map[string]any:
		for key, nested := range v {
			if _, bulky := bulkyFieldNames[key]; bulky {
				delete(v, key)
				continue
			}
			v[key] = stripBulkyFields(nested)
		}
		return v
	case []any:
		for i := range v {
			v[i] = stripBulkyFields(v[i])
		}
		return v
	default:
		return value
	}
}

func projectFields(value any, fields []string) any {
	switch v := value.(type) {
	case map[string]any:
		if items, ok := v["items"].([]any); ok {
			clone := copyMap(v)
			projected := make([]any, len(items))
			for i, item := range items {
				projected[i] = projectSingle(item, fields)
			}
			clone["items"] = projected
			return clone
		}
		return projectSingle(v, fields)
	case []any:
		projected := make([]any, len(v))
		for i, item := range v {
			projected[i] = projectSingle(item, fields)
		}
		return projected
	default:
		return value
	}
}

func projectSingle(value any, fields []string) any {
	switch v := value.(type) {
	case map[string]any:
		out := pickFields(v, fields)
		if len(out) > 0 {
			return out
		}
		// Envelopes such as {"article": {...}} keep their wrapper while
		// projecting the nested object.
		keys := sortedMapKeys(v)
		wrapped := copyMap(v)
		found := false
		for _, key := range keys {
			nested, ok := v[key].(map[string]any)
			if !ok {
				continue
			}
			nestedOut := projectSingle(nested, fields)
			if nestedMap, ok := nestedOut.(map[string]any); ok && len(nestedMap) > 0 {
				wrapped[key] = nestedMap
				found = true
			}
		}
		if found {
			return wrapped
		}
		return out
	case []any:
		projected := make([]any, len(v))
		for i, item := range v {
			projected[i] = projectSingle(item, fields)
		}
		return projected
	default:
		return value
	}
}

func pickFields(m map[string]any, fields []string) map[string]any {
	out := make(map[string]any, len(fields))
	for _, field := range fields {
		if value, ok := lookupField(m, field); ok {
			out[field] = value
		}
	}
	return out
}

func lookupField(m map[string]any, field string) (any, bool) {
	if value, ok := m[field]; ok {
		return value, true
	}
	if !strings.Contains(field, ".") {
		return nil, false
	}
	var current any = m
	for _, part := range strings.Split(field, ".") {
		next, ok := current.(map[string]any)
		if !ok {
			return nil, false
		}
		value, exists := next[part]
		if !exists {
			return nil, false
		}
		current = value
	}
	return current, true
}

func copyMap(m map[string]any) map[string]any {
	out := make(map[string]any, len(m))
	for key, value := range m {
		out[key] = value
	}
	return out
}

func sortedMapKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}
