-- User-editable overrides for LLM summarization and briefing prompts.
-- Missing keys fall back to the built-in defaults in internal/model/prompts.go.

CREATE TABLE prompt_overrides (
    key TEXT PRIMARY KEY,
    prompt TEXT NOT NULL,
    updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%f000000Z', 'now'))
);
