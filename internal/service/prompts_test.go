package service_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/obra/edition/internal/db"
	"github.com/obra/edition/internal/model"
	"github.com/obra/edition/internal/service"
)

func promptSettingsByKey(t *testing.T, settings []model.PromptSetting) map[string]model.PromptSetting {
	t.Helper()
	byKey := make(map[string]model.PromptSetting, len(settings))
	for _, setting := range settings {
		byKey[setting.Key] = setting
	}
	return byKey
}

func promptDefault(t *testing.T, key string) string {
	t.Helper()
	prompt, ok := model.DefaultPrompt(key)
	if !ok {
		t.Fatalf("DefaultPrompt(%q) is missing", key)
	}
	return prompt
}

func TestPromptServiceListDefaults(t *testing.T) {
	ctx := context.Background()
	svc := service.NewPromptService(db.NewTestDB(t))

	settings, err := svc.ListPrompts(ctx)
	if err != nil {
		t.Fatalf("ListPrompts: %v", err)
	}
	specs := model.DefaultPromptSpecs()
	if len(settings) != len(specs) {
		t.Fatalf("ListPrompts returned %d prompts, want %d", len(settings), len(specs))
	}
	for i, spec := range specs {
		setting := settings[i]
		if setting.Key != spec.Key {
			t.Fatalf("prompt %d key = %q, want %q", i, setting.Key, spec.Key)
		}
		if setting.Title != spec.Title || setting.Description != spec.Description ||
			setting.OutputContract != spec.OutputContract {
			t.Errorf("prompt %s metadata = %+v, want spec %+v", spec.Key, setting, spec)
		}
		if setting.DefaultPrompt != spec.DefaultPrompt {
			t.Errorf("prompt %s default_prompt does not match the registry", spec.Key)
		}
		if setting.Prompt != spec.DefaultPrompt {
			t.Errorf("prompt %s prompt = %q, want the default", spec.Key, setting.Prompt)
		}
		if setting.IsCustom {
			t.Errorf("prompt %s is_custom = true, want false", spec.Key)
		}
		if setting.UpdatedAt != nil {
			t.Errorf("prompt %s updated_at = %v, want nil", spec.Key, setting.UpdatedAt)
		}
	}
}

func TestPromptServiceUpdateResolveAndReset(t *testing.T) {
	ctx := context.Background()
	d := db.NewTestDB(t)
	svc := service.NewPromptService(d)

	const custom = "  Write every overview as a haiku.  "
	updated, err := svc.UpdatePrompt(ctx, model.PromptStoryOverview, custom)
	if err != nil {
		t.Fatalf("UpdatePrompt: %v", err)
	}
	if updated.Prompt != strings.TrimSpace(custom) {
		t.Fatalf("updated prompt = %q, want trimmed %q", updated.Prompt, strings.TrimSpace(custom))
	}
	if !updated.IsCustom {
		t.Fatal("updated is_custom = false, want true")
	}
	if updated.UpdatedAt == nil {
		t.Fatal("updated updated_at = nil, want a timestamp")
	}
	var storedAt string
	if err := d.QueryRow(ctx, `SELECT updated_at FROM prompt_overrides WHERE key = ?`,
		model.PromptStoryOverview).Scan(&storedAt); err != nil {
		t.Fatalf("read stored updated_at: %v", err)
	}
	if got := db.FormatTime(*updated.UpdatedAt); got != storedAt {
		t.Fatalf("returned updated_at = %q, stored %q", got, storedAt)
	}

	resolved, err := svc.ResolvePrompt(ctx, model.PromptStoryOverview)
	if err != nil {
		t.Fatalf("ResolvePrompt: %v", err)
	}
	if resolved != strings.TrimSpace(custom) {
		t.Fatalf("resolved prompt = %q, want %q", resolved, strings.TrimSpace(custom))
	}

	settings, err := svc.ListPrompts(ctx)
	if err != nil {
		t.Fatalf("ListPrompts after update: %v", err)
	}
	stored := promptSettingsByKey(t, settings)[model.PromptStoryOverview]
	if !stored.IsCustom || stored.Prompt != strings.TrimSpace(custom) || stored.UpdatedAt == nil {
		t.Fatalf("listed override = %+v, want custom prompt with timestamp", stored)
	}

	// A second update replaces the one row instead of inserting a duplicate.
	if _, err := svc.UpdatePrompt(ctx, model.PromptStoryOverview, "Second override."); err != nil {
		t.Fatalf("second UpdatePrompt: %v", err)
	}
	var rows int
	if err := d.QueryRow(ctx, `SELECT count(*) FROM prompt_overrides WHERE key = ?`,
		model.PromptStoryOverview).Scan(&rows); err != nil {
		t.Fatalf("count overrides: %v", err)
	}
	if rows != 1 {
		t.Fatalf("override rows after second update = %d, want 1", rows)
	}

	// Saving the default (even padded with whitespace) clears the override.
	cleared, err := svc.UpdatePrompt(ctx, model.PromptStoryOverview, "  "+promptDefault(t, model.PromptStoryOverview)+"\n")
	if err != nil {
		t.Fatalf("UpdatePrompt with the default: %v", err)
	}
	if cleared.IsCustom || cleared.UpdatedAt != nil {
		t.Fatalf("cleared setting = %+v, want is_custom false and no timestamp", cleared)
	}
	if got := countPromptOverrides(t, ctx, d, model.PromptStoryOverview); got != 0 {
		t.Fatalf("override rows after saving the default = %d, want 0", got)
	}

	// Reset reports the default and removes an existing override.
	if _, err := svc.UpdatePrompt(ctx, model.PromptEditionBlurb, "Custom blurb instructions."); err != nil {
		t.Fatalf("UpdatePrompt edition blurb: %v", err)
	}
	reset, err := svc.ResetPrompt(ctx, model.PromptEditionBlurb)
	if err != nil {
		t.Fatalf("ResetPrompt: %v", err)
	}
	if reset.IsCustom || reset.UpdatedAt != nil || reset.Prompt != reset.DefaultPrompt {
		t.Fatalf("reset setting = %+v, want the default", reset)
	}
	if got := countPromptOverrides(t, ctx, d, model.PromptEditionBlurb); got != 0 {
		t.Fatalf("override rows after reset = %d, want 0", got)
	}
}

func TestPromptServiceValidation(t *testing.T) {
	ctx := context.Background()
	d := db.NewTestDB(t)
	svc := service.NewPromptService(d)

	if _, err := svc.UpdatePrompt(ctx, "unknown", "text"); !errors.Is(err, service.ErrNotFound) {
		t.Errorf("UpdatePrompt unknown key error = %v, want ErrNotFound", err)
	}
	if _, err := svc.ResolvePrompt(ctx, "unknown"); !errors.Is(err, service.ErrNotFound) {
		t.Errorf("ResolvePrompt unknown key error = %v, want ErrNotFound", err)
	}
	if _, err := svc.ResetPrompt(ctx, "unknown"); !errors.Is(err, service.ErrNotFound) {
		t.Errorf("ResetPrompt unknown key error = %v, want ErrNotFound", err)
	}

	for _, prompt := range []string{"", "   \n\t "} {
		if _, err := svc.UpdatePrompt(ctx, model.PromptTopicDiscover, prompt); !errors.Is(err, service.ErrInvalidInput) {
			t.Errorf("UpdatePrompt(%q) error = %v, want ErrInvalidInput", prompt, err)
		}
	}
	tooLong := strings.Repeat("x", 16001)
	if _, err := svc.UpdatePrompt(ctx, model.PromptTopicDiscover, tooLong); !errors.Is(err, service.ErrInvalidInput) {
		t.Errorf("UpdatePrompt(16001 runes) error = %v, want ErrInvalidInput", err)
	}
	if got := countPromptOverrides(t, ctx, d, model.PromptTopicDiscover); got != 0 {
		t.Fatalf("invalid updates stored %d rows, want 0", got)
	}

	// Exactly the limit is accepted.
	atLimit := strings.Repeat("y", 16000)
	setting, err := svc.UpdatePrompt(ctx, model.PromptTopicDiscover, atLimit)
	if err != nil {
		t.Fatalf("UpdatePrompt(16000 runes): %v", err)
	}
	if !setting.IsCustom || setting.Prompt != atLimit {
		t.Fatalf("limit update = %+v, want the 16000-rune prompt", setting)
	}
}

func TestPromptServiceBlankOverrideFallsBackToDefault(t *testing.T) {
	ctx := context.Background()
	d := db.NewTestDB(t)
	svc := service.NewPromptService(d)

	if _, err := d.Exec(ctx, `
		INSERT INTO prompt_overrides (key, prompt, updated_at)
		VALUES (?, '   ', ?)`, model.PromptEditionTopicBrief, db.Now()); err != nil {
		t.Fatalf("insert blank override: %v", err)
	}

	resolved, err := svc.ResolvePrompt(ctx, model.PromptEditionTopicBrief)
	if err != nil {
		t.Fatalf("ResolvePrompt: %v", err)
	}
	if want := promptDefault(t, model.PromptEditionTopicBrief); resolved != want {
		t.Fatalf("resolved blank override = %q, want the default", resolved)
	}
	settings, err := svc.ListPrompts(ctx)
	if err != nil {
		t.Fatalf("ListPrompts: %v", err)
	}
	setting := promptSettingsByKey(t, settings)[model.PromptEditionTopicBrief]
	if setting.IsCustom || setting.UpdatedAt != nil || setting.Prompt != setting.DefaultPrompt {
		t.Fatalf("blank override listed as %+v, want the default setting", setting)
	}
}

func countPromptOverrides(t *testing.T, ctx context.Context, d *db.DB, key string) int {
	t.Helper()
	var count int
	if err := d.QueryRow(ctx, `SELECT count(*) FROM prompt_overrides WHERE key = ?`, key).Scan(&count); err != nil {
		t.Fatalf("count overrides for %s: %v", key, err)
	}
	return count
}
