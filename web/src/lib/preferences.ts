export type UiFontPreset = "inter" | "system" | "serif" | "mono" | "custom";
export type EditorFontPreset =
  | "sans"
  | "serif"
  | "mono"
  | "inherit"
  | "custom";

export interface UserPreferences {
  sidebarWidth: number;
  uiFontPreset: UiFontPreset;
  uiCustomFont: string;
  uiFontSize: number;
  editorFontPreset: EditorFontPreset;
  editorCustomFont: string;
  editorFontSize: number;
}

export const SIDEBAR_MIN_WIDTH = 200;
export const SIDEBAR_MAX_WIDTH = 520;
export const SIDEBAR_DEFAULT_WIDTH = 288;

export const UI_FONT_SIZE_MIN = 12;
export const UI_FONT_SIZE_MAX = 18;
export const EDITOR_FONT_SIZE_MIN = 13;
export const EDITOR_FONT_SIZE_MAX = 24;

// Notion heading scale ratios relative to document body font size (base 16px -> H1 30px, H2 24px, H3 20px).
export const NOTION_HEADING_SCALES = {
  h1: 1.875,
  h2: 1.5,
  h3: 1.25,
  h4: 1.125,
  h5: 1.05,
  h6: 1,
} as const;

export const UI_FONT_OPTIONS: Array<{
  value: UiFontPreset;
  label: string;
  stack: string;
}> = [
  {
    value: "inter",
    label: "Inter（默认无衬线）",
    stack:
      '"Inter", ui-sans-serif, system-ui, -apple-system, BlinkMacSystemFont, "Segoe UI", "PingFang SC", "Hiragino Sans GB", "Microsoft YaHei", sans-serif',
  },
  {
    value: "system",
    label: "系统原生无衬线",
    stack:
      'system-ui, -apple-system, BlinkMacSystemFont, "Segoe UI", "PingFang SC", "Hiragino Sans GB", "Microsoft YaHei", sans-serif',
  },
  {
    value: "serif",
    label: "衬线字体（Serif）",
    stack:
      'Georgia, "Songti SC", "Noto Serif SC", "Source Han Serif SC", "Times New Roman", serif',
  },
  {
    value: "mono",
    label: "等宽字体（Mono）",
    stack:
      '"JetBrains Mono", ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace',
  },
  {
    value: "custom",
    label: "自定义字体...",
    stack: "",
  },
];

export const EDITOR_FONT_OPTIONS: Array<{
  value: EditorFontPreset;
  label: string;
  stack: string;
}> = [
  {
    value: "sans",
    label: "无衬线（Notion 默认）",
    stack:
      '"Inter", ui-sans-serif, -apple-system, BlinkMacSystemFont, "Segoe UI", "PingFang SC", "Hiragino Sans GB", "Microsoft YaHei", sans-serif',
  },
  {
    value: "serif",
    label: "衬线体（Notion Serif）",
    stack:
      'Lyon-Text, Georgia, "Noto Serif SC", "Songti SC", "Source Han Serif SC", ui-serif, serif',
  },
  {
    value: "mono",
    label: "等宽体（Notion Mono）",
    stack:
      'iawriter-mono, "JetBrains Mono", ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace',
  },
  {
    value: "inherit",
    label: "跟随界面字体",
    stack: "",
  },
  {
    value: "custom",
    label: "自定义字体...",
    stack: "",
  },
];

export const DEFAULT_PREFERENCES: UserPreferences = {
  sidebarWidth: SIDEBAR_DEFAULT_WIDTH,
  uiFontPreset: "inter",
  uiCustomFont: "",
  uiFontSize: 14,
  editorFontPreset: "sans",
  editorCustomFont: "",
  editorFontSize: 16,
};

const PREFS_STORAGE_KEY = "md_server_preferences";
const SIDEBAR_WIDTH_KEY = "md_server_sidebar_width";
const EXPANDED_FOLDERS_KEY = "md_server_expanded_folders";

export function loadExpandedFolders(): Set<string> | null {
  try {
    const raw = localStorage.getItem(EXPANDED_FOLDERS_KEY);
    if (raw === null) return null;
    const parsed = JSON.parse(raw);
    if (!Array.isArray(parsed)) return null;
    return new Set(
      parsed.filter((item): item is string => typeof item === "string"),
    );
  } catch {
    return null;
  }
}

export function saveExpandedFolders(folders: Set<string>): void {
  try {
    localStorage.setItem(
      EXPANDED_FOLDERS_KEY,
      JSON.stringify(Array.from(folders).sort()),
    );
  } catch {
    // Ignore storage quota / privacy mode errors.
  }
}

export function clamp(value: number, min: number, max: number): number {
  if (!Number.isFinite(value)) return min;
  return Math.min(max, Math.max(min, Math.round(value)));
}

export function loadPreferences(): UserPreferences {
  const result: UserPreferences = { ...DEFAULT_PREFERENCES };

  try {
    const raw = localStorage.getItem(PREFS_STORAGE_KEY);
    if (raw) {
      const parsed = JSON.parse(raw) as Partial<UserPreferences>;
      if (typeof parsed.sidebarWidth === "number") {
        result.sidebarWidth = clamp(
          parsed.sidebarWidth,
          SIDEBAR_MIN_WIDTH,
          SIDEBAR_MAX_WIDTH,
        );
      }
      if (
        parsed.uiFontPreset &&
        UI_FONT_OPTIONS.some((o) => o.value === parsed.uiFontPreset)
      ) {
        result.uiFontPreset = parsed.uiFontPreset;
      }
      if (typeof parsed.uiCustomFont === "string") {
        result.uiCustomFont = parsed.uiCustomFont;
      }
      if (typeof parsed.uiFontSize === "number") {
        result.uiFontSize = clamp(
          parsed.uiFontSize,
          UI_FONT_SIZE_MIN,
          UI_FONT_SIZE_MAX,
        );
      }
      if (
        parsed.editorFontPreset &&
        EDITOR_FONT_OPTIONS.some((o) => o.value === parsed.editorFontPreset)
      ) {
        result.editorFontPreset = parsed.editorFontPreset;
      }
      if (typeof parsed.editorCustomFont === "string") {
        result.editorCustomFont = parsed.editorCustomFont;
      }
      if (typeof parsed.editorFontSize === "number") {
        result.editorFontSize = clamp(
          parsed.editorFontSize,
          EDITOR_FONT_SIZE_MIN,
          EDITOR_FONT_SIZE_MAX,
        );
      }
    }

    const legacyWidth = localStorage.getItem(SIDEBAR_WIDTH_KEY);
    if (legacyWidth) {
      const n = Number(legacyWidth);
      if (Number.isFinite(n) && n >= SIDEBAR_MIN_WIDTH) {
        result.sidebarWidth = clamp(n, SIDEBAR_MIN_WIDTH, SIDEBAR_MAX_WIDTH);
      }
    }
  } catch {
    // Ignore storage access or malformed JSON errors.
  }

  return result;
}

export function savePreferences(prefs: UserPreferences): void {
  try {
    localStorage.setItem(PREFS_STORAGE_KEY, JSON.stringify(prefs));
    localStorage.setItem(SIDEBAR_WIDTH_KEY, String(prefs.sidebarWidth));
  } catch {
    // Ignore storage quota / privacy mode errors.
  }
}

export function resolveUiFontStack(prefs: UserPreferences): string {
  const defaultStack = UI_FONT_OPTIONS[0].stack;
  if (prefs.uiFontPreset === "custom") {
    const custom = prefs.uiCustomFont.trim();
    return custom ? `${custom}, ${defaultStack}` : defaultStack;
  }
  return (
    UI_FONT_OPTIONS.find((o) => o.value === prefs.uiFontPreset)?.stack ??
    defaultStack
  );
}

export function resolveEditorFontStack(prefs: UserPreferences): string {
  const uiStack = resolveUiFontStack(prefs);
  if (prefs.editorFontPreset === "inherit") {
    return uiStack;
  }
  if (prefs.editorFontPreset === "custom") {
    const custom = prefs.editorCustomFont.trim();
    return custom ? `${custom}, ${EDITOR_FONT_OPTIONS[0].stack}` : uiStack;
  }
  return (
    EDITOR_FONT_OPTIONS.find((o) => o.value === prefs.editorFontPreset)
      ?.stack ?? EDITOR_FONT_OPTIONS[0].stack
  );
}

export function applyPreferencesToDOM(prefs: UserPreferences): void {
  const root = document.documentElement;
  root.style.setProperty("--ui-font-family", resolveUiFontStack(prefs));
  root.style.setProperty("--ui-font-size", `${prefs.uiFontSize}px`);
  root.style.setProperty("--editor-font-family", resolveEditorFontStack(prefs));
  root.style.setProperty("--editor-font-size", `${prefs.editorFontSize}px`);
}
