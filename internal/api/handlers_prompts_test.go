package api_test

import (
	"context"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/obra/edition/internal/api"
	"github.com/obra/edition/internal/db"
	"github.com/obra/edition/internal/model"
	"github.com/obra/edition/internal/service"
)

// newPromptsTestApp wires the prompt service into a real router and HTTP
// server. Auth may be nil to leave every route public.
func newPromptsTestApp(t *testing.T, auth *api.AuthManager) (*apiTestApp, *db.DB) {
	t.Helper()
	d := db.NewTestDB(t)
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatalf("create cookie jar: %v", err)
	}
	router := api.NewRouter(api.RouterDeps{
		Auth:    auth,
		Prompts: service.NewPromptService(d),
		SPAFS: fstest.MapFS{
			"index.html": &fstest.MapFile{Data: []byte(apiTestIndexHTML)},
		},
	})
	server := httptest.NewServer(router)
	t.Cleanup(server.Close)
	return &apiTestApp{
		db:     d,
		server: server,
		client: &http.Client{Jar: jar},
	}, d
}

type apiPromptList struct {
	Prompts []model.PromptSetting `json:"prompts"`
}

func TestAPIPromptsListDefaultsAndUpdate(t *testing.T) {
	app, d := newPromptsTestApp(t, nil)
	ctx := context.Background()

	resp := app.request(t, http.MethodGet, "/api/settings/prompts", "", nil)
	var listed apiPromptList
	decodeAPIResponse(t, resp, http.StatusOK, &listed)
	if got := resp.Header.Get("Cache-Control"); got != "no-store" {
		t.Errorf("GET prompts Cache-Control = %q, want no-store", got)
	}
	specs := model.DefaultPromptSpecs()
	if len(listed.Prompts) != len(specs) {
		t.Fatalf("GET prompts returned %d entries, want %d", len(listed.Prompts), len(specs))
	}
	for i, spec := range specs {
		setting := listed.Prompts[i]
		if setting.Key != spec.Key {
			t.Fatalf("prompt %d key = %q, want %q", i, setting.Key, spec.Key)
		}
		if setting.IsCustom || setting.UpdatedAt != nil {
			t.Errorf("default prompt %s = %+v, want no override", spec.Key, setting)
		}
		if setting.Prompt != setting.DefaultPrompt {
			t.Errorf("default prompt %s text = %q, want %q", spec.Key, setting.Prompt, setting.DefaultPrompt)
		}
	}

	defaultText := listed.Prompts[0].DefaultPrompt
	const custom = "  Rewrite every overview as a three-line haiku.  "
	resp = app.requestJSON(t, http.MethodPut, "/api/settings/prompts/story_overview", map[string]string{
		"prompt": custom,
	})
	var updated model.PromptSetting
	decodeAPIResponse(t, resp, http.StatusOK, &updated)
	if updated.Key != model.PromptStoryOverview || !updated.IsCustom || updated.Prompt != strings.TrimSpace(custom) {
		t.Fatalf("PUT override = %+v, want is_custom story overview with trimmed text", updated)
	}
	if updated.UpdatedAt == nil {
		t.Fatal("PUT override updated_at = nil, want a timestamp")
	}

	// The override is stored once and reflected by the next GET.
	var stored string
	if err := d.QueryRow(ctx, `SELECT prompt FROM prompt_overrides WHERE key = ?`,
		model.PromptStoryOverview).Scan(&stored); err != nil {
		t.Fatalf("read stored override: %v", err)
	}
	if stored != strings.TrimSpace(custom) {
		t.Fatalf("stored override = %q, want %q", stored, strings.TrimSpace(custom))
	}
	resp = app.request(t, http.MethodGet, "/api/settings/prompts", "", nil)
	decodeAPIResponse(t, resp, http.StatusOK, &listed)
	if listed.Prompts[0].Prompt != strings.TrimSpace(custom) || !listed.Prompts[0].IsCustom {
		t.Fatalf("GET after PUT story overview = %+v, want the custom prompt", listed.Prompts[0])
	}

	// Saving the built-in default clears is_custom and the stored row.
	resp = app.requestJSON(t, http.MethodPut, "/api/settings/prompts/story_overview", map[string]string{
		"prompt": "  " + defaultText + "\n",
	})
	var cleared model.PromptSetting
	decodeAPIResponse(t, resp, http.StatusOK, &cleared)
	if cleared.IsCustom || cleared.UpdatedAt != nil || cleared.Prompt != defaultText {
		t.Fatalf("PUT default text = %+v, want the default setting", cleared)
	}
	if got := countAPIOverrides(t, ctx, d, model.PromptStoryOverview); got != 0 {
		t.Fatalf("override rows after saving the default = %d, want 0", got)
	}

	// Reset removes a stored override and returns the default.
	resp = app.requestJSON(t, http.MethodPut, "/api/settings/prompts/topic_discover", map[string]string{
		"prompt": "Custom discovery instructions.",
	})
	decodeAPIResponse(t, resp, http.StatusOK, &updated)
	if !updated.IsCustom {
		t.Fatal("PUT topic discovery is_custom = false, want true")
	}
	resp = app.request(t, http.MethodDelete, "/api/settings/prompts/topic_discover", "", nil)
	var reset model.PromptSetting
	decodeAPIResponse(t, resp, http.StatusOK, &reset)
	if reset.Key != model.PromptTopicDiscover || reset.IsCustom || reset.UpdatedAt != nil {
		t.Fatalf("DELETE reset = %+v, want the default topic discovery setting", reset)
	}
	if got := countAPIOverrides(t, ctx, d, model.PromptTopicDiscover); got != 0 {
		t.Fatalf("override rows after DELETE = %d, want 0", got)
	}

	// Validation and unknown keys.
	resp = app.requestJSON(t, http.MethodPut, "/api/settings/prompts/story_overview", map[string]string{
		"prompt": "   ",
	})
	if msg := decodeAPIError(t, resp, http.StatusBadRequest); msg != "invalid input" {
		t.Errorf("PUT empty prompt error = %q, want invalid input", msg)
	}
	resp = app.requestJSON(t, http.MethodPut, "/api/settings/prompts/story_overview", map[string]string{
		"prompt": strings.Repeat("x", 16001),
	})
	if msg := decodeAPIError(t, resp, http.StatusBadRequest); msg != "invalid input" {
		t.Errorf("PUT too-long prompt error = %q, want invalid input", msg)
	}
	resp = app.requestJSON(t, http.MethodPut, "/api/settings/prompts/not_a_prompt", map[string]string{
		"prompt": "text",
	})
	if msg := decodeAPIError(t, resp, http.StatusNotFound); msg != "not found" {
		t.Errorf("PUT unknown key error = %q, want not found", msg)
	}
	resp = app.request(t, http.MethodDelete, "/api/settings/prompts/not_a_prompt", "", nil)
	if msg := decodeAPIError(t, resp, http.StatusNotFound); msg != "not found" {
		t.Errorf("DELETE unknown key error = %q, want not found", msg)
	}
}

func TestAPIPromptsRequireAuth(t *testing.T) {
	auth, err := api.NewAuthManager("hunter2", "", "test-secret")
	if err != nil {
		t.Fatalf("NewAuthManager: %v", err)
	}
	app, _ := newPromptsTestApp(t, auth)

	requests := []struct {
		method string
		path   string
		body   map[string]string
	}{
		{http.MethodGet, "/api/settings/prompts", nil},
		{http.MethodPut, "/api/settings/prompts/story_overview", map[string]string{"prompt": "text"}},
		{http.MethodDelete, "/api/settings/prompts/story_overview", nil},
	}
	for _, request := range requests {
		var resp *http.Response
		if request.body != nil {
			resp = app.requestJSON(t, request.method, request.path, request.body)
		} else {
			resp = app.request(t, request.method, request.path, "", nil)
		}
		if msg := decodeAPIError(t, resp, http.StatusUnauthorized); msg != "unauthorized" {
			t.Errorf("%s %s error = %q, want unauthorized", request.method, request.path, msg)
		}
	}
}

func TestAPIPromptsUnavailableWithoutService(t *testing.T) {
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatalf("create cookie jar: %v", err)
	}
	router := api.NewRouter(api.RouterDeps{
		SPAFS: fstest.MapFS{
			"index.html": &fstest.MapFile{Data: []byte(apiTestIndexHTML)},
		},
	})
	server := httptest.NewServer(router)
	t.Cleanup(server.Close)
	app := &apiTestApp{server: server, client: &http.Client{Jar: jar}}

	requests := []struct {
		method string
		path   string
		body   map[string]string
	}{
		{http.MethodGet, "/api/settings/prompts", nil},
		{http.MethodPut, "/api/settings/prompts/story_overview", map[string]string{"prompt": "text"}},
		{http.MethodDelete, "/api/settings/prompts/story_overview", nil},
	}
	for _, request := range requests {
		var resp *http.Response
		if request.body != nil {
			resp = app.requestJSON(t, request.method, request.path, request.body)
		} else {
			resp = app.request(t, request.method, request.path, "", nil)
		}
		if msg := decodeAPIError(t, resp, http.StatusServiceUnavailable); msg != "prompts unavailable" {
			t.Errorf("%s %s error = %q, want prompts unavailable", request.method, request.path, msg)
		}
	}
}

func countAPIOverrides(t *testing.T, ctx context.Context, d *db.DB, key string) int {
	t.Helper()
	var count int
	if err := d.QueryRow(ctx, `SELECT count(*) FROM prompt_overrides WHERE key = ?`, key).Scan(&count); err != nil {
		t.Fatalf("count prompt overrides: %v", err)
	}
	return count
}
