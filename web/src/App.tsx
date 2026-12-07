import {
  BookOpen,
  Check,
  Clock,
  Code2,
  Copy,
  Eye,
  FilePlus2,
  FileText,
  FolderInput,
  KeyRound,
  PanelLeft,
  PencilLine,
  RefreshCw,
  Save,
  Search,
  SlidersHorizontal,
  Sparkles,
  Trash2,
} from "lucide-react";
import {
  Fragment,
  useCallback,
  useEffect,
  useMemo,
  useRef,
  useState,
} from "react";
import { FileTreeSidebar } from "@/components/FileTreeSidebar";
import {
  ConfirmDropDialog,
  CreateFolderDialog,
  DeleteFolderDialog,
  MoveDocDialog,
  RenameFolderDialog,
} from "@/components/FolderDialogs";
import { MarkdownEditor, type ViewMode } from "@/components/MarkdownEditor";
import {
  AuthTokenDialog,
  CreateDocDialog,
  DeleteDocDialog,
  UnsavedChangesDialog,
} from "@/components/Modals";
import { SearchDialog } from "@/components/SearchDialog";
import { SettingsDialog } from "@/components/SettingsDialog";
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
import {
  applyPreferencesToDOM,
  clamp,
  DEFAULT_PREFERENCES,
  loadExpandedFolders,
  loadPreferences,
  SIDEBAR_DEFAULT_WIDTH,
  SIDEBAR_MAX_WIDTH,
  SIDEBAR_MIN_WIDTH,
  saveExpandedFolders,
  savePreferences,
  type UserPreferences,
} from "@/lib/preferences";
import {
  ancestorFolders,
  joinDocPath,
  rewriteFolderPrefix,
} from "@/lib/tree";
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
  const [preferences, setPreferences] =
    useState<UserPreferences>(loadPreferences);
  const [sidebarOpen, setSidebarOpen] = useState(true);
  const [isResizingSidebar, setIsResizingSidebar] = useState(false);
  const [health, setHealth] = useState<HealthResponse | null>(null);
  const [token, setToken] = useState<string>(getStoredToken);
  const [authRequiredError, setAuthRequiredError] = useState(false);

  const [docs, setDocs] = useState<DocumentMeta[]>([]);
  const [loadingDocs, setLoadingDocs] = useState(true);
  const [hasSavedFolderState] = useState<boolean>(
    () => loadExpandedFolders() !== null,
  );
  const [expandedFolders, setExpandedFolders] = useState<Set<string>>(
    () => loadExpandedFolders() ?? new Set(),
  );
  const folderStateReadyRef = useRef(hasSavedFolderState);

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
  const [settingsOpen, setSettingsOpen] = useState(false);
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

  // Folder management dialog states
  const [folders, setFolders] = useState<string[]>([]);
  const [moveDocTargetPath, setMoveDocTargetPath] = useState<string | null>(
    null,
  );
  const [movingDoc, setMovingDoc] = useState(false);
  const [createFolderDialogOpen, setCreateFolderDialogOpen] = useState(false);
  const [createFolderParent, setCreateFolderParent] = useState<
    string | undefined
  >(undefined);
  const [creatingFolder, setCreatingFolder] = useState(false);
  const [renameFolderTarget, setRenameFolderTarget] = useState<string | null>(
    null,
  );
  const [renamingFolder, setRenamingFolder] = useState(false);
  const [deleteFolderTarget, setDeleteFolderTarget] = useState<string | null>(
    null,
  );
  const [deletingFolder, setDeletingFolder] = useState(false);
  const [pendingDrop, setPendingDrop] = useState<{
    docPath: string;
    folderPath: string;
  } | null>(null);

  const resizeStartRef = useRef<{ x: number; width: number } | null>(null);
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

  // Apply and persist typography + sidebar layout preferences
  useEffect(() => {
    applyPreferencesToDOM(preferences);
    savePreferences(preferences);
  }, [preferences]);

  // Persist sidebar folder open/collapsed state whenever it changes
  useEffect(() => {
    if (!folderStateReadyRef.current) return;
    saveExpandedFolders(expandedFolders);
  }, [expandedFolders]);

  const updatePreferences = useCallback((patch: Partial<UserPreferences>) => {
    setPreferences((prev) => ({ ...prev, ...patch }));
  }, []);

  const resetPreferences = useCallback(() => {
    setPreferences({ ...DEFAULT_PREFERENCES });
    toastManager.add({
      title: "已恢复默认设置",
      description: "界面字体、文档字号及侧边栏宽度已重置",
      type: "info",
    });
  }, []);

  // Drag-to-resize sidebar divider
  useEffect(() => {
    if (!isResizingSidebar) return;

    const handlePointerMove = (e: PointerEvent) => {
      const start = resizeStartRef.current;
      if (!start) return;
      const viewportMax = Math.max(
        SIDEBAR_MIN_WIDTH,
        Math.floor(window.innerWidth * 0.55),
      );
      const maxWidth = Math.min(SIDEBAR_MAX_WIDTH, viewportMax);
      const nextWidth = clamp(
        start.width + (e.clientX - start.x),
        SIDEBAR_MIN_WIDTH,
        maxWidth,
      );
      setPreferences((prev) =>
        prev.sidebarWidth === nextWidth
          ? prev
          : { ...prev, sidebarWidth: nextWidth },
      );
    };

    const handlePointerUp = () => {
      resizeStartRef.current = null;
      setIsResizingSidebar(false);
    };

    const prevCursor = document.body.style.cursor;
    const prevUserSelect = document.body.style.userSelect;
    document.body.style.cursor = "col-resize";
    document.body.style.userSelect = "none";

    window.addEventListener("pointermove", handlePointerMove);
    window.addEventListener("pointerup", handlePointerUp);
    window.addEventListener("pointercancel", handlePointerUp);

    return () => {
      document.body.style.cursor = prevCursor;
      document.body.style.userSelect = prevUserSelect;
      window.removeEventListener("pointermove", handlePointerMove);
      window.removeEventListener("pointerup", handlePointerUp);
      window.removeEventListener("pointercancel", handlePointerUp);
    };
  }, [isResizingSidebar]);

  const handleResizePointerDown = (e: React.PointerEvent<HTMLDivElement>) => {
    if (!sidebarOpen) return;
    e.preventDefault();
    resizeStartRef.current = {
      x: e.clientX,
      width: preferences.sidebarWidth,
    };
    setIsResizingSidebar(true);
  };

  const handleUnauthorized = useCallback(() => {
    setAuthRequiredError(true);
    setAuthDialogOpen(true);
  }, []);

  const loadDoc = useCallback(
    async (docPath: string, nextMode?: ViewMode, expandAncestors = true) => {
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
        if (expandAncestors) {
          const ancestors = ancestorFolders(doc.path);
          if (ancestors.length > 0) {
            folderStateReadyRef.current = true;
            setExpandedFolders((prev) => {
              const next = new Set(prev);
              for (const folder of ancestors) {
                next.add(folder);
              }
              return next;
            });
          }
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

        // The folder list is only used by the move dialogs, so a failure here
        // must not block the document tree from rendering.
        const [list, folderList] = await Promise.all([
          api.listDocs("", tokenOverride),
          api.listFolders().catch(() => [] as string[]),
        ]);
        setDocs(list);
        setFolders(folderList);
        setAuthRequiredError(false);

        // Auto-expand top-level folders only on first visit when no saved state exists
        if (autoOpenInitial) {
          if (!folderStateReadyRef.current) {
            const topFolders = new Set<string>();
            for (const d of list) {
              const firstSlash = d.path.indexOf("/");
              if (firstSlash > 0) {
                topFolders.add(d.path.slice(0, firstSlash));
              }
            }
            folderStateReadyRef.current = true;
            setExpandedFolders(topFolders);
          }

          const urlDoc = getInitialDocFromURL();
          if (urlDoc && list.some((d) => d.path === urlDoc)) {
            await loadDoc(urlDoc, undefined, false);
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
    folderStateReadyRef.current = true;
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

  const handleSetExpandedFolders = useCallback((paths: Set<string>) => {
    folderStateReadyRef.current = true;
    setExpandedFolders(paths);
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

  /**
    * Keeps the open document, the URL and the expanded folders in sync after a
    * document has been moved to a new path.
    */
  const applyDocPathChange = useCallback(
    (sourcePath: string, destinationPath: string) => {
      setDocs((prev) =>
        prev.map((d) =>
          d.path === sourcePath ? { ...d, path: destinationPath } : d,
        ),
      );
      folderStateReadyRef.current = true;
      setExpandedFolders((prev) => {
        const next = new Set(prev);
        for (const folder of ancestorFolders(destinationPath)) {
          next.add(folder);
        }
        return next;
      });
      setActiveDoc((prev) =>
        prev && prev.path === sourcePath
          ? { ...prev, path: destinationPath }
          : prev,
      );
      syncDocToURL(destinationPath);
    },
    [],
  );

  const handleMoveDoc = async (
    sourcePath: string,
    destinationPath: string,
  ): Promise<void> => {
    setMovingDoc(true);
    try {
      const moved = await api.moveDoc(sourcePath, destinationPath);
      applyDocPathChange(sourcePath, moved.path);
      setMoveDocTargetPath(null);
      await refreshWorkspace();
      toastManager.add({
        title: "文档已移动",
        description: `${sourcePath} → ${moved.path}`,
        type: "success",
      });
    } catch (err) {
      if (err instanceof ApiError && err.status === 401) {
        setMoveDocTargetPath(null);
        handleUnauthorized();
        return;
      }
      throw err;
    } finally {
      setMovingDoc(false);
    }
  };

  const handleDropDocToFolder = (
    docPath: string,
    folderPath: string,
  ): void => {
    const fileName = docPath.split("/").filter(Boolean).pop() ?? "";
    if (!fileName) return;

    const destination = joinDocPath(folderPath, fileName);
    if (destination === docPath) return;

    setPendingDrop({ docPath, folderPath });
  };

  const handleConfirmDrop = (docPath: string, folderPath: string): void => {
    const fileName = docPath.split("/").filter(Boolean).pop() ?? "";
    if (!fileName) return;

    setPendingDrop(null);
    void handleMoveDoc(docPath, joinDocPath(folderPath, fileName)).catch(
      (err: unknown) => {
        toastManager.add({
          title: "移动失败",
          description: err instanceof Error ? err.message : "未知错误",
          type: "error",
        });
      },
    );
  };

  const handleCreateFolder = async (folderPath: string): Promise<void> => {
    setCreatingFolder(true);
    try {
      const created = await api.createFolder(folderPath);
      setCreateFolderDialogOpen(false);
      await refreshWorkspace();
      folderStateReadyRef.current = true;
      setExpandedFolders((prev) => {
        const next = new Set(prev);
        for (const folder of ancestorFolders(`${created.folder}/placeholder`)) {
          next.add(folder);
        }
        return next;
      });
      toastManager.add({
        title: "目录已创建",
        description: created.folder,
        type: "success",
      });
    } catch (err) {
      if (err instanceof ApiError && err.status === 401) {
        setCreateFolderDialogOpen(false);
        handleUnauthorized();
        return;
      }
      throw err;
    } finally {
      setCreatingFolder(false);
    }
  };

  const handleRenameFolder = async (
    sourcePath: string,
    destinationPath: string,
  ): Promise<void> => {
    setRenamingFolder(true);
    try {
      const moved = await api.moveFolder(sourcePath, destinationPath);
      setRenameFolderTarget(null);

      const prefix = `${sourcePath}/`;
      const activePath = activeDoc?.path;
      if (activePath?.startsWith(prefix)) {
        const nextPath = `${moved.folder}/${activePath.slice(prefix.length)}`;
        setActiveDoc((prev) => (prev ? { ...prev, path: nextPath } : prev));
        syncDocToURL(nextPath);
      }
      folderStateReadyRef.current = true;
      setExpandedFolders((prev) =>
        rewriteFolderPrefix(prev, sourcePath, moved.folder),
      );
      await refreshWorkspace();
      toastManager.add({
        title: "目录已移动",
        description: `${sourcePath} → ${moved.folder}`,
        type: "success",
      });
    } catch (err) {
      if (err instanceof ApiError && err.status === 401) {
        setRenameFolderTarget(null);
        handleUnauthorized();
        return;
      }
      throw err;
    } finally {
      setRenamingFolder(false);
    }
  };

  const handleDeleteFolder = async (
    folderPath: string,
    recursive: boolean,
  ): Promise<void> => {
    setDeletingFolder(true);
    try {
      const result = await api.deleteFolder(folderPath, recursive);
      setDeleteFolderTarget(null);

      if (activeDoc?.path.startsWith(`${folderPath}/`)) {
        setActiveDoc(null);
        setDraftContent("");
        syncDocToURL(null);
      }
      folderStateReadyRef.current = true;
      setExpandedFolders((prev) => {
        const prefix = `${folderPath}/`;
        const next = new Set<string>();
        for (const folder of prev) {
          if (folder !== folderPath && !folder.startsWith(prefix)) {
            next.add(folder);
          }
        }
        return next;
      });
      await refreshWorkspace();
      toastManager.add({
        title: "目录已删除",
        description:
          result.deleted_documents.length > 0
            ? `${folderPath}（含 ${result.deleted_documents.length} 篇文档）`
            : folderPath,
        type: "info",
      });
    } catch (err) {
      if (err instanceof ApiError && err.status === 401) {
        setDeleteFolderTarget(null);
        handleUnauthorized();
        return;
      }
      toastManager.add({
        title: "删除目录失败",
        description: err instanceof Error ? err.message : "未知错误",
        type: "error",
      });
    } finally {
      setDeletingFolder(false);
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
          "h-full shrink-0 overflow-hidden",
          !isResizingSidebar && "transition-[width] duration-200 ease-out",
        )}
        style={{ width: sidebarOpen ? `${preferences.sidebarWidth}px` : "0px" }}
      >
        <div
          className="h-full"
          style={{ width: `${preferences.sidebarWidth}px` }}
        >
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
            onSetExpandedFolders={handleSetExpandedFolders}
            onSelectDoc={requestSelectDoc}
            onRequestCreateDoc={(folder) => {
              setCreateParentFolder(folder);
              setCreateDialogOpen(true);
            }}
            onRequestDeleteDoc={(path) => setDeleteTargetPath(path)}
            onRequestMoveDoc={(path) => setMoveDocTargetPath(path)}
            onRequestCreateFolder={(folder) => {
              setCreateFolderParent(folder);
              setCreateFolderDialogOpen(true);
            }}
            onRequestRenameFolder={(path) => setRenameFolderTarget(path)}
            onRequestDeleteFolder={(path) => setDeleteFolderTarget(path)}
            onDropDocToFolder={handleDropDocToFolder}
            onOpenSearch={() => setSearchOpen(true)}
            onOpenAuth={() => setAuthDialogOpen(true)}
            onOpenSettings={() => setSettingsOpen(true)}
            onReindex={() => void handleReindex()}
            onToggleTheme={() =>
              setTheme((prev) => (prev === "dark" ? "light" : "dark"))
            }
          />
        </div>
      </div>

      {/* Resizable Divider */}
      {sidebarOpen && (
        <div
          role="separator"
          aria-orientation="vertical"
          aria-label="拖拽调整侧边栏宽度（双击恢复默认）"
          aria-valuemin={SIDEBAR_MIN_WIDTH}
          aria-valuemax={SIDEBAR_MAX_WIDTH}
          aria-valuenow={preferences.sidebarWidth}
          tabIndex={0}
          title="拖拽调整宽度，双击恢复默认"
          onPointerDown={handleResizePointerDown}
          onDoubleClick={() =>
            updatePreferences({ sidebarWidth: SIDEBAR_DEFAULT_WIDTH })
          }
          onKeyDown={(e) => {
            if (e.key === "ArrowLeft") {
              e.preventDefault();
              updatePreferences({
                sidebarWidth: clamp(
                  preferences.sidebarWidth - 16,
                  SIDEBAR_MIN_WIDTH,
                  SIDEBAR_MAX_WIDTH,
                ),
              });
            } else if (e.key === "ArrowRight") {
              e.preventDefault();
              updatePreferences({
                sidebarWidth: clamp(
                  preferences.sidebarWidth + 16,
                  SIDEBAR_MIN_WIDTH,
                  SIDEBAR_MAX_WIDTH,
                ),
              });
            }
          }}
          className="group relative z-20 flex w-px shrink-0 cursor-col-resize items-stretch justify-center bg-sidebar-border outline-none select-none focus-visible:bg-ring"
        >
          <span
            className={cn(
              "absolute inset-y-0 -left-1 -right-1 transition-colors",
              isResizingSidebar
                ? "bg-ring/20"
                : "group-hover:bg-ring/12",
            )}
          />
          <span
            className={cn(
              "pointer-events-none absolute inset-y-0 w-0.5 transition-colors",
              isResizingSidebar
                ? "bg-foreground/45"
                : "bg-transparent group-hover:bg-foreground/25",
            )}
          />
        </div>
      )}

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
          <div className="flex shrink-0 items-center gap-2">
            {activeDoc && (
              <>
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
                        onClick={() => setMoveDocTargetPath(activeDoc.path)}
                        aria-label="移动文档到其它目录"
                        className="text-muted-foreground hover:text-foreground"
                      >
                        <FolderInput className="size-3.5" />
                      </Button>
                    }
                  />
                  <TooltipPopup>移动到其它目录</TooltipPopup>
                </Tooltip>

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

                <Separator orientation="vertical" className="h-4" />
              </>
            )}

            <Tooltip>
              <TooltipTrigger
                render={
                  <Button
                    variant="ghost"
                    size="icon-xs"
                    onClick={() => setSettingsOpen(true)}
                    aria-label="外观与排版设置"
                    className="text-muted-foreground hover:text-foreground"
                  >
                    <SlidersHorizontal className="size-3.5" />
                  </Button>
                }
              />
              <TooltipPopup>外观与排版设置</TooltipPopup>
            </Tooltip>
          </div>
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

      <SettingsDialog
        open={settingsOpen}
        preferences={preferences}
        onOpenChange={setSettingsOpen}
        onChange={updatePreferences}
        onReset={resetPreferences}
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

      <MoveDocDialog
        docPath={moveDocTargetPath}
        folders={folders}
        submitting={movingDoc}
        onClose={() => setMoveDocTargetPath(null)}
        onSubmit={handleMoveDoc}
      />

      <CreateFolderDialog
        open={createFolderDialogOpen}
        initialParent={createFolderParent}
        submitting={creatingFolder}
        onOpenChange={setCreateFolderDialogOpen}
        onSubmit={handleCreateFolder}
      />

      <RenameFolderDialog
        folderPath={renameFolderTarget}
        submitting={renamingFolder}
        onClose={() => setRenameFolderTarget(null)}
        onSubmit={handleRenameFolder}
      />

      <DeleteFolderDialog
        folderPath={deleteFolderTarget}
        documentCount={
          deleteFolderTarget
            ? docs.filter((d) => d.path.startsWith(`${deleteFolderTarget}/`))
                .length
            : 0
        }
        deleting={deletingFolder}
        onClose={() => setDeleteFolderTarget(null)}
        onConfirm={handleDeleteFolder}
      />

      <ConfirmDropDialog
        pending={pendingDrop}
        submitting={movingDoc}
        onClose={() => setPendingDrop(null)}
        onConfirm={handleConfirmDrop}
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
