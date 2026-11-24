import {
  CornerDownLeft,
  FileText,
  Search,
  Sparkles,
  TextSearch,
} from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { Badge } from "@/components/ui/badge";
import {
  Dialog,
  DialogPopup,
  DialogTitle,
} from "@/components/ui/dialog";
import { Kbd } from "@/components/ui/kbd";
import { ScrollArea } from "@/components/ui/scroll-area";
import { Separator } from "@/components/ui/separator";
import { Spinner } from "@/components/ui/spinner";
import { Tabs, TabsList, TabsTab } from "@/components/ui/tabs";
import {
  api,
  type SearchHit,
  type SearchMode,
  type SearchResponse,
} from "@/lib/api";
import { cn } from "@/lib/utils";

interface SearchDialogProps {
  open: boolean;
  embeddingEnabled: boolean;
  onOpenChange: (open: boolean) => void;
  onSelectDoc: (docPath: string) => void;
  onUnauthorized: () => void;
}

export function SearchDialog({
  open,
  embeddingEnabled,
  onOpenChange,
  onSelectDoc,
  onUnauthorized,
}: SearchDialogProps) {
  const [query, setQuery] = useState("");
  const [mode, setMode] = useState<SearchMode>(
    embeddingEnabled ? "hybrid" : "fts",
  );
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [result, setResult] = useState<SearchResponse | null>(null);
  const [selectedIndex, setSelectedIndex] = useState(0);
  const inputRef = useRef<HTMLInputElement>(null);

  useEffect(() => {
    if (open) {
      setTimeout(() => inputRef.current?.focus(), 20);
    }
  }, [open]);

  useEffect(() => {
    if (!open) return;
    const trimmed = query.trim();
    if (!trimmed) {
      setResult(null);
      setError(null);
      setLoading(false);
      return;
    }

    let cancelled = false;
    const timer = window.setTimeout(async () => {
      setLoading(true);
      setError(null);
      try {
        const res = await api.search(trimmed, mode, 15);
        if (!cancelled) {
          setResult(res);
          setSelectedIndex(0);
        }
      } catch (err) {
        if (!cancelled) {
          if (err instanceof Error && "status" in err && (err as { status: number }).status === 401) {
            onOpenChange(false);
            onUnauthorized();
            return;
          }
          setError(err instanceof Error ? err.message : "搜索失败");
          setResult(null);
        }
      } finally {
        if (!cancelled) {
          setLoading(false);
        }
      }
    }, 220);

    return () => {
      cancelled = true;
      window.clearTimeout(timer);
    };
  }, [query, mode, open, onOpenChange, onUnauthorized]);

  const hits: SearchHit[] = result?.hits ?? [];

  const handleKeyDown = (e: React.KeyboardEvent) => {
    if (hits.length === 0) return;
    if (e.key === "ArrowDown") {
      e.preventDefault();
      setSelectedIndex((i) => (i + 1) % hits.length);
    } else if (e.key === "ArrowUp") {
      e.preventDefault();
      setSelectedIndex((i) => (i - 1 + hits.length) % hits.length);
    } else if (e.key === "Enter") {
      e.preventDefault();
      const hit = hits[selectedIndex];
      if (hit) {
        onSelectDoc(hit.doc_path);
        onOpenChange(false);
      }
    }
  };

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogPopup
        showCloseButton={false}
        className="max-w-2xl gap-0 overflow-hidden p-0"
      >
        <DialogTitle className="sr-only">搜索 Markdown 文档</DialogTitle>

        {/* Search input header */}
        <div
          className="flex items-center gap-2.5 border-b px-4 py-3"
          onKeyDown={handleKeyDown}
        >
          {loading ? (
            <Spinner className="size-4 shrink-0 text-muted-foreground" />
          ) : (
            <Search className="size-4 shrink-0 text-muted-foreground" />
          )}
          <input
            ref={inputRef}
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            placeholder="输入关键词或语义描述，搜索文档内容..."
            className="flex-1 bg-transparent text-sm text-foreground outline-none placeholder:text-muted-foreground"
          />
          <Kbd className="text-[10px]">ESC</Kbd>
        </div>

        {/* Mode bar */}
        <div className="flex flex-wrap items-center justify-between gap-2 border-b bg-muted/35 px-4 py-2">
          <Tabs
            value={mode}
            onValueChange={(v) => setMode(v as SearchMode)}
          >
            <TabsList className="h-7">
              <TabsTab value="hybrid" className="h-6 px-2.5 text-xs">
                <Sparkles className="size-3" />
                混合检索
              </TabsTab>
              <TabsTab value="fts" className="h-6 px-2.5 text-xs">
                <TextSearch className="size-3" />
                全文 (BM25)
              </TabsTab>
              <TabsTab
                value="vector"
                disabled={!embeddingEnabled}
                className="h-6 px-2.5 text-xs"
              >
                语义向量
              </TabsTab>
            </TabsList>
          </Tabs>

          <div className="flex items-center gap-2 text-[11px] text-muted-foreground">
            {result?.notice && (
              <Badge variant="warning" size="sm">
                {result.notice}
              </Badge>
            )}
            {result && !loading && (
              <span className="font-mono">
                {hits.length} 条命中 · {result.effective_mode}
              </span>
            )}
          </div>
        </div>

        {/* Results */}
        <ScrollArea className="max-h-[55vh] min-h-60">
          <div className="p-2">
            {error ? (
              <div className="px-4 py-10 text-center text-sm text-destructive-foreground">
                {error}
              </div>
            ) : !query.trim() ? (
              <div className="px-4 py-12 text-center text-sm text-muted-foreground">
                输入关键词开始检索，支持中文分词全文检索与语义向量混合召回
              </div>
            ) : hits.length === 0 && !loading ? (
              <div className="px-4 py-12 text-center text-sm text-muted-foreground">
                未找到与 “{query.trim()}” 匹配的片段
              </div>
            ) : (
              <div className="space-y-1">
                {hits.map((hit, idx) => {
                  const active = idx === selectedIndex;
                  const cleanedSnippet = hit.content
                    .replace(/^Document:.*\n?/m, "")
                    .replace(/^Section:.*\n?/m, "")
                    .trim();

                  return (
                    <button
                      key={`${hit.chunk_id}-${idx}`}
                      type="button"
                      onMouseEnter={() => setSelectedIndex(idx)}
                      onClick={() => {
                        onSelectDoc(hit.doc_path);
                        onOpenChange(false);
                      }}
                      className={cn(
                        "flex w-full cursor-pointer flex-col gap-1 rounded-lg px-3 py-2.5 text-left transition-colors",
                        active ? "bg-accent text-accent-foreground" : "hover:bg-accent/50",
                      )}
                    >
                      <div className="flex items-center justify-between gap-2">
                        <div className="flex min-w-0 items-center gap-1.5">
                          <FileText className="size-3.5 shrink-0 text-muted-foreground" />
                          <span className="truncate font-mono text-xs font-medium text-foreground">
                            {hit.doc_path}
                          </span>
                          {hit.heading && (
                            <span className="truncate text-xs text-muted-foreground">
                              · {hit.heading}
                            </span>
                          )}
                        </div>
                        <div className="flex shrink-0 items-center gap-1.5">
                          <Badge variant="outline" size="sm" className="font-mono text-[10px]">
                            L{hit.start_line}–{hit.end_line}
                          </Badge>
                          <Badge variant="secondary" size="sm" className="font-mono text-[10px]">
                            {hit.score.toFixed(3)}
                          </Badge>
                        </div>
                      </div>
                      <p className="line-clamp-2 text-xs leading-relaxed text-muted-foreground">
                        {cleanedSnippet}
                      </p>
                    </button>
                  );
                })}
              </div>
            )}
          </div>
        </ScrollArea>

        <Separator />

        <div className="flex items-center justify-between bg-muted/30 px-4 py-2 text-[11px] text-muted-foreground">
          <div className="flex items-center gap-3">
            <span className="inline-flex items-center gap-1">
              <Kbd className="h-4 px-1 text-[10px]">↑</Kbd>
              <Kbd className="h-4 px-1 text-[10px]">↓</Kbd>
              选择
            </span>
            <span className="inline-flex items-center gap-1">
              <Kbd className="h-4 px-1 text-[10px]">
                <CornerDownLeft className="size-2.5" />
              </Kbd>
              打开文档
            </span>
          </div>
          <span>Zvec {embeddingEnabled ? "Hybrid RRF" : "BM25 FTS"}</span>
        </div>
      </DialogPopup>
    </Dialog>
  );
}
