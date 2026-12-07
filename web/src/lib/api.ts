export interface HealthResponse {
  status: string;
  auth_required: boolean;
  document_count: number;
  embedding_enabled: boolean;
  embedding_dim: number;
}

export interface DocumentMeta {
  path: string;
  title: string;
  size: number;
  updated_at: string;
}

export interface Document extends DocumentMeta {
  content: string;
  hash: string;
}

export type SearchMode = "hybrid" | "fts" | "vector";

export interface SearchHit {
  chunk_id: string;
  doc_path: string;
  heading?: string;
  content: string;
  start_line: number;
  end_line: number;
  score: number;
}

export interface SearchResponse {
  query: string;
  requested_mode: SearchMode;
  effective_mode: SearchMode;
  notice?: string;
  hits: SearchHit[];
}

export interface SyncStats {
  total_docs: number;
  updated_docs: number;
  unchanged_docs: number;
  deleted_docs: number;
  failed_docs: number;
  chunks_created: number;
  chunks_updated: number;
  chunks_deleted: number;
  vectors_reused: number;
  vectors_computed: number;
}

export class ApiError extends Error {
  status: number;

  constructor(status: number, message: string) {
    super(message);
    this.name = "ApiError";
    this.status = status;
  }
}

const TOKEN_STORAGE_KEY = "md_server_token";

export function getStoredToken(): string {
  try {
    return localStorage.getItem(TOKEN_STORAGE_KEY) ?? "";
  } catch {
    return "";
  }
}

export function setStoredToken(token: string): void {
  try {
    const trimmed = token.trim();
    if (trimmed) {
      localStorage.setItem(TOKEN_STORAGE_KEY, trimmed);
    } else {
      localStorage.removeItem(TOKEN_STORAGE_KEY);
    }
  } catch {
    // Ignore storage quota / privacy mode errors.
  }
}

async function request<T>(
  path: string,
  options: RequestInit = {},
  tokenOverride?: string,
): Promise<T> {
  const token = tokenOverride !== undefined ? tokenOverride : getStoredToken();
  const headers = new Headers(options.headers);
  if (options.body && !headers.has("Content-Type")) {
    headers.set("Content-Type", "application/json");
  }
  if (token) {
    headers.set("Authorization", `Bearer ${token}`);
  }

  const resp = await fetch(path, { ...options, headers });
  const text = await resp.text();
  let parsed: unknown = null;
  if (text) {
    try {
      parsed = JSON.parse(text);
    } catch {
      parsed = null;
    }
  }

  if (!resp.ok) {
    const errMsg =
      typeof parsed === "object" &&
      parsed !== null &&
      "error" in parsed &&
      typeof (parsed as { error: unknown }).error === "string"
        ? (parsed as { error: string }).error
        : resp.statusText || `HTTP ${resp.status}`;
    throw new ApiError(resp.status, errMsg);
  }

  return parsed as T;
}

export const api = {
  health(): Promise<HealthResponse> {
    return request<HealthResponse>("/api/health");
  },

  async listDocs(prefix = "", tokenOverride?: string): Promise<DocumentMeta[]> {
    const qs = prefix ? `?prefix=${encodeURIComponent(prefix)}` : "";
    const data = await request<{ documents: DocumentMeta[] }>(
      `/api/docs${qs}`,
      {},
      tokenOverride,
    );
    return data.documents ?? [];
  },

  readDoc(docPath: string): Promise<Document> {
    return request<Document>(`/api/doc?path=${encodeURIComponent(docPath)}`);
  },

  createDoc(docPath: string, content: string): Promise<Document> {
    return request<Document>("/api/doc", {
      method: "POST",
      body: JSON.stringify({ path: docPath, content }),
    });
  },

  saveDoc(
    docPath: string,
    content: string,
    expectedHash?: string,
  ): Promise<Document> {
    return request<Document>("/api/doc", {
      method: "PUT",
      body: JSON.stringify({
        path: docPath,
        content,
        expected_hash: expectedHash || undefined,
      }),
    });
  },

  deleteDoc(docPath: string): Promise<{ deleted: string }> {
    return request<{ deleted: string }>(
      `/api/doc?path=${encodeURIComponent(docPath)}`,
      { method: "DELETE" },
    );
  },

  moveDoc(sourcePath: string, destinationPath: string): Promise<Document> {
    return request<Document>("/api/doc/move", {
      method: "POST",
      body: JSON.stringify({
        source_path: sourcePath,
        destination_path: destinationPath,
      }),
    });
  },

  async listFolders(): Promise<string[]> {
    const data = await request<{ folders: string[] }>("/api/folders");
    return data.folders ?? [];
  },

  createFolder(folderPath: string): Promise<{ folder: string }> {
    return request<{ folder: string }>("/api/folder", {
      method: "POST",
      body: JSON.stringify({ path: folderPath }),
    });
  },

  moveFolder(
    sourcePath: string,
    destinationPath: string,
  ): Promise<{ folder: string }> {
    return request<{ folder: string }>("/api/folder/move", {
      method: "POST",
      body: JSON.stringify({
        source_path: sourcePath,
        destination_path: destinationPath,
      }),
    });
  },

  deleteFolder(
    folderPath: string,
    recursive = false,
  ): Promise<{ deleted: string; deleted_documents: string[] }> {
    const qs = new URLSearchParams({ path: folderPath });
    if (recursive) {
      qs.set("recursive", "true");
    }
    return request<{ deleted: string; deleted_documents: string[] }>(
      `/api/folder?${qs.toString()}`,
      { method: "DELETE" },
    );
  },

  search(
    query: string,
    mode: SearchMode = "hybrid",
    topK = 15,
    prefix = "",
  ): Promise<SearchResponse> {
    const params = new URLSearchParams({
      q: query,
      mode,
      top_k: String(topK),
    });
    if (prefix) {
      params.set("prefix", prefix);
    }
    return request<SearchResponse>(`/api/search?${params.toString()}`);
  },

  reindex(): Promise<SyncStats> {
    return request<SyncStats>("/api/reindex", { method: "POST" });
  },
};
