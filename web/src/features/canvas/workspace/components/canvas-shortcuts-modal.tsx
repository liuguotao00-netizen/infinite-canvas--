import { useEffect, useMemo, useRef, useState } from "react";
import { Modal } from "antd";
import { Command, Search, X } from "lucide-react";

import { canvasThemes } from "@/shared/lib/canvas-theme";
import { useThemeStore } from "@/shared/stores/use-theme-store";
import {
    CANVAS_SHORTCUT_CATEGORIES,
    CANVAS_SHORTCUTS,
    filterCanvasShortcuts,
    type CanvasShortcutCategoryId,
    type CanvasShortcutItem,
} from "@/features/canvas/lib/canvas-shortcuts";

type ShortcutCategoryFilter = CanvasShortcutCategoryId | "all";

/**
 * 画布快捷键中心：
 * 支持 4 大分类切换、中英文关键词实时过滤、打开自动聚焦搜索框与 `Esc` 关闭。
 */
export function CanvasShortcutsModal({ open, onClose }: { open: boolean; onClose: () => void }) {
    const colorTheme = useThemeStore((state) => state.theme);
    const dark = colorTheme === "dark";
    const theme = canvasThemes[colorTheme];
    const inputRef = useRef<HTMLInputElement>(null);
    const [query, setQuery] = useState("");
    const [category, setCategory] = useState<ShortcutCategoryFilter>("all");

    useEffect(() => {
        if (!open) return;
        setQuery("");
        setCategory("all");
    }, [open]);

    const results = useMemo(() => filterCanvasShortcuts(query, category), [category, query]);
    const categoryCounts = useMemo(
        () =>
            new Map(
                CANVAS_SHORTCUT_CATEGORIES.map((entry) => [
                    entry.id,
                    CANVAS_SHORTCUTS.filter((shortcut) => shortcut.category === entry.id).length,
                ]),
            ),
        [],
    );

    const borderSubtle = dark ? "rgba(255, 255, 255, 0.09)" : "rgba(24, 24, 27, 0.09)";
    const surfaceBg = dark ? "#141417" : "#ffffff";
    const subtleBg = dark ? "rgba(255, 255, 255, 0.04)" : "rgba(24, 24, 27, 0.035)";

    return (
        <Modal
            open={open}
            onCancel={onClose}
            footer={null}
            title={null}
            closable={false}
            centered
            keyboard
            width="min(840px, calc(100vw - 24px))"
            destroyOnHidden
            afterOpenChange={(visible) => {
                if (visible) window.requestAnimationFrame(() => inputRef.current?.focus());
            }}
            styles={{
                container: {
                    padding: 0,
                    overflow: "hidden",
                    borderRadius: 18,
                    background: surfaceBg,
                    border: `1px solid ${borderSubtle}`,
                    color: theme.node.text,
                    boxShadow: dark ? "0 28px 80px rgba(0, 0, 0, 0.62)" : "0 24px 70px rgba(15, 15, 20, 0.16)",
                },
                body: { padding: 0 },
            }}
        >
            <div
                data-canvas-no-zoom
                className="flex h-[min(600px,calc(100dvh-64px))] flex-col"
                onMouseDown={(event) => event.stopPropagation()}
                onPointerDown={(event) => event.stopPropagation()}
                onWheel={(event) => event.stopPropagation()}
            >
                {/* 顶栏：标题 + 搜索框 + 关闭 */}
                <header
                    className="flex flex-wrap items-center justify-between gap-3 border-b px-5 py-4"
                    style={{ borderColor: borderSubtle }}
                >
                    <div className="flex items-center gap-3">
                        <span
                            className="grid size-9 shrink-0 place-items-center rounded-xl border"
                            style={{ background: subtleBg, borderColor: borderSubtle, color: theme.node.text }}
                            aria-hidden="true"
                        >
                            <Command className="size-4" />
                        </span>
                        <div className="min-w-0">
                            <div className="text-sm font-semibold leading-tight">快捷键中心</div>
                            <div className="mt-0.5 text-xs" style={{ color: theme.node.muted }}>
                                画布导航、选择、编辑与 Agent 快捷操作
                            </div>
                        </div>
                    </div>

                    <div className="flex items-center gap-2">
                        <label
                            className="flex h-9 w-[240px] max-w-[calc(100vw-110px)] items-center gap-2 rounded-xl border px-3 text-xs transition-colors focus-within:border-current"
                            style={{ background: subtleBg, borderColor: borderSubtle, color: theme.node.text }}
                        >
                            <Search className="size-3.5 shrink-0 opacity-55" aria-hidden="true" />
                            <input
                                ref={inputRef}
                                value={query}
                                onChange={(event) => setQuery(event.target.value)}
                                placeholder="搜索操作名称、按键或关键词..."
                                aria-label="搜索快捷键"
                                className="min-w-0 flex-1 bg-transparent text-xs outline-none placeholder:opacity-50"
                                style={{ color: theme.node.text }}
                            />
                            {query ? (
                                <button
                                    type="button"
                                    onClick={() => setQuery("")}
                                    aria-label="清空搜索"
                                    className="cursor-pointer rounded px-1 text-[11px] opacity-65 transition-opacity hover:opacity-100"
                                >
                                    清空
                                </button>
                            ) : null}
                        </label>
                        <button
                            type="button"
                            aria-label="关闭快捷键中心"
                            onClick={onClose}
                            className="grid size-8 shrink-0 cursor-pointer place-items-center rounded-lg transition-colors hover:bg-black/5 dark:hover:bg-white/10"
                            style={{ color: theme.node.muted }}
                        >
                            <X className="size-4" />
                        </button>
                    </div>
                </header>

                {/* 主体：左分类 + 右列表 */}
                <div className="flex min-h-0 flex-1 flex-col sm:flex-row">
                    <nav
                        className="flex shrink-0 gap-1 overflow-x-auto border-b p-3 sm:w-[196px] sm:flex-col sm:border-b-0 sm:border-r"
                        style={{ borderColor: borderSubtle }}
                        aria-label="快捷键分类"
                    >
                        <CategoryButton
                            label="全部"
                            count={CANVAS_SHORTCUTS.length}
                            active={category === "all"}
                            dark={dark}
                            theme={theme}
                            onClick={() => setCategory("all")}
                        />
                        {CANVAS_SHORTCUT_CATEGORIES.map((entry) => (
                            <CategoryButton
                                key={entry.id}
                                label={entry.label}
                                count={categoryCounts.get(entry.id) || 0}
                                active={category === entry.id}
                                dark={dark}
                                theme={theme}
                                onClick={() => setCategory(entry.id)}
                            />
                        ))}
                    </nav>

                    <main className="min-h-0 flex-1 overflow-y-auto p-4" aria-live="polite">
                        {results.length ? (
                            <div className="divide-y" style={{ borderColor: borderSubtle }}>
                                {results.map((shortcut) => (
                                    <ShortcutRow
                                        key={shortcut.id}
                                        shortcut={shortcut}
                                        showCategory={category === "all" || Boolean(query)}
                                        dark={dark}
                                        theme={theme}
                                        borderColor={borderSubtle}
                                    />
                                ))}
                            </div>
                        ) : (
                            <div className="flex h-full flex-col items-center justify-center gap-2 py-12 text-center" style={{ color: theme.node.muted }}>
                                <Search className="size-7 opacity-40" aria-hidden="true" />
                                <strong className="text-sm font-medium" style={{ color: theme.node.text }}>
                                    没有匹配的快捷键
                                </strong>
                                <span className="text-xs">试试搜索“缩放”、“保存”、“Agent”或“连线”</span>
                            </div>
                        )}
                    </main>
                </div>

                {/* 底栏 */}
                <footer
                    className="flex items-center justify-between border-t px-5 py-2.5 text-xs"
                    style={{ borderColor: borderSubtle, color: theme.node.muted }}
                >
                    <span>共 {results.length} 项快捷操作</span>
                    <span className="inline-flex items-center gap-1.5">
                        <KeyCap dark={dark} theme={theme}>
                            Esc
                        </KeyCap>
                        <span>关闭</span>
                    </span>
                </footer>
            </div>
        </Modal>
    );
}

function CategoryButton({
    label,
    count,
    active,
    dark,
    theme,
    onClick,
}: {
    label: string;
    count: number;
    active: boolean;
    dark: boolean;
    theme: (typeof canvasThemes)[keyof typeof canvasThemes];
    onClick: () => void;
}) {
    return (
        <button
            type="button"
            aria-pressed={active}
            onClick={onClick}
            className="flex shrink-0 cursor-pointer items-center justify-between gap-2 rounded-xl px-3 py-2 text-xs font-medium transition-colors"
            style={
                active
                    ? {
                          background: dark ? "rgba(255, 255, 255, 0.12)" : "rgba(24, 24, 27, 0.08)",
                          color: theme.node.text,
                      }
                    : {
                          background: "transparent",
                          color: theme.node.muted,
                      }
            }
        >
            <span className="whitespace-nowrap">{label}</span>
            <span className="tabular-nums opacity-65">{count}</span>
        </button>
    );
}

function ShortcutRow({
    shortcut,
    showCategory,
    dark,
    theme,
    borderColor,
}: {
    shortcut: CanvasShortcutItem;
    showCategory: boolean;
    dark: boolean;
    theme: (typeof canvasThemes)[keyof typeof canvasThemes];
    borderColor: string;
}) {
    const categoryLabel = CANVAS_SHORTCUT_CATEGORIES.find((entry) => entry.id === shortcut.category)?.label;

    return (
        <article
            className="flex flex-wrap items-center justify-between gap-3 py-3 first:pt-1 last:pb-1"
            style={{ borderColor }}
        >
            <div className="min-w-0 flex-1">
                <div className="flex items-center gap-2">
                    <strong className="text-[13px] font-medium" style={{ color: theme.node.text }}>
                        {shortcut.title}
                    </strong>
                    {showCategory && categoryLabel ? (
                        <span
                            className="rounded-md px-1.5 py-0.5 text-[10px] font-medium"
                            style={{
                                background: dark ? "rgba(255, 255, 255, 0.07)" : "rgba(24, 24, 27, 0.06)",
                                color: theme.node.muted,
                            }}
                        >
                            {categoryLabel}
                        </span>
                    ) : null}
                </div>
                <p className="mt-0.5 text-xs leading-5" style={{ color: theme.node.muted }}>
                    {shortcut.description}
                </p>
            </div>
            <div className="flex shrink-0 flex-wrap items-center justify-end gap-1.5">
                {shortcut.keys.map((combination, combinationIndex) => (
                    <span key={`${shortcut.id}-${combination.join("-")}`} className="inline-flex items-center gap-1">
                        {combinationIndex > 0 ? (
                            <span className="px-0.5 text-[11px] opacity-45">或</span>
                        ) : null}
                        {combination.map((key, keyIndex) => (
                            <span key={`${key}-${keyIndex}`} className="inline-flex items-center gap-1">
                                {keyIndex > 0 ? <span className="text-[11px] opacity-40">+</span> : null}
                                <KeyCap dark={dark} theme={theme}>
                                    {key}
                                </KeyCap>
                            </span>
                        ))}
                    </span>
                ))}
            </div>
        </article>
    );
}

function KeyCap({
    children,
    dark,
    theme,
}: {
    children: string;
    dark: boolean;
    theme: (typeof canvasThemes)[keyof typeof canvasThemes];
}) {
    return (
        <kbd
            className="inline-flex min-w-7 items-center justify-center rounded-md border px-2 py-1 text-[11px] font-medium leading-none"
            style={{
                borderColor: dark ? "rgba(255, 255, 255, 0.14)" : "rgba(24, 24, 27, 0.14)",
                background: dark ? "rgba(255, 255, 255, 0.06)" : "rgba(24, 24, 27, 0.04)",
                color: theme.node.text,
                boxShadow: dark ? "inset 0 -1px 0 rgba(0,0,0,0.45)" : "inset 0 -1px 0 rgba(15,15,20,0.12)",
            }}
        >
            {children}
        </kbd>
    );
}
