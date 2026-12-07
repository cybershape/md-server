package config

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	Addr            string
	Transport       string
	DocsDir         string
	IndexDir        string
	WebDir          string
	AuthToken       string
	ZvecLibraryPath string
	Tokenizer       string

	EmbeddingBaseURL string
	EmbeddingAPIKey  string
	EmbeddingModel   string
	EmbeddingDim     int

	RerankBaseURL  string
	RerankAPIKey   string
	RerankModel    string
	RerankTopK     int
	RerankMinScore float64
	RerankTimeout  time.Duration

	IndexDebounce      time.Duration
	SyncOnStart        bool
	SyncConcurrency    int
	ChunkMaxChars      int
	ChunkOverlapBlocks int
}

func Load(args []string) (*Config, error) {
	envFile, explicitEnvFile := extractEnvFileFlag(args)
	var (
		dotEnv map[string]string
		err    error
	)
	if envFile != "" {
		dotEnv, err = loadDotEnvFile(envFile, explicitEnvFile)
		if err != nil {
			return nil, err
		}
	}

	lookup := func(key string) (string, bool) {
		if v, ok := os.LookupEnv(key); ok {
			return v, true
		}
		if dotEnv != nil {
			if v, ok := dotEnv[key]; ok {
				return v, true
			}
		}
		return "", false
	}

	cfg := &Config{
		Addr:               envString(lookup, "MD_ADDR", ":8080"),
		Transport:          envString(lookup, "MD_TRANSPORT", "http"),
		DocsDir:            envString(lookup, "MD_DOCS_DIR", "./data/docs"),
		IndexDir:           envString(lookup, "MD_INDEX_DIR", "./data/index"),
		WebDir:             envString(lookup, "MD_WEB_DIR", "./web/dist"),
		AuthToken:          envString(lookup, "MD_AUTH_TOKEN", ""),
		ZvecLibraryPath:    envString(lookup, "ZVEC_LIBRARY_PATH", ""),
		Tokenizer:          envString(lookup, "MD_TOKENIZER", "jieba"),
		EmbeddingBaseURL:   envString(lookup, "EMBEDDING_BASE_URL", "https://api.openai.com/v1"),
		EmbeddingAPIKey:    envString(lookup, "EMBEDDING_API_KEY", ""),
		EmbeddingModel:     envString(lookup, "EMBEDDING_MODEL", "text-embedding-3-small"),
		EmbeddingDim:       envInt(lookup, "EMBEDDING_DIM", 1536),
		RerankBaseURL:      envString(lookup, "RERANK_BASE_URL", "https://api.openai.com/v1"),
		RerankAPIKey:       envString(lookup, "RERANK_API_KEY", ""),
		RerankModel:        envString(lookup, "RERANK_MODEL", "qwen3-rerank"),
		RerankTopK:         envInt(lookup, "RERANK_TOP_K", 30),
		RerankMinScore:     envFloat(lookup, "RERANK_MIN_SCORE", 0),
		RerankTimeout:      envDuration(lookup, "RERANK_TIMEOUT", 15*time.Second),
		IndexDebounce:      envDuration(lookup, "MD_INDEX_DEBOUNCE", time.Second),
		SyncOnStart:        envBool(lookup, "MD_SYNC_ON_START", true),
		SyncConcurrency:    envInt(lookup, "MD_SYNC_CONCURRENCY", 4),
		ChunkMaxChars:      envInt(lookup, "MD_CHUNK_MAX_CHARS", 1000),
		ChunkOverlapBlocks: envInt(lookup, "MD_CHUNK_OVERLAP_BLOCKS", 1),
	}

	fs := flag.NewFlagSet("md-server", flag.ContinueOnError)
	fs.StringVar(&envFile, "env-file", envFile, "path to .env file (default .env in current directory; empty to disable)")
	fs.StringVar(&cfg.Addr, "addr", cfg.Addr, "HTTP listen address (Web UI, /api/*, /mcp)")
	fs.StringVar(&cfg.Transport, "transport", cfg.Transport, "server transport: http or stdio")
	fs.StringVar(&cfg.DocsDir, "docs-dir", cfg.DocsDir, "markdown documents root directory")
	fs.StringVar(&cfg.IndexDir, "index-dir", cfg.IndexDir, "zvec index storage directory")
	fs.StringVar(&cfg.WebDir, "web-dir", cfg.WebDir, "compiled web frontend static directory (falls back to embedded UI if absent)")
	fs.StringVar(&cfg.AuthToken, "auth-token", cfg.AuthToken, "optional bearer token for /api/* and /mcp")
	fs.StringVar(&cfg.ZvecLibraryPath, "zvec-lib", cfg.ZvecLibraryPath, "path to libzvec_c_api shared library")
	fs.StringVar(&cfg.Tokenizer, "tokenizer", cfg.Tokenizer, "zvec FTS tokenizer: jieba, standard, ngram, whitespace")
	fs.StringVar(&cfg.EmbeddingBaseURL, "embedding-base-url", cfg.EmbeddingBaseURL, "OpenAI-compatible embedding API base URL")
	fs.StringVar(&cfg.EmbeddingAPIKey, "embedding-api-key", cfg.EmbeddingAPIKey, "OpenAI-compatible embedding API key")
	fs.StringVar(&cfg.EmbeddingModel, "embedding-model", cfg.EmbeddingModel, "embedding model name")
	fs.IntVar(&cfg.EmbeddingDim, "embedding-dim", cfg.EmbeddingDim, "embedding vector dimension")
	fs.StringVar(&cfg.RerankBaseURL, "rerank-base-url", cfg.RerankBaseURL, "OpenAI-compatible rerank API base URL")
	fs.StringVar(&cfg.RerankAPIKey, "rerank-api-key", cfg.RerankAPIKey, "rerank API key (empty disables reranking)")
	fs.StringVar(&cfg.RerankModel, "rerank-model", cfg.RerankModel, "rerank model name")
	fs.IntVar(&cfg.RerankTopK, "rerank-top-k", cfg.RerankTopK, "number of recall candidates sent to the rerank model")
	fs.Float64Var(&cfg.RerankMinScore, "rerank-min-score", cfg.RerankMinScore, "drop reranked chunks scoring below this relevance threshold (0 keeps all)")
	fs.DurationVar(&cfg.RerankTimeout, "rerank-timeout", cfg.RerankTimeout, "rerank request timeout")
	fs.DurationVar(&cfg.IndexDebounce, "index-debounce", cfg.IndexDebounce, "async indexing debounce duration")
	fs.BoolVar(&cfg.SyncOnStart, "sync-on-start", cfg.SyncOnStart, "index all markdown files on startup")
	fs.IntVar(&cfg.SyncConcurrency, "sync-concurrency", cfg.SyncConcurrency, "worker concurrency for full sync")
	fs.IntVar(&cfg.ChunkMaxChars, "chunk-max-chars", cfg.ChunkMaxChars, "max characters per markdown chunk")
	fs.IntVar(&cfg.ChunkOverlapBlocks, "chunk-overlap-blocks", cfg.ChunkOverlapBlocks, "number of trailing text blocks overlapped on forced splits")

	if err := fs.Parse(args); err != nil {
		return nil, err
	}

	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	return cfg, nil
}

func extractEnvFileFlag(args []string) (string, bool) {
	path := ".env"
	explicit := false
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			break
		}
		if arg == "-env-file" || arg == "--env-file" {
			if i+1 < len(args) {
				path = args[i+1]
				explicit = true
				i++
			}
			continue
		}
		if v, ok := strings.CutPrefix(arg, "--env-file="); ok {
			path = v
			explicit = true
			continue
		}
		if v, ok := strings.CutPrefix(arg, "-env-file="); ok {
			path = v
			explicit = true
			continue
		}
	}
	return path, explicit
}

func (c *Config) EmbeddingEnabled() bool {
	return strings.TrimSpace(c.EmbeddingAPIKey) != ""
}

// RerankEnabled reports whether reranking is configured. When it falls back to
// the embedding API key, reranking is only usable if embedding is enabled too.
func (c *Config) RerankEnabled() bool {
	if strings.TrimSpace(c.RerankAPIKey) != "" {
		return true
	}
	return c.RerankUseEmbeddingKey() && c.EmbeddingEnabled()
}

// RerankUseEmbeddingKey reports whether RERANK_API_KEY was left empty, in which
// case the embedding credentials are reused for reranking.
func (c *Config) RerankUseEmbeddingKey() bool {
	return strings.TrimSpace(c.RerankAPIKey) == ""
}

// RerankResolvedAPIKey returns the API key the rerank client should use.
func (c *Config) RerankResolvedAPIKey() string {
	if key := strings.TrimSpace(c.RerankAPIKey); key != "" {
		return key
	}
	return strings.TrimSpace(c.EmbeddingAPIKey)
}

// RerankResolvedBaseURL returns the base URL the rerank client should use.
func (c *Config) RerankResolvedBaseURL() string {
	if url := strings.TrimSpace(c.RerankBaseURL); url != "" && strings.TrimSpace(c.RerankAPIKey) != "" {
		return url
	}
	return strings.TrimSpace(c.EmbeddingBaseURL)
}

func (c *Config) Validate() error {
	c.Transport = strings.ToLower(strings.TrimSpace(c.Transport))
	if c.Transport != "http" && c.Transport != "stdio" {
		return fmt.Errorf("invalid transport %q: must be http or stdio", c.Transport)
	}
	if strings.TrimSpace(c.DocsDir) == "" {
		return errors.New("docs-dir must not be empty")
	}
	if strings.TrimSpace(c.IndexDir) == "" {
		return errors.New("index-dir must not be empty")
	}
	if c.EmbeddingDim <= 0 {
		return errors.New("embedding-dim must be positive")
	}
	if c.SyncConcurrency <= 0 {
		return errors.New("sync-concurrency must be positive")
	}
	if c.ChunkMaxChars <= 0 {
		return errors.New("chunk-max-chars must be positive")
	}
	if c.ChunkOverlapBlocks < 0 {
		return errors.New("chunk-overlap-blocks must be >= 0")
	}
	if c.RerankTopK <= 0 {
		return errors.New("rerank-top-k must be positive")
	}
	if c.RerankMinScore < 0 || c.RerankMinScore > 1 {
		return errors.New("rerank-min-score must be between 0 and 1")
	}
	if c.RerankEnabled() && c.RerankTimeout <= 0 {
		return errors.New("rerank-timeout must be positive")
	}
	return nil
}

type envLookupFunc func(key string) (string, bool)

func envString(lookup envLookupFunc, key, fallback string) string {
	if v, ok := lookup(key); ok {
		return v
	}
	return fallback
}

func envInt(lookup envLookupFunc, key string, fallback int) int {
	v, ok := lookup(key)
	if !ok || strings.TrimSpace(v) == "" {
		return fallback
	}
	n, err := strconv.Atoi(strings.TrimSpace(v))
	if err != nil {
		return fallback
	}
	return n
}

func envFloat(lookup envLookupFunc, key string, fallback float64) float64 {
	v, ok := lookup(key)
	if !ok || strings.TrimSpace(v) == "" {
		return fallback
	}
	f, err := strconv.ParseFloat(strings.TrimSpace(v), 64)
	if err != nil {
		return fallback
	}
	return f
}

func envBool(lookup envLookupFunc, key string, fallback bool) bool {
	v, ok := lookup(key)
	if !ok || strings.TrimSpace(v) == "" {
		return fallback
	}
	b, err := strconv.ParseBool(strings.TrimSpace(v))
	if err != nil {
		return fallback
	}
	return b
}

func envDuration(lookup envLookupFunc, key string, fallback time.Duration) time.Duration {
	v, ok := lookup(key)
	if !ok || strings.TrimSpace(v) == "" {
		return fallback
	}
	d, err := time.ParseDuration(strings.TrimSpace(v))
	if err != nil {
		return fallback
	}
	return d
}
