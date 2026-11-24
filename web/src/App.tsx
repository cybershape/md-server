import {
  BookOpen,
  Check,
  Clock,
  Code2,
  Copy,
  Eye,
  FilePlus2,
  FileText,
  KeyRound,
  PanelLeft,
  PencilLine,
  RefreshCw,
  Save,
  Search,
  Sparkles,
  Trash2,
} from "lucide-react";
import { Fragment, useCallback, useEffect, useMemo, useState } from "react";
import { FileTreeSidebar } from "@/components/FileTreeSidebar";
import { MarkdownEditor, type ViewMode } from "@/components/MarkdownEditor";
import {
  AuthTokenDialog,
  CreateDocDialog,
  DeleteDocDialog,
  UnsavedChangesDialog,
} from "@/components/Modals";
import { SearchDialog } from "@/components/SearchDialog";
import { Badge } from "@/components/ui/badge";
import {
  Breadcrumb,
  BreadcrumbItem,
  BreadcrumbLink,
  BreadcrumbList,
  BreadcrumbPage,
  BreadcrumbSeparator,
} from "@/components/ui/breadcrumb";
import { Button } from "@/components/ui/button";
import {
  Empty,
  EmptyContent,
  EmptyDescription,
  EmptyHeader,
  EmptyMedia,
  EmptyTitle,
} from "@/components/ui/empty";
import { Kbd } from "@/components/ui/kbd";
import { ScrollArea } from "@/components/ui/scroll-area";
import { Separator } from "@/components/ui/separator";
import { Spinner } from "@/components/ui/spinner";
import { Tabs, TabsList, TabsTab } from "@/components/ui/tabs";
import { toastManager } from "@/components/ui/toast";
import {
  Tooltip,
  TooltipPopup,
  TooltipTrigger,
} from "@/components/ui/tooltip";
import {
  ApiError,
  api,
  type Document,
  type DocumentMeta,
  getStoredToken,
  type HealthResponse,
  setStoredToken,
} from "@/lib/api";
import { ancestorFolders } from "@/lib/tree";
import { cn } from "@/lib/utils";

const THEME_STORAGE_KEY = "md_server_theme";

function getInitialTheme(): "light" | "dark" {
  try {
    const saved = localStorage.getItem(THEME_STORAGE_KEY);
    if (saved === "light" || saved === "dark") return saved;
  } catch {
    // ignore
  }
  if (
    typeof window !== "undefined" &&
    window.matchMedia("(prefers-color-scheme: dark)").matches
  ) {
    return "dark";
  }
  return "light";
}

function getInitialDocFromURL(): string | null {
  try {
    const params = new URLSearchParams(window.location.search);
    return params.get("doc");
  } catch {
    return null;
  }
}

function syncDocToURL(docPath: string | null) {
  try {
    const url = new URL(window.location.href);
    if (docPath) {
      url.searchParams.set("doc", docPath);
    } else {
      url.searchParams.delete("doc");
    }
    window.history.replaceState({}, "", url.toString());
  } catch {
    // ignore
  }
}

function formatBytes(bytes: number): string {
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
  return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
}

function formatTime(iso: string): string {
  const date = new Date(iso);
  if (Number.isNaN(date.getTime())) return iso;
  return new Intl.DateTimeFormat("zh-CN", {
    month: "2-digit",
    day: "2-digit",
    hour: "2-digit",
    minute: "2-digit",
  }).format(date);
}

export function App() {
  const [theme, setTheme] = useState<"light" | "dark">(getInitialTheme);
  const [sidebarOpen, setSidebarOpen] = useState(true);
  const [health, setHealth] = useState<HealthResponse | null>(null);
  const [token, setToken] = useState<string>(getStoredToken);
  const [authRequiredError, setAuthRequiredError] = useState(false);

  const [docs, setDocs] = useState<DocumentMeta[]>([]);
  const [loadingDocs, setLoadingDocs] = useState(true);
  const [expandedFolders, setExpandedFolders] = useState<Set<string>>(
    () => new Set(),
  );

  const [activeDoc, setActiveDoc] = useState<Document | null>(null);
  const [draftContent, setDraftContent] = useState("");
  const [docRevision, setDocRevision] = useState(0);
  const [loadingDoc, setLoadingDoc] = useState(false);
  const [viewMode, setViewMode] = useState<ViewMode>("read");
  const [saving, setSaving] = useState(false);
  const [reindexing, setReindexing] = useState(false);
  const [copiedPath, setCopiedPath] = useState(false);

  // Dialog states
  const [searchOpen, setSearchOpen] = useState(false);
  const [authDialogOpen, setAuthDialogOpen] = useState(false);
  const [createDialogOpen, setCreateDialogOpen] = useState(false);
  const [createParentFolder, setCreateParentFolder] = useState<
    string | undefined
  >(undefined);
  const [creatingDoc, setCreatingDoc] = useState(false);
  const [deleteTargetPath, setDeleteTargetPath] = useState<string | null>(null);
  const [deletingDoc, setDeletingDoc] = useState(false);
  const [pendingSelectPath, setPendingSelectPath] = useState<string | null>(
    null,
  );

  const isDirty = activeDoc !== null && draftContent !== activeDoc.content;

  // Apply theme class
  useEffect(() => {
    document.documentElement.classList.toggle("dark", theme === "dark");
    try {
      localStorage.setItem(THEME_STORAGE_KEY, theme);
    } catch {
      // ignore
    }
  }, [theme]);

  const handleUnauthorized = useCallback(() => {
    setAuthRequiredError(true);
    setAuthDialogOpen(true);
  }, []);

  const loadDoc = useCallback(
    async (docPath: string, nextMode?: ViewMode) => {
      setLoadingDoc(true);
      try {
        const doc = await api.readDoc(docPath);
        setActiveDoc(doc);
        setDraftContent(doc.content);
        setDocRevision((r) => r + 1);
        if (nextMode) {
          setViewMode(nextMode);
        }
        syncDocToURL(doc.path);
        const ancestors = ancestorFolders(doc.path);
        if (ancestors.length > 0) {
          setExpandedFolders((prev) => {
            const next = new Set(prev);
            for (const folder of ancestors) {
              next.add(folder);
            }
            return next;
          });
        }
      } catch (err) {
        if (err instanceof ApiError && err.status === 401) {
          handleUnauthorized();
          return;
        }
        toastManager.add({
          title: "打开文档失败",
          description: err instanceof Error ? err.message : "未知错误",
          type: "error",
        });
      } finally {
        setLoadingDoc(false);
      }
    },
    [handleUnauthorized],
  );

  const refreshWorkspace = useCallback(
    async (tokenOverride?: string, autoOpenInitial = false) => {
      setLoadingDocs(true);
      try {
        const healthData = await api.health();
        setHealth(healthData);

        const list = await api.listDocs("", tokenOverride);
        setDocs(list);
        setAuthRequiredError(false);

        // Auto-expand top-level folders on initial load for immediate clarity
        if (autoOpenInitial) {
          const topFolders = new Set<string>();
          for (const d of list) {
            const firstSlash = d.path.indexOf("/");
            if (firstSlash > 0) {
              topFolders.add(d.path.slice(0, firstSlash));
            }
          }
          setExpandedFolders(topFolders);

          const urlDoc = getInitialDocFromURL();
          if (urlDoc && list.some((d) => d.path === urlDoc)) {
            await loadDoc(urlDoc);
          }
        }
      } catch (err) {
        if (err instanceof ApiError && err.status === 401) {
          handleUnauthorized();
        } else {
          toastManager.add({
            title: "加载文档列表失败",
            description: err instanceof Error ? err.message : "无法连接到服务端",
            type: "error",
          });
        }
      } finally {
        setLoadingDocs(false);
      }
    },
    [handleUnauthorized, loadDoc],
  );

  useEffect(() => {
    void refreshWorkspace(undefined, true);
  }, [refreshWorkspace]);

  const handleSave = useCallback(async (): Promise<boolean> => {
    if (!activeDoc) return false;
    setSaving(true);
    try {
      const updated = await api.saveDoc(
        activeDoc.path,
        draftContent,
        activeDoc.hash,
      );
      setActiveDoc(updated);
      setDraftContent(updated.content);
      setDocs((prev) =>
        prev.map((d) =>
          d.path === updated.path
            ? {
                path: updated.path,
                title: updated.title,
                size: updated.size,
                updated_at: updated.updated_at,
              }
            : d,
        ),
      );
      toastManager.add({
        title: "已保存",
        description: `${updated.path} 已写入磁盘并加入异步索引队列`,
        type: "success",
      });
      return true;
    } catch (err) {
      if (err instanceof ApiError && err.status === 401) {
        handleUnauthorized();
        return false;
      }
      if (err instanceof ApiError && err.status === 409) {
        toastManager.add({
          title: "保存冲突",
          description: "该文档在别处已被更新，请刷新重新加载后再修改。",
          type: "warning",
        });
        return false;
      }
      toastManager.add({
        title: "保存失败",
        description: err instanceof Error ? err.message : "未知错误",
        type: "error",
      });
      return false;
    } finally {
      setSaving(false);
    }
  }, [activeDoc, draftContent, handleUnauthorized]);

  // Global keyboard shortcuts: Cmd/Ctrl+K search, Cmd/Ctrl+S save
  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "k") {
        e.preventDefault();
        setSearchOpen((prev) => !prev);
      } else if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "s") {
        if (activeDoc) {
          e.preventDefault();
          if (isDirty && !saving) {
            void handleSave();
          }
        }
      }
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [activeDoc, isDirty, saving, handleSave]);

  // Warn before closing tab with unsaved edits
  useEffect(() => {
    const onBeforeUnload = (e: BeforeUnloadEvent) => {
      if (isDirty) {
        e.preventDefault();
      }
    };
    window.addEventListener("beforeunload", onBeforeUnload);
    return () => window.removeEventListener("beforeunload", onBeforeUnload);
  }, [isDirty]);

  const requestSelectDoc = useCallback(
    (docPath: string) => {
      if (activeDoc?.path === docPath) return;
      if (isDirty) {
        setPendingSelectPath(docPath);
        return;
      }
      void loadDoc(docPath);
    },
    [activeDoc?.path, isDirty, loadDoc],
  );

  const handleToggleFolder = useCallback((folderPath: string) => {
    setExpandedFolders((prev) => {
      const next = new Set(prev);
      if (next.has(folderPath)) {
        next.delete(folderPath);
      } else {
        next.add(folderPath);
      }
      return next;
    });
  }, []);

  const handleCreateDoc = async (docPath: string, initialContent: string) => {
    setCreatingDoc(true);
    try {
      const created = await api.createDoc(docPath, initialContent);
      setCreateDialogOpen(false);
      await refreshWorkspace();
      setActiveDoc(created);
      setDraftContent(created.content);
      setDocRevision((r) => r + 1);
      setViewMode("edit");
      syncDocToURL(created.path);
      const ancestors = ancestorFolders(created.path);
      setExpandedFolders((prev) => {
        const next = new Set(prev);
        for (const f of ancestors) next.add(f);
        return next;
      });
      toastManager.add({
        title: "文档已创建",
        description: created.path,
        type: "success",
      });
    } catch (err) {
      if (err instanceof ApiError && err.status === 401) {
        setCreateDialogOpen(false);
        handleUnauthorized();
        return;
      }
      throw err;
    } finally {
      setCreatingDoc(false);
    }
  };

  const handleDeleteDoc = async (docPath: string) => {
    setDeletingDoc(true);
    try {
      await api.deleteDoc(docPath);
      setDeleteTargetPath(null);
      if (activeDoc?.path === docPath) {
        setActiveDoc(null);
        setDraftContent("");
        syncDocToURL(null);
      }
      await refreshWorkspace();
      toastManager.add({
        title: "文档已删除",
        description: docPath,
        type: "info",
      });
    } catch (err) {
      if (err instanceof ApiError && err.status === 401) {
        setDeleteTargetPath(null);
        handleUnauthorized();
        return;
      }
      toastManager.add({
        title: "删除失败",
        description: err instanceof Error ? err.message : "未知错误",
        type: "error",
      });
    } finally {
      setDeletingDoc(false);
    }
  };

  const handleReindex = async () => {
    setReindexing(true);
    try {
      const stats = await api.reindex();
      await refreshWorkspace();
      toastManager.add({
        title: "增量同步完成",
        description: `共 ${stats.total_docs} 篇（更新 ${stats.updated_docs}，未变 ${stats.unchanged_docs}，清理 ${stats.deleted_docs}，向量复用 ${stats.vectors_reused} / 新算 ${stats.vectors_computed}）`,
        type: "success",
      });
    } catch (err) {
      if (err instanceof ApiError && err.status === 401) {
        handleUnauthorized();
        return;
      }
      toastManager.add({
        title: "同步索引失败",
        description: err instanceof Error ? err.message : "未知错误",
        type: "error",
      });
    } finally {
      setReindexing(false);
    }
  };

  const handleSaveToken = async (nextToken: string) => {
    // Verify token before saving
    await api.listDocs("", nextToken);
    setStoredToken(nextToken);
    setToken(nextToken);
    setAuthRequiredError(false);
    await refreshWorkspace(nextToken, !activeDoc);
    toastManager.add({
      title: "连接成功",
      description: "访问令牌已验证并保存到本地浏览器",
      type: "success",
    });
  };

  const handleCopyPath = async () => {
    if (!activeDoc) return;
    try {
      await navigator.clipboard.writeText(activeDoc.path);
      setCopiedPath(true);
      setTimeout(() => setCopiedPath(false), 1600);
    } catch {
      // ignore clipboard errors
    }
  };

  const recentDocs = useMemo(() => {
    return [...docs]
      .sort(
        (a, b) =>
          new Date(b.updated_at).getTime() - new Date(a.updated_at).getTime(),
      )
      .slice(0, 6);
  }, [docs]);

  const pathSegments = useMemo(
    () => (activeDoc ? activeDoc.path.split("/") : []),
    [activeDoc],
  );

  return (
    <div className="flex h-screen w-screen overflow-hidden bg-background text-foreground">
      {/* Left Sidebar */}
      <div
        className={cn(
          "h-full shrink-0 transition-[width] duration-200 ease-out",
          sidebarOpen ? "w-72" : "w-0 overflow-hidden",
        )}
      >
        <div className="h-full w-72">
          <FileTreeSidebar
            docs={docs}
            activePath={activeDoc?.path ?? null}
            expandedFolders={expandedFolders}
            health={health}
            hasToken={Boolean(token)}
            loadingDocs={loadingDocs}
            reindexing={reindexing}
            theme={theme}
            onToggleFolder={handleToggleFolder}
            onSetExpandedFolders={setExpandedFolders}
            onSelectDoc={requestSelectDoc}
            onRequestCreateDoc={(folder) => {
              setCreateParentFolder(folder);
              setCreateDialogOpen(true);
            }}
            onRequestDeleteDoc={(path) => setDeleteTargetPath(path)}
            onOpenSearch={() => setSearchOpen(true)}
            onOpenAuth={() => setAuthDialogOpen(true)}
            onReindex={() => void handleReindex()}
            onToggleTheme={() =>
              setTheme((prev) => (prev === "dark" ? "light" : "dark"))
            }
          />
        </div>
      </div>

      {/* Main Content Area */}
      <div className="flex min-w-0 flex-1 flex-col bg-background">
        {/* Top Workspace Header */}
        <header className="flex h-12 shrink-0 items-center justify-between gap-3 border-b bg-background/80 px-3 backdrop-blur-xs">
          <div className="flex min-w-0 items-center gap-2">
            <Tooltip>
              <TooltipTrigger
                render={
                  <Button
                    variant="ghost"
                    size="icon-xs"
                    onClick={() => setSidebarOpen((v) => !v)}
                    aria-label="切换侧边栏"
                    className="text-muted-foreground hover:text-foreground"
                  >
                    <PanelLeft className="size-4" />
                  </Button>
                }
              />
              <TooltipPopup>
                {sidebarOpen ? "收起目录树" : "展开目录树"}
              </TooltipPopup>
            </Tooltip>

            <Separator orientation="vertical" className="h-4" />

            {activeDoc ? (
              <div className="flex min-w-0 items-center gap-2">
                <Breadcrumb className="min-w-0">
                  <BreadcrumbList className="flex-nowrap text-xs">
                    {pathSegments.map((seg, idx) => {
                      const isLast = idx === pathSegments.length - 1;
                      const folderPath = pathSegments
                        .slice(0, idx + 1)
                        .join("/");
                      return (
                        <Fragment key={folderPath}>
                          <BreadcrumbItem className="min-w-0">
                            {isLast ? (
                              <BreadcrumbPage className="truncate font-mono text-xs font-medium">
                                {seg}
                              </BreadcrumbPage>
                            ) : (
                              <BreadcrumbLink
                                render={
                                  <button
                                    type="button"
                                    onClick={() => {
                                      setSidebarOpen(true);
                                      setExpandedFolders((prev) => {
                                        const next = new Set(prev);
                                        next.add(folderPath);
                                        return next;
                                      });
                                    }}
                                    className="cursor-pointer truncate text-muted-foreground hover:text-foreground"
                                  />
                                }
                              >
                                {seg}
                              </BreadcrumbLink>
                            )}
                          </BreadcrumbItem>
                          {!isLast && <BreadcrumbSeparator />}
                        </Fragment>
                      );
                    })}
                  </BreadcrumbList>
                </Breadcrumb>

                <Tooltip>
                  <TooltipTrigger
                    render={
                      <Button
                        variant="ghost"
                        size="icon-xs"
                        onClick={() => void handleCopyPath()}
                        aria-label="复制文档路径"
                        className="text-muted-foreground hover:text-foreground"
                      >
                        {copiedPath ? (
                          <Check className="size-3.5 text-success" />
                        ) : (
                          <Copy className="size-3.5" />
                        )}
                      </Button>
                    }
                  />
                  <TooltipPopup>
                    {copiedPath ? "已复制路径" : "复制相对路径"}
                  </TooltipPopup>
                </Tooltip>

                {isDirty ? (
                  <Badge variant="warning" size="sm">
                    未保存
                  </Badge>
                ) : (
                  <Badge variant="outline" size="sm" className="hidden sm:inline-flex">
                    已同步
                  </Badge>
                )}
              </div>
            ) : (
              <span className="text-xs font-medium text-muted-foreground">
                知识库概览
              </span>
            )}
          </div>

          {/* Right Action Controls */}
          {activeDoc && (
            <div className="flex shrink-0 items-center gap-2">
              <Tabs
                value={viewMode}
                onValueChange={(v) => setViewMode(v as ViewMode)}
              >
                <TabsList className="h-7.5">
                  <TabsTab value="read" className="h-6.5 px-2.5 text-xs">
                    <Eye className="size-3.5" />
                    <span className="hidden sm:inline">阅读</span>
                  </TabsTab>
                  <TabsTab value="edit" className="h-6.5 px-2.5 text-xs">
                    <PencilLine className="size-3.5" />
                    <span className="hidden sm:inline">编辑</span>
                  </TabsTab>
                  <TabsTab value="source" className="h-6.5 px-2.5 text-xs">
                    <Code2 className="size-3.5" />
                    <span className="hidden md:inline">源码</span>
                  </TabsTab>
                </TabsList>
              </Tabs>

              <Tooltip>
                <TooltipTrigger
                  render={
                    <Button
                      variant="ghost"
                      size="icon-xs"
                      onClick={() => void loadDoc(activeDoc.path)}
                      disabled={loadingDoc}
                      aria-label="重新加载文档"
                      className="text-muted-foreground hover:text-foreground"
                    >
                      <RefreshCw
                        className={cn("size-3.5", loadingDoc && "animate-spin")}
                      />
                    </Button>
                  }
                />
                <TooltipPopup>从磁盘重新加载最新内容</TooltipPopup>
              </Tooltip>

              <Button
                size="xs"
                variant={isDirty ? "default" : "outline"}
                loading={saving}
                disabled={!isDirty}
                onClick={() => void handleSave()}
              >
                <Save className="size-3.5" />
                <span>保存</span>
                <Kbd className="ml-0.5 hidden h-4 bg-transparent px-1 text-[10px] opacity-75 sm:inline-flex">
                  ⌘S
                </Kbd>
              </Button>

              <Tooltip>
                <TooltipTrigger
                  render={
                    <Button
                      variant="ghost"
                      size="icon-xs"
                      onClick={() => setDeleteTargetPath(activeDoc.path)}
                      aria-label="删除文档"
                      className="text-muted-foreground hover:text-destructive-foreground"
                    >
                      <Trash2 className="size-3.5" />
                    </Button>
                  }
                />
                <TooltipPopup>删除当前文档</TooltipPopup>
              </Tooltip>
            </div>
          )}
        </header>

        {/* Document Surface or Empty Overview */}
        <ScrollArea className="min-h-0 flex-1">
          {authRequiredError ? (
            <div className="flex min-h-[75vh] items-center justify-center p-6">
              <Empty className="max-w-md border">
                <EmptyHeader>
                  <EmptyMedia variant="icon">
                    <KeyRound className="size-5" />
                  </EmptyMedia>
                  <EmptyTitle>需要访问令牌</EmptyTitle>
                  <EmptyDescription>
                    服务端已开启 Bearer Token 鉴权，请输入 MD_AUTH_TOKEN 后加载文档目录。
                  </EmptyDescription>
                </EmptyHeader>
                <EmptyContent>
                  <Button onClick={() => setAuthDialogOpen(true)}>
                    配置访问令牌
                  </Button>
                </EmptyContent>
              </Empty>
            </div>
          ) : loadingDoc && !activeDoc ? (
            <div className="flex min-h-[70vh] items-center justify-center gap-2 text-sm text-muted-foreground">
              <Spinner />
              <span>正在加载文档...</span>
            </div>
          ) : activeDoc ? (
            <div className="pb-16">
              {/* Subtle metadata strip */}
              <div className="mx-auto flex w-full max-w-4xl flex-wrap items-center justify-between gap-2 px-6 pt-5 pb-1 text-xs text-muted-foreground sm:px-10">
                <div className="flex flex-wrap items-center gap-3">
                  <span className="inline-flex items-center gap-1">
                    <Clock className="size-3.5" />
                    更新于 {formatTime(activeDoc.updated_at)}
                  </span>
                  <span className="font-mono">{formatBytes(activeDoc.size)}</span>
                  <span className="font-mono">
                    {draftContent.length} 字符
                  </span>
                </div>
                {viewMode === "read" && (
                  <button
                    type="button"
                    onClick={() => setViewMode("edit")}
                    className="inline-flex cursor-pointer items-center gap-1 text-xs font-medium text-muted-foreground transition-colors hover:text-foreground"
                  >
                    <PencilLine className="size-3" />
                    切换到块编辑模式
                  </button>
                )}
              </div>

              <MarkdownEditor
                docKey={`${activeDoc.path}#${docRevision}`}
                content={draftContent}
                mode={viewMode}
                theme={theme}
                onChange={setDraftContent}
              />
            </div>
          ) : (
            <div className="mx-auto flex w-full max-w-4xl flex-col gap-8 px-6 py-12 sm:px-10">
              <Empty className="border bg-card/50 py-10 shadow-xs/5">
                <EmptyHeader>
                  <EmptyMedia variant="icon">
                    <BookOpen className="size-5" />
                  </EmptyMedia>
                  <EmptyTitle>Markdown 知识库工作台</EmptyTitle>
                  <EmptyDescription>
                    从左侧树形目录选择一篇文档开始阅读或使用 BlockNote 块级编辑，也可以随时按下 ⌘K 进行全文与语义向量混合搜索。
                  </EmptyDescription>
                </EmptyHeader>
                <EmptyContent className="flex-row flex-wrap justify-center gap-2">
                  <Button
                    onClick={() => {
                      setCreateParentFolder(undefined);
                      setCreateDialogOpen(true);
                    }}
                  >
                    <FilePlus2 className="size-4" />
                    新建文档
                  </Button>
                  <Button variant="outline" onClick={() => setSearchOpen(true)}>
                    <Search className="size-4" />
                    混合检索
                    <Kbd className="ml-1 text-[10px]">⌘K</Kbd>
                  </Button>
                </EmptyContent>
              </Empty>

              {/* Status summary strip */}
              <div className="grid grid-cols-1 gap-3 sm:grid-cols-3">
                <div className="rounded-xl border bg-card p-4 shadow-xs/5">
                  <div className="text-xs text-muted-foreground">文档总数</div>
                  <div className="mt-1 font-mono text-2xl font-semibold tracking-tight text-foreground">
                    {docs.length}
                  </div>
                </div>
                <div className="rounded-xl border bg-card p-4 shadow-xs/5">
                  <div className="text-xs text-muted-foreground">检索引擎</div>
                  <div className="mt-1 flex items-center gap-2">
                    <span className="text-base font-semibold text-foreground">
                      {health?.embedding_enabled ? "Hybrid RRF" : "BM25 FTS"}
                    </span>
                    {health?.embedding_enabled && (
                      <Badge variant="success" size="sm">
                        <Sparkles className="size-2.5" />
                        {health.embedding_dim}d
                      </Badge>
                    )}
                  </div>
                </div>
                <div className="rounded-xl border bg-card p-4 shadow-xs/5">
                  <div className="text-xs text-muted-foreground">编辑体验</div>
                  <div className="mt-1 text-base font-semibold text-foreground">
                    BlockNote + Markdown 源码
                  </div>
                </div>
              </div>

              {/* Recent documents */}
              {recentDocs.length > 0 && (
                <div className="space-y-3">
                  <div className="flex items-center justify-between">
                    <h2 className="text-xs font-medium tracking-wide text-muted-foreground uppercase">
                      最近更新
                    </h2>
                    <span className="font-mono text-xs text-muted-foreground">
                      Top {recentDocs.length}
                    </span>
                  </div>

                  <div className="grid grid-cols-1 gap-2.5 sm:grid-cols-2">
                    {recentDocs.map((doc) => (
                      <button
                        key={doc.path}
                        type="button"
                        onClick={() => requestSelectDoc(doc.path)}
                        className="group flex cursor-pointer items-start gap-3 rounded-xl border bg-card p-3.5 text-left shadow-xs/5 transition-all hover:border-foreground/20 hover:bg-accent/35"
                      >
                        <div className="mt-0.5 flex size-8 shrink-0 items-center justify-center rounded-lg border bg-background text-muted-foreground group-hover:text-foreground">
                          <FileText className="size-4" />
                        </div>
                        <div className="min-w-0 flex-1">
                          <div className="truncate text-sm font-medium text-foreground">
                            {doc.title}
                          </div>
                          <div className="mt-0.5 truncate font-mono text-[11px] text-muted-foreground">
                            {doc.path}
                          </div>
                          <div className="mt-1.5 flex items-center gap-2 text-[11px] text-muted-foreground">
                            <span>{formatTime(doc.updated_at)}</span>
                            <span>·</span>
                            <span className="font-mono">
                              {formatBytes(doc.size)}
                            </span>
                          </div>
                        </div>
                      </button>
                    ))}
                  </div>
                </div>
              )}
            </div>
          )}
        </ScrollArea>
      </div>

      {/* Dialogs */}
      <SearchDialog
        open={searchOpen}
        embeddingEnabled={Boolean(health?.embedding_enabled)}
        onOpenChange={setSearchOpen}
        onSelectDoc={requestSelectDoc}
        onUnauthorized={handleUnauthorized}
      />

      <CreateDocDialog
        open={createDialogOpen}
        initialFolder={createParentFolder}
        submitting={creatingDoc}
        onOpenChange={setCreateDialogOpen}
        onSubmit={handleCreateDoc}
      />

      <DeleteDocDialog
        docPath={deleteTargetPath}
        deleting={deletingDoc}
        onClose={() => setDeleteTargetPath(null)}
        onConfirm={handleDeleteDoc}
      />

      <AuthTokenDialog
        open={authDialogOpen}
        initialToken={token}
        required={Boolean(health?.auth_required)}
        onOpenChange={setAuthDialogOpen}
        onSave={handleSaveToken}
      />

      <UnsavedChangesDialog
        open={Boolean(pendingSelectPath)}
        saving={saving}
        onCancel={() => setPendingSelectPath(null)}
        onDiscard={() => {
          const target = pendingSelectPath;
          setPendingSelectPath(null);
          if (target) {
            void loadDoc(target);
          }
        }}
        onSaveAndContinue={() => {
          const target = pendingSelectPath;
          void handleSave().then((ok) => {
            if (ok && target) {
              setPendingSelectPath(null);
              void loadDoc(target);
            }
          });
        }}
      />
    </div>
  );
}
