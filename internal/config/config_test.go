package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestParseDotEnv(t *testing.T) {
	raw := "\uFEFF" + strings.Join([]string{
		"# full line comment",
		"",
		"MD_ADDR=:9090 # inline comment",
		"export MD_DOCS_DIR=./notes",
		`MD_AUTH_TOKEN="abc=123#not-comment" # trailing comment`,
		`EMBEDDING_BASE_URL='http://localhost:11434/v1#keep' # single quotes`,
		`ESCAPED="line1\nline2\t\"quoted\"\\end"`,
		"EMPTY_VAL=",
		"HASH_NO_SPACE=foo#bar",
	}, "\r\n")

	got, err := parseDotEnv(strings.NewReader(raw))
	if err != nil {
		t.Fatalf("parseDotEnv failed: %v", err)
	}

	want := map[string]string{
		"MD_ADDR":            ":9090",
		"MD_DOCS_DIR":        "./notes",
		"MD_AUTH_TOKEN":      "abc=123#not-comment",
		"EMBEDDING_BASE_URL": "http://localhost:11434/v1#keep",
		"ESCAPED":            "line1\nline2\t\"quoted\"\\end",
		"EMPTY_VAL":          "",
		"HASH_NO_SPACE":      "foo#bar",
	}
	for k, w := range want {
		if got[k] != w {
			t.Errorf("key %q = %q, want %q", k, got[k], w)
		}
	}
}

func TestParseDotEnvErrors(t *testing.T) {
	cases := []struct {
		name  string
		input string
	}{
		{"missing equals", "MD_ADDR :8080"},
		{"invalid key", "123BAD=value"},
		{"unterminated single quote", "MD_ADDR=':8080"},
		{"unterminated double quote", `MD_ADDR=":8080`},
		{"trailing garbage after quote", `MD_ADDR=":8080" extra`},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := parseDotEnv(strings.NewReader(tc.input)); err == nil {
				t.Fatalf("expected error for %q, got nil", tc.input)
			}
		})
	}
}

func TestLoadFromCurrentDirDotEnvAndPrecedence(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)

	dotEnvContent := strings.Join([]string{
		"MD_ADDR=:9001",
		"MD_DOCS_DIR=./env-docs",
		"MD_INDEX_DIR=./env-index",
		"MD_AUTH_TOKEN=from-dotenv",
		"EMBEDDING_API_KEY=sk-dotenv",
		"EMBEDDING_DIM=768",
		"MD_INDEX_DEBOUNCE=2s",
		"MD_SYNC_ON_START=false",
		"MD_SYNC_CONCURRENCY=8",
		"MD_CHUNK_MAX_CHARS=1200",
		"MD_CHUNK_OVERLAP_BLOCKS=2",
	}, "\n")
	if err := os.WriteFile(filepath.Join(dir, ".env"), []byte(dotEnvContent), 0o600); err != nil {
		t.Fatalf("write .env: %v", err)
	}

	// Process env overrides .env, and CLI flags override both.
	t.Setenv("MD_DOCS_DIR", "./os-env-docs")
	t.Setenv("MD_ADDR", ":9002")

	cfg, err := Load([]string{"--addr", ":9003", "--chunk-max-chars", "1500"})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	if cfg.Addr != ":9003" {
		t.Errorf("Addr = %q, want :9003 (CLI precedence)", cfg.Addr)
	}
	if cfg.DocsDir != "./os-env-docs" {
		t.Errorf("DocsDir = %q, want ./os-env-docs (OS env precedence)", cfg.DocsDir)
	}
	if cfg.IndexDir != "./env-index" {
		t.Errorf("IndexDir = %q, want ./env-index (.env value)", cfg.IndexDir)
	}
	if cfg.AuthToken != "from-dotenv" {
		t.Errorf("AuthToken = %q, want from-dotenv", cfg.AuthToken)
	}
	if !cfg.EmbeddingEnabled() || cfg.EmbeddingAPIKey != "sk-dotenv" {
		t.Errorf("EmbeddingAPIKey = %q, want sk-dotenv", cfg.EmbeddingAPIKey)
	}
	if cfg.EmbeddingDim != 768 {
		t.Errorf("EmbeddingDim = %d, want 768", cfg.EmbeddingDim)
	}
	if cfg.IndexDebounce != 2*time.Second {
		t.Errorf("IndexDebounce = %v, want 2s", cfg.IndexDebounce)
	}
	if cfg.SyncOnStart {
		t.Errorf("SyncOnStart = true, want false")
	}
	if cfg.SyncConcurrency != 8 {
		t.Errorf("SyncConcurrency = %d, want 8", cfg.SyncConcurrency)
	}
	if cfg.ChunkMaxChars != 1500 {
		t.Errorf("ChunkMaxChars = %d, want 1500 (CLI precedence)", cfg.ChunkMaxChars)
	}
	if cfg.ChunkOverlapBlocks != 2 {
		t.Errorf("ChunkOverlapBlocks = %d, want 2", cfg.ChunkOverlapBlocks)
	}
}

func TestLoadWithoutDotEnvAndCustomEnvFile(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)

	// Missing default .env is ignored.
	cfg, err := Load(nil)
	if err != nil {
		t.Fatalf("Load without .env failed: %v", err)
	}
	if cfg.Addr != ":8080" {
		t.Errorf("Addr = %q, want :8080", cfg.Addr)
	}

	// Explicit missing --env-file returns an error.
	if _, err := Load([]string{"--env-file", "missing.env"}); err == nil {
		t.Fatalf("expected error for missing explicit --env-file")
	}

	// Explicit custom --env-file loads values.
	customPath := filepath.Join(dir, "custom.env")
	if err := os.WriteFile(customPath, []byte("MD_ADDR=:7777\n"), 0o600); err != nil {
		t.Fatalf("write custom.env: %v", err)
	}
	cfg, err = Load([]string{"--env-file=" + customPath})
	if err != nil {
		t.Fatalf("Load custom env file: %v", err)
	}
	if cfg.Addr != ":7777" {
		t.Errorf("Addr = %q, want :7777", cfg.Addr)
	}

	// Empty --env-file disables loading default .env.
	if err := os.WriteFile(filepath.Join(dir, ".env"), []byte("MD_ADDR=:6666\n"), 0o600); err != nil {
		t.Fatalf("write .env: %v", err)
	}
	cfg, err = Load([]string{"--env-file="})
	if err != nil {
		t.Fatalf("Load disabled env file: %v", err)
	}
	if cfg.Addr != ":8080" {
		t.Errorf("Addr = %q, want :8080 when --env-file is empty", cfg.Addr)
	}
}

func TestRerankConfigDefaults(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)

	cfg, err := Load([]string{"--env-file="})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	if cfg.RerankModel != "qwen3-rerank" {
		t.Errorf("RerankModel = %q, want qwen3-rerank", cfg.RerankModel)
	}
	if cfg.RerankTopK != 30 {
		t.Errorf("RerankTopK = %d, want 30", cfg.RerankTopK)
	}
	if cfg.RerankMinScore != 0 {
		t.Errorf("RerankMinScore = %v, want 0", cfg.RerankMinScore)
	}
	if cfg.RerankTimeout != 15*time.Second {
		t.Errorf("RerankTimeout = %v, want 15s", cfg.RerankTimeout)
	}
	// Without any API key, reranking must stay disabled.
	if cfg.RerankEnabled() {
		t.Error("RerankEnabled() = true with no API key configured")
	}
}

func TestRerankConfigFromEnv(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)

	t.Setenv("RERANK_BASE_URL", "https://example.invalid/compatible-api/v1")
	t.Setenv("RERANK_API_KEY", "sk-rerank")
	t.Setenv("RERANK_MODEL", "qwen3.7-text-rerank")
	t.Setenv("RERANK_TOP_K", "50")
	t.Setenv("RERANK_MIN_SCORE", "0.35")
	t.Setenv("RERANK_TIMEOUT", "8s")

	cfg, err := Load([]string{"--env-file="})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	if !cfg.RerankEnabled() {
		t.Error("RerankEnabled() = false with RERANK_API_KEY set")
	}
	if cfg.RerankModel != "qwen3.7-text-rerank" {
		t.Errorf("RerankModel = %q", cfg.RerankModel)
	}
	if cfg.RerankTopK != 50 {
		t.Errorf("RerankTopK = %d, want 50", cfg.RerankTopK)
	}
	if cfg.RerankMinScore != 0.35 {
		t.Errorf("RerankMinScore = %v, want 0.35", cfg.RerankMinScore)
	}
	if cfg.RerankTimeout != 8*time.Second {
		t.Errorf("RerankTimeout = %v, want 8s", cfg.RerankTimeout)
	}
	if cfg.RerankResolvedAPIKey() != "sk-rerank" {
		t.Errorf("RerankResolvedAPIKey() = %q", cfg.RerankResolvedAPIKey())
	}
	if cfg.RerankResolvedBaseURL() != "https://example.invalid/compatible-api/v1" {
		t.Errorf("RerankResolvedBaseURL() = %q", cfg.RerankResolvedBaseURL())
	}
}

func TestRerankFallsBackToEmbeddingCredentials(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)

	t.Setenv("EMBEDDING_BASE_URL", "https://dashscope.aliyuncs.com/compatible-mode/v1")
	t.Setenv("EMBEDDING_API_KEY", "sk-embed")

	cfg, err := Load([]string{"--env-file="})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	// With only embedding credentials configured, reranking reuses them.
	if !cfg.RerankEnabled() {
		t.Error("RerankEnabled() should be true when it can reuse the embedding key")
	}
	if cfg.RerankResolvedAPIKey() != "sk-embed" {
		t.Errorf("RerankResolvedAPIKey() = %q, want sk-embed", cfg.RerankResolvedAPIKey())
	}
	if cfg.RerankResolvedBaseURL() != "https://dashscope.aliyuncs.com/compatible-mode/v1" {
		t.Errorf("RerankResolvedBaseURL() = %q", cfg.RerankResolvedBaseURL())
	}
}

func TestRerankDisabledWithoutAnyKey(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)

	cfg, err := Load([]string{"--env-file="})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.RerankEnabled() {
		t.Error("RerankEnabled() must be false when neither key is configured")
	}
}

func TestRerankConfigValidation(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)

	cases := []struct {
		name string
		args []string
	}{
		{"top-k zero", []string{"--env-file=", "--rerank-top-k", "0"}},
		{"top-k negative", []string{"--env-file=", "--rerank-top-k", "-5"}},
		{"min-score above 1", []string{"--env-file=", "--rerank-min-score", "1.5"}},
		{"min-score negative", []string{"--env-file=", "--rerank-min-score", "-0.1"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := Load(tc.args); err == nil {
				t.Fatalf("expected a validation error for %v", tc.args)
			}
		})
	}

	// Boundary values must be accepted.
	for _, args := range [][]string{
		{"--env-file=", "--rerank-min-score", "0"},
		{"--env-file=", "--rerank-min-score", "1"},
	} {
		if _, err := Load(args); err != nil {
			t.Errorf("Load(%v) = %v, want success", args, err)
		}
	}
}
