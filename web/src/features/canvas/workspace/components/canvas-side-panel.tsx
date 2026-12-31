import { useEffect, useMemo, useRef, useState, useSyncExternalStore, type PointerEvent as ReactPointerEvent } from "react";
import { Input, Select } from "antd";

import { ChevronRight, Search } from "lucide-react";
import { motion } from "motion/react";






import { canvasGlassPanelSurface, CANVAS_GLASS_BACKDROP_CLASS, canvasThemes, type CanvasTheme } from "@/shared/lib/canvas-theme";
import { cn } from "@/shared/lib/utils";



import { useResourceAccessUrl } from "@/shared/hooks/use-resource-access-url";
import { getImagePreviewRevision, previewUrlFor, subscribeImagePreviews } from "@/shared/media/image-storage";


import { useThemeStore } from "@/shared/stores/use-theme-store";


import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";
import { CANVAS_NODE_FILTER_OPTIONS, CANVAS_NODE_REGISTRY, extractNodeSearchableText } from "@/features/canvas/editor/node-registry";
import { getAnchorCardActiveImages } from "@/features/canvas/lib/canvas-anchor-cards";
import { canvasNodePrompt } from "../utils/canvas-resource-references";
import type { InsertAssetPayload } from "@/features/assets";



const PANEL_MOTION_SECONDS = 0.22;
const PANEL_EASE = [0.22, 1, 0.36, 1] as const;
const PANEL_MIN_WIDTH = 220;
const PANEL_MAX_WIDTH = 480;
const PANEL_HEIGHT = "70%";
const PANEL_LEFT = "4.75rem";
export { CANVAS_ASSET_DRAG_TYPE } from "./canvas-side-panel-constants";
import { CanvasAssetsTab } from "./canvas-side-panel-assets";
import { CanvasPromptsTab } from "./canvas-side-panel-prompts";
import { CanvasVideoPosterThumb } from "../shared/canvas-video-poster-thumb";
import { getCanvasNodeIcon } from "./canvas-node-icons";

export type CanvasSidePanelTab = "canvas" | "assets" | "prompts";

const PANEL_TAB_LABEL: Record<CanvasSidePanelTab, string> = {
    canvas: "画布节点",
    assets: "资产",
    prompts: "提示词库",
};

type Props = {
    nodes: CanvasNodeData[];
    selectedNodeIds: Set<string>;
    open: boolean;
    tab: CanvasSidePanelTab;
    width: number;
    onWidthChange: (width: number) => void;
    onFocusNode: (nodeId: string) => void;
    onAssetDragStart: (payload: InsertAssetPayload) => void;
    onAssetDragEnd: () => void;
    onInsertAsset: (payload: InsertAssetPayload) => void;
};

const STATUS_COLOR: Record<string, string> = {
    success: "#22c55e",
    loading: "#f59e0b",
    error: "#ef4444",
};

function CanvasNodeListThumbnail({ node, theme }: { node: CanvasNodeData; theme: CanvasTheme }) {
    const [failed, setFailed] = useState(false);
    const Icon = getCanvasNodeIcon(node.type);
    const isImageLike = node.type === CanvasNodeType.Image || node.type === CanvasNodeType.Panorama;
    const isAnchorCard = node.type === CanvasNodeType.Character || node.type === CanvasNodeType.Product;
    const anchorCover = isAnchorCard ? getAnchorCardActiveImages(node)[0] : undefined;
    // 优先使用已生成的本地轻量缩略图缓存（previewUrlFor / previewContent），避免大画布打开侧栏时批量拉取原图。
    useSyncExternalStore(subscribeImagePreviews, getImagePreviewRevision, getImagePreviewRevision);
    const previewKey = isAnchorCard
        ? (anchorCover?.storageKey?.trim() || anchorCover?.previewUrl?.trim() || "")
        : (node.metadata?.storageKey?.trim() || node.metadata?.content?.trim() || "");
    const localPreview = isImageLike
        ? previewUrlFor(previewKey, node.metadata?.previewContent) || node.metadata?.previewContent || ""
        : isAnchorCard
            ? previewUrlFor(previewKey, anchorCover?.previewUrl) || ""
            : "";
    const fallbackMediaSource = isImageLike ? node.metadata?.content : isAnchorCard ? anchorCover?.previewUrl : undefined;
    const remoteMediaSource = useResourceAccessUrl(
        isAnchorCard ? anchorCover?.storageKey : node.metadata?.storageKey,
        fallbackMediaSource,
        {
            variant: "original",
            enabled: (isImageLike || isAnchorCard) && !localPreview && Boolean(anchorCover?.storageKey || anchorCover?.previewUrl || isImageLike),
        },
    );
    const mediaSource = localPreview || remoteMediaSource;
    useEffect(() => {
        setFailed(false);
    }, [mediaSource]);
    const shellStyle = {
        borderColor: theme.node.stroke,
        background: theme.toolbar.itemHover,
        color: theme.toolbar.item,
    };
    const mediaClass = "h-9 w-11 shrink-0 rounded-md border object-cover";
    const fallbackBadge = (
        <span aria-hidden="true" className="grid h-9 w-11 shrink-0 place-items-center rounded-md border opacity-70" style={shellStyle}>
            <Icon className="size-3.5" />
        </span>
    );

    if (node.type === CanvasNodeType.Video && (node.metadata?.previewContent || node.metadata?.storageKey || node.metadata?.content)) {
        return (
            <CanvasVideoPosterThumb
                storageKey={node.metadata?.storageKey}
                fallbackUrl={node.metadata?.content}
                previewContent={node.metadata?.previewContent}
                alt=""
                width={44}
                height={36}
                className={mediaClass}
                style={shellStyle}
                fallbackIcon={fallbackBadge}
            />
        );
    }

    if ((isImageLike || isAnchorCard) && mediaSource && !failed) {
        return (
            <img
                src={mediaSource}
                alt=""
                width={44}
                height={36}
                loading="lazy"
                decoding="async"
                className={mediaClass}
                style={shellStyle}
                onError={() => setFailed(true)}
            />
        );
    }

    const textPreview = node.metadata?.composerContent || node.metadata?.content;
    if (textPreview && (node.type === CanvasNodeType.Text || node.type === CanvasNodeType.Config)) {
        return (
            <span
                aria-hidden="true"
                className="line-clamp-3 h-9 w-11 shrink-0 overflow-hidden rounded-md border px-1 py-0.5 text-[7px] leading-[10px] opacity-70"
                style={shellStyle}
            >
                {textPreview}
            </span>
        );
    }

    return fallbackBadge;
}

export function CanvasSidePanel({ nodes, selectedNodeIds, open, tab, width, onWidthChange, onFocusNode, onAssetDragStart, onAssetDragEnd, onInsertAsset }: Props) {
    const colorTheme = useThemeStore((state) => state.theme);
    const theme = canvasThemes[colorTheme];
    const [mounted, setMounted] = useState(open);
    const [closing, setClosing] = useState(false);
    const [resizing, setResizing] = useState(false);

    useEffect(() => {
        if (open) {
            setMounted(true);
            setClosing(false);
            return;
        }
        setClosing(true);
        const timer = window.setTimeout(() => {
            setMounted(false);
            setClosing(false);
        }, PANEL_MOTION_SECONDS * 1000);
        return () => window.clearTimeout(timer);
    }, [open]);

    const startResize = (event: ReactPointerEvent<HTMLButtonElement>) => {
        event.preventDefault();
        const startX = event.clientX;
        const startWidth = width;
        const onMove = (moveEvent: PointerEvent) => onWidthChange(Math.min(PANEL_MAX_WIDTH, Math.max(PANEL_MIN_WIDTH, startWidth + moveEvent.clientX - startX)));
        const onUp = () => {
            window.removeEventListener("pointermove", onMove);
            window.removeEventListener("pointerup", onUp);
            setResizing(false);
        };
        setResizing(true);
        window.addEventListener("pointermove", onMove);
        window.addEventListener("pointerup", onUp);
    };

    if (!mounted) return null;

    return (
        <motion.div
            data-canvas-side-panel
            className="pointer-events-none absolute inset-y-0 z-[65] flex items-center"
            style={{ left: PANEL_LEFT, pointerEvents: closing || !open ? "none" : undefined }}
            initial={{ opacity: 0, x: -16 }}
            animate={{ opacity: open ? 1 : 0, x: open ? 0 : -16 }}
            transition={{ duration: resizing ? 0 : PANEL_MOTION_SECONDS, ease: PANEL_EASE }}
        >
            <motion.aside
                className={`pointer-events-auto relative flex shrink-0 flex-col overflow-hidden rounded-2xl border shadow-2xl ${CANVAS_GLASS_BACKDROP_CLASS}`}
                transition={{ duration: resizing ? 0 : PANEL_MOTION_SECONDS, ease: PANEL_EASE }}
                style={{
                    width,
                    height: PANEL_HEIGHT,
                    maxHeight: PANEL_HEIGHT,
                    ...canvasGlassPanelSurface(colorTheme),
                }}
                data-canvas-no-zoom
                onMouseDown={(event) => event.stopPropagation()}
                onPointerDown={(event) => event.stopPropagation()}
            >
                <div className="flex shrink-0 items-center px-4 pb-1 pt-3.5">
                    <span className="text-sm font-semibold" style={{ color: theme.node.text }}>
                        {PANEL_TAB_LABEL[tab]}
                    </span>
                </div>
                <div className="mt-1 min-h-0 flex-1 overflow-hidden">
                    {tab === "canvas" ? (
                        <CanvasNodesTab nodes={nodes} selectedNodeIds={selectedNodeIds} onFocusNode={onFocusNode} theme={theme} />
                    ) : tab === "assets" ? (
                        <CanvasAssetsTab theme={theme} onAssetDragStart={onAssetDragStart} onAssetDragEnd={onAssetDragEnd} />
                    ) : (
                        <CanvasPromptsTab theme={theme} onInsert={onInsertAsset} />
                    )}
                </div>
                <button type="button" className="absolute inset-y-0 right-0 z-40 w-4 translate-x-1/2 cursor-col-resize" onPointerDown={startResize} aria-label="调整侧栏宽度" />
            </motion.aside>
        </motion.div>
    );
}

function CanvasNodesTab({ nodes, selectedNodeIds, onFocusNode, theme }: { nodes: CanvasNodeData[]; selectedNodeIds: Set<string>; onFocusNode: (nodeId: string) => void; theme: CanvasTheme }) {
    const [keyword, setKeyword] = useState("");
    const [typeFilter, setTypeFilter] = useState<string>("all");
    const [collapsedGroups, setCollapsedGroups] = useState<Set<string>>(new Set());
    const rowRefs = useRef<Record<string, HTMLButtonElement | null>>({});

    const filtered = useMemo(() => {
        const query = keyword.trim().toLowerCase();
        return nodes.filter((node) => {
            if (typeFilter !== "all" && node.type !== typeFilter) return false;
            return !query || [node.title, CANVAS_NODE_REGISTRY[node.type]?.label, extractNodeSearchableText(node)].filter(Boolean).join(" ").toLowerCase().includes(query);
        });
    }, [keyword, nodes, typeFilter]);
    const treeRows = useMemo(() => {
        const filteredIds = new Set(filtered.map((node) => node.id));
        const groups = new Set(nodes.filter((node) => node.type === CanvasNodeType.Group).map((node) => node.id));
        const children = new Map<string, CanvasNodeData[]>();
        filtered.forEach((node) => {
            const groupId = node.metadata?.groupId;
            if (groupId && groups.has(groupId)) children.set(groupId, [...(children.get(groupId) || []), node]);
        });
        return nodes.flatMap((node) => {
            if (node.metadata?.groupId && groups.has(node.metadata.groupId)) return [];
            if (node.type !== CanvasNodeType.Group) return filteredIds.has(node.id) ? [{ node, depth: 0, hasChildren: false }] : [];
            const groupChildren = children.get(node.id) || [];
            if (!filteredIds.has(node.id) && !groupChildren.length) return [];
            return [{ node, depth: 0, hasChildren: groupChildren.length > 0 }, ...(collapsedGroups.has(node.id) ? [] : groupChildren.map((child) => ({ node: child, depth: 1, hasChildren: false })))];
        });
    }, [collapsedGroups, filtered, nodes]);

    useEffect(() => {
        const selectedId = Array.from(selectedNodeIds)[0];
        if (selectedId) rowRefs.current[selectedId]?.scrollIntoView({ block: "nearest", behavior: "smooth" });
    }, [selectedNodeIds]);

    return (
        <div className="flex h-full flex-col">
            <div className="flex items-center gap-2 px-3 pb-2.5 pt-1">
                <span className="text-xs font-medium opacity-60">画布元素</span>
                <span className="text-xs opacity-35">{nodes.length}</span>
                <Select size="small" variant="borderless" className="w-auto" popupMatchSelectWidth={false} value={typeFilter} onChange={setTypeFilter} options={CANVAS_NODE_FILTER_OPTIONS} />
            </div>
            <div className="px-3 pb-2.5">
                <Input size="small" allowClear prefix={<Search className="size-3.5 text-zinc-400" />} placeholder="搜索节点" value={keyword} onChange={(event) => setKeyword(event.target.value)} />
            </div>
            <div className="hover-scrollbar min-h-0 flex-1 overflow-y-auto px-2 pb-3">
                {treeRows.length ? (
                    <div className="space-y-1.5">
                        {treeRows.map(({ node, depth, hasChildren }) => {
                            const active = selectedNodeIds.has(node.id);
                            return (
                                <div key={node.id} className={cn("relative flex items-center rounded-lg transition", depth && "ml-5", active ? "" : "hover:bg-black/5 dark:hover:bg-white/5")} style={active ? { background: theme.toolbar.activeBg } : undefined}>
                                    {depth ? <span className="pointer-events-none absolute -left-3 top-[calc(-50%-0.4rem)] h-[calc(100%+0.4rem)] w-3 rounded-bl-md border-b border-l opacity-45" style={{ borderColor: theme.node.stroke }} /> : null}
                                    {node.type === CanvasNodeType.Group && hasChildren ? (
                                        <button type="button" onClick={() => setCollapsedGroups((current) => (current.has(node.id) ? new Set([...current].filter((id) => id !== node.id)) : new Set(current).add(node.id)))} className="ml-1 grid size-6 shrink-0 place-items-center opacity-55 transition hover:opacity-100" aria-label={node.title}>
                                            <ChevronRight className={cn("size-3.5 transition-transform", !collapsedGroups.has(node.id) && "rotate-90")} />
                                        </button>
                                    ) : null}
                                    <button
                                        ref={(element) => {
                                            rowRefs.current[node.id] = element;
                                        }}
                                        type="button"
                                        onClick={() => onFocusNode(node.id)}
                                        className={cn("flex min-w-0 flex-1 items-center gap-3 py-2 pr-2 text-left", node.type === CanvasNodeType.Group && hasChildren ? "pl-0" : "pl-2")}
                                    >
                                        <CanvasNodeListThumbnail node={node} theme={theme} />
                                        <span className="min-w-0 flex-1 space-y-0.5">
                                            <span className="block truncate text-sm font-medium leading-snug">{node.title || CANVAS_NODE_REGISTRY[node.type]?.label || "未命名节点"}</span>
                                            <span className="block truncate text-xs leading-snug opacity-50">{node.type === CanvasNodeType.Text ? canvasNodePrompt(node) : CANVAS_NODE_REGISTRY[node.type]?.label || node.type}</span>
                                        </span>
                                        {node.metadata?.status && node.metadata.status !== "idle" ? <span className="size-1.5 shrink-0 rounded-full" style={{ background: STATUS_COLOR[node.metadata.status] || "transparent" }} /> : null}
                                    </button>
                                </div>
                            );
                        })}
                    </div>
                ) : (
                    <div className="pt-16 text-center text-sm opacity-40">{nodes.length ? "无匹配节点" : "画布暂无节点"}</div>
                )}
            </div>
        </div>
    );
}
