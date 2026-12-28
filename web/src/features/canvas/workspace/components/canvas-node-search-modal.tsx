import { useEffect, useMemo, useRef, useState } from "react";
import { CornerDownLeft, Search, X } from "lucide-react";

import { CANVAS_GLASS_BACKDROP_CLASS, canvasGlassPanelSurface, canvasThemes } from "@/shared/lib/canvas-theme";
import { useThemeStore } from "@/shared/stores/use-theme-store";
import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";
import { CANVAS_NODE_REGISTRY } from "@/features/canvas/editor/node-registry";
import { getCanvasNodeIcon } from "./canvas-node-icons";

type CanvasNodeSearchModalProps = {
    open: boolean;
    nodes: CanvasNodeData[];
    onSelectNode: (nodeId: string) => void;
    onClose: () => void;
};

type SearchCandidate = {
    node: CanvasNodeData;
    typeLabel: string;
    title: string;
    model: string;
    snippet: string;
    searchable: string;
};

function isSubsequence(needle: string, haystack: string): boolean {
    let i = 0;
    for (let j = 0; j < haystack.length && i < needle.length; j += 1) {
        if (haystack[j] === needle[i]) i += 1;
    }
    return i === needle.length;
}

function extractNodeSnippet(node: CanvasNodeData): string {
    const meta = node.metadata;
    if (!meta) return "";
    const candidates = [
        node.type === CanvasNodeType.Text ? meta.content : undefined,
        meta.prompt,
        meta.composerContent,
        meta.generationSpec?.prompt,
        meta.originalFileName,
    ];
    for (const item of candidates) {
        if (typeof item === "string" && item.trim()) {
            return item.trim().replace(/\s+/g, " ");
        }
    }
    return "";
}

function scoreCandidate(candidate: SearchCandidate, rawQuery: string): number {
    const normalized = rawQuery.trim().toLowerCase();
    if (!normalized) return 1;
    const tokens = normalized.split(/\s+/).filter(Boolean);
    const titleLower = candidate.title.toLowerCase();
    const typeLower = `${candidate.typeLabel} ${candidate.node.type}`.toLowerCase();
    const modelLower = candidate.model.toLowerCase();
    const snippetLower = candidate.snippet.toLowerCase();

    let totalScore = 0;
    for (const token of tokens) {
        if (titleLower.startsWith(token)) {
            totalScore += 120;
        } else if (titleLower.includes(token)) {
            totalScore += 90;
        } else if (modelLower.includes(token)) {
            totalScore += 70;
        } else if (typeLower.includes(token)) {
            totalScore += 60;
        } else if (snippetLower.includes(token)) {
            totalScore += 50;
        } else if (isSubsequence(token, candidate.searchable)) {
            totalScore += 20;
        } else {
            return 0;
        }
    }
    return totalScore;
}

/**
 * 画布节点命令搜索弹窗（Mod+F）：
 * 按节点标题、类型、正文/提示词、模型名实时模糊检索，支持键盘上下选择与回车聚焦。
 */
export function CanvasNodeSearchModal({ open, nodes, onSelectNode, onClose }: CanvasNodeSearchModalProps) {
    const colorTheme = useThemeStore((state) => state.theme);
    const theme = canvasThemes[colorTheme];
    const [query, setQuery] = useState("");
    const [activeIndex, setActiveIndex] = useState(0);
    const inputRef = useRef<HTMLInputElement>(null);
    const listRef = useRef<HTMLDivElement>(null);

    const candidates = useMemo<SearchCandidate[]>(
        () =>
            nodes.map((node) => {
                const typeLabel = CANVAS_NODE_REGISTRY[node.type]?.shortLabel ?? String(node.type);
                const title = node.title?.trim() || `${typeLabel}节点`;
                const model = (node.metadata?.model || node.metadata?.logicalModelId || "").trim();
                const snippet = extractNodeSnippet(node);
                const searchable = `${title} ${typeLabel} ${node.type} ${model} ${snippet}`.toLowerCase();
                return { node, typeLabel, title, model, snippet, searchable };
            }),
        [nodes],
    );

    const results = useMemo(() => {
        if (!query.trim()) return candidates;
        return candidates
            .map((item) => ({ item, score: scoreCandidate(item, query) }))
            .filter((entry) => entry.score > 0)
            .sort((a, b) => b.score - a.score)
            .map((entry) => entry.item);
    }, [candidates, query]);

    useEffect(() => {
        if (!open) return;
        setQuery("");
        setActiveIndex(0);
        const timer = window.setTimeout(() => {
            inputRef.current?.focus();
        }, 0);
        return () => window.clearTimeout(timer);
    }, [open]);

    const clampedIndex = results.length === 0 ? -1 : Math.min(activeIndex, results.length - 1);

    useEffect(() => {
        if (!open || clampedIndex < 0) return;
        const activeEl = listRef.current?.querySelector<HTMLElement>(`[data-search-index="${clampedIndex}"]`);
        activeEl?.scrollIntoView?.({ block: "nearest" });
    }, [clampedIndex, open]);

    // 弹窗打开期间在捕获阶段拦截 Escape 并阻止冒泡，无论焦点是否在输入框内都能直接关闭且不穿透。
    useEffect(() => {
        if (!open) return;
        const handleWindowKeyDown = (event: KeyboardEvent) => {
            if (event.key !== "Escape") return;
            event.preventDefault();
            event.stopPropagation();
            onClose();
        };
        window.addEventListener("keydown", handleWindowKeyDown, true);
        return () => window.removeEventListener("keydown", handleWindowKeyDown, true);
    }, [onClose, open]);

    if (!open) return null;

    const handleSelect = (nodeId: string) => {
        onSelectNode(nodeId);
        onClose();
    };

    return (
        <div
            className="fixed inset-0 z-50 flex items-start justify-center px-4 pt-[14vh] backdrop-blur-[2px]"
            style={{
                background:
                    colorTheme === "dark"
                        ? `color-mix(in srgb, ${theme.canvas.background} 55%, transparent)`
                        : `color-mix(in srgb, ${theme.node.activeStroke} 30%, transparent)`,
            }}
            data-canvas-no-zoom
            onMouseDown={(event) => {
                if (event.target === event.currentTarget) onClose();
            }}
        >
            <div
                role="dialog"
                aria-modal="true"
                aria-label="搜索画布节点"
                className={`w-full max-w-lg overflow-hidden rounded-2xl border ${CANVAS_GLASS_BACKDROP_CLASS}`}
                style={{
                    ...canvasGlassPanelSurface(colorTheme),
                    background: theme.toolbar.panel,
                    borderColor: theme.toolbar.border,
                }}
                onKeyDown={(event) => {
                    if (event.key === "ArrowDown") {
                        event.preventDefault();
                        if (results.length > 0) {
                            setActiveIndex((prev) => (prev + 1) % results.length);
                        }
                    } else if (event.key === "ArrowUp") {
                        event.preventDefault();
                        if (results.length > 0) {
                            setActiveIndex((prev) => (prev - 1 + results.length) % results.length);
                        }
                    } else if (event.key === "Enter") {
                        event.preventDefault();
                        if (clampedIndex >= 0 && results[clampedIndex]) {
                            handleSelect(results[clampedIndex].node.id);
                        }
                    }
                }}
            >
                <div className="flex items-center gap-2.5 border-b px-3.5 py-3" style={{ borderColor: theme.toolbar.border }}>
                    <Search className="size-4 shrink-0" style={{ color: theme.node.muted }} />
                    <input
                        ref={inputRef}
                        type="text"
                        value={query}
                        onChange={(event) => {
                            setQuery(event.target.value);
                            setActiveIndex(0);
                        }}
                        placeholder="搜索节点标题、类型、提示词或模型..."
                        aria-label="搜索画布节点输入框"
                        className="w-full bg-transparent text-sm outline-none placeholder:opacity-60"
                        style={{ color: theme.node.text }}
                    />
                    {query ? (
                        <button
                            type="button"
                            aria-label="清空搜索"
                            onClick={() => {
                                setQuery("");
                                setActiveIndex(0);
                                inputRef.current?.focus();
                            }}
                            className="grid size-6 shrink-0 place-items-center rounded-md transition-opacity hover:opacity-75"
                            style={{ color: theme.node.muted }}
                        >
                            <X className="size-3.5" />
                        </button>
                    ) : null}
                </div>

                <div ref={listRef} role="listbox" aria-label="匹配节点列表" className="max-h-80 overflow-y-auto p-1.5">
                    {results.length === 0 ? (
                        <div className="px-3 py-8 text-center text-xs" style={{ color: theme.node.muted }}>
                            未找到匹配的画布节点
                        </div>
                    ) : (
                        results.map((item, index) => {
                            const Icon = getCanvasNodeIcon(item.node.type);
                            const isActive = index === clampedIndex;
                            return (
                                <button
                                    key={item.node.id}
                                    type="button"
                                    role="option"
                                    aria-selected={isActive}
                                    data-search-index={index}
                                    onMouseEnter={() => setActiveIndex(index)}
                                    onClick={() => handleSelect(item.node.id)}
                                    className="flex w-full items-center gap-3 rounded-xl px-3 py-2 text-left transition-colors"
                                    style={{
                                        background: isActive ? theme.toolbar.activeBg : "transparent",
                                        color: theme.node.text,
                                    }}
                                >
                                    <span
                                        className="grid size-8 shrink-0 place-items-center rounded-lg border"
                                        style={{
                                            borderColor: theme.toolbar.border,
                                            color: theme.node.muted,
                                            background: theme.node.panel,
                                        }}
                                    >
                                        <Icon className="size-4" />
                                    </span>
                                    <div className="min-w-0 flex-1">
                                        <div className="flex items-center gap-2">
                                            <span className="truncate text-sm font-medium">{item.title}</span>
                                            <span
                                                className="shrink-0 rounded px-1.5 py-0.5 text-[10px] font-medium"
                                                style={{
                                                    background: theme.node.fill,
                                                    color: theme.node.muted,
                                                }}
                                            >
                                                {item.typeLabel}
                                            </span>
                                            {item.model ? (
                                                <span className="truncate text-[11px]" style={{ color: theme.node.muted }}>
                                                    {item.model}
                                                </span>
                                            ) : null}
                                        </div>
                                        {item.snippet ? (
                                            <div className="mt-0.5 truncate text-xs" style={{ color: theme.node.muted }}>
                                                {item.snippet}
                                            </div>
                                        ) : null}
                                    </div>
                                    {isActive ? (
                                        <CornerDownLeft className="size-3.5 shrink-0" style={{ color: theme.node.muted }} />
                                    ) : null}
                                </button>
                            );
                        })
                    )}
                </div>

                <div
                    className="flex items-center justify-between border-t px-3.5 py-2 text-[11px]"
                    style={{ borderColor: theme.toolbar.border, color: theme.node.muted }}
                >
                    <span>共 {results.length} 个节点</span>
                    <span>↑↓ 选择 · Enter 聚焦 · Esc 关闭</span>
                </div>
            </div>
        </div>
    );
}
