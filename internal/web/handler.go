package web

import (
	"crypto/subtle"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"

	"md-server/internal/index"
	"md-server/internal/service"
	"md-server/internal/storage"
)

//go:embed static/*
var staticFS embed.FS

type Handler struct {
	svc        *service.Service
	authToken  string
	servingDir string
	mux        *http.ServeMux
}

func NewHandler(svc *service.Service, mcpHandler http.Handler, authToken, webDir string) *Handler {
	h := &Handler{
		svc:       svc,
		authToken: strings.TrimSpace(authToken),
		mux:       http.NewServeMux(),
	}

	h.mux.HandleFunc("GET /api/health", h.handleHealth)
	h.mux.Handle("GET /api/docs", h.requireAuth(http.HandlerFunc(h.handleListDocs)))
	h.mux.Handle("GET /api/doc", h.requireAuth(http.HandlerFunc(h.handleReadDoc)))
	h.mux.Handle("POST /api/doc", h.requireAuth(http.HandlerFunc(h.handleCreateDoc)))
	h.mux.Handle("PUT /api/doc", h.requireAuth(http.HandlerFunc(h.handleSaveDoc)))
	h.mux.Handle("POST /api/doc/move", h.requireAuth(http.HandlerFunc(h.handleMoveDoc)))
	h.mux.Handle("DELETE /api/doc", h.requireAuth(http.HandlerFunc(h.handleDeleteDoc)))
	h.mux.Handle("GET /api/folders", h.requireAuth(http.HandlerFunc(h.handleListFolders)))
	h.mux.Handle("POST /api/folder", h.requireAuth(http.HandlerFunc(h.handleCreateFolder)))
	h.mux.Handle("POST /api/folder/move", h.requireAuth(http.HandlerFunc(h.handleMoveFolder)))
	h.mux.Handle("DELETE /api/folder", h.requireAuth(http.HandlerFunc(h.handleDeleteFolder)))
	h.mux.Handle("GET /api/search", h.requireAuth(http.HandlerFunc(h.handleSearch)))
	h.mux.Handle("POST /api/reindex", h.requireAuth(http.HandlerFunc(h.handleReindex)))

	if mcpHandler != nil {
		h.mux.Handle("/mcp", h.requireAuth(mcpHandler))
	}

	if dir := resolveWebDir(webDir); dir != "" {
		h.servingDir = dir
		h.mux.Handle("/", newSPAFileServer(dir))
	} else {
		sub, err := fs.Sub(staticFS, "static")
		if err == nil {
			h.mux.Handle("/", http.FileServer(http.FS(sub)))
		}
	}

	return h
}

func (h *Handler) ServingDir() string {
	return h.servingDir
}

func resolveWebDir(webDir string) string {
	trimmed := strings.TrimSpace(webDir)
	if trimmed == "" {
		return ""
	}

	candidates := []string{trimmed}
	if !filepath.IsAbs(trimmed) {
		if exePath, err := os.Executable(); err == nil {
			if resolved, symErr := filepath.EvalSymlinks(exePath); symErr == nil {
				exePath = resolved
			}
			exeDir := filepath.Dir(exePath)
			candidates = append(candidates,
				filepath.Join(exeDir, trimmed),
				filepath.Join(exeDir, "..", trimmed),
			)
		}
	}

	for _, c := range candidates {
		absDir, err := filepath.Abs(c)
		if err != nil {
			continue
		}
		if info, err := os.Stat(filepath.Join(absDir, "index.html")); err == nil && !info.IsDir() {
			return absDir
		}
	}
	return ""
}

func newSPAFileServer(dir string) http.Handler {
	fsys := os.DirFS(dir)
	fileServer := http.FileServer(http.FS(fsys))
	indexPath := filepath.Join(dir, "index.html")

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") || r.URL.Path == "/api" || strings.HasPrefix(r.URL.Path, "/mcp") {
			http.NotFound(w, r)
			return
		}

		cleaned := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
		if cleaned == "" || cleaned == "." {
			w.Header().Set("Cache-Control", "no-cache")
			http.ServeFile(w, r, indexPath)
			return
		}

		if info, err := fs.Stat(fsys, cleaned); err == nil && !info.IsDir() {
			if strings.HasPrefix(cleaned, "assets/") {
				w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			} else if cleaned == "index.html" {
				w.Header().Set("Cache-Control", "no-cache")
			}
			fileServer.ServeHTTP(w, r)
			return
		}

		// Missing static asset with a file extension should return 404 rather than HTML.
		if strings.Contains(path.Base(cleaned), ".") {
			http.NotFound(w, r)
			return
		}

		// SPA client-side route fallback.
		w.Header().Set("Cache-Control", "no-cache")
		http.ServeFile(w, r, indexPath)
	})
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h.mux.ServeHTTP(w, r)
}

func (h *Handler) requireAuth(next http.Handler) http.Handler {
	if h.authToken == "" {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth := strings.TrimSpace(r.Header.Get("Authorization"))
		token := strings.TrimSpace(strings.TrimPrefix(auth, "Bearer "))
		if !strings.HasPrefix(auth, "Bearer ") || subtle.ConstantTimeCompare([]byte(token), []byte(h.authToken)) != 1 {
			writeError(w, http.StatusUnauthorized, "unauthorized: missing or invalid bearer token")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (h *Handler) handleHealth(w http.ResponseWriter, _ *http.Request) {
	status, err := h.svc.Status()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"status":            "ok",
		"auth_required":     h.authToken != "",
		"document_count":    status.DocumentCount,
		"embedding_enabled": status.EmbeddingEnabled,
		"embedding_dim":     status.EmbeddingDim,
	})
}

func (h *Handler) handleListDocs(w http.ResponseWriter, r *http.Request) {
	prefix := r.URL.Query().Get("prefix")
	docs, err := h.svc.ListDocs(prefix)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	if docs == nil {
		docs = []storage.DocumentMeta{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"documents": docs})
}

func (h *Handler) handleReadDoc(w http.ResponseWriter, r *http.Request) {
	docPath := r.URL.Query().Get("path")
	doc, err := h.svc.ReadDoc(docPath)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, doc)
}

type writeDocBody struct {
	Path         string `json:"path"`
	Content      string `json:"content"`
	ExpectedHash string `json:"expected_hash,omitempty"`
}

func (h *Handler) handleCreateDoc(w http.ResponseWriter, r *http.Request) {
	var body writeDocBody
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	doc, err := h.svc.CreateDoc(body.Path, body.Content)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, doc)
}

func (h *Handler) handleSaveDoc(w http.ResponseWriter, r *http.Request) {
	var body writeDocBody
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	doc, err := h.svc.SaveDoc(body.Path, body.Content, body.ExpectedHash)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, doc)
}

func (h *Handler) handleDeleteDoc(w http.ResponseWriter, r *http.Request) {
	docPath := r.URL.Query().Get("path")
	if err := h.svc.DeleteDoc(docPath); err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"deleted": docPath})
}

type moveDocBody struct {
	SourcePath      string `json:"source_path"`
	DestinationPath string `json:"destination_path"`
}

func (h *Handler) handleMoveDoc(w http.ResponseWriter, r *http.Request) {
	var body moveDocBody
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	doc, err := h.svc.MoveDoc(body.SourcePath, body.DestinationPath)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, doc)
}

func (h *Handler) handleListFolders(w http.ResponseWriter, r *http.Request) {
	folders, err := h.svc.ListAllFolders()
	if err != nil {
		writeServiceError(w, err)
		return
	}
	if folders == nil {
		folders = []string{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"folders": folders})
}

type folderBody struct {
	Path string `json:"path"`
}

func (h *Handler) handleCreateFolder(w http.ResponseWriter, r *http.Request) {
	var body folderBody
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	folder, err := h.svc.CreateFolder(body.Path)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]string{"folder": folder})
}

func (h *Handler) handleMoveFolder(w http.ResponseWriter, r *http.Request) {
	var body moveDocBody
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	folder, err := h.svc.MoveFolder(body.SourcePath, body.DestinationPath)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"folder": folder})
}

func (h *Handler) handleDeleteFolder(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	folderPath := q.Get("path")
	recursive := q.Get("recursive") == "true" || q.Get("recursive") == "1"

	deleted, err := h.svc.DeleteFolder(folderPath, recursive)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	if deleted == nil {
		deleted = []string{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"deleted":           folderPath,
		"deleted_documents": deleted,
	})
}

func parseSearchRequest(rawQuery string) (index.SearchRequest, error) {
	q, err := url.ParseQuery(rawQuery)
	if err != nil {
		return index.SearchRequest{}, errors.New("invalid search query string")
	}
	for key, values := range q {
		for _, value := range values[1:] {
			if value != values[0] {
				return index.SearchRequest{}, fmt.Errorf("conflicting values for %s", key)
			}
		}
	}
	req := index.SearchRequest{
		Query:      q.Get("q"),
		Mode:       index.SearchMode(q.Get("mode")),
		TopK:       10,
		PathPrefix: q.Get("prefix"),
		GroupBy:    q.Get("group_by"),
		Output:     q.Get("output"),
	}
	if q.Has("path_prefix") {
		if q.Has("prefix") && req.PathPrefix != q.Get("path_prefix") {
			return index.SearchRequest{}, errors.New("conflicting prefix and path_prefix")
		}
		req.PathPrefix = q.Get("path_prefix")
	}
	for _, key := range []string{"top_k", "limit", "max_chunks_per_doc", "snippet_chars"} {
		if !q.Has(key) {
			continue
		}
		n, err := strconv.Atoi(q.Get(key))
		if err != nil {
			return index.SearchRequest{}, fmt.Errorf("invalid %s", key)
		}
		switch key {
		case "top_k", "limit":
			if key == "limit" && q.Has("top_k") && req.TopK != n {
				return index.SearchRequest{}, errors.New("conflicting top_k and limit")
			}
			req.TopK = n
		case "max_chunks_per_doc":
			req.MaxChunksPerDoc = n
		case "snippet_chars":
			req.SnippetChars = n
		}
	}
	if q.Has("rerank") {
		rerank, err := strconv.ParseBool(q.Get("rerank"))
		if err != nil {
			return index.SearchRequest{}, errors.New("invalid rerank")
		}
		req.Rerank = &rerank
	}
	if q.Has("min_score") {
		score, err := strconv.ParseFloat(q.Get("min_score"), 64)
		if err != nil {
			return index.SearchRequest{}, errors.New("invalid min_score")
		}
		req.MinScore = &score
	}
	if q.Has("explain") {
		req.Explain, err = strconv.ParseBool(q.Get("explain"))
		if err != nil {
			return index.SearchRequest{}, errors.New("invalid explain")
		}
	}
	return req, nil
}

func (h *Handler) handleSearch(w http.ResponseWriter, r *http.Request) {
	req, err := parseSearchRequest(r.URL.RawQuery)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	resp, err := h.svc.Search(r.Context(), req)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *Handler) handleReindex(w http.ResponseWriter, r *http.Request) {
	stats, err := h.svc.ReindexAll(r.Context())
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, stats)
}

func decodeJSON(r *http.Request, dst any) error {
	defer r.Body.Close()
	dec := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 10<<20))
	if err := dec.Decode(dst); err != nil {
		return errors.New("invalid JSON body")
	}
	return nil
}

func writeServiceError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, service.ErrInvalidSearch), errors.Is(err, storage.ErrInvalidPath):
		writeError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, storage.ErrNotFound):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, storage.ErrAlreadyExists), errors.Is(err, storage.ErrConflict):
		writeError(w, http.StatusConflict, err.Error())
	case errors.Is(err, storage.ErrFolderNotEmpty):
		writeError(w, http.StatusPreconditionRequired, err.Error())
	default:
		writeError(w, http.StatusBadRequest, err.Error())
	}
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
