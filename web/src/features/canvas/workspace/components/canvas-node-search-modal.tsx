import { useEffect, useMemo, useRef, useState } from "react";
import { ArrowUpRight, Search, X } from "lucide-react";

import { CANVAS_GLASS_BACKDROP_CLASS, canvasNodeChipTone, canvasThemes } from "@/shared/lib/canvas-theme";
import { useResourceAccessUrl } from "@/shared/hooks/use-resource-access-url";
import { previewUrlFor } from "@/shared/media/image-storage";
import { useThemeStore } from "@/shared/stores/use-theme-store";
import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";
import {
    CANVAS_NODE_REGISTRY,
    extractNodePrimaryVisual,
    extractNodeSearchableText,
} from "@/features/canvas/editor/node-registry";
import { findOwnerStack, isStackGroupNode } from "@/features/canvas/lib/canvas-stack";
import { setCanvasAgentHoverHighlight } from "../shared/canvas-agent-hover-highlight";
import { CanvasVideoPosterThumb } from "../shared/canvas-video-poster-thumb";
import { getCanvasNodeIcon } from "./canvas-node-icons";

type CanvasNodeSearchModalProps = {
    open: boolean;
    projectId?: string;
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

const UUID_FILE_NAME_PATTERN = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}(?:\.[a-z0-9]+)?$/i;

function isSubsequence(needle: string, haystack: string): boolean {
    let i = 0;
    for (let j = 0; j < haystack.length && i < needle.length; j += 1) {
        if (haystack[j] === needle[i]) i += 1;
    }
    return i === needle.length;
}

function readableNodeTitle(rawTitle: string | undefined, typeLabel: string): string {
    const trimmed = (rawTitle || "").trim();
    if (trimmed && !UUID_FILE_NAME_PATTERN.test(trimmed)) return trimmed;
    return `${typeLabel}节点`;
}

function extractNodeSnippet(node: CanvasNodeData): string {
    const registryText = extractNodeSearchableText(node);
    if (registryText) return registryText.replace(/\s+/g, " ");
    const meta = node.metadata;
    if (!meta) return "";
    const candidates = [
        meta.generationSpec?.prompt,
        meta.originalFileName && !UUID_FILE_NAME_PATTERN.test(meta.originalFileName) ? meta.originalFileName : undefined,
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

const FILTER_TABS: ReadonlyArray<{ key: "all" | CanvasNodeType; label: string }> = [
    { key: "all", label: "全部" },
    { key: CanvasNodeType.Character, label: "角色卡" },
    { key: CanvasNodeType.Product, label: "商品卡" },
    { key: CanvasNodeType.Image, label: "图片" },
    { key: CanvasNodeType.Video, label: "视频" },
    { key: CanvasNodeType.Text, label: "文本" },
    { key: CanvasNodeType.Note, label: "便笺" },
    { key: CanvasNodeType.Audio, label: "音频" },
];

/**
 * 搜索结果节点缩略图：
 * - 统一通过 L1 注册表 extractNodePrimaryVisual 覆盖图片、全景图、预处理、角色卡与商品卡；
 * - 视频节点复用 CanvasVideoPosterThumb（零常驻 <video> 解码器）；
 * - 其它类型或加载失败时回退为语义色图标方块。
 */
function SearchNodeThumb({
    node,
    projectId,
    colorTheme,
    borderColor,
}: {
    node: CanvasNodeData;
    projectId?: string;
    colorTheme: "light" | "dark";
    borderColor: string;
}) {
    const visual = extractNodePrimaryVisual(node);
    const hasVisual = Boolean(visual);
    const isVideo = node.type === CanvasNodeType.Video;
    const meta = node.metadata;
    const rawPreviewSource = visual?.previewUrl || visual?.content || "";
    const localPreview = hasVisual && projectId && (node.type === CanvasNodeType.Image || node.type === CanvasNodeType.Panorama)
        ? previewUrlFor(`canvas-node:${projectId}:${node.id}`, rawPreviewSource) || rawPreviewSource
        : rawPreviewSource;
    const imageUrl = useResourceAccessUrl(visual?.storageKey, localPreview, {
        variant: "original",
        enabled: hasVisual && Boolean(visual?.storageKey || localPreview),
    });
    const [failedUrl, setFailedUrl] = useState("");
    const Icon = getCanvasNodeIcon(node.type);
    const tone = canvasNodeChipTone(node.type, colorTheme);

    const fallback = (
        <span
            className="grid size-9 shrink-0 place-items-center rounded-[8px]"
            style={{ background: tone.background, color: tone.color }}
        >
            <Icon className="size-4" strokeWidth={1.85} />
        </span>
    );

    if (hasVisual && imageUrl && failedUrl !== imageUrl) {
        return (
            <img
                src={imageUrl}
                alt=""
                loading="lazy"
                decoding="async"
                className="size-9 shrink-0 rounded-[8px] border object-cover"
                style={{ borderColor }}
                onError={() => setFailedUrl(imageUrl)}
            />
        );
    }

    if (isVideo && (meta?.storageKey || meta?.previewContent || meta?.content)) {
        return (
            <CanvasVideoPosterThumb
                storageKey={meta?.storageKey}
                previewContent={typeof meta?.previewContent === "string" ? meta.previewContent : undefined}
                fallbackUrl={typeof meta?.content === "string" ? meta.content : undefined}
                alt=""
                className="size-9 shrink-0 rounded-[8px] border object-cover"
                style={{ borderColor }}
                fallbackIcon={fallback}
            />
        );
    }

    return fallback;
}

/**
 * 画布节点命令搜索弹窗（Mod+F / 底部搜索按钮）：
 * 按节点标题、类型、正文/提示词、模型名实时模糊检索，支持缩略图预览、类型快筛、键盘上下选择与一键定位聚焦节点。
 */
export function CanvasNodeSearchModal({ open, projectId, nodes, onSelectNode, onClose }: CanvasNodeSearchModalProps) {
    const colorTheme = useThemeStore((state) => state.theme);
    const isDark = colorTheme === "dark";
    const theme = canvasThemes[colorTheme];
    const [query, setQuery] = useState("");
    const [typeFilter, setTypeFilter] = useState<"all" | CanvasNodeType>("all");
    const [activeIndex, setActiveIndex] = useState(0);
    const inputRef = useRef<HTMLInputElement>(null);
    const listRef = useRef<HTMLDivElement>(null);

    const candidates = useMemo<SearchCandidate[]>(
        () =>
            nodes.map((node) => {
                const typeLabel = isStackGroupNode(node)
                    ? "堆叠"
                    : CANVAS_NODE_REGISTRY[node.type]?.shortLabel ?? String(node.type);
                const title = readableNodeTitle(node.title, typeLabel);
                const model = (node.metadata?.model || node.metadata?.logicalModelId || "").trim();
                const snippet = extractNodeSnippet(node);
                const searchable = `${title} ${node.title || ""} ${typeLabel} ${node.type} ${model} ${snippet}`.toLowerCase();
                return { node, typeLabel, title, model, snippet, searchable };
            }),
        [nodes],
    );

    const availableTabs = useMemo(() => {
        const presentTypes = new Set(nodes.map((n) => n.type));
        return FILTER_TABS.filter((tab) => tab.key === "all" || presentTypes.has(tab.key));
    }, [nodes]);

    const results = useMemo(() => {
        const scoped = typeFilter === "all" ? candidates : candidates.filter((item) => item.node.type === typeFilter);
        if (!query.trim()) return scoped;
        return scoped
            .map((item) => ({ item, score: scoreCandidate(item, query) }))
            .filter((entry) => entry.score > 0)
            .sort((a, b) => b.score - a.score)
            .map((entry) => entry.item);
    }, [candidates, query, typeFilter]);

    useEffect(() => {
        if (!open) return;
        setQuery("");
        setTypeFilter("all");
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

    // 悬停或键盘切换高亮项时，同步在画布上预高亮对应节点，关闭弹窗时自动清除。
    useEffect(() => {
        if (!open || clampedIndex < 0) {
            setCanvasAgentHoverHighlight(null);
            return;
        }
        const target = results[clampedIndex];
        setCanvasAgentHoverHighlight(target?.node.id ?? null);
        return () => {
            setCanvasAgentHoverHighlight(null);
        };
    }, [clampedIndex, open, results]);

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
        setCanvasAgentHoverHighlight(null);
        onSelectNode(nodeId);
        onClose();
    };

    const borderColor = isDark ? "rgba(255, 255, 255, 0.10)" : "rgba(24, 24, 27, 0.10)";
    const activeBg = isDark ? "rgba(255, 255, 255, 0.085)" : "rgba(24, 24, 27, 0.06)";
    const surfaceBg = isDark ? "rgba(255, 255, 255, 0.045)" : "rgba(24, 24, 27, 0.04)";
    const footerBg = isDark ? "rgba(255, 255, 255, 0.025)" : "rgba(24, 24, 27, 0.025)";

    return (
        <div
            className="fixed inset-0 z-[1300] flex items-start justify-center px-4 pt-[14vh] backdrop-blur-[2px]"
            style={{
                background: isDark ? "rgba(9, 9, 11, 0.56)" : "rgba(24, 24, 27, 0.24)",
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
                className={`w-full max-w-[520px] overflow-hidden rounded-[16px] border shadow-2xl ${CANVAS_GLASS_BACKDROP_CLASS}`}
                style={{
                    background: isDark ? "rgba(24, 24, 27, 0.94)" : "rgba(255, 255, 255, 0.96)",
                    borderColor,
                    color: theme.node.text,
                    boxShadow: isDark
                        ? "0 24px 60px rgba(0, 0, 0, 0.62), 0 2px 10px rgba(0, 0, 0, 0.36)"
                        : "0 20px 52px rgba(15, 23, 42, 0.14), 0 2px 8px rgba(15, 23, 42, 0.06)",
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
                <div className="flex items-center gap-2.5 border-b px-3.5 py-2.5" style={{ borderColor }}>
                    <Search className="size-4 shrink-0 opacity-55" />
                    <input
                        ref={inputRef}
                        type="text"
                        value={query}
                        onChange={(event) => {
                            setQuery(event.target.value);
                            setActiveIndex(0);
                        }}
                        placeholder="搜索节点标题、类型、提示词或模型…"
                        aria-label="搜索画布节点输入框"
                        className="w-full bg-transparent text-[13.5px] outline-none placeholder:opacity-55"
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
                            className="grid size-6 shrink-0 cursor-pointer place-items-center rounded-md opacity-55 transition hover:opacity-100"
                            style={{ color: theme.node.muted }}
                        >
                            <X className="size-3.5" />
                        </button>
                    ) : null}
                </div>

                {availableTabs.length > 2 ? (
                    <div className="flex items-center gap-1 border-b px-3 py-1.5" style={{ borderColor }}>
                        {availableTabs.map((tab) => {
                            const active = typeFilter === tab.key;
                            return (
                                <button
                                    key={tab.key}
                                    type="button"
                                    onClick={() => {
                                        setTypeFilter(tab.key);
                                        setActiveIndex(0);
                                    }}
                                    className="h-6 cursor-pointer rounded-full px-2.5 !text-[11px] font-medium transition-colors"
                                    style={{
                                        background: active ? activeBg : "transparent",
                                        color: active ? theme.node.text : theme.node.muted,
                                    }}
                                >
                                    {tab.label}
                                </button>
                            );
                        })}
                    </div>
                ) : null}

                <div ref={listRef} role="listbox" aria-label="匹配节点列表" className="max-h-80 overflow-y-auto p-1.5">
                    {results.length === 0 ? (
                        <div className="px-3 py-9 text-center text-xs" style={{ color: theme.node.muted }}>
                            未找到匹配的画布节点
                        </div>
                    ) : (
                        <div className="flex flex-col gap-0.5">
                            {results.map((item, index) => {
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
                                        className="group flex w-full cursor-pointer items-center gap-2.5 rounded-[10px] px-2.5 py-2 text-left transition-colors"
                                        style={{
                                            background: isActive ? activeBg : "transparent",
                                            color: theme.node.text,
                                        }}
                                    >
                                        <SearchNodeThumb
                                            node={item.node}
                                            projectId={projectId}
                                            colorTheme={colorTheme}
                                            borderColor={borderColor}
                                        />
                                        <div className="min-w-0 flex-1">
                                            <div className="flex items-center gap-1.5">
                                                <span className="truncate text-[12.5px] font-medium leading-4">{item.title}</span>
                                                <span
                                                    className="shrink-0 rounded px-1.5 py-[1px] text-[10px] font-medium leading-tight"
                                                    style={{ background: surfaceBg, color: theme.node.muted }}
                                                >
                                                    {item.typeLabel}
                                                </span>
                                                {findOwnerStack(nodes, item.node.id) ? (
                                                    <span
                                                        className="shrink-0 rounded px-1.5 py-[1px] text-[10px] font-medium leading-tight"
                                                        style={{ background: surfaceBg, color: theme.node.muted }}
                                                    >
                                                        在堆叠中
                                                    </span>
                                                ) : null}
                                                {item.model ? (
                                                    <span className="truncate text-[11px]" style={{ color: theme.node.faint }}>
                                                        {item.model}
                                                    </span>
                                                ) : null}
                                            </div>
                                            {item.snippet ? (
                                                <div className="mt-0.5 truncate text-[11px] leading-4" style={{ color: theme.node.muted }}>
                                                    {item.snippet}
                                                </div>
                                            ) : null}
                                        </div>
                                        <span
                                            className={`inline-flex shrink-0 items-center gap-0.5 rounded-md px-1.5 py-0.5 text-[11px] font-medium transition-opacity ${
                                                isActive ? "opacity-100" : "opacity-0 group-hover:opacity-85"
                                            }`}
                                            style={{ background: surfaceBg, color: theme.node.text }}
                                        >
                                            <span>定位</span>
                                            <ArrowUpRight className="size-3" />
                                        </span>
                                    </button>
                                );
                            })}
                        </div>
                    )}
                </div>

                <div
                    className="flex items-center justify-between border-t px-3.5 py-1.5 text-[10.5px]"
                    style={{ borderColor, background: footerBg, color: theme.node.faint }}
                >
                    <span>共 {results.length} 个节点</span>
                    <span>↑↓ 选择 · ↵ 定位节点 · Esc 关闭</span>
                </div>
            </div>
        </div>
    );
}
