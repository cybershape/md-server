import { RotateCcw, SlidersHorizontal, Type } from "lucide-react";
import { Badge } from "@/components/ui/badge";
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
import {
  Select,
  SelectItem,
  SelectPopup,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { Separator } from "@/components/ui/separator";
import { Slider } from "@/components/ui/slider";
import {
  EDITOR_FONT_OPTIONS,
  EDITOR_FONT_SIZE_MAX,
  EDITOR_FONT_SIZE_MIN,
  type EditorFontPreset,
  NOTION_HEADING_SCALES,
  resolveEditorFontStack,
  UI_FONT_OPTIONS,
  UI_FONT_SIZE_MAX,
  UI_FONT_SIZE_MIN,
  type UiFontPreset,
  type UserPreferences,
} from "@/lib/preferences";

interface SettingsDialogProps {
  open: boolean;
  preferences: UserPreferences;
  onOpenChange: (open: boolean) => void;
  onChange: (patch: Partial<UserPreferences>) => void;
  onReset: () => void;
}

function formatPx(value: number): string {
  const rounded = Math.round(value * 10) / 10;
  return `${Number.isInteger(rounded) ? rounded : rounded.toFixed(1)}px`;
}

export function SettingsDialog({
  open,
  preferences,
  onOpenChange,
  onChange,
  onReset,
}: SettingsDialogProps) {
  const uiFontLabel =
    UI_FONT_OPTIONS.find((o) => o.value === preferences.uiFontPreset)?.label ??
    UI_FONT_OPTIONS[0].label;
  const editorFontLabel =
    EDITOR_FONT_OPTIONS.find((o) => o.value === preferences.editorFontPreset)
      ?.label ?? EDITOR_FONT_OPTIONS[0].label;

  const previewFontFamily = resolveEditorFontStack(preferences);
  const baseSize = preferences.editorFontSize;
  const h1Size = baseSize * NOTION_HEADING_SCALES.h1;
  const h2Size = baseSize * NOTION_HEADING_SCALES.h2;
  const h3Size = baseSize * NOTION_HEADING_SCALES.h3;

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogPopup className="max-w-xl">
        <DialogHeader>
          <DialogTitle className="flex items-center gap-2">
            <SlidersHorizontal className="size-4 text-muted-foreground" />
            外观与排版设置
          </DialogTitle>
          <DialogDescription>
            分别定制界面与文档编辑器的字体和字号。所有配置自动保存在当前浏览器本地，实时生效。
          </DialogDescription>
        </DialogHeader>

        <div className="space-y-5 px-6 pb-5">
          {/* UI Typography */}
          <section className="space-y-3">
            <div className="flex items-center justify-between">
              <div className="flex items-center gap-1.5 text-xs font-semibold tracking-wide text-foreground">
                <Type className="size-3.5 text-muted-foreground" />
                界面元素（侧边栏、工具栏与弹窗）
              </div>
              <Badge variant="outline" size="sm" className="font-mono">
                {preferences.uiFontSize}px
              </Badge>
            </div>

            <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
              <div className="space-y-1.5">
                <label className="text-xs text-muted-foreground">
                  界面字体
                </label>
                <Select
                  value={preferences.uiFontPreset}
                  onValueChange={(value) => {
                    if (value) {
                      onChange({ uiFontPreset: value as UiFontPreset });
                    }
                  }}
                >
                  <SelectTrigger size="sm" className="w-full">
                    <SelectValue>{uiFontLabel}</SelectValue>
                  </SelectTrigger>
                  <SelectPopup>
                    {UI_FONT_OPTIONS.map((opt) => (
                      <SelectItem key={opt.value} value={opt.value}>
                        {opt.label}
                      </SelectItem>
                    ))}
                  </SelectPopup>
                </Select>
              </div>

              <div className="space-y-1.5">
                <div className="flex items-center justify-between text-xs text-muted-foreground">
                  <span>界面字体大小</span>
                  <span className="font-mono text-[11px]">
                    {UI_FONT_SIZE_MIN}–{UI_FONT_SIZE_MAX}px
                  </span>
                </div>
                <div className="flex h-8 items-center">
                  <Slider
                    min={UI_FONT_SIZE_MIN}
                    max={UI_FONT_SIZE_MAX}
                    step={1}
                    value={preferences.uiFontSize}
                    onValueChange={(val) => {
                      const next = Array.isArray(val) ? val[0] : val;
                      if (typeof next === "number") {
                        onChange({ uiFontSize: next });
                      }
                    }}
                    getAriaLabel={() => "界面字体大小"}
                  />
                </div>
              </div>
            </div>

            {preferences.uiFontPreset === "custom" && (
              <div className="space-y-1.5">
                <label
                  htmlFor="custom-ui-font"
                  className="text-xs text-muted-foreground"
                >
                  自定义界面字体名称（CSS font-family）
                </label>
                <Input
                  id="custom-ui-font"
                  size="sm"
                  value={preferences.uiCustomFont}
                  onChange={(e) => onChange({ uiCustomFont: e.target.value })}
                  placeholder='例如："PingFang SC", "Noto Sans SC"'
                />
              </div>
            )}
          </section>

          <Separator />

          {/* Editor / Document Typography */}
          <section className="space-y-3">
            <div className="flex items-center justify-between">
              <div className="flex items-center gap-1.5 text-xs font-semibold tracking-wide text-foreground">
                <Type className="size-3.5 text-muted-foreground" />
                编辑器与文档阅读区域
              </div>
              <Badge variant="info" size="sm" className="font-mono">
                基准 {preferences.editorFontSize}px
              </Badge>
            </div>

            <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
              <div className="space-y-1.5">
                <label className="text-xs text-muted-foreground">
                  编辑器字体
                </label>
                <Select
                  value={preferences.editorFontPreset}
                  onValueChange={(value) => {
                    if (value) {
                      onChange({ editorFontPreset: value as EditorFontPreset });
                    }
                  }}
                >
                  <SelectTrigger size="sm" className="w-full">
                    <SelectValue>{editorFontLabel}</SelectValue>
                  </SelectTrigger>
                  <SelectPopup>
                    {EDITOR_FONT_OPTIONS.map((opt) => (
                      <SelectItem key={opt.value} value={opt.value}>
                        {opt.label}
                      </SelectItem>
                    ))}
                  </SelectPopup>
                </Select>
              </div>

              <div className="space-y-1.5">
                <div className="flex items-center justify-between text-xs text-muted-foreground">
                  <span>文档基础字号</span>
                  <span className="font-mono text-[11px]">
                    {EDITOR_FONT_SIZE_MIN}–{EDITOR_FONT_SIZE_MAX}px
                  </span>
                </div>
                <div className="flex h-8 items-center">
                  <Slider
                    min={EDITOR_FONT_SIZE_MIN}
                    max={EDITOR_FONT_SIZE_MAX}
                    step={1}
                    value={preferences.editorFontSize}
                    onValueChange={(val) => {
                      const next = Array.isArray(val) ? val[0] : val;
                      if (typeof next === "number") {
                        onChange({ editorFontSize: next });
                      }
                    }}
                    getAriaLabel={() => "编辑器基础字体大小"}
                  />
                </div>
              </div>
            </div>

            {preferences.editorFontPreset === "custom" && (
              <div className="space-y-1.5">
                <label
                  htmlFor="custom-editor-font"
                  className="text-xs text-muted-foreground"
                >
                  自定义编辑器字体名称（CSS font-family）
                </label>
                <Input
                  id="custom-editor-font"
                  size="sm"
                  value={preferences.editorCustomFont}
                  onChange={(e) =>
                    onChange({ editorCustomFont: e.target.value })
                  }
                  placeholder='例如："LXGW WenKai", "Noto Serif SC"'
                />
              </div>
            )}

            {/* Live Notion heading ratio preview */}
            <div className="rounded-xl border bg-muted/30 p-3.5">
              <div className="mb-2.5 flex flex-wrap items-center justify-between gap-2 text-[11px] text-muted-foreground">
                <span className="font-medium text-foreground/80">
                  Notion 标题比例实时预览
                </span>
                <span className="font-mono">
                  H1 {formatPx(h1Size)} · H2 {formatPx(h2Size)} · H3{" "}
                  {formatPx(h3Size)} · 正文 {formatPx(baseSize)}
                </span>
              </div>

              <div
                className="space-y-1 overflow-hidden text-foreground"
                style={{ fontFamily: previewFontFamily }}
              >
                <div
                  className="truncate font-bold tracking-tight"
                  style={{ fontSize: `${h1Size}px`, lineHeight: 1.3 }}
                >
                  一级标题 H1（1.875×）
                </div>
                <div
                  className="truncate font-semibold tracking-tight"
                  style={{ fontSize: `${h2Size}px`, lineHeight: 1.3 }}
                >
                  二级标题 H2（1.5×）
                </div>
                <div
                  className="truncate font-semibold"
                  style={{ fontSize: `${h3Size}px`, lineHeight: 1.35 }}
                >
                  三级标题 H3（1.25×）
                </div>
                <div
                  className="truncate text-muted-foreground"
                  style={{ fontSize: `${baseSize}px`, lineHeight: 1.65 }}
                >
                  正文基础字号（1.0×）：文档标题与正文按 Notion 比例同步缩放。
                </div>
              </div>
            </div>
          </section>
        </div>

        <DialogFooter className="sm:justify-between">
          <Button
            type="button"
            variant="ghost"
            size="sm"
            onClick={onReset}
            className="text-muted-foreground hover:text-foreground"
          >
            <RotateCcw className="size-3.5" />
            恢复默认
          </Button>
          <DialogClose render={<Button type="button" size="sm" />}>
            完成
          </DialogClose>
        </DialogFooter>
      </DialogPopup>
    </Dialog>
  );
}
