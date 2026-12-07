import {
  Folder,
  FolderInput,
  FolderPlus,
  FolderX,
  Search,
} from "lucide-react";
import { useEffect, useMemo, useState } from "react";
import {
  AlertDialog,
  AlertDialogClose,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogPopup,
  AlertDialogTitle,
} from "@/components/ui/alert-dialog";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogClose,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogPopup,
  DialogTitle,
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { ScrollArea } from "@/components/ui/scroll-area";
import { cn } from "@/lib/utils";

const FOLDER_PATH_PATTERN = /^\/?[^\s/](?:\/?[^\s/]+)*\/?$/;

function normalizeFolderInput(raw: string): string {
  return raw.trim().replace(/\\/g, "/").replace(/^\/+|\/+$/g, "");
}

function validateFolderPath(raw: string): string | null {
  const normalized = normalizeFolderInput(raw);
  if (!normalized) {
    return "请输入目录路径";
  }
  if (normalized.includes("..")) {
    return "目录路径不能包含 ..";
  }
  for (const segment of normalized.split("/")) {
    if (!segment || segment === "." || segment === "..") {
      return "目录路径包含无效片段";
    }
    if (segment.startsWith(".")) {
      return "目录名不能以 . 开头";
    }
  }
  if (!FOLDER_PATH_PATTERN.test(normalized)) {
    return "目录路径包含非法字符";
  }
  return null;
}

interface CreateFolderDialogProps {
  open: boolean;
  initialParent?: string;
  submitting: boolean;
  onOpenChange: (open: boolean) => void;
  onSubmit: (folderPath: string) => Promise<void>;
}

export function CreateFolderDialog({
  open,
  initialParent,
  submitting,
  onOpenChange,
  onSubmit,
}: CreateFolderDialogProps) {
  const [pathInput, setPathInput] = useState("");
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    if (open) {
      setPathInput(initialParent ? `${initialParent}/` : "");
      setError(null);
    }
  }, [open, initialParent]);

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    const validation = validateFolderPath(pathInput);
    if (validation) {
      setError(validation);
      return;
    }

    setError(null);
    try {
      await onSubmit(normalizeFolderInput(pathInput));
    } catch (err) {
      setError(err instanceof Error ? err.message : "创建目录失败");
    }
  };

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogPopup className="max-w-md">
        <form onSubmit={handleSubmit}>
          <DialogHeader>
            <DialogTitle className="flex items-center gap-2">
              <FolderPlus className="size-4" />
              新建目录
            </DialogTitle>
            <DialogDescription>
              输入相对路径（支持多级目录，将自动创建缺失的上级目录）。
            </DialogDescription>
          </DialogHeader>

          <div className="space-y-4 px-6 pb-4">
            <div className="space-y-1.5">
              <label
                htmlFor="new-folder-path"
                className="text-xs font-medium text-foreground"
              >
                目录路径
              </label>
              <Input
                id="new-folder-path"
                value={pathInput}
                onChange={(e) => setPathInput(e.target.value)}
                placeholder="notes/2026"
                autoFocus
              />
            </div>

            {error && (
              <p className="text-xs text-destructive-foreground">{error}</p>
            )}
          </div>

          <DialogFooter>
            <DialogClose render={<Button variant="ghost" type="button" />}>
              取消
            </DialogClose>
            <Button type="submit" loading={submitting}>
              创建目录
            </Button>
          </DialogFooter>
        </form>
      </DialogPopup>
    </Dialog>
  );
}

interface RenameFolderDialogProps {
  folderPath: string | null;
  submitting: boolean;
  onClose: () => void;
  onSubmit: (sourcePath: string, destinationPath: string) => Promise<void>;
}

export function RenameFolderDialog({
  folderPath,
  submitting,
  onClose,
  onSubmit,
}: RenameFolderDialogProps) {
  const [pathInput, setPathInput] = useState("");
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    if (folderPath) {
      setPathInput(folderPath);
      setError(null);
    }
  }, [folderPath]);

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!folderPath) return;

    const validation = validateFolderPath(pathInput);
    if (validation) {
      setError(validation);
      return;
    }

    const destination = normalizeFolderInput(pathInput);
    if (destination === folderPath) {
      setError("目录路径未发生变化");
      return;
    }

    setError(null);
    try {
      await onSubmit(folderPath, destination);
    } catch (err) {
      setError(err instanceof Error ? err.message : "重命名目录失败");
    }
  };

  return (
    <Dialog
      open={Boolean(folderPath)}
      onOpenChange={(next) => {
        if (!next) onClose();
      }}
    >
      <DialogPopup className="max-w-md">
        <form onSubmit={handleSubmit}>
          <DialogHeader>
            <DialogTitle className="flex items-center gap-2">
              <FolderInput className="size-4" />
              重命名 / 移动目录
            </DialogTitle>
            <DialogDescription>
              修改目录的相对路径即可重命名或移动到其它位置，目录下的所有文档会一并移动。
            </DialogDescription>
          </DialogHeader>

          <div className="space-y-4 px-6 pb-4">
            <div className="space-y-1.5">
              <label
                htmlFor="rename-folder-path"
                className="text-xs font-medium text-foreground"
              >
                新的目录路径
              </label>
              <Input
                id="rename-folder-path"
                value={pathInput}
                onChange={(e) => setPathInput(e.target.value)}
                placeholder="archive/2026"
                autoFocus
              />
            </div>

            {error && (
              <p className="text-xs text-destructive-foreground">{error}</p>
            )}
          </div>

          <DialogFooter>
            <DialogClose render={<Button variant="ghost" type="button" />}>
              取消
            </DialogClose>
            <Button type="submit" loading={submitting}>
              确认移动
            </Button>
          </DialogFooter>
        </form>
      </DialogPopup>
    </Dialog>
  );
}

interface DeleteFolderDialogProps {
  folderPath: string | null;
  documentCount: number;
  deleting: boolean;
  onClose: () => void;
  onConfirm: (folderPath: string, recursive: boolean) => Promise<void>;
}

export function DeleteFolderDialog({
  folderPath,
  documentCount,
  deleting,
  onClose,
  onConfirm,
}: DeleteFolderDialogProps) {
  const hasDocs = documentCount > 0;

  return (
    <AlertDialog
      open={Boolean(folderPath)}
      onOpenChange={(next) => {
        if (!next) onClose();
      }}
    >
      <AlertDialogPopup>
        <AlertDialogHeader>
          <AlertDialogTitle className="flex items-center gap-2">
            <FolderX className="size-4" />
            确认删除目录？
          </AlertDialogTitle>
          <AlertDialogDescription>
            将从磁盘和搜索索引中永久删除目录{" "}
            <span className="font-mono text-foreground">{folderPath}</span>
            {hasDocs
              ? ` 及其下的 ${documentCount} 篇文档`
              : "（该目录为空）"}
            ，此操作不可撤销。
          </AlertDialogDescription>
        </AlertDialogHeader>
        <AlertDialogFooter>
          <AlertDialogClose render={<Button variant="ghost" type="button" />}>
            取消
          </AlertDialogClose>
          <Button
            variant="destructive"
            loading={deleting}
            onClick={() => {
              if (folderPath) {
                void onConfirm(folderPath, hasDocs);
              }
            }}
          >
            确认删除
          </Button>
        </AlertDialogFooter>
      </AlertDialogPopup>
    </AlertDialog>
  );
}

interface ConfirmDropDialogProps {
  pending: { docPath: string; folderPath: string } | null;
  submitting: boolean;
  onClose: () => void;
  onConfirm: (docPath: string, folderPath: string) => void;
}

export function ConfirmDropDialog({
  pending,
  submitting,
  onClose,
  onConfirm,
}: ConfirmDropDialogProps) {
  return (
    <AlertDialog
      open={Boolean(pending)}
      onOpenChange={(next) => {
        if (!next) onClose();
      }}
    >
      <AlertDialogPopup>
        <AlertDialogHeader>
          <AlertDialogTitle className="flex items-center gap-2">
            <FolderInput className="size-4" />
            确认移动文档？
          </AlertDialogTitle>
          <AlertDialogDescription>
            将{" "}
            <span className="font-mono text-foreground">{pending?.docPath}</span>{" "}
            移动到{" "}
            <span className="font-mono text-foreground">
              {pending?.folderPath ? `${pending.folderPath}/` : "文档根目录"}
            </span>
            。
          </AlertDialogDescription>
        </AlertDialogHeader>
        <AlertDialogFooter>
          <AlertDialogClose render={<Button variant="ghost" type="button" />}>
            取消
          </AlertDialogClose>
          <Button
            loading={submitting}
            onClick={() => {
              if (pending) {
                onConfirm(pending.docPath, pending.folderPath);
              }
            }}
          >
            确认移动
          </Button>
        </AlertDialogFooter>
      </AlertDialogPopup>
    </AlertDialog>
  );
}

interface MoveDocDialogProps {
  docPath: string | null;
  folders: string[];
  submitting: boolean;
  onClose: () => void;
  onSubmit: (sourcePath: string, destinationPath: string) => Promise<void>;
}

export function MoveDocDialog({
  docPath,
  folders,
  submitting,
  onClose,
  onSubmit,
}: MoveDocDialogProps) {
  const [selectedFolder, setSelectedFolder] = useState("");
  const [newFolderInput, setNewFolderInput] = useState("");
  const [filterText, setFilterText] = useState("");
  const [error, setError] = useState<string | null>(null);

  const currentFolder = useMemo(() => {
    if (!docPath) return "";
    const parts = docPath.split("/").filter(Boolean);
    return parts.slice(0, -1).join("/");
  }, [docPath]);

  useEffect(() => {
    if (docPath) {
      setSelectedFolder("");
      setNewFolderInput("");
      setFilterText("");
      setError(null);
    }
  }, [docPath]);

  const candidateFolders = useMemo(() => {
    const trimmed = filterText.trim().toLowerCase();
    return folders.filter(
      (folder) =>
        folder !== currentFolder &&
        (!trimmed || folder.toLowerCase().includes(trimmed)),
    );
  }, [folders, currentFolder, filterText]);

  const fileName = useMemo(() => {
    if (!docPath) return "";
    const parts = docPath.split("/").filter(Boolean);
    return parts[parts.length - 1] ?? "";
  }, [docPath]);

  const targetFolder = newFolderInput.trim()
    ? normalizeFolderInput(newFolderInput)
    : selectedFolder;

  const destinationPreview = docPath
    ? targetFolder
      ? `${targetFolder}/${fileName}`
      : fileName
    : "";

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!docPath) return;

    if (!newFolderInput.trim() && !selectedFolder) {
      setError("请选择目标目录，或输入新的目录路径");
      return;
    }
    if (newFolderInput.trim()) {
      const validation = validateFolderPath(newFolderInput);
      if (validation) {
        setError(validation);
        return;
      }
    }
    if (targetFolder === currentFolder) {
      setError("文档已在该目录中");
      return;
    }

    setError(null);
    try {
      await onSubmit(docPath, destinationPreview);
    } catch (err) {
      setError(err instanceof Error ? err.message : "移动文档失败");
    }
  };

  return (
    <Dialog
      open={Boolean(docPath)}
      onOpenChange={(next) => {
        if (!next) onClose();
      }}
    >
      <DialogPopup className="max-w-md">
        <form onSubmit={handleSubmit}>
          <DialogHeader>
            <DialogTitle className="flex items-center gap-2">
              <FolderInput className="size-4" />
              移动文档
            </DialogTitle>
            <DialogDescription>
              选择目标目录，或直接输入新的目录路径（将自动创建缺失的上级目录）。
            </DialogDescription>
          </DialogHeader>

          <div className="space-y-4 px-6 pb-4">
            <div className="space-y-1.5">
              <span className="text-xs font-medium text-foreground">
                当前文档
              </span>
              <p className="truncate rounded-lg border bg-muted/40 px-2.5 py-1.5 font-mono text-xs text-muted-foreground">
                {docPath}
              </p>
            </div>

            <div className="space-y-1.5">
              <label
                htmlFor="move-doc-filter"
                className="text-xs font-medium text-foreground"
              >
                选择已有目录
              </label>
              <div className="relative">
                <Search className="pointer-events-none absolute top-1/2 left-2.5 size-3.5 -translate-y-1/2 text-muted-foreground/70" />
                <Input
                  id="move-doc-filter"
                  size="sm"
                  value={filterText}
                  onChange={(e) => setFilterText(e.target.value)}
                  placeholder="筛选目录..."
                  className="pl-7"
                />
              </div>

              <ScrollArea className="h-44 rounded-lg border">
                <div className="p-1">
                  <button
                    type="button"
                    onClick={() => {
                      setSelectedFolder("");
                      setNewFolderInput("");
                    }}
                    className={cn(
                      "flex w-full cursor-pointer items-center gap-2 rounded-md px-2 py-1.5 text-left text-xs transition-colors",
                      !selectedFolder && !newFolderInput.trim()
                        ? "bg-accent text-foreground"
                        : "text-muted-foreground hover:bg-accent/50 hover:text-foreground",
                    )}
                  >
                    <Folder className="size-3.5 shrink-0" />
                    <span className="truncate">（文档根目录）</span>
                  </button>

                  {candidateFolders.map((folder) => (
                    <button
                      key={folder}
                      type="button"
                      onClick={() => {
                        setSelectedFolder(folder);
                        setNewFolderInput("");
                      }}
                      className={cn(
                        "flex w-full cursor-pointer items-center gap-2 rounded-md px-2 py-1.5 text-left font-mono text-xs transition-colors",
                        selectedFolder === folder
                          ? "bg-accent text-foreground"
                          : "text-muted-foreground hover:bg-accent/50 hover:text-foreground",
                      )}
                    >
                      <Folder className="size-3.5 shrink-0" />
                      <span className="truncate">{folder}</span>
                    </button>
                  ))}

                  {candidateFolders.length === 0 && (
                    <p className="px-2 py-3 text-center text-xs text-muted-foreground">
                      {folders.length === 0
                        ? "暂无目录，可在下方输入新目录路径"
                        : "未匹配到目录"}
                    </p>
                  )}
                </div>
              </ScrollArea>
            </div>

            <div className="space-y-1.5">
              <label
                htmlFor="move-doc-new-folder"
                className="text-xs font-medium text-foreground"
              >
                或输入新目录路径
              </label>
              <Input
                id="move-doc-new-folder"
                size="sm"
                value={newFolderInput}
                onChange={(e) => {
                  setNewFolderInput(e.target.value);
                  setSelectedFolder("");
                }}
                placeholder="archive/2026"
              />
            </div>

            <div className="space-y-1.5">
              <span className="text-xs font-medium text-foreground">
                移动后路径
              </span>
              <p className="truncate rounded-lg border bg-muted/40 px-2.5 py-1.5 font-mono text-xs text-foreground">
                {destinationPreview || "—"}
              </p>
            </div>

            {error && (
              <p className="text-xs text-destructive-foreground">{error}</p>
            )}
          </div>

          <DialogFooter>
            <DialogClose render={<Button variant="ghost" type="button" />}>
              取消
            </DialogClose>
            <Button type="submit" loading={submitting}>
              确认移动
            </Button>
          </DialogFooter>
        </form>
      </DialogPopup>
    </Dialog>
  );
}
