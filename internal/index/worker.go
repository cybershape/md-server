package index

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"md-server/internal/chunker"
	"md-server/internal/embedding"
	"md-server/internal/storage"
)

type IndexDocStats struct {
	ChunksTotal     int `json:"chunks_total"`
	ChunksCreated   int `json:"chunks_created"`
	ChunksUpdated   int `json:"chunks_updated"`
	ChunksDeleted   int `json:"chunks_deleted"`
	VectorsReused   int `json:"vectors_reused"`
	VectorsComputed int `json:"vectors_computed"`
}

func (s IndexDocStats) Changed() bool {
	return s.ChunksCreated > 0 || s.ChunksUpdated > 0 || s.ChunksDeleted > 0
}

type SyncStats struct {
	TotalDocs       int `json:"total_docs"`
	UpdatedDocs     int `json:"updated_docs"`
	UnchangedDocs   int `json:"unchanged_docs"`
	DeletedDocs     int `json:"deleted_docs"`
	FailedDocs      int `json:"failed_docs"`
	ChunksCreated   int `json:"chunks_created"`
	ChunksUpdated   int `json:"chunks_updated"`
	ChunksDeleted   int `json:"chunks_deleted"`
	VectorsReused   int `json:"vectors_reused"`
	VectorsComputed int `json:"vectors_computed"`
}

type jobKind int

const (
	jobUpsert jobKind = iota + 1
	jobDelete
)

type pendingJob struct {
	kind  jobKind
	ready time.Time
}

type Worker struct {
	store              *storage.Store
	engine             Engine
	embedder           embedding.Embedder
	chunkMaxChars      int
	chunkOverlapBlocks int
	debounce           time.Duration
	syncConcurrency    int
	logger             *slog.Logger

	docLocksMu sync.Mutex
	docLocks   map[string]*sync.Mutex

	mu      sync.Mutex
	pending map[string]pendingJob
	wakeCh  chan struct{}
	doneCh  chan struct{}
	stopCh  chan struct{}
	started bool
	stopped bool
}

func NewWorker(
	store *storage.Store,
	engine Engine,
	embedder embedding.Embedder,
	chunkMaxChars, chunkOverlapBlocks int,
	debounce time.Duration,
	syncConcurrency int,
	logger *slog.Logger,
) *Worker {
	if logger == nil {
		logger = slog.Default()
	}
	if syncConcurrency <= 0 {
		syncConcurrency = 4
	}
	return &Worker{
		store:              store,
		engine:             engine,
		embedder:           embedder,
		chunkMaxChars:      chunkMaxChars,
		chunkOverlapBlocks: chunkOverlapBlocks,
		debounce:           debounce,
		syncConcurrency:    syncConcurrency,
		logger:             logger,
		docLocks:           make(map[string]*sync.Mutex),
		pending:            make(map[string]pendingJob),
		wakeCh:             make(chan struct{}, 1),
		doneCh:             make(chan struct{}),
		stopCh:             make(chan struct{}),
	}
}

func (w *Worker) lockDoc(docPath string) func() {
	w.docLocksMu.Lock()
	mu, ok := w.docLocks[docPath]
	if !ok {
		mu = &sync.Mutex{}
		w.docLocks[docPath] = mu
	}
	w.docLocksMu.Unlock()

	mu.Lock()
	return mu.Unlock
}

func (w *Worker) Start(ctx context.Context) {
	w.mu.Lock()
	if w.started {
		w.mu.Unlock()
		return
	}
	w.started = true
	w.mu.Unlock()

	go w.loop(ctx)
}

func (w *Worker) Close() {
	w.mu.Lock()
	if !w.started || w.stopped {
		w.stopped = true
		w.mu.Unlock()
		return
	}
	w.stopped = true
	close(w.stopCh)
	w.mu.Unlock()

	<-w.doneCh
}

func (w *Worker) EnqueueUpsert(docPath string) {
	w.enqueue(docPath, jobUpsert)
}

func (w *Worker) EnqueueDelete(docPath string) {
	w.enqueue(docPath, jobDelete)
}

func (w *Worker) enqueue(docPath string, kind jobKind) {
	w.mu.Lock()
	w.pending[docPath] = pendingJob{
		kind:  kind,
		ready: time.Now().Add(w.debounce),
	}
	w.mu.Unlock()

	select {
	case w.wakeCh <- struct{}{}:
	default:
	}
}

func (w *Worker) IndexNow(ctx context.Context, docPath string) (IndexDocStats, error) {
	unlock := w.lockDoc(docPath)
	defer unlock()

	var stats IndexDocStats

	doc, err := w.store.Read(docPath)
	if err != nil {
		if errors.Is(err, storage.ErrNotFound) {
			return stats, w.engine.DeleteDocument(ctx, docPath)
		}
		return stats, err
	}

	now := time.Now().Unix()
	rawChunks := chunker.Split(doc.Path, doc.Title, doc.Content, w.chunkMaxChars, w.chunkOverlapBlocks)
	incoming := BuildLinkedChunks(doc.Path, rawChunks, now)
	stats.ChunksTotal = len(incoming)

	includeVector := w.embedder != nil && w.embedder.Enabled()
	existing, err := w.engine.ListDocChunks(ctx, doc.Path, includeVector)
	if err != nil {
		return stats, err
	}

	if includeVector && len(incoming) > 0 {
		reused, computed := w.fillChunkVectors(ctx, doc.Path, existing, incoming)
		stats.VectorsReused = reused
		stats.VectorsComputed = computed
	}

	diff := CalculateChunkDiffs(existing, incoming)
	stats.ChunksCreated = len(diff.Creating)
	stats.ChunksUpdated = len(diff.Changed)
	stats.ChunksDeleted = len(diff.Deleting)

	if diff.IsEmpty() {
		return stats, nil
	}

	for i := range diff.Changed {
		diff.Changed[i].UpdatedAt = now
	}

	upserting := make([]IndexedChunk, 0, len(diff.Creating)+len(diff.Changed))
	upserting = append(upserting, diff.Creating...)
	upserting = append(upserting, diff.Changed...)

	deletingIDs := make([]string, len(diff.Deleting))
	for i, d := range diff.Deleting {
		deletingIDs[i] = d.ChunkID
	}

	if err := w.engine.ApplyChunkDiff(ctx, deletingIDs, upserting); err != nil {
		return stats, err
	}
	return stats, nil
}

func (w *Worker) fillChunkVectors(
	ctx context.Context,
	docPath string,
	existing []IndexedChunk,
	incoming []IndexedChunk,
) (reused int, computed int) {
	// Level 1: Reuse vectors from existing chunks of the same document.
	sameDocVecs := make(map[string][]float32, len(existing))
	for _, ex := range existing {
		if len(ex.Vector) > 0 {
			sameDocVecs[ex.TextHash] = ex.Vector
		}
	}

	var missing []int
	for i := range incoming {
		if vec, ok := sameDocVecs[incoming[i].TextHash]; ok {
			incoming[i].Vector = vec
			reused++
		} else {
			missing = append(missing, i)
		}
	}
	if len(missing) == 0 {
		return reused, 0
	}

	// Level 2: Reuse vectors across the collection by text_hash.
	missingHashes := make([]string, len(missing))
	for i, idx := range missing {
		missingHashes[i] = incoming[idx].TextHash
	}
	dbVecs, err := w.engine.LoadVectorsByTextHashes(ctx, missingHashes)
	if err != nil {
		w.logger.Warn("cross-document vector lookup failed; falling back to embedding API", "path", docPath, "err", err)
	}

	var toCompute []int
	for _, idx := range missing {
		if vec, ok := dbVecs[incoming[idx].TextHash]; ok && len(vec) > 0 {
			incoming[idx].Vector = vec
			reused++
		} else {
			toCompute = append(toCompute, idx)
		}
	}
	if len(toCompute) == 0 {
		return reused, 0
	}

	// Level 3: Compute embeddings only for unique unseen texts.
	uniqueIdx := make([]int, 0, len(toCompute))
	uniqueTexts := make([]string, 0, len(toCompute))
	hashToPos := make(map[string]int, len(toCompute))
	for _, idx := range toCompute {
		h := incoming[idx].TextHash
		if _, seen := hashToPos[h]; seen {
			continue
		}
		hashToPos[h] = len(uniqueTexts)
		uniqueIdx = append(uniqueIdx, idx)
		uniqueTexts = append(uniqueTexts, incoming[idx].Content)
	}

	vecs, err := w.embedder.Embed(ctx, uniqueTexts)
	if err != nil {
		w.logger.Warn("embedding failed; indexing FTS only for new chunks", "path", docPath, "err", err)
		return reused, 0
	}

	computedVecs := make(map[string][]float32, len(uniqueIdx))
	for i, idx := range uniqueIdx {
		if i < len(vecs) && len(vecs[i]) > 0 {
			computedVecs[incoming[idx].TextHash] = vecs[i]
		}
	}
	for _, idx := range toCompute {
		if vec, ok := computedVecs[incoming[idx].TextHash]; ok {
			incoming[idx].Vector = vec
		}
	}
	return reused, len(computedVecs)
}

func (w *Worker) SyncAll(ctx context.Context) (SyncStats, error) {
	var stats SyncStats

	docs, err := w.store.List("")
	if err != nil {
		return stats, err
	}
	stats.TotalDocs = len(docs)

	diskPaths := make(map[string]struct{}, len(docs))
	for _, d := range docs {
		diskPaths[d.Path] = struct{}{}
	}

	// Concurrent worker pool for indexing all disk documents incrementally.
	workerCount := min(w.syncConcurrency, max(len(docs), 1))
	jobs := make(chan string, workerCount*2)

	var (
		mu sync.Mutex
		wg sync.WaitGroup
	)
	for i := 0; i < workerCount; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for docPath := range jobs {
				if ctx.Err() != nil {
					return
				}
				docStats, idxErr := w.IndexNow(ctx, docPath)
				mu.Lock()
				if idxErr != nil {
					stats.FailedDocs++
					w.logger.Error("sync document failed", "path", docPath, "err", idxErr)
				} else {
					if docStats.Changed() {
						stats.UpdatedDocs++
					} else {
						stats.UnchangedDocs++
					}
					stats.ChunksCreated += docStats.ChunksCreated
					stats.ChunksUpdated += docStats.ChunksUpdated
					stats.ChunksDeleted += docStats.ChunksDeleted
					stats.VectorsReused += docStats.VectorsReused
					stats.VectorsComputed += docStats.VectorsComputed
				}
				mu.Unlock()
			}
		}()
	}

enqueueLoop:
	for _, meta := range docs {
		select {
		case <-ctx.Done():
			break enqueueLoop
		case jobs <- meta.Path:
		}
	}
	close(jobs)
	wg.Wait()

	if ctx.Err() != nil {
		return stats, ctx.Err()
	}

	// Clean up orphan documents that exist in the index but were deleted on disk.
	indexedPaths, err := w.engine.ListIndexedDocPaths(ctx)
	if err != nil {
		w.logger.Warn("list indexed doc paths failed; skipping orphan cleanup", "err", err)
		return stats, nil
	}
	for _, indexedPath := range indexedPaths {
		if ctx.Err() != nil {
			return stats, ctx.Err()
		}
		if _, exists := diskPaths[indexedPath]; exists {
			continue
		}
		unlock := w.lockDoc(indexedPath)
		delErr := w.engine.DeleteDocument(ctx, indexedPath)
		unlock()
		if delErr != nil {
			w.logger.Warn("delete orphan document failed", "path", indexedPath, "err", delErr)
			continue
		}
		stats.DeletedDocs++
	}

	return stats, nil
}

func (w *Worker) loop(ctx context.Context) {
	defer close(w.doneCh)

	timer := time.NewTimer(time.Hour)
	timer.Stop()
	defer timer.Stop()

	for {
		due, nextDelay := w.popDueJobs(time.Now())
		for docPath, kind := range due {
			if ctx.Err() != nil {
				return
			}
			w.runJob(ctx, docPath, kind)
		}

		if nextDelay > 0 {
			timer.Reset(nextDelay)
		}

		select {
		case <-ctx.Done():
			return
		case <-w.stopCh:
			return
		case <-w.wakeCh:
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
		case <-timer.C:
		}
	}
}

func (w *Worker) popDueJobs(now time.Time) (map[string]jobKind, time.Duration) {
	w.mu.Lock()
	defer w.mu.Unlock()

	var (
		due       map[string]jobKind
		nextDelay time.Duration
	)
	for path, job := range w.pending {
		if !job.ready.After(now) {
			if due == nil {
				due = make(map[string]jobKind)
			}
			due[path] = job.kind
			delete(w.pending, path)
			continue
		}
		wait := job.ready.Sub(now)
		if nextDelay == 0 || wait < nextDelay {
			nextDelay = wait
		}
	}
	return due, nextDelay
}

func (w *Worker) runJob(ctx context.Context, docPath string, kind jobKind) {
	switch kind {
	case jobUpsert:
		stats, err := w.IndexNow(ctx, docPath)
		if err != nil {
			w.logger.Error("async index upsert failed", "path", docPath, "err", err)
			return
		}
		w.logger.Info("async index updated",
			"path", docPath,
			"created", stats.ChunksCreated,
			"updated", stats.ChunksUpdated,
			"deleted", stats.ChunksDeleted,
			"vectors_reused", stats.VectorsReused,
			"vectors_computed", stats.VectorsComputed,
		)
	case jobDelete:
		unlock := w.lockDoc(docPath)
		err := w.engine.DeleteDocument(ctx, docPath)
		unlock()
		if err != nil {
			w.logger.Error("async index delete failed", "path", docPath, "err", err)
		}
	}
}
