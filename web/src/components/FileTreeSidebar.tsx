import {
  BookOpen,
  ChevronRight,
  ChevronsDownUp,
  ChevronsUpDown,
  FilePlus2,
  FileText,
  Folder,
  FolderInput,
  FolderOpen,
  FolderPen,
  FolderPlus,
  KeyRound,
  Moon,
  Plus,
  RefreshCw,
  Search,
  SlidersHorizontal,
  Sparkles,
  Sun,
  Trash2,
  X,
} from "lucide-react";
import { useMemo, useState } from "react";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import {
  Collapsible,
  CollapsiblePanel,
  CollapsibleTrigger,
} from "@/components/ui/collapsible";
import { Input } from "@/components/ui/input";
import { Kbd } from "@/components/ui/kbd";
import { ScrollArea } from "@/components/ui/scroll-area";
import { Separator } from "@/components/ui/separator";
import {
  Tooltip,
  TooltipPopup,
  TooltipTrigger,
} from "@/components/ui/tooltip";
import type { DocumentMeta, HealthResponse } from "@/lib/api";
import {
  buildDocTree,
  collectFolderPaths,
  filterDocs,
  type TreeNode,
} from "@/lib/tree";
import { cn } from "@/lib/utils";

const DOC_DRAG_MIME = "application/x-md-server-doc";

interface FileTreeSidebarProps {
  docs: DocumentMeta[];
  activePath: string | null;
  expandedFolders: Set<string>;
  health: HealthResponse | null;
  hasToken: boolean;
  loadingDocs: boolean;
  reindexing: boolean;
  theme: "light" | "dark";
  onToggleFolder: (folderPath: string) => void;
  onSetExpandedFolders: (paths: Set<string>) => void;
  onSelectDoc: (docPath: string) => void;
  onRequestCreateDoc: (parentFolder?: string) => void;
  onRequestDeleteDoc: (docPath: string) => void;
  onRequestMoveDoc: (docPath: string) => void;
  onRequestCreateFolder: (parentFolder?: string) => void;
  onRequestRenameFolder: (folderPath: string) => void;
  onRequestDeleteFolder: (folderPath: string) => void;
  onDropDocToFolder: (docPath: string, folderPath: string) => void;
  onOpenSearch: () => void;
  onOpenAuth: () => void;
  onOpenSettings: () => void;
  onReindex: () => void;
  onToggleTheme: () => void;
}

export function FileTreeSidebar({
  docs,
  activePath,
  expandedFolders,
  health,
  hasToken,
  loadingDocs,
  reindexing,
  theme,
  onToggleFolder,
  onSetExpandedFolders,
  onSelectDoc,
  onRequestCreateDoc,
  onRequestDeleteDoc,
  onRequestMoveDoc,
  onRequestCreateFolder,
  onRequestRenameFolder,
  onRequestDeleteFolder,
  onDropDocToFolder,
  onOpenSearch,
  onOpenAuth,
  onOpenSettings,
  onReindex,
  onToggleTheme,
}: FileTreeSidebarProps) {
  const [filterText, setFilterText] = useState("");
  const [draggingDocPath, setDraggingDocPath] = useState<string | null>(null);
  const [dropTarget, setDropTarget] = useState<string | null>(null);

  const filteredDocs = useMemo(
    () => filterDocs(docs, filterText),
    [docs, filterText],
  );
  const tree = useMemo(() => buildDocTree(filteredDocs), [filteredDocs]);
  const allFolderPaths = useMemo(() => collectFolderPaths(tree), [tree]);
  const isFiltering = filterText.trim().length > 0;
  const allExpanded =
    allFolderPaths.length > 0 &&
    allFolderPaths.every((p) => expandedFolders.has(p));

  const handleToggleAllFolders = () => {
    if (allExpanded) {
      onSetExpandedFolders(new Set());
    } else {
      onSetExpandedFolders(new Set(allFolderPaths));
    }
  };

  const handleDragStartDoc = (docPath: string) => {
    setDraggingDocPath(docPath);
  };

  const handleDragEndDoc = () => {
    setDraggingDocPath(null);
    setDropTarget(null);
  };

  const handleDropOnFolder = (folderPath: string, docPath: string) => {
    setDraggingDocPath(null);
    setDropTarget(null);
    if (docPath) {
      onDropDocToFolder(docPath, folderPath);
    }
  };

  return (
    <aside className="flex h-full w-full flex-col bg-sidebar text-sidebar-foreground select-none">
      {/* Brand header */}
      <div className="flex h-12 shrink-0 items-center justify-between px-3">
        <div className="flex min-w-0 items-center gap-2">
          <div className="flex size-7 shrink-0 items-center justify-center rounded-lg border bg-background text-foreground shadow-xs/5">
            <BookOpen className="size-3.5" />
          </div>
          <div className="min-w-0">
            <div className="flex items-center gap-1.5">
              <span className="truncate text-sm font-semibold tracking-tight text-foreground">
                md-server
              </span>
              {health?.embedding_enabled ? (
                <Badge variant="success" size="sm" className="px-1.5 text-[10px]">
                  <Sparkles className="size-2.5" />
                  {health.embedding_dim}d
                </Badge>
              ) : (
                <Badge variant="outline" size="sm" className="px-1.5 text-[10px]">
                  FTS
                </Badge>
              )}
            </div>
          </div>
        </div>

        <div className="flex items-center gap-1">
          <Tooltip>
            <TooltipTrigger
              render={
                <Button
                  variant="outline"
                  size="icon-xs"
                  onClick={() => onRequestCreateFolder()}
                  aria-label="新建目录"
                >
                  <FolderPlus className="size-3.5" />
                </Button>
              }
            />
            <TooltipPopup>新建目录</TooltipPopup>
          </Tooltip>

          <Tooltip>
            <TooltipTrigger
              render={
                <Button
                  variant="outline"
                  size="icon-xs"
                  onClick={() => onRequestCreateDoc()}
                  aria-label="新建文档"
                >
                  <Plus className="size-3.5" />
                </Button>
              }
            />
            <TooltipPopup>新建 Markdown 文档</TooltipPopup>
          </Tooltip>
        </div>
      </div>

      {/* Command search trigger & quick filter */}
      <div className="space-y-2 px-3 pb-2.5">
        <button
          type="button"
          onClick={onOpenSearch}
          className="flex h-8 w-full cursor-pointer items-center justify-between rounded-lg border border-input bg-background px-2.5 text-xs text-muted-foreground shadow-xs/5 transition-colors hover:bg-accent/50 hover:text-foreground"
        >
          <span className="inline-flex items-center gap-2">
            <Search className="size-3.5 opacity-70" />
            <span>全文 / 向量搜索...</span>
          </span>
          <Kbd className="h-5 px-1.5 text-[10px]">⌘K</Kbd>
        </button>

        <div className="flex items-center gap-1">
          <div className="relative flex-1">
            <Input
              size="sm"
              value={filterText}
              onChange={(e) => setFilterText(e.target.value)}
              placeholder="筛选文件名或标题..."
              className="w-full"
            />
            {filterText && (
              <button
                type="button"
                onClick={() => setFilterText("")}
                className="absolute top-1/2 right-2 -translate-y-1/2 rounded p-0.5 text-muted-foreground hover:text-foreground"
                aria-label="清空筛选"
              >
                <X className="size-3" />
              </button>
            )}
          </div>

          {allFolderPaths.length > 0 && (
            <Tooltip>
              <TooltipTrigger
                render={
                  <Button
                    variant="ghost"
                    size="icon-xs"
                    onClick={handleToggleAllFolders}
                    aria-label={allExpanded ? "全部折叠" : "全部展开"}
                  >
                    {allExpanded ? (
                      <ChevronsDownUp className="size-3.5" />
                    ) : (
                      <ChevronsUpDown className="size-3.5" />
                    )}
                  </Button>
                }
              />
              <TooltipPopup>
                {allExpanded ? "全部折叠目录" : "全部展开目录"}
              </TooltipPopup>
            </Tooltip>
          )}
        </div>
      </div>

      {/* Section title */}
      <div className="flex items-center justify-between px-3.5 pb-1 text-[11px] font-medium text-muted-foreground">
        <span>文档目录</span>
        <span className="font-mono text-[10px]">
          {isFiltering ? `${filteredDocs.length} / ${docs.length}` : docs.length}
        </span>
      </div>

      {/* Tree view */}
      <ScrollArea className="min-h-0 flex-1" scrollFade>
        <div className="px-2 pb-4">
          {loadingDocs ? (
            <div className="space-y-1.5 px-2 py-2">
              {Array.from({ length: 7 }).map((_, i) => (
                <div
                  key={i}
                  className="h-7 animate-pulse rounded-md bg-muted/80"
                  style={{ width: `${65 + ((i * 13) % 30)}%` }}
                />
              ))}
            </div>
          ) : tree.length === 0 ? (
            <div className="px-3 py-8 text-center text-xs text-muted-foreground">
              {isFiltering ? "未匹配到相关文档" : "暂无 Markdown 文档"}
            </div>
          ) : (
            <div className="space-y-0.5">
              <div
                onDragOver={(e) => {
                  if (!draggingDocPath) return;
                  e.preventDefault();
                  setDropTarget("");
                }}
                onDragLeave={() => {
                  if (dropTarget === "") setDropTarget(null);
                }}
                onDrop={(e) => {
                  e.preventDefault();
                  const docPath =
                    e.dataTransfer.getData(DOC_DRAG_MIME) || draggingDocPath;
                  handleDropOnFolder("", docPath ?? "");
                }}
                title="拖拽文档到此处可移动到根目录"
                className={cn(
                  "flex items-center gap-1.5 rounded-md px-2 py-1 text-[11px] transition-colors",
                  draggingDocPath
                    ? "border border-dashed border-muted-foreground/40 text-muted-foreground"
                    : "text-muted-foreground/70",
                  dropTarget === "" && "bg-accent text-foreground",
                )}
              >
                <Folder className="size-3 shrink-0" />
                <span className="truncate">根目录</span>
              </div>

              {tree.map((node) => (
                <TreeBranch
                  key={node.kind === "folder" ? `dir:${node.path}` : `file:${node.path}`}
                  node={node}
                  depth={0}
                  activePath={activePath}
                  expandedFolders={expandedFolders}
                  forceExpand={isFiltering}
                  draggingDocPath={draggingDocPath}
                  dropTarget={dropTarget}
                  onToggleFolder={onToggleFolder}
                  onSelectDoc={onSelectDoc}
                  onRequestCreateDoc={onRequestCreateDoc}
                  onRequestDeleteDoc={onRequestDeleteDoc}
                  onRequestMoveDoc={onRequestMoveDoc}
                  onRequestCreateFolder={onRequestCreateFolder}
                  onRequestRenameFolder={onRequestRenameFolder}
                  onRequestDeleteFolder={onRequestDeleteFolder}
                  onDragStartDoc={handleDragStartDoc}
                  onDragEndDoc={handleDragEndDoc}
                  onDropOnFolder={handleDropOnFolder}
                  onSetDropTarget={setDropTarget}
                />
              ))}
            </div>
          )}
        </div>
      </ScrollArea>

      <Separator className="bg-sidebar-border" />

      {/* Bottom utility bar */}
      <div className="flex h-11 shrink-0 items-center justify-between px-2.5">
        <Tooltip>
          <TooltipTrigger
            render={
              <Button
                variant="ghost"
                size="xs"
                loading={reindexing}
                onClick={onReindex}
                className="text-muted-foreground hover:text-foreground"
              >
                <RefreshCw className="size-3.5" />
                <span>同步索引</span>
              </Button>
            }
          />
          <TooltipPopup>增量同步磁盘文档到 Zvec 索引</TooltipPopup>
        </Tooltip>

        <div className="flex items-center gap-1">
          <Tooltip>
            <TooltipTrigger
              render={
                <Button
                  variant="ghost"
                  size="icon-xs"
                  onClick={onOpenSettings}
                  aria-label="外观与排版设置"
                  className="text-muted-foreground hover:text-foreground"
                >
                  <SlidersHorizontal className="size-3.5" />
                </Button>
              }
            />
            <TooltipPopup>外观与排版设置</TooltipPopup>
          </Tooltip>

          <Tooltip>
            <TooltipTrigger
              render={
                <Button
                  variant={health?.auth_required && !hasToken ? "outline" : "ghost"}
                  size="icon-xs"
                  onClick={onOpenAuth}
                  aria-label="配置访问令牌"
                  className={cn(
                    health?.auth_required && !hasToken
                      ? "border-warning/40 text-warning-foreground"
                      : "text-muted-foreground hover:text-foreground",
                  )}
                >
                  <KeyRound className="size-3.5" />
                </Button>
              }
            />
            <TooltipPopup>
              {health?.auth_required
                ? hasToken
                  ? "已配置访问令牌（点击修改）"
                  : "需要配置 Bearer Token"
                : "配置访问令牌（可选）"}
            </TooltipPopup>
          </Tooltip>

          <Tooltip>
            <TooltipTrigger
              render={
                <Button
                  variant="ghost"
                  size="icon-xs"
                  onClick={onToggleTheme}
                  aria-label="切换浅色或深色主题"
                  className="text-muted-foreground hover:text-foreground"
                >
                  {theme === "dark" ? (
                    <Sun className="size-3.5" />
                  ) : (
                    <Moon className="size-3.5" />
                  )}
                </Button>
              }
            />
            <TooltipPopup>
              {theme === "dark" ? "切换到浅色主题" : "切换到深色主题"}
            </TooltipPopup>
          </Tooltip>
        </div>
      </div>
    </aside>
  );
}

interface TreeBranchProps {
  node: TreeNode;
  depth: number;
  activePath: string | null;
  expandedFolders: Set<string>;
  forceExpand: boolean;
  draggingDocPath: string | null;
  dropTarget: string | null;
  onToggleFolder: (folderPath: string) => void;
  onSelectDoc: (docPath: string) => void;
  onRequestCreateDoc: (parentFolder?: string) => void;
  onRequestDeleteDoc: (docPath: string) => void;
  onRequestMoveDoc: (docPath: string) => void;
  onRequestCreateFolder: (parentFolder?: string) => void;
  onRequestRenameFolder: (folderPath: string) => void;
  onRequestDeleteFolder: (folderPath: string) => void;
  onDragStartDoc: (docPath: string) => void;
  onDragEndDoc: () => void;
  onDropOnFolder: (folderPath: string, docPath: string) => void;
  onSetDropTarget: (folderPath: string | null) => void;
}

function TreeBranch({
  node,
  depth,
  activePath,
  expandedFolders,
  forceExpand,
  draggingDocPath,
  dropTarget,
  onToggleFolder,
  onSelectDoc,
  onRequestCreateDoc,
  onRequestDeleteDoc,
  onRequestMoveDoc,
  onRequestCreateFolder,
  onRequestRenameFolder,
  onRequestDeleteFolder,
  onDragStartDoc,
  onDragEndDoc,
  onDropOnFolder,
  onSetDropTarget,
}: TreeBranchProps) {
  if (node.kind === "folder") {
    const isOpen = forceExpand || expandedFolders.has(node.path);
    const isDropTarget = dropTarget === node.path;

    return (
      <Collapsible
        open={isOpen}
        onOpenChange={() => onToggleFolder(node.path)}
      >
        <div
          onDragOver={(e) => {
            if (!draggingDocPath) return;
            e.preventDefault();
            e.stopPropagation();
            onSetDropTarget(node.path);
          }}
          onDragLeave={(e) => {
            e.stopPropagation();
            if (dropTarget === node.path) onSetDropTarget(null);
          }}
          onDrop={(e) => {
            e.preventDefault();
            e.stopPropagation();
            const docPath =
              e.dataTransfer.getData(DOC_DRAG_MIME) || draggingDocPath;
            onDropOnFolder(node.path, docPath ?? "");
          }}
          className={cn(
            "group relative flex items-center rounded-md pr-1 text-[13px] transition-colors hover:bg-sidebar-accent hover:text-sidebar-accent-foreground",
            isDropTarget && "bg-accent ring-1 ring-ring",
          )}
          style={{ paddingLeft: `${depth * 12 + 4}px` }}
        >
          <CollapsibleTrigger className="flex min-w-0 flex-1 cursor-pointer items-center gap-1.5 py-1.5 text-left outline-none">
            <ChevronRight
              className={cn(
                "size-3.5 shrink-0 text-muted-foreground/75 transition-transform duration-150",
                isOpen && "rotate-90",
              )}
            />
            {isOpen ? (
              <FolderOpen className="size-3.5 shrink-0 text-muted-foreground" />
            ) : (
              <Folder className="size-3.5 shrink-0 text-muted-foreground" />
            )}
            <span className="truncate font-medium text-foreground/85">
              {node.name}
            </span>
            <span className="ml-auto pr-1 font-mono text-[10px] text-muted-foreground/75 group-hover:hidden">
              {node.docCount}
            </span>
          </CollapsibleTrigger>

          <button
            type="button"
            title={`在 ${node.path}/ 下新建文档`}
            onClick={(e) => {
              e.stopPropagation();
              onRequestCreateDoc(node.path);
            }}
            className="hidden size-5 shrink-0 cursor-pointer items-center justify-center rounded text-muted-foreground hover:bg-background hover:text-foreground group-hover:flex"
          >
            <FilePlus2 className="size-3" />
          </button>

          <button
            type="button"
            title={`在 ${node.path}/ 下新建目录`}
            onClick={(e) => {
              e.stopPropagation();
              onRequestCreateFolder(node.path);
            }}
            className="hidden size-5 shrink-0 cursor-pointer items-center justify-center rounded text-muted-foreground hover:bg-background hover:text-foreground group-hover:flex"
          >
            <FolderPlus className="size-3" />
          </button>

          <button
            type="button"
            title={`重命名或移动 ${node.path}`}
            onClick={(e) => {
              e.stopPropagation();
              onRequestRenameFolder(node.path);
            }}
            className="hidden size-5 shrink-0 cursor-pointer items-center justify-center rounded text-muted-foreground hover:bg-background hover:text-foreground group-hover:flex"
          >
            <FolderPen className="size-3" />
          </button>

          <button
            type="button"
            title={`删除目录 ${node.path}`}
            onClick={(e) => {
              e.stopPropagation();
              onRequestDeleteFolder(node.path);
            }}
            className="hidden size-5 shrink-0 cursor-pointer items-center justify-center rounded text-muted-foreground hover:bg-destructive/10 hover:text-destructive-foreground group-hover:flex"
          >
            <Trash2 className="size-3" />
          </button>
        </div>

        <CollapsiblePanel>
          <div className="relative space-y-0.5 pt-0.5">
            {node.children.map((child) => (
              <TreeBranch
                key={
                  child.kind === "folder"
                    ? `dir:${child.path}`
                    : `file:${child.path}`
                }
                node={child}
                depth={depth + 1}
                activePath={activePath}
                expandedFolders={expandedFolders}
                forceExpand={forceExpand}
                draggingDocPath={draggingDocPath}
                dropTarget={dropTarget}
                onToggleFolder={onToggleFolder}
                onSelectDoc={onSelectDoc}
                onRequestCreateDoc={onRequestCreateDoc}
                onRequestDeleteDoc={onRequestDeleteDoc}
                onRequestMoveDoc={onRequestMoveDoc}
                onRequestCreateFolder={onRequestCreateFolder}
                onRequestRenameFolder={onRequestRenameFolder}
                onRequestDeleteFolder={onRequestDeleteFolder}
                onDragStartDoc={onDragStartDoc}
                onDragEndDoc={onDragEndDoc}
                onDropOnFolder={onDropOnFolder}
                onSetDropTarget={onSetDropTarget}
              />
            ))}
          </div>
        </CollapsiblePanel>
      </Collapsible>
    );
  }

  const isActive = activePath === node.path;
  const displayName = node.name.replace(/\.md$/i, "");
  const showSubtitle =
    node.doc.title &&
    node.doc.title.trim().toLowerCase() !== displayName.trim().toLowerCase();

  return (
    <div
      className={cn(
        "group relative flex items-center rounded-md pr-1 text-[13px] transition-colors",
        isActive
          ? "bg-background font-medium text-foreground shadow-xs/5 ring-1 ring-border"
          : "text-sidebar-foreground hover:bg-sidebar-accent hover:text-sidebar-accent-foreground",
        draggingDocPath === node.path && "opacity-50",
      )}
      style={{ paddingLeft: `${depth * 12 + 22}px` }}
    >
      <button
        type="button"
        draggable
        onDragStart={(e) => {
          e.dataTransfer.setData(DOC_DRAG_MIME, node.path);
          e.dataTransfer.effectAllowed = "move";
          onDragStartDoc(node.path);
        }}
        onDragEnd={onDragEndDoc}
        onClick={() => onSelectDoc(node.path)}
        title={`${node.doc.title}\n${node.path}\n（可拖拽到其它目录）`}
        className="flex min-w-0 flex-1 cursor-pointer items-start gap-2 py-1.5 text-left outline-none"
      >
        <FileText
          className={cn(
            "mt-0.5 size-3.5 shrink-0",
            isActive ? "text-foreground" : "text-muted-foreground/75",
          )}
        />
        <div className="min-w-0 flex-1">
          <div className="truncate leading-snug">
            {node.doc.title || displayName}
          </div>
          {showSubtitle && (
            <div className="truncate font-mono text-[10.5px] text-muted-foreground/75">
              {node.name}
            </div>
          )}
        </div>
      </button>

      <button
        type="button"
        title={`移动 ${node.path} 到其它目录`}
        onClick={(e) => {
          e.stopPropagation();
          onRequestMoveDoc(node.path);
        }}
        className="hidden size-5 shrink-0 cursor-pointer items-center justify-center rounded text-muted-foreground hover:bg-background hover:text-foreground group-hover:flex"
      >
        <FolderInput className="size-3" />
      </button>

      <button
        type="button"
        title={`删除 ${node.path}`}
        onClick={(e) => {
          e.stopPropagation();
          onRequestDeleteDoc(node.path);
        }}
        className="hidden size-5 shrink-0 cursor-pointer items-center justify-center rounded text-muted-foreground hover:bg-destructive/10 hover:text-destructive-foreground group-hover:flex"
      >
        <Trash2 className="size-3" />
      </button>
    </div>
  );
}
