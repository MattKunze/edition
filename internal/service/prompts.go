package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/obra/edition/internal/db"
	"github.com/obra/edition/internal/model"
)

// maxPromptRunes bounds one stored prompt override.
const maxPromptRunes = 16000

// PromptService stores user overrides for the built-in LLM prompts.
type PromptService struct {
	db *db.DB
}

// NewPromptService builds a PromptService backed by d.
func NewPromptService(d *db.DB) *PromptService {
	return &PromptService{db: d}
}

var _ model.PromptResolver = (*PromptService)(nil)

// promptSetting returns the default setting for spec.
func promptSetting(spec model.PromptSpec) model.PromptSetting {
	return model.PromptSetting{
		Key: spec.Key, Title: spec.Title,
		Description:    spec.Description,
		OutputContract: spec.OutputContract,
		DefaultPrompt:  spec.DefaultPrompt,
		Prompt:         spec.DefaultPrompt,
		IsCustom:       false,
	}
}

// ListPrompts returns every editable prompt in canonical order with its
// effective text: the stored override when one exists, the built-in default
// otherwise.
func (s *PromptService) ListPrompts(ctx context.Context) ([]model.PromptSetting, error) {
	overrides := make(map[string]model.PromptSetting)
	rows, err := s.db.Query(ctx, `SELECT key, prompt, updated_at FROM prompt_overrides`)
	if err != nil {
		return nil, fmt.Errorf("list prompt overrides: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var (
			key, prompt string
			updatedAt   time.Time
		)
		if err := rows.Scan(&key, &prompt, db.ScanTime(&updatedAt)); err != nil {
			return nil, fmt.Errorf("scan prompt override: %w", err)
		}
		overrides[key] = model.PromptSetting{Prompt: prompt, UpdatedAt: &updatedAt}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate prompt overrides: %w", err)
	}

	specs := model.DefaultPromptSpecs()
	settings := make([]model.PromptSetting, 0, len(specs))
	for _, spec := range specs {
		setting := promptSetting(spec)
		if stored, ok := overrides[spec.Key]; ok && strings.TrimSpace(stored.Prompt) != "" {
			setting.Prompt = stored.Prompt
			setting.IsCustom = true
			setting.UpdatedAt = stored.UpdatedAt
		}
		settings = append(settings, setting)
	}
	return settings, nil
}

// ResolvePrompt returns the effective instructions for key. It returns
// ErrNotFound for an unknown key and never surfaces an empty override.
func (s *PromptService) ResolvePrompt(ctx context.Context, key string) (string, error) {
	spec, ok := model.DefaultPromptSpec(key)
	if !ok {
		return "", fmt.Errorf("resolve prompt %q: %w", key, ErrNotFound)
	}
	var prompt string
	err := s.db.QueryRow(ctx, `SELECT prompt FROM prompt_overrides WHERE key = ?`, key).Scan(&prompt)
	if errors.Is(err, db.ErrNoRows) {
		return spec.DefaultPrompt, nil
	}
	if err != nil {
		return "", fmt.Errorf("load prompt override %q: %w", key, err)
	}
	if strings.TrimSpace(prompt) == "" {
		return spec.DefaultPrompt, nil
	}
	return prompt, nil
}

// UpdatePrompt stores a trimmed override for key. Saving text equal to the
// built-in default removes any stored override and reports IsCustom false.
func (s *PromptService) UpdatePrompt(ctx context.Context, key, prompt string) (model.PromptSetting, error) {
	spec, ok := model.DefaultPromptSpec(key)
	if !ok {
		return model.PromptSetting{}, fmt.Errorf("update prompt %q: %w", key, ErrNotFound)
	}
	trimmed := strings.TrimSpace(prompt)
	if trimmed == "" || utf8.RuneCountInString(trimmed) > maxPromptRunes {
		return model.PromptSetting{}, fmt.Errorf("update prompt %q: %w", key, ErrInvalidInput)
	}
	if trimmed == strings.TrimSpace(spec.DefaultPrompt) {
		if _, err := s.db.Exec(ctx, `DELETE FROM prompt_overrides WHERE key = ?`, key); err != nil {
			return model.PromptSetting{}, fmt.Errorf("clear prompt override %q: %w", key, err)
		}
		return promptSetting(spec), nil
	}

	var updatedAt time.Time
	if err := s.db.WriteQueryRow(ctx, `
		INSERT INTO prompt_overrides (key, prompt, updated_at)
		VALUES (?, ?, ?)
		ON CONFLICT (key) DO UPDATE SET
			prompt = excluded.prompt,
			updated_at = excluded.updated_at
		RETURNING updated_at`,
		key, trimmed, db.Now()).Scan(db.ScanTime(&updatedAt)); err != nil {
		return model.PromptSetting{}, fmt.Errorf("store prompt override %q: %w", key, err)
	}
	setting := promptSetting(spec)
	setting.Prompt = trimmed
	setting.IsCustom = true
	setting.UpdatedAt = &updatedAt
	return setting, nil
}

// ResetPrompt deletes any stored override for key and returns the default.
func (s *PromptService) ResetPrompt(ctx context.Context, key string) (model.PromptSetting, error) {
	spec, ok := model.DefaultPromptSpec(key)
	if !ok {
		return model.PromptSetting{}, fmt.Errorf("reset prompt %q: %w", key, ErrNotFound)
	}
	if _, err := s.db.Exec(ctx, `DELETE FROM prompt_overrides WHERE key = ?`, key); err != nil {
		return model.PromptSetting{}, fmt.Errorf("reset prompt %q: %w", key, err)
	}
	return promptSetting(spec), nil
}
