import { useEffect, useState } from "react";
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

interface CreateDocDialogProps {
  open: boolean;
  initialFolder?: string;
  submitting: boolean;
  onOpenChange: (open: boolean) => void;
  onSubmit: (docPath: string, initialContent: string) => Promise<void>;
}

export function CreateDocDialog({
  open,
  initialFolder,
  submitting,
  onOpenChange,
  onSubmit,
}: CreateDocDialogProps) {
  const [pathInput, setPathInput] = useState("");
  const [titleInput, setTitleInput] = useState("");
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    if (open) {
      setPathInput(initialFolder ? `${initialFolder}/` : "notes/");
      setTitleInput("");
      setError(null);
    }
  }, [open, initialFolder]);

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    let normalized = pathInput.trim().replace(/^\/+/, "");
    if (!normalized || normalized.endsWith("/")) {
      setError("请输入完整的文件路径，例如 notes/guide.md");
      return;
    }
    if (!normalized.toLowerCase().endsWith(".md")) {
      normalized += ".md";
    }

    const fallbackTitle =
      normalized
        .split("/")
        .pop()
        ?.replace(/\.md$/i, "") ?? "新文档";
    const heading = titleInput.trim() || fallbackTitle;
    const initialContent = `# ${heading}\n\n`;

    setError(null);
    try {
      await onSubmit(normalized, initialContent);
    } catch (err) {
      setError(err instanceof Error ? err.message : "创建失败");
    }
  };

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogPopup className="max-w-md">
        <form onSubmit={handleSubmit}>
          <DialogHeader>
            <DialogTitle>新建 Markdown 文档</DialogTitle>
            <DialogDescription>
              输入相对路径（支持多级目录，将自动创建缺失文件夹与 .md 后缀）。
            </DialogDescription>
          </DialogHeader>

          <div className="space-y-4 px-6 pb-4">
            <div className="space-y-1.5">
              <label
                htmlFor="new-doc-path"
                className="text-xs font-medium text-foreground"
              >
                文档路径
              </label>
              <Input
                id="new-doc-path"
                value={pathInput}
                onChange={(e) => setPathInput(e.target.value)}
                placeholder="notes/architecture.md"
                autoFocus
              />
            </div>

            <div className="space-y-1.5">
              <label
                htmlFor="new-doc-title"
                className="text-xs font-medium text-foreground"
              >
                初始标题（可选）
              </label>
              <Input
                id="new-doc-title"
                value={titleInput}
                onChange={(e) => setTitleInput(e.target.value)}
                placeholder="留空则使用文件名作为一级标题"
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
              创建并打开
            </Button>
          </DialogFooter>
        </form>
      </DialogPopup>
    </Dialog>
  );
}

interface DeleteDocDialogProps {
  docPath: string | null;
  deleting: boolean;
  onClose: () => void;
  onConfirm: (docPath: string) => Promise<void>;
}

export function DeleteDocDialog({
  docPath,
  deleting,
  onClose,
  onConfirm,
}: DeleteDocDialogProps) {
  return (
    <AlertDialog
      open={Boolean(docPath)}
      onOpenChange={(next) => {
        if (!next) onClose();
      }}
    >
      <AlertDialogPopup>
        <AlertDialogHeader>
          <AlertDialogTitle>确认删除文档？</AlertDialogTitle>
          <AlertDialogDescription>
            将从磁盘和搜索索引中永久删除{" "}
            <span className="font-mono text-foreground">{docPath}</span>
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
              if (docPath) {
                void onConfirm(docPath);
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

interface AuthTokenDialogProps {
  open: boolean;
  initialToken: string;
  required: boolean;
  onOpenChange: (open: boolean) => void;
  onSave: (token: string) => Promise<void>;
}

export function AuthTokenDialog({
  open,
  initialToken,
  required,
  onOpenChange,
  onSave,
}: AuthTokenDialogProps) {
  const [token, setToken] = useState(initialToken);
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    if (open) {
      setToken(initialToken);
      setError(null);
    }
  }, [open, initialToken]);

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    setSubmitting(true);
    setError(null);
    try {
      await onSave(token.trim());
      onOpenChange(false);
    } catch (err) {
      setError(err instanceof Error ? err.message : "认证失败，请检查 Token");
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogPopup className="max-w-md">
        <form onSubmit={handleSubmit}>
          <DialogHeader>
            <DialogTitle>访问令牌配置</DialogTitle>
            <DialogDescription>
              {required
                ? "当前服务端已启用 MD_AUTH_TOKEN，请输入 Bearer Token 后继续浏览和编辑。"
                : "如果服务端配置了 MD_AUTH_TOKEN，可在此保存 Bearer Token（仅存储在本地浏览器）。"}
            </DialogDescription>
          </DialogHeader>

          <div className="space-y-3 px-6 pb-4">
            <Input
              type="password"
              value={token}
              onChange={(e) => setToken(e.target.value)}
              placeholder="输入 Bearer Token..."
              autoFocus
            />
            {error && (
              <p className="text-xs text-destructive-foreground">{error}</p>
            )}
          </div>

          <DialogFooter>
            <DialogClose render={<Button variant="ghost" type="button" />}>
              取消
            </DialogClose>
            <Button type="submit" loading={submitting}>
              保存并连接
            </Button>
          </DialogFooter>
        </form>
      </DialogPopup>
    </Dialog>
  );
}

interface UnsavedChangesDialogProps {
  open: boolean;
  onCancel: () => void;
  onDiscard: () => void;
  onSaveAndContinue: () => void;
  saving: boolean;
}

export function UnsavedChangesDialog({
  open,
  onCancel,
  onDiscard,
  onSaveAndContinue,
  saving,
}: UnsavedChangesDialogProps) {
  return (
    <AlertDialog
      open={open}
      onOpenChange={(next) => {
        if (!next) onCancel();
      }}
    >
      <AlertDialogPopup>
        <AlertDialogHeader>
          <AlertDialogTitle>当前文档有未保存的更改</AlertDialogTitle>
          <AlertDialogDescription>
            切换前是否先保存当前编辑内容？直接放弃将丢失未保存的修改。
          </AlertDialogDescription>
        </AlertDialogHeader>
        <AlertDialogFooter>
          <AlertDialogClose render={<Button variant="ghost" type="button" />}>
            留在此页
          </AlertDialogClose>
          <Button variant="destructive-outline" onClick={onDiscard}>
            放弃更改
          </Button>
          <Button loading={saving} onClick={onSaveAndContinue}>
            保存并继续
          </Button>
        </AlertDialogFooter>
      </AlertDialogPopup>
    </AlertDialog>
  );
}
