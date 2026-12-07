package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	zvec "github.com/zvec-ai/zvec-go"

	"md-server/internal/config"
	"md-server/internal/embedding"
	"md-server/internal/index"
	"md-server/internal/mcpserver"
	"md-server/internal/rerank"
	"md-server/internal/service"
	"md-server/internal/storage"
	"md-server/internal/web"
)

func main() {
	cfg, err := config.Load(os.Args[1:])
	if err != nil {
		slog.Error("load config failed", "err", err)
		os.Exit(1)
	}

	logOutput := os.Stdout
	if cfg.Transport == "stdio" {
		logOutput = os.Stderr
	}
	logger := slog.New(slog.NewTextHandler(logOutput, &slog.HandlerOptions{Level: slog.LevelInfo}))
	slog.SetDefault(logger)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	store, err := storage.New(cfg.DocsDir)
	if err != nil {
		logger.Error("init markdown storage failed", "err", err)
		os.Exit(1)
	}

	engine, err := index.OpenZvec(index.ZvecOptions{
		IndexDir:    cfg.IndexDir,
		LibraryPath: cfg.ZvecLibraryPath,
		Tokenizer:   cfg.Tokenizer,
		VectorDim:   cfg.EmbeddingDim,
	})
	if err != nil {
		logger.Error("open zvec index failed", "err", err)
		os.Exit(1)
	}
	defer func() {
		if err := engine.Close(); err != nil {
			logger.Warn("close zvec engine failed", "err", err)
		}
		_ = zvec.Shutdown()
	}()

	var embedder embedding.Embedder
	if cfg.EmbeddingEnabled() {
		embedder = embedding.NewOpenAIClient(
			cfg.EmbeddingBaseURL,
			cfg.EmbeddingAPIKey,
			cfg.EmbeddingModel,
			cfg.EmbeddingDim,
		)
		logger.Info("embedding enabled", "base_url", cfg.EmbeddingBaseURL, "model", cfg.EmbeddingModel, "dim", cfg.EmbeddingDim)
	} else {
		embedder = embedding.NewNoop(cfg.EmbeddingDim)
		logger.Warn("EMBEDDING_API_KEY is empty; vector search disabled, running in full-text search mode")
	}

	var reranker rerank.Reranker = rerank.NewNoop()
	if cfg.RerankEnabled() {
		reranker = rerank.NewOpenAIClientWithTimeout(
			cfg.RerankResolvedBaseURL(),
			cfg.RerankResolvedAPIKey(),
			cfg.RerankModel,
			cfg.RerankTimeout,
		)
		logger.Info("rerank enabled",
			"base_url", cfg.RerankResolvedBaseURL(),
			"model", cfg.RerankModel,
			"top_k", cfg.RerankTopK,
			"min_score", cfg.RerankMinScore,
			"timeout", cfg.RerankTimeout,
		)
	} else {
		logger.Info("rerank disabled; set RERANK_API_KEY (or EMBEDDING_API_KEY) to enable reranking")
	}

	worker := index.NewWorker(
		store,
		engine,
		embedder,
		cfg.ChunkMaxChars,
		cfg.ChunkOverlapBlocks,
		cfg.IndexDebounce,
		cfg.SyncConcurrency,
		logger,
	)
	worker.Start(ctx)
	defer worker.Close()

	svc := service.NewWithRerank(store, engine, embedder, worker, reranker, cfg.RerankTopK, cfg.RerankMinScore)

	if cfg.SyncOnStart {
		go func() {
			stats, syncErr := worker.SyncAll(ctx)
			if syncErr != nil && !errors.Is(syncErr, context.Canceled) {
				logger.Warn("startup index sync finished with error", "stats", stats, "err", syncErr)
				return
			}
			logger.Info("startup index sync completed",
				"total_docs", stats.TotalDocs,
				"updated_docs", stats.UpdatedDocs,
				"unchanged_docs", stats.UnchangedDocs,
				"deleted_docs", stats.DeletedDocs,
				"failed_docs", stats.FailedDocs,
				"chunks_created", stats.ChunksCreated,
				"chunks_updated", stats.ChunksUpdated,
				"chunks_deleted", stats.ChunksDeleted,
				"vectors_reused", stats.VectorsReused,
				"vectors_computed", stats.VectorsComputed,
			)
		}()
	}

	mcpSrv := mcpserver.New(svc)

	if cfg.Transport == "stdio" {
		logger.Info("starting md-server in MCP stdio mode", "docs_dir", store.RootDir())
		if err := mcpSrv.RunStdio(ctx); err != nil && !errors.Is(err, context.Canceled) {
			logger.Error("mcp stdio server exited with error", "err", err)
			os.Exit(1)
		}
		return
	}

	handler := web.NewHandler(svc, mcpSrv.StreamableHTTPHandler(logger), cfg.AuthToken, cfg.WebDir)
	httpSrv := &http.Server{
		Addr:              cfg.Addr,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
	}

	webSource := handler.ServingDir()
	if webSource == "" {
		webSource = "embedded"
	}

	errCh := make(chan error, 1)
	go func() {
		logger.Info("md-server listening",
			"addr", cfg.Addr,
			"web_ui", "/",
			"web_source", webSource,
			"mcp_endpoint", "/mcp",
			"docs_dir", store.RootDir(),
		)
		errCh <- httpSrv.ListenAndServe()
	}()

	select {
	case <-ctx.Done():
		logger.Info("shutting down md-server")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := httpSrv.Shutdown(shutdownCtx); err != nil {
			logger.Warn("http shutdown error", "err", err)
		}
	case err := <-errCh:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("http server error", "err", err)
			os.Exit(1)
		}
	}
}
