package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/obra/edition/internal/db"
)

// newFakeOllamaEmbeddings serves /v1/embeddings the way a local Ollama does:
// no authentication, the bare model name, and 768-dimension vectors.
func newFakeOllamaEmbeddings(t *testing.T, wantModel string, requests *atomic.Int32) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.URL.Path != "/v1/embeddings" {
			t.Errorf("path = %q, want /v1/embeddings", r.URL.Path)
			http.NotFound(w, r)
			return
		}
		if auth := r.Header.Get("Authorization"); auth != "" {
			t.Errorf("local Ollama request carried Authorization %q", auth)
		}
		var req struct {
			Model string   `json:"model"`
			Input []string `json:"input"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Errorf("decode request: %v", err)
		}
		if req.Model != wantModel {
			t.Errorf("model = %q, want %q", req.Model, wantModel)
		}
		type item struct {
			Index     int       `json:"index"`
			Embedding []float32 `json:"embedding"`
		}
		data := make([]item, len(req.Input))
		for i := range req.Input {
			vec := make([]float32, 768)
			vec[i%768] = 1
			// Answer in reverse order to prove the client reorders by index.
			data[len(req.Input)-1-i] = item{Index: i, Embedding: vec}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"object": "list", "data": data})
	}))
	t.Cleanup(srv.Close)
	return srv
}

// TestEmbedBackfillCLIUsesOllamaProviderInItsOwnVectorSpace switches the
// embeddings role from LunaRoute to Ollama and proves the backfill reaches
// only Ollama, stores vectors under the ollama/ namespace, and keeps the
// LunaRoute vectors for rollback.
func TestEmbedBackfillCLIUsesOllamaProviderInItsOwnVectorSpace(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	d := db.NewTestDB(t)
	t.Setenv("EDITION_DB_PATH", d.Path())
	lunarouteServer := newFakeLunaRoute(t)
	t.Setenv("LUNAROUTE_BASE_URL", lunarouteServer.URL+"/v1")
	t.Setenv("LUNAROUTE_API_KEY", "test-lunaroute-key")
	t.Setenv("EDITION_EMBED_MODEL", "emb-qwen3")

	feedID := insertFeed(t, ctx, d, "https://example.com/providers.xml", "Provider Feed")
	articleIDs := make([]int64, 3)
	for i := range articleIDs {
		articleIDs[i] = queryID(t, ctx, d, `
			INSERT INTO articles (feed_id, guid, url, title, content_text, published_at)
			VALUES (?, ?, ?, ?, ?, ?)
			RETURNING id`,
			feedID,
			fmt.Sprintf("provider-%d", i),
			fmt.Sprintf("https://example.com/provider/%d", i),
			fmt.Sprintf("Provider article %d", i),
			strings.Repeat(fmt.Sprintf("body %d ", i), 20),
			db.FormatTime(time.Date(2026, 11, 20, 12+i, 0, 0, 0, time.UTC)),
		)
	}

	var stdout, stderr bytes.Buffer
	if code := runCLI([]string{"embed-backfill"}, &stdout, &stderr); code != 0 {
		t.Fatalf("LunaRoute embed-backfill = %d; stderr = %s", code, stderr.String())
	}

	var ollamaRequests atomic.Int32
	ollama := newFakeOllamaEmbeddings(t, "embeddinggemma-2:270m", &ollamaRequests)
	t.Setenv("LUNAROUTE_API_KEY", "")
	t.Setenv("LUNAROUTE_BASE_URL", "http://127.0.0.1:1/v1")
	t.Setenv("EDITION_EMBED_PROVIDER", "ollama")
	t.Setenv("EDITION_EMBED_BASE_URL", ollama.URL+"/v1")
	t.Setenv("EDITION_EMBED_MODEL", "embeddinggemma-2:270m")

	stdout.Reset()
	stderr.Reset()
	if code := runCLI([]string{"embed-backfill", "--batch-size", "2"}, &stdout, &stderr); code != 0 {
		t.Fatalf("Ollama embed-backfill = %d; stderr = %s", code, stderr.String())
	}
	if ollamaRequests.Load() == 0 {
		t.Fatal("Ollama embed-backfill made no requests to the Ollama endpoint")
	}
	if got := embeddedArticleIDs(t, ctx, d, "ollama/embeddinggemma-2:270m"); !slices.Equal(got, articleIDs) {
		t.Fatalf("ollama/ vectors for %v, want %v", got, articleIDs)
	}
	if got := embeddedArticleIDs(t, ctx, d, "emb-qwen3"); !slices.Equal(got, articleIDs) {
		t.Fatalf("emb-qwen3 vectors after switching = %v, want all %v kept", got, articleIDs)
	}
	if got := queryID(t, ctx, d, `SELECT count(*) FROM article_embeddings WHERE model = 'embeddinggemma-2:270m'`); got != 0 {
		t.Fatalf("%d vectors stored under the bare Ollama model name, want 0", got)
	}
}

func TestEmbedBackfillCLINamesMissingProvider(t *testing.T) {
	d := db.NewTestDB(t)
	t.Setenv("EDITION_DB_PATH", d.Path())
	t.Setenv("LUNAROUTE_API_KEY", "")
	t.Setenv("EDITION_EMBED_PROVIDER", "")
	t.Setenv("EDITION_EMBED_API_KEY", "")

	var stdout, stderr bytes.Buffer
	if code := runCLI([]string{"embed-backfill"}, &stdout, &stderr); code != 1 {
		t.Fatalf("embed-backfill without a provider = %d, want 1", code)
	}
	if !strings.Contains(stderr.String(), "LUNAROUTE_API_KEY or EDITION_EMBED_PROVIDER is required") {
		t.Fatalf("stderr = %q", stderr.String())
	}
}

// TestClusterEvalCLINormalizesOllamaEmbedModels runs cluster-eval with bare
// --embed names against the Ollama provider and proves vectors are stored
// under the ollama/ namespace and never under the bare model name.
func TestClusterEvalCLINormalizesOllamaEmbedModels(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	d := db.NewTestDB(t)
	t.Setenv("EDITION_DB_PATH", d.Path())
	server := newFakeLunaRoute(t)
	t.Setenv("LUNAROUTE_BASE_URL", server.URL+"/v1")
	t.Setenv("LUNAROUTE_API_KEY", "test-lunaroute-key")
	t.Setenv("EDITION_EMBED_PROVIDER", "ollama")
	t.Setenv("EDITION_EMBED_BASE_URL", server.URL+"/v1")
	t.Setenv("EDITION_EMBED_MODEL", "m1")
	t.Setenv("EDITION_EMBED_API_KEY", "")
	t.Setenv("EDITION_DECIDER_PROVIDER", "")
	t.Setenv("EDITION_DECIDER_API_KEY", "")
	t.Setenv("EDITION_LLM_PROVIDER", "")
	t.Setenv("EDITION_LLM_API_KEY", "")
	t.Setenv("OLLAMA_API_KEY", "")

	feedID := insertFeed(t, ctx, d, "https://example.com/cluster-eval.xml", "Eval Feed")
	articleID := queryID(t, ctx, d, `
		INSERT INTO articles (feed_id, guid, url, title, content_text, published_at)
		VALUES (?, ?, ?, ?, ?, ?)
		RETURNING id`,
		feedID,
		"cluster-eval-ollama",
		"https://example.com/cluster-eval/ollama",
		"Ollama eval article",
		strings.Repeat("eval body ", 20),
		db.FormatTime(time.Now().UTC().Add(-time.Hour)),
	)

	var stdout, stderr bytes.Buffer
	if code := runCLI([]string{
		"cluster-eval",
		"--days", "7",
		"--embed", "m1,m2",
		"--deciders", "pplx-decider-v1.3",
		"--out", t.TempDir(),
		"--llm", "deepseek-4.1-flash-background",
	}, &stdout, &stderr); code != 0 {
		t.Fatalf("cluster-eval with Ollama = %d; stderr = %s", code, stderr.String())
	}
	for _, modelName := range []string{"ollama/m1", "ollama/m2"} {
		if got := embeddedArticleIDs(t, ctx, d, modelName); !slices.Equal(got, []int64{articleID}) {
			t.Fatalf("%s vectors for %v, want [%d]", modelName, got, articleID)
		}
	}
	for _, bare := range []string{"m1", "m2"} {
		if got := queryID(t, ctx, d, `SELECT count(*) FROM article_embeddings WHERE model = ?`, bare); got != 0 {
			t.Fatalf("%d vectors stored under bare model %q, want 0", got, bare)
		}
	}
}
