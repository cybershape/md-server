import { zh } from "@blocknote/core/locales";
import { useCreateBlockNote } from "@blocknote/react";
import { BlockNoteView } from "@blocknote/shadcn";
import { FileCode2, Info } from "lucide-react";
import { useEffect, useMemo, useRef } from "react";
import { Badge } from "@/components/ui/badge";
import { cn } from "@/lib/utils";

export type ViewMode = "read" | "edit" | "source";

interface MarkdownEditorProps {
  docKey: string;
  content: string;
  mode: ViewMode;
  theme: "light" | "dark";
  onChange: (nextMarkdown: string) => void;
}

interface FrontmatterSplit {
  frontmatter: string;
  body: string;
  entries: Array<{ key: string; value: string }>;
}

function splitFrontmatter(markdown: string): FrontmatterSplit {
  const match = markdown.match(/^---\r?\n([\s\S]*?)\r?\n---(?:\r?\n|$)/);
  if (!match) {
    return { frontmatter: "", body: markdown, entries: [] };
  }

  const rawBlock = match[0];
  const inner = match[1];
  const body = markdown.slice(rawBlock.length);

  const entries: Array<{ key: string; value: string }> = [];
  for (const line of inner.split(/\r?\n/)) {
    const trimmed = line.trim();
    if (!trimmed || trimmed.startsWith("#")) continue;
    const idx = trimmed.indexOf(":");
    if (idx > 0) {
      const key = trimmed.slice(0, idx).trim();
      const value = trimmed.slice(idx + 1).trim();
      if (key) {
        entries.push({ key, value });
      }
    }
  }

  return {
    frontmatter: rawBlock.endsWith("\n") ? rawBlock : `${rawBlock}\n`,
    body,
    entries,
  };
}

export function MarkdownEditor({
  docKey,
  content,
  mode,
  theme,
  onChange,
}: MarkdownEditorProps) {
  const { frontmatter, body, entries } = useMemo(
    () => splitFrontmatter(content),
    [content],
  );

  if (mode === "source") {
    return (
      <div className="mx-auto flex h-full w-full max-w-4xl flex-col px-6 py-6 sm:px-10">
        <div className="flex flex-1 flex-col overflow-hidden rounded-xl border bg-card shadow-xs/5">
          <div className="flex items-center justify-between border-b bg-muted/40 px-4 py-2 text-xs text-muted-foreground">
            <span className="inline-flex items-center gap-1.5 font-medium text-foreground">
              <FileCode2 className="size-3.5 text-muted-foreground" />
              Markdown 源码
            </span>
            <span className="font-mono">
              {content.split("\n").length} 行 · {content.length} 字符
            </span>
          </div>
          <textarea
            value={content}
            onChange={(e) => onChange(e.target.value)}
            spellCheck={false}
            placeholder="# 输入 Markdown 内容..."
            className="min-h-[68vh] w-full flex-1 resize-none bg-transparent p-5 font-mono text-[13.5px] leading-7 text-foreground outline-none placeholder:text-muted-foreground/60"
          />
        </div>
      </div>
    );
  }

  return (
    <div className="mx-auto w-full max-w-4xl px-6 py-6 sm:px-10">
      {entries.length > 0 && (
        <div className="mb-5 rounded-xl border bg-muted/35 px-4 py-3">
          <div className="mb-2 flex items-center gap-1.5 text-[11px] font-medium tracking-wide text-muted-foreground uppercase">
            <Info className="size-3.5" />
            Frontmatter 元数据（编辑正文时自动保留）
          </div>
          <div className="flex flex-wrap gap-1.5">
            {entries.map((entry) => (
              <Badge
                key={`${entry.key}-${entry.value}`}
                variant="outline"
                className="font-mono text-[11px] font-normal"
              >
                <span className="text-muted-foreground">{entry.key}:</span>
                <span className="max-w-60 truncate text-foreground">
                  {entry.value || "—"}
                </span>
              </Badge>
            ))}
          </div>
        </div>
      )}

      <BlockNoteSurface
        key={docKey}
        body={body}
        frontmatter={frontmatter}
        editable={mode === "edit"}
        theme={theme}
        onChange={onChange}
      />
    </div>
  );
}

interface BlockNoteSurfaceProps {
  body: string;
  frontmatter: string;
  editable: boolean;
  theme: "light" | "dark";
  onChange: (nextMarkdown: string) => void;
}

function BlockNoteSurface({
  body,
  frontmatter,
  editable,
  theme,
  onChange,
}: BlockNoteSurfaceProps) {
  const editor = useCreateBlockNote({
    dictionary: zh,
  });

  const isHydratingRef = useRef(true);
  const lastEmittedBodyRef = useRef<string | null>(null);
  const frontmatterRef = useRef(frontmatter);
  frontmatterRef.current = frontmatter;

  useEffect(() => {
    if (lastEmittedBodyRef.current === body) {
      return;
    }

    isHydratingRef.current = true;
    try {
      const blocks = editor.tryParseMarkdownToBlocks(body);
      if (blocks.length > 0) {
        editor.replaceBlocks(editor.document, blocks);
      } else {
        editor.replaceBlocks(editor.document, [
          { type: "paragraph", content: "" },
        ]);
      }
      lastEmittedBodyRef.current = body;
    } finally {
      queueMicrotask(() => {
        isHydratingRef.current = false;
      });
    }
  }, [editor, body]);

  const handleEditorChange = () => {
    if (isHydratingRef.current || !editable) {
      return;
    }
    const serialized = editor.blocksToMarkdownLossy(editor.document);
    lastEmittedBodyRef.current = serialized;
    const prefix = frontmatterRef.current;
    onChange(prefix ? `${prefix}\n${serialized.replace(/^\n+/, "")}` : serialized);
  };

  return (
    <div
      className={cn(
        "bn-coss-editor min-h-[65vh] transition-colors",
        editable && "is-editable",
      )}
    >
      <BlockNoteView
        editor={editor}
        editable={editable}
        theme={theme}
        onChange={handleEditorChange}
      />
    </div>
  );
}
