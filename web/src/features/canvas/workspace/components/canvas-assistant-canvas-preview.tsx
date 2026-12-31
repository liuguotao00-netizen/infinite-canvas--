import { useEffect, useMemo, useRef, useState, type MouseEvent as ReactMouseEvent, type PointerEvent as ReactPointerEvent } from "react";
import { Map as MapIcon, Maximize2, X } from "lucide-react";

import { extractNodePrimaryVisual } from "@/features/canvas/editor/node-registry";
import { getCanvasHiddenNodeIds } from "@/features/canvas/lib/canvas-selection";
import { getStackCoverMembers, isStackGroupNode } from "@/features/canvas/lib/canvas-stack";
import { canvasThemes, type CanvasColorTheme } from "@/shared/lib/canvas-theme";
import { resolveImageUrl } from "@/shared/media/image-storage";
import { CanvasNodeType, type CanvasConnection, type CanvasNodeData } from "@/shared/types/canvas";
import {
    AGENT_PREVIEW_HEIGHT,
    AGENT_PREVIEW_WIDTH,
    clampAgentPreviewPosition,
    type AgentPreviewPosition,
} from "../agent/core/agent-panel-dock";

type CanvasAssistantCanvasPreviewProps = {
    colorTheme: CanvasColorTheme;
    nodes: readonly CanvasNodeData[];
    connections: readonly CanvasConnection[];
    onClose: () => void;
    onJumpToCanvas: (nodeId?: string) => void;
};

type DrawnNodeRect = {
    id: string;
    x: number;
    y: number;
    w: number;
    h: number;
};

type CachedPreviewImage = {
    img: HTMLImageElement;
    objectUrl?: string;
};

const CANVAS_DRAW_WIDTH = AGENT_PREVIEW_WIDTH;
const CANVAS_DRAW_HEIGHT = AGENT_PREVIEW_HEIGHT - 36;
const PADDING = 18;
const MAX_PREVIEW_IMAGE_CACHE_SIZE = 80;

function resolveSingleNodeVisualCandidate(node: CanvasNodeData): { storageKey?: string; fallback?: string } | null {
    const visual = extractNodePrimaryVisual(node);
    if (visual && (visual.storageKey || visual.previewUrl || visual.content)) {
        return {
            storageKey: visual.storageKey,
            fallback: visual.previewUrl || visual.content,
        };
    }
    if (node.type === CanvasNodeType.Video) {
        const preview = node.metadata?.previewContent?.trim();
        if (preview) return { fallback: preview };
    }
    return null;
}

function resolveNodeThumbCandidate(
    node: CanvasNodeData,
    allNodes: readonly CanvasNodeData[],
): { storageKey?: string; fallback?: string } | null {
    if (isStackGroupNode(node)) {
        const cover = getStackCoverMembers(allNodes, node.id, 1)[0];
        return cover ? resolveSingleNodeVisualCandidate(cover) : null;
    }
    return resolveSingleNodeVisualCandidate(node);
}

function revokePreviewEntry(entry: CachedPreviewImage | undefined): void {
    if (entry?.objectUrl && typeof URL !== "undefined" && typeof URL.revokeObjectURL === "function") {
        try {
            URL.revokeObjectURL(entry.objectUrl);
        } catch {
            /* ignore */
        }
    }
}

function readLruPreviewImage(cache: Map<string, CachedPreviewImage>, key: string): HTMLImageElement | undefined {
    const entry = cache.get(key);
    if (!entry) return undefined;
    cache.delete(key);
    cache.set(key, entry);
    return entry.img;
}

function writeLruPreviewImage(cache: Map<string, CachedPreviewImage>, key: string, entry: CachedPreviewImage): void {
    const existing = cache.get(key);
    if (existing) {
        if (existing.objectUrl && existing.objectUrl !== entry.objectUrl) revokePreviewEntry(existing);
        cache.delete(key);
    } else if (cache.size >= MAX_PREVIEW_IMAGE_CACHE_SIZE) {
        const oldestKey = cache.keys().next().value;
        if (oldestKey !== undefined) {
            const evicted = cache.get(oldestKey);
            cache.delete(oldestKey);
            revokePreviewEntry(evicted);
        }
    }
    cache.set(key, entry);
}

function nodeAccentFill(type: CanvasNodeType, isDark: boolean): string {
    switch (type) {
        case CanvasNodeType.Image:
        case CanvasNodeType.Panorama:
            return isDark ? "rgba(96, 165, 250, 0.22)" : "rgba(37, 99, 235, 0.14)";
        case CanvasNodeType.Video:
            return isDark ? "rgba(192, 132, 252, 0.22)" : "rgba(147, 51, 234, 0.14)";
        case CanvasNodeType.Audio:
            return isDark ? "rgba(52, 211, 153, 0.22)" : "rgba(5, 150, 105, 0.14)";
        case CanvasNodeType.Group:
            return isDark ? "rgba(255, 255, 255, 0.05)" : "rgba(15, 23, 42, 0.04)";
        default:
            return isDark ? "rgba(255, 255, 255, 0.10)" : "rgba(15, 23, 42, 0.08)";
    }
}

/**
 * 全屏 Agent 模式下的可拖拽实时画布预览窗：
 * - 实时绘制画布节点布局、连线与图片封面缩略图；
 * - 按住标题栏可在视口内自由拖拽；
 * - 点击预览画布任意节点或空白处一键退出全屏并聚焦回画布。
 */
export function CanvasAssistantCanvasPreview({
    colorTheme,
    nodes,
    connections,
    onClose,
    onJumpToCanvas,
}: CanvasAssistantCanvasPreviewProps) {
    const isDark = colorTheme === "dark";
    const theme = canvasThemes[colorTheme];
    const containerRef = useRef<HTMLDivElement>(null);
    const canvasRef = useRef<HTMLCanvasElement>(null);
    const drawnRectsRef = useRef<DrawnNodeRect[]>([]);
    const imageCacheRef = useRef<Map<string, CachedPreviewImage>>(new Map());
    const inFlightRef = useRef<Set<string>>(new Set());
    const dragCleanupRef = useRef<(() => void) | null>(null);
    const [imageTick, setImageTick] = useState(0);

    const hiddenNodeIds = useMemo(() => getCanvasHiddenNodeIds(nodes), [nodes]);
    const visibleNodes = useMemo(
        () => (hiddenNodeIds.size ? nodes.filter((node) => !hiddenNodeIds.has(node.id)) : nodes),
        [hiddenNodeIds, nodes],
    );

    // 未拖拽前直接用 CSS right/bottom 贴紧右下角，彻底避免缩放/初始视口误差漂移到中间遮挡对话。
    const [draggedPosition, setDraggedPosition] = useState<AgentPreviewPosition | null>(null);

    useEffect(() => {
        const cache = imageCacheRef.current;
        const inFlight = inFlightRef.current;
        return () => {
            dragCleanupRef.current?.();
            dragCleanupRef.current = null;
            for (const entry of cache.values()) revokePreviewEntry(entry);
            cache.clear();
            inFlight.clear();
        };
    }, []);

    useEffect(() => {
        if (typeof window === "undefined") return;
        const onResize = () => {
            setDraggedPosition((prev) => (prev ? clampAgentPreviewPosition(prev, window.innerWidth, window.innerHeight) : null));
        };
        window.addEventListener("resize", onResize);
        return () => window.removeEventListener("resize", onResize);
    }, []);

    // 异步解析可见节点（含 Stack 首卡封面与角色/商品卡）封面并缓存至 80 条上限 LRU，带 in-flight 去重。
    useEffect(() => {
        let cancelled = false;
        const cache = imageCacheRef.current;
        const inFlight = inFlightRef.current;
        for (const node of visibleNodes) {
            const candidate = resolveNodeThumbCandidate(node, nodes);
            if (!candidate) continue;
            const cacheKey = `${node.id}:${candidate.storageKey || ""}:${candidate.fallback || ""}`;
            if (cache.has(cacheKey) || inFlight.has(cacheKey)) continue;
            inFlight.add(cacheKey);
            void resolveImageUrl(candidate.storageKey, candidate.fallback || "")
                .then((url) => {
                    if (cancelled || !url) {
                        inFlight.delete(cacheKey);
                        return;
                    }
                    const isOwnedObjectUrl = url.startsWith("blob:") && url !== candidate.fallback;
                    const img = new Image();
                    img.crossOrigin = "anonymous";
                    img.onload = () => {
                        inFlight.delete(cacheKey);
                        if (cancelled) {
                            if (isOwnedObjectUrl) revokePreviewEntry({ img, objectUrl: url });
                            return;
                        }
                        writeLruPreviewImage(cache, cacheKey, {
                            img,
                            ...(isOwnedObjectUrl ? { objectUrl: url } : {}),
                        });
                        setImageTick((tick) => tick + 1);
                    };
                    img.onerror = () => {
                        inFlight.delete(cacheKey);
                        if (isOwnedObjectUrl) revokePreviewEntry({ img, objectUrl: url });
                    };
                    img.src = url;
                })
                .catch(() => {
                    inFlight.delete(cacheKey);
                });
        }
        return () => {
            cancelled = true;
        };
    }, [nodes, visibleNodes]);

    // HiDPI 实时绘制画布缩略全景（背景网格 + 连线 + 节点卡片 + 封面图）。
    useEffect(() => {
        const canvas = canvasRef.current;
        if (!canvas) return;
        const ctx = canvas.getContext("2d");
        if (!ctx) return;

        const dpr = Math.min(window.devicePixelRatio || 1, 2);
        canvas.width = Math.round(CANVAS_DRAW_WIDTH * dpr);
        canvas.height = Math.round(CANVAS_DRAW_HEIGHT * dpr);
        ctx.setTransform(dpr, 0, 0, dpr, 0, 0);

        ctx.fillStyle = theme.canvas.background;
        ctx.fillRect(0, 0, CANVAS_DRAW_WIDTH, CANVAS_DRAW_HEIGHT);

        // 轻网格背景
        ctx.strokeStyle = theme.canvas.line;
        ctx.lineWidth = 1;
        const grid = 20;
        for (let x = grid; x < CANVAS_DRAW_WIDTH; x += grid) {
            ctx.beginPath();
            ctx.moveTo(x, 0);
            ctx.lineTo(x, CANVAS_DRAW_HEIGHT);
            ctx.stroke();
        }
        for (let y = grid; y < CANVAS_DRAW_HEIGHT; y += grid) {
            ctx.beginPath();
            ctx.moveTo(0, y);
            ctx.lineTo(CANVAS_DRAW_WIDTH, y);
            ctx.stroke();
        }

        if (!visibleNodes.length) {
            drawnRectsRef.current = [];
            ctx.fillStyle = theme.node.muted;
            ctx.font = "12px -apple-system, BlinkMacSystemFont, sans-serif";
            ctx.textAlign = "center";
            ctx.textBaseline = "middle";
            ctx.fillText("当前画布暂无节点", CANVAS_DRAW_WIDTH / 2, CANVAS_DRAW_HEIGHT / 2);
            return;
        }

        let minX = Infinity;
        let minY = Infinity;
        let maxX = -Infinity;
        let maxY = -Infinity;
        for (const node of visibleNodes) {
            minX = Math.min(minX, node.position.x);
            minY = Math.min(minY, node.position.y);
            maxX = Math.max(maxX, node.position.x + Math.max(40, node.width));
            maxY = Math.max(maxY, node.position.y + Math.max(40, node.height));
        }
        const spanW = Math.max(1, maxX - minX);
        const spanH = Math.max(1, maxY - minY);
        const availW = CANVAS_DRAW_WIDTH - PADDING * 2;
        const availH = CANVAS_DRAW_HEIGHT - PADDING * 2;
        const scale = Math.min(availW / spanW, availH / spanH);
        const offsetX = PADDING - minX * scale + (availW - spanW * scale) / 2;
        const offsetY = PADDING - minY * scale + (availH - spanH * scale) / 2;

        const nodeById = new Map(visibleNodes.map((node) => [node.id, node]));

        // 连线
        ctx.strokeStyle = isDark ? "rgba(255, 255, 255, 0.24)" : "rgba(15, 23, 42, 0.22)";
        ctx.lineWidth = 1;
        for (const edge of connections) {
            const from = nodeById.get(edge.fromNodeId);
            const to = nodeById.get(edge.toNodeId);
            if (!from || !to) continue;
            const x1 = offsetX + (from.position.x + from.width) * scale;
            const y1 = offsetY + (from.position.y + from.height / 2) * scale;
            const x2 = offsetX + to.position.x * scale;
            const y2 = offsetY + (to.position.y + to.height / 2) * scale;
            const midX = (x1 + x2) / 2;
            ctx.beginPath();
            ctx.moveTo(x1, y1);
            ctx.bezierCurveTo(midX, y1, midX, y2, x2, y2);
            ctx.stroke();
        }

        // 先画普通区域分组，再画普通节点与 Stack 堆叠卡，确保 Stack 可绘制封面并可点击命中定位。
        const orderedNodes = [...visibleNodes].sort((a, b) => {
            const aFrame = a.type === CanvasNodeType.Group && !isStackGroupNode(a) ? 0 : 1;
            const bFrame = b.type === CanvasNodeType.Group && !isStackGroupNode(b) ? 0 : 1;
            return aFrame - bFrame;
        });
        const rects: DrawnNodeRect[] = [];
        for (const node of orderedNodes) {
            const x = offsetX + node.position.x * scale;
            const y = offsetY + node.position.y * scale;
            const w = Math.max(8, node.width * scale);
            const h = Math.max(8, node.height * scale);
            const radius = Math.min(4, w / 4, h / 4);
            const isStack = isStackGroupNode(node);

            ctx.save();
            ctx.beginPath();
            ctx.roundRect(x, y, w, h, radius);
            ctx.fillStyle = nodeAccentFill(node.type, isDark);
            ctx.fill();

            const candidate = resolveNodeThumbCandidate(node, nodes);
            const cacheKey = candidate ? `${node.id}:${candidate.storageKey || ""}:${candidate.fallback || ""}` : "";
            const img = cacheKey ? readLruPreviewImage(imageCacheRef.current, cacheKey) : undefined;
            if (img && img.complete && img.naturalWidth > 0) {
                ctx.clip();
                ctx.drawImage(img, x, y, w, h);
            }
            ctx.restore();

            ctx.strokeStyle = isDark ? "rgba(255, 255, 255, 0.22)" : "rgba(15, 23, 42, 0.18)";
            ctx.lineWidth = node.type === CanvasNodeType.Group && !isStack ? 0.75 : 1;
            ctx.beginPath();
            ctx.roundRect(x, y, w, h, radius);
            ctx.stroke();

            if (node.type !== CanvasNodeType.Group || isStack) {
                rects.push({ id: node.id, x, y, w, h });
            }
        }
        drawnRectsRef.current = rects;
    }, [connections, imageTick, isDark, nodes, theme.canvas.background, theme.canvas.line, theme.node.muted, visibleNodes]);

    const handleDragStart = (event: ReactPointerEvent<HTMLDivElement>) => {
        if (event.button !== 0) return;
        const target = event.target as HTMLElement | null;
        if (target?.closest("button")) return;
        const rect = containerRef.current?.getBoundingClientRect();
        if (!rect) return;
        event.preventDefault();
        dragCleanupRef.current?.();
        const originX = event.clientX;
        const originY = event.clientY;
        const initial: AgentPreviewPosition = draggedPosition ?? { x: rect.left, y: rect.top };

        const onMove = (moveEvent: PointerEvent) => {
            setDraggedPosition(
                clampAgentPreviewPosition(
                    {
                        x: initial.x + (moveEvent.clientX - originX),
                        y: initial.y + (moveEvent.clientY - originY),
                    },
                    window.innerWidth,
                    window.innerHeight,
                ),
            );
        };
        const cleanup = () => {
            document.body.style.userSelect = "";
            window.removeEventListener("pointermove", onMove);
            window.removeEventListener("pointerup", cleanup);
            window.removeEventListener("pointercancel", cleanup);
            if (dragCleanupRef.current === cleanup) {
                dragCleanupRef.current = null;
            }
        };
        dragCleanupRef.current = cleanup;
        document.body.style.userSelect = "none";
        window.addEventListener("pointermove", onMove);
        window.addEventListener("pointerup", cleanup);
        window.addEventListener("pointercancel", cleanup);
    };

    const handleCanvasClick = (event: ReactMouseEvent<HTMLCanvasElement>) => {
        const canvas = canvasRef.current;
        if (!canvas) {
            onJumpToCanvas();
            return;
        }
        const rect = canvas.getBoundingClientRect();
        const clickX = event.clientX - rect.left;
        const clickY = event.clientY - rect.top;
        // 逆序命中上层节点
        const hit = [...drawnRectsRef.current].reverse().find(
            (item) => clickX >= item.x && clickX <= item.x + item.w && clickY >= item.y && clickY <= item.y + item.h,
        );
        onJumpToCanvas(hit?.id);
    };

    return (
        <div
            ref={containerRef}
            data-agent-canvas-preview
            data-canvas-no-zoom
            className="group fixed z-[130] flex flex-col overflow-hidden rounded-2xl border shadow-2xl"
            style={{
                ...(draggedPosition
                    ? { left: draggedPosition.x, top: draggedPosition.y }
                    : { right: 24, bottom: 24 }),
                width: AGENT_PREVIEW_WIDTH,
                height: AGENT_PREVIEW_HEIGHT,
                background: isDark ? "#16161a" : "#ffffff",
                borderColor: isDark ? "rgba(255, 255, 255, 0.12)" : "rgba(15, 23, 42, 0.10)",
                color: theme.node.text,
            }}
            onWheel={(event) => event.stopPropagation()}
            onPointerDown={(event) => event.stopPropagation()}
        >
            <div
                onPointerDown={handleDragStart}
                className="flex h-9 shrink-0 cursor-grab select-none items-center justify-between border-b px-3 active:cursor-grabbing"
                style={{ borderColor: theme.toolbar.border }}
            >
                <div className="flex items-center gap-1.5 text-xs font-medium">
                    <MapIcon className="size-3.5 opacity-70" />
                    <span>画布预览</span>
                    <span
                        className="rounded-full px-1.5 py-0.5 text-[10px] tabular-nums"
                        style={{
                            background: isDark ? "rgba(255,255,255,0.07)" : "rgba(15,23,42,0.06)",
                            color: theme.node.muted,
                        }}
                    >
                        {nodes.length}
                    </span>
                </div>
                <div className="flex items-center gap-0.5">
                    <button
                        type="button"
                        aria-label="返回画布"
                        onClick={() => onJumpToCanvas()}
                        className="grid size-6 cursor-pointer place-items-center rounded-md transition-colors hover:bg-foreground/[0.08]"
                        style={{ color: theme.node.muted }}
                    >
                        <Maximize2 className="size-3.5" />
                    </button>
                    <button
                        type="button"
                        aria-label="关闭画布预览"
                        onClick={onClose}
                        className="grid size-6 cursor-pointer place-items-center rounded-md transition-colors hover:bg-foreground/[0.08]"
                        style={{ color: theme.node.muted }}
                    >
                        <X className="size-3.5" />
                    </button>
                </div>
            </div>
            <canvas
                ref={canvasRef}
                width={CANVAS_DRAW_WIDTH}
                height={CANVAS_DRAW_HEIGHT}
                onClick={handleCanvasClick}
                className="block flex-1 cursor-pointer"
                style={{ width: CANVAS_DRAW_WIDTH, height: CANVAS_DRAW_HEIGHT }}
            />
        </div>
    );
}
