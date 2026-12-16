package index

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"

	zvec "github.com/zvec-ai/zvec-go"
)

const (
	collectionName    = "markdown_chunks"
	fieldDocPath      = "doc_path"
	fieldTextHash     = "text_hash"
	fieldPrevChunkID  = "prev_chunk_id"
	fieldNextChunkID  = "next_chunk_id"
	fieldHeading      = "heading"
	fieldContent      = "content"
	fieldStartLine    = "start_line"
	fieldEndLine      = "end_line"
	fieldCreatedAt    = "created_at"
	fieldUpdatedAt    = "updated_at"
	fieldEmbedding    = "embedding"
	defaultRRFConst   = 60
	maxChunksPerDoc   = 10000
	hashLookupBatchSz = 50
)

var (
	zvecInitOnce sync.Once
	zvecInitErr  error
)

type ZvecOptions struct {
	IndexDir    string
	LibraryPath string
	Tokenizer   string
	VectorDim   int
}

type ZvecEngine struct {
	mu         sync.RWMutex
	collection *zvec.Collection
	closed     bool
}

func OpenZvec(opts ZvecOptions) (*ZvecEngine, error) {
	if opts.VectorDim <= 0 {
		return nil, errors.New("vector dimension must be positive")
	}
	if opts.Tokenizer == "" {
		opts.Tokenizer = "jieba"
	}

	configureLibraryPath(opts.LibraryPath)

	zvecInitOnce.Do(func() {
		zvecInitErr = zvec.Initialize(nil)
	})
	if zvecInitErr != nil {
		return nil, fmt.Errorf("initialize zvec (hint: run `make fetch-lib` or set ZVEC_LIBRARY_PATH): %w", zvecInitErr)
	}

	absDir, err := filepath.Abs(opts.IndexDir)
	if err != nil {
		return nil, fmt.Errorf("resolve index dir: %w", err)
	}

	col, err := openOrCreateCollection(absDir, opts.Tokenizer, uint32(opts.VectorDim))
	if err != nil {
		return nil, err
	}

	return &ZvecEngine{collection: col}, nil
}

func openOrCreateCollection(dir, tokenizer string, dim uint32) (*zvec.Collection, error) {
	entries, err := os.ReadDir(dir)
	if err == nil && len(entries) > 0 {
		col, openErr := zvec.Open(dir, nil)
		if openErr != nil {
			return nil, fmt.Errorf("open zvec collection at %s: %w", dir, openErr)
		}
		return col, nil
	}
	if err == nil && len(entries) == 0 {
		if rmErr := os.Remove(dir); rmErr != nil {
			return nil, fmt.Errorf("prepare empty index dir: %w", rmErr)
		}
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("inspect index dir: %w", err)
	}

	if err := os.MkdirAll(filepath.Dir(dir), 0o755); err != nil {
		return nil, fmt.Errorf("create index parent dir: %w", err)
	}

	schema, err := buildSchema(tokenizer, dim)
	if err != nil {
		return nil, err
	}
	defer schema.Destroy()

	col, err := zvec.CreateAndOpen(dir, schema, nil)
	if err != nil {
		return nil, fmt.Errorf("create zvec collection at %s: %w", dir, err)
	}
	return col, nil
}

func buildSchema(tokenizer string, dim uint32) (*zvec.CollectionSchema, error) {
	schema := zvec.NewCollectionSchema(collectionName)
	if schema == nil {
		return nil, errors.New("failed to allocate zvec collection schema")
	}

	cleanup := true
	defer func() {
		if cleanup {
			schema.Destroy()
		}
	}()

	docPathField := zvec.NewFieldSchema(fieldDocPath, zvec.DataTypeString, false, 0)
	defer docPathField.Destroy()
	docPathIdx, err := zvec.NewInvertIndexParams(false, true)
	if err != nil {
		return nil, fmt.Errorf("create doc_path invert index params: %w", err)
	}
	defer docPathIdx.Destroy()
	if err := docPathField.SetIndexParams(docPathIdx); err != nil {
		return nil, fmt.Errorf("set doc_path index params: %w", err)
	}
	if err := schema.AddField(docPathField); err != nil {
		return nil, fmt.Errorf("add doc_path field: %w", err)
	}

	textHashField := zvec.NewFieldSchema(fieldTextHash, zvec.DataTypeString, false, 0)
	defer textHashField.Destroy()
	textHashIdx, err := zvec.NewInvertIndexParams(false, false)
	if err != nil {
		return nil, fmt.Errorf("create text_hash invert index params: %w", err)
	}
	defer textHashIdx.Destroy()
	if err := textHashField.SetIndexParams(textHashIdx); err != nil {
		return nil, fmt.Errorf("set text_hash index params: %w", err)
	}
	if err := schema.AddField(textHashField); err != nil {
		return nil, fmt.Errorf("add text_hash field: %w", err)
	}

	prevField := zvec.NewFieldSchema(fieldPrevChunkID, zvec.DataTypeString, true, 0)
	defer prevField.Destroy()
	if err := schema.AddField(prevField); err != nil {
		return nil, fmt.Errorf("add prev_chunk_id field: %w", err)
	}

	nextField := zvec.NewFieldSchema(fieldNextChunkID, zvec.DataTypeString, true, 0)
	defer nextField.Destroy()
	if err := schema.AddField(nextField); err != nil {
		return nil, fmt.Errorf("add next_chunk_id field: %w", err)
	}

	headingField := zvec.NewFieldSchema(fieldHeading, zvec.DataTypeString, true, 0)
	defer headingField.Destroy()
	if err := schema.AddField(headingField); err != nil {
		return nil, fmt.Errorf("add heading field: %w", err)
	}

	contentField := zvec.NewFieldSchema(fieldContent, zvec.DataTypeString, false, 0)
	defer contentField.Destroy()
	ftsParams, err := zvec.NewFTSIndexParams(tokenizer, []string{"lowercase"}, "")
	if err != nil {
		return nil, fmt.Errorf("create FTS index params: %w", err)
	}
	defer ftsParams.Destroy()
	if err := contentField.SetIndexParams(ftsParams); err != nil {
		return nil, fmt.Errorf("set content FTS params: %w", err)
	}
	if err := schema.AddField(contentField); err != nil {
		return nil, fmt.Errorf("add content field: %w", err)
	}

	startLineField := zvec.NewFieldSchema(fieldStartLine, zvec.DataTypeInt32, false, 0)
	defer startLineField.Destroy()
	if err := schema.AddField(startLineField); err != nil {
		return nil, fmt.Errorf("add start_line field: %w", err)
	}

	endLineField := zvec.NewFieldSchema(fieldEndLine, zvec.DataTypeInt32, false, 0)
	defer endLineField.Destroy()
	if err := schema.AddField(endLineField); err != nil {
		return nil, fmt.Errorf("add end_line field: %w", err)
	}

	createdAtField := zvec.NewFieldSchema(fieldCreatedAt, zvec.DataTypeInt64, false, 0)
	defer createdAtField.Destroy()
	if err := schema.AddField(createdAtField); err != nil {
		return nil, fmt.Errorf("add created_at field: %w", err)
	}

	updatedAtField := zvec.NewFieldSchema(fieldUpdatedAt, zvec.DataTypeInt64, false, 0)
	defer updatedAtField.Destroy()
	if err := schema.AddField(updatedAtField); err != nil {
		return nil, fmt.Errorf("add updated_at field: %w", err)
	}

	embField := zvec.NewFieldSchema(fieldEmbedding, zvec.DataTypeVectorFP32, true, dim)
	defer embField.Destroy()
	hnswParams, err := zvec.NewHNSWIndexParams(zvec.MetricTypeCosine, 16, 200)
	if err != nil {
		return nil, fmt.Errorf("create HNSW index params: %w", err)
	}
	defer hnswParams.Destroy()
	if err := embField.SetIndexParams(hnswParams); err != nil {
		return nil, fmt.Errorf("set embedding index params: %w", err)
	}
	if err := schema.AddField(embField); err != nil {
		return nil, fmt.Errorf("add embedding field: %w", err)
	}

	cleanup = false
	return schema, nil
}

func (e *ZvecEngine) ListDocChunks(_ context.Context, docPath string, includeVector bool) ([]IndexedChunk, error) {
	e.mu.RLock()
	defer e.mu.RUnlock()
	if e.closed {
		return nil, errors.New("zvec engine is closed")
	}

	q := zvec.NewSearchQuery()
	defer q.Destroy()

	filter := fmt.Sprintf("%s = '%s'", fieldDocPath, escapeFilterLiteral(docPath))
	if err := q.SetFilter(filter); err != nil {
		return nil, err
	}
	if err := q.SetTopK(maxChunksPerDoc); err != nil {
		return nil, err
	}
	if err := q.SetIncludeVector(includeVector); err != nil {
		return nil, err
	}
	if err := q.SetOutputFields(allChunkFields()); err != nil {
		return nil, err
	}

	docs, err := e.collection.Query(q)
	if err != nil {
		return nil, fmt.Errorf("zvec list doc chunks %s: %w", docPath, err)
	}
	defer zvec.FreeDocs(docs)

	chunks := make([]IndexedChunk, 0, len(docs))
	for _, d := range docs {
		chunks = append(chunks, docToIndexedChunk(d, includeVector))
	}
	return chunks, nil
}

func (e *ZvecEngine) LoadVectorsByTextHashes(_ context.Context, textHashes []string) (map[string][]float32, error) {
	if len(textHashes) == 0 {
		return nil, nil
	}

	e.mu.RLock()
	defer e.mu.RUnlock()
	if e.closed {
		return nil, errors.New("zvec engine is closed")
	}

	unique := dedupeStrings(textHashes)
	result := make(map[string][]float32, len(unique))

	for start := 0; start < len(unique); start += hashLookupBatchSz {
		end := min(start+hashLookupBatchSz, len(unique))
		batch := unique[start:end]

		quoted := make([]string, len(batch))
		for i, h := range batch {
			quoted[i] = "'" + escapeFilterLiteral(h) + "'"
		}
		filter := fmt.Sprintf("%s in (%s)", fieldTextHash, strings.Join(quoted, ", "))

		q := zvec.NewSearchQuery()
		if err := q.SetFilter(filter); err != nil {
			q.Destroy()
			return nil, err
		}
		if err := q.SetTopK(max(len(batch)*4, 64)); err != nil {
			q.Destroy()
			return nil, err
		}
		if err := q.SetIncludeVector(true); err != nil {
			q.Destroy()
			return nil, err
		}
		if err := q.SetOutputFields([]string{fieldTextHash}); err != nil {
			q.Destroy()
			return nil, err
		}

		docs, err := e.collection.Query(q)
		q.Destroy()
		if err != nil {
			return nil, fmt.Errorf("zvec load vectors by text_hash: %w", err)
		}

		for _, d := range docs {
			h, _ := d.GetStringField(fieldTextHash)
			if h == "" {
				continue
			}
			if _, exists := result[h]; exists {
				continue
			}
			if d.HasFieldValue(fieldEmbedding) && !d.IsFieldNull(fieldEmbedding) {
				if vec, vecErr := d.GetVectorFP32Field(fieldEmbedding); vecErr == nil && len(vec) > 0 {
					result[h] = vec
				}
			}
		}
		zvec.FreeDocs(docs)
	}

	return result, nil
}

func (e *ZvecEngine) ApplyChunkDiff(_ context.Context, deletingIDs []string, upserting []IndexedChunk) error {
	if len(deletingIDs) == 0 && len(upserting) == 0 {
		return nil
	}

	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return errors.New("zvec engine is closed")
	}

	if len(upserting) > 0 {
		docs := make([]*zvec.Doc, 0, len(upserting))
		defer func() {
			for _, d := range docs {
				d.Destroy()
			}
		}()

		for _, ch := range upserting {
			doc, err := indexedChunkToDoc(ch)
			if err != nil {
				return err
			}
			docs = append(docs, doc)
		}

		res, err := e.collection.Upsert(docs)
		if err != nil {
			return fmt.Errorf("zvec upsert diff (%d chunks): %w", len(docs), err)
		}
		if res != nil && res.ErrorCount > 0 {
			return fmt.Errorf("zvec upsert diff had %d errors", res.ErrorCount)
		}
	}

	if len(deletingIDs) > 0 {
		res, err := e.collection.Delete(deletingIDs)
		if err != nil {
			return fmt.Errorf("zvec delete diff (%d chunks): %w", len(deletingIDs), err)
		}
		if res != nil && res.ErrorCount > 0 {
			return fmt.Errorf("zvec delete diff had %d errors", res.ErrorCount)
		}
	}

	return nil
}

func (e *ZvecEngine) ListIndexedDocPaths(_ context.Context) ([]string, error) {
	e.mu.RLock()
	defer e.mu.RUnlock()
	if e.closed {
		return nil, errors.New("zvec engine is closed")
	}

	opts := zvec.NewIteratorOptions()
	defer opts.Destroy()
	if err := opts.SetIncludeVector(false); err != nil {
		return nil, err
	}
	if err := opts.SetOutputFields([]string{fieldDocPath}); err != nil {
		return nil, err
	}

	iter, err := e.collection.CreateIterator(opts)
	if err != nil {
		return nil, fmt.Errorf("zvec create iterator: %w", err)
	}
	defer iter.Close()

	seen := make(map[string]struct{})
	for {
		doc, nextErr := iter.Next()
		if errors.Is(nextErr, io.EOF) {
			break
		}
		if nextErr != nil {
			return nil, fmt.Errorf("zvec iterate docs: %w", nextErr)
		}
		docPath, _ := doc.GetStringField(fieldDocPath)
		doc.Destroy()
		if docPath != "" {
			seen[docPath] = struct{}{}
		}
	}

	paths := make([]string, 0, len(seen))
	for p := range seen {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	return paths, nil
}

func (e *ZvecEngine) DeleteDocument(_ context.Context, docPath string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return errors.New("zvec engine is closed")
	}
	filter := fmt.Sprintf("%s = '%s'", fieldDocPath, escapeFilterLiteral(docPath))
	if err := e.collection.DeleteByFilter(filter); err != nil {
		return fmt.Errorf("zvec delete %s: %w", docPath, err)
	}
	return nil
}

func searchPathFilter(prefix string) (string, error) {
	prefix = strings.Trim(strings.ReplaceAll(strings.TrimSpace(prefix), "\\", "/"), "/")
	if prefix == "" {
		return "", nil
	}
	if strings.ContainsRune(prefix, 0) {
		return "", errors.New("path prefix contains NUL")
	}
	literal := escapeFilterLiteral(prefix)
	if strings.HasSuffix(strings.ToLower(prefix), ".md") {
		return fmt.Sprintf("%s = '%s'", fieldDocPath, literal), nil
	}
	const afterSlash = '/' + 1
	return fmt.Sprintf("%s >= '%s/' AND %s < '%s%c'", fieldDocPath, literal, fieldDocPath, literal, afterSlash), nil
}

func (e *ZvecEngine) Search(_ context.Context, req SearchRequest, queryVector []float32) ([]SearchHit, error) {
	e.mu.RLock()
	defer e.mu.RUnlock()
	if e.closed {
		return nil, errors.New("zvec engine is closed")
	}

	topK := req.TopK
	if topK <= 0 {
		topK = 10
	}
	filter, err := searchPathFilter(req.PathPrefix)
	if err != nil {
		return nil, err
	}

	mode := req.Mode
	if mode == "" {
		mode = SearchModeHybrid
	}
	if mode == SearchModeHybrid && len(queryVector) == 0 {
		mode = SearchModeFTS
	}

	var docs []*zvec.Doc
	switch mode {
	case SearchModeFTS:
		docs, err = e.queryFTSLocked(req.Query, topK, filter)
	case SearchModeVector:
		if len(queryVector) == 0 {
			return nil, errors.New("vector search requires a query embedding")
		}
		docs, err = e.queryVectorLocked(queryVector, topK, filter)
	case SearchModeHybrid:
		docs, err = e.queryHybridLocked(req.Query, queryVector, topK, filter)
	default:
		return nil, fmt.Errorf("unsupported search mode %q", req.Mode)
	}
	if err != nil {
		return nil, err
	}
	defer zvec.FreeDocs(docs)

	hits := make([]SearchHit, 0, min(len(docs), topK))
	for _, d := range docs {
		docPath, _ := d.GetStringField(fieldDocPath)
		heading, _ := d.GetStringField(fieldHeading)
		content, _ := d.GetStringField(fieldContent)
		startLine, _ := d.GetInt32Field(fieldStartLine)
		endLine, _ := d.GetInt32Field(fieldEndLine)

		hits = append(hits, SearchHit{
			ChunkID:   d.GetPK(),
			DocPath:   docPath,
			Heading:   heading,
			Content:   content,
			StartLine: int(startLine),
			EndLine:   int(endLine),
			Score:     d.GetScore(),
		})
		if len(hits) >= topK {
			break
		}
	}
	return hits, nil
}

type zvecSearchQuery interface {
	SetFilter(string) error
	SetTopK(int) error
	SetOutputFields([]string) error
}

func configureSearchQuery(q zvecSearchQuery, topK int, filter string) error {
	if filter != "" {
		if err := q.SetFilter(filter); err != nil {
			return err
		}
	}
	if err := q.SetTopK(topK); err != nil {
		return err
	}
	return q.SetOutputFields(searchOutputFields())
}

func (e *ZvecEngine) queryFTSLocked(queryText string, topK int, filter string) ([]*zvec.Doc, error) {
	q := zvec.NewSearchQuery()
	defer q.Destroy()

	fts := zvec.NewFTS()
	defer fts.Destroy()
	if err := fts.SetMatchString(queryText); err != nil {
		return nil, err
	}

	if err := q.SetFieldName(fieldContent); err != nil {
		return nil, err
	}
	if err := q.SetFTS(fts); err != nil {
		return nil, err
	}
	if err := configureSearchQuery(q, topK, filter); err != nil {
		return nil, err
	}
	return e.collection.Query(q)
}

func (e *ZvecEngine) queryVectorLocked(vec []float32, topK int, filter string) ([]*zvec.Doc, error) {
	q := zvec.NewSearchQuery()
	defer q.Destroy()

	if err := q.SetFieldName(fieldEmbedding); err != nil {
		return nil, err
	}
	if err := q.SetQueryVector(vec); err != nil {
		return nil, err
	}
	if err := configureSearchQuery(q, topK, filter); err != nil {
		return nil, err
	}
	return e.collection.Query(q)
}

func (e *ZvecEngine) queryHybridLocked(queryText string, vec []float32, topK int, filter string) ([]*zvec.Doc, error) {
	mq := zvec.NewMultiQuery()
	defer mq.Destroy()

	candidates := max(topK*2, 20)

	subFTS := zvec.NewSubQuery()
	defer subFTS.Destroy()
	fts := zvec.NewFTS()
	defer fts.Destroy()
	if err := fts.SetMatchString(queryText); err != nil {
		return nil, err
	}
	if err := subFTS.SetFieldName(fieldContent); err != nil {
		return nil, err
	}
	if err := subFTS.SetFTS(fts); err != nil {
		return nil, err
	}
	if err := subFTS.SetNumCandidates(candidates); err != nil {
		return nil, err
	}
	if err := mq.AddSubQuery(subFTS); err != nil {
		return nil, err
	}

	subVec := zvec.NewSubQuery()
	defer subVec.Destroy()
	if err := subVec.SetFieldName(fieldEmbedding); err != nil {
		return nil, err
	}
	if err := subVec.SetQueryVector(vec); err != nil {
		return nil, err
	}
	if err := subVec.SetNumCandidates(candidates); err != nil {
		return nil, err
	}
	if err := mq.AddSubQuery(subVec); err != nil {
		return nil, err
	}

	if err := mq.SetRerankRRF(defaultRRFConst); err != nil {
		return nil, err
	}
	if err := configureSearchQuery(mq, topK, filter); err != nil {
		return nil, err
	}
	return e.collection.MultiQuery(mq)
}

func (e *ZvecEngine) Close() error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return nil
	}
	e.closed = true
	if e.collection != nil {
		_ = e.collection.Flush()
		return e.collection.Close()
	}
	return nil
}

func indexedChunkToDoc(ch IndexedChunk) (*zvec.Doc, error) {
	doc := zvec.NewDoc()
	if doc == nil {
		return nil, errors.New("failed to allocate zvec doc")
	}
	ok := false
	defer func() {
		if !ok {
			doc.Destroy()
		}
	}()

	doc.SetPK(ch.ChunkID)
	if err := doc.AddStringField(fieldDocPath, ch.DocPath); err != nil {
		return nil, err
	}
	if err := doc.AddStringField(fieldTextHash, ch.TextHash); err != nil {
		return nil, err
	}
	if ch.PrevChunkID != "" {
		if err := doc.AddStringField(fieldPrevChunkID, ch.PrevChunkID); err != nil {
			return nil, err
		}
	} else {
		if err := doc.SetFieldNull(fieldPrevChunkID); err != nil {
			return nil, err
		}
	}
	if ch.NextChunkID != "" {
		if err := doc.AddStringField(fieldNextChunkID, ch.NextChunkID); err != nil {
			return nil, err
		}
	} else {
		if err := doc.SetFieldNull(fieldNextChunkID); err != nil {
			return nil, err
		}
	}
	if ch.Heading != "" {
		if err := doc.AddStringField(fieldHeading, ch.Heading); err != nil {
			return nil, err
		}
	} else {
		if err := doc.SetFieldNull(fieldHeading); err != nil {
			return nil, err
		}
	}
	if err := doc.AddStringField(fieldContent, ch.Content); err != nil {
		return nil, err
	}
	if err := doc.AddInt32Field(fieldStartLine, int32(ch.StartLine)); err != nil {
		return nil, err
	}
	if err := doc.AddInt32Field(fieldEndLine, int32(ch.EndLine)); err != nil {
		return nil, err
	}
	if err := doc.AddInt64Field(fieldCreatedAt, ch.CreatedAt); err != nil {
		return nil, err
	}
	if err := doc.AddInt64Field(fieldUpdatedAt, ch.UpdatedAt); err != nil {
		return nil, err
	}
	if len(ch.Vector) > 0 {
		if err := doc.AddVectorFP32Field(fieldEmbedding, ch.Vector); err != nil {
			return nil, err
		}
	} else {
		if err := doc.SetFieldNull(fieldEmbedding); err != nil {
			return nil, err
		}
	}

	ok = true
	return doc, nil
}

func docToIndexedChunk(d *zvec.Doc, includeVector bool) IndexedChunk {
	docPath, _ := d.GetStringField(fieldDocPath)
	textHash, _ := d.GetStringField(fieldTextHash)
	prevID := ""
	if d.HasFieldValue(fieldPrevChunkID) && !d.IsFieldNull(fieldPrevChunkID) {
		prevID, _ = d.GetStringField(fieldPrevChunkID)
	}
	nextID := ""
	if d.HasFieldValue(fieldNextChunkID) && !d.IsFieldNull(fieldNextChunkID) {
		nextID, _ = d.GetStringField(fieldNextChunkID)
	}
	heading := ""
	if d.HasFieldValue(fieldHeading) && !d.IsFieldNull(fieldHeading) {
		heading, _ = d.GetStringField(fieldHeading)
	}
	content, _ := d.GetStringField(fieldContent)
	startLine, _ := d.GetInt32Field(fieldStartLine)
	endLine, _ := d.GetInt32Field(fieldEndLine)
	createdAt, _ := d.GetInt64Field(fieldCreatedAt)
	updatedAt, _ := d.GetInt64Field(fieldUpdatedAt)

	var vec []float32
	if includeVector && d.HasFieldValue(fieldEmbedding) && !d.IsFieldNull(fieldEmbedding) {
		vec, _ = d.GetVectorFP32Field(fieldEmbedding)
	}

	return IndexedChunk{
		ChunkID:     d.GetPK(),
		DocPath:     docPath,
		TextHash:    textHash,
		PrevChunkID: prevID,
		NextChunkID: nextID,
		Heading:     heading,
		Content:     content,
		StartLine:   int(startLine),
		EndLine:     int(endLine),
		CreatedAt:   createdAt,
		UpdatedAt:   updatedAt,
		Vector:      vec,
	}
}

func searchOutputFields() []string {
	return []string{fieldDocPath, fieldHeading, fieldContent, fieldStartLine, fieldEndLine}
}

func allChunkFields() []string {
	return []string{
		fieldDocPath,
		fieldTextHash,
		fieldPrevChunkID,
		fieldNextChunkID,
		fieldHeading,
		fieldContent,
		fieldStartLine,
		fieldEndLine,
		fieldCreatedAt,
		fieldUpdatedAt,
	}
}

func dedupeStrings(in []string) []string {
	seen := make(map[string]struct{}, len(in))
	out := make([]string, 0, len(in))
	for _, s := range in {
		if s == "" {
			continue
		}
		if _, ok := seen[s]; ok {
			continue
		}
		seen[s] = struct{}{}
		out = append(out, s)
	}
	return out
}

func escapeFilterLiteral(s string) string {
	s = strings.ReplaceAll(s, "\\", "\\\\")
	return strings.ReplaceAll(s, "'", "\\'")
}

func configureLibraryPath(explicit string) {
	if explicit != "" {
		_ = os.Setenv("ZVEC_LIBRARY_PATH", explicit)
		return
	}
	if os.Getenv("ZVEC_LIBRARY_PATH") != "" {
		return
	}

	libName := "libzvec_c_api.so"
	if runtime.GOOS == "darwin" {
		libName = "libzvec_c_api.dylib"
	} else if runtime.GOOS == "windows" {
		libName = "zvec_c_api.dll"
	}

	candidates := []string{
		filepath.Join("lib", runtime.GOOS+"_"+runtime.GOARCH, libName),
		filepath.Join("lib", libName),
	}
	if exePath, err := os.Executable(); err == nil {
		if resolved, symErr := filepath.EvalSymlinks(exePath); symErr == nil {
			exePath = resolved
		}
		exeDir := filepath.Dir(exePath)
		candidates = append(candidates,
			filepath.Join(exeDir, "lib", runtime.GOOS+"_"+runtime.GOARCH, libName),
			filepath.Join(exeDir, "lib", libName),
			filepath.Join(exeDir, "..", "lib", runtime.GOOS+"_"+runtime.GOARCH, libName),
			filepath.Join(exeDir, "..", "lib", libName),
		)
	}
	for _, c := range candidates {
		if abs, err := filepath.Abs(c); err == nil {
			if _, statErr := os.Stat(abs); statErr == nil {
				_ = os.Setenv("ZVEC_LIBRARY_PATH", abs)
				return
			}
		}
	}
}
