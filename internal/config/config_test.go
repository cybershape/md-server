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
