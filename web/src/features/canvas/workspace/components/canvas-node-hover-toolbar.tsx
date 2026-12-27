import { useEffect, useLayoutEffect, useMemo, useRef, useState, type ReactNode, type RefObject } from "react";
import { Dropdown, Modal, Segmented } from "antd";
import { canRetryGeneration, summarizeBatch } from "../../generation/domain/batch";
import { nodeMediaTools } from "@/features/canvas/editor/media-tools";
import { ChevronDown, Download, Image as ImageIcon, Images, Info, Layers, Maximize2, Music2, RefreshCw, Scissors, Settings2, Sparkles, Upload, Video, Wrench, AudioLines } from "lucide-react";

import { type CanvasColorTheme, canvasGlassFrostedSurface, CANVAS_GLASS_FROSTED_CLASS, canvasThemes } from "@/shared/lib/canvas-theme";
import { formatBytes, getDataUrlByteSize } from "@/shared/lib/image-utils";
import { useThemeStore } from "@/shared/stores/use-theme-store";
import { CanvasNodeType, type CanvasNodeData, type ViewportTransform } from "@/shared/types/canvas";
import type { VideoToolId } from "../../media/domain/video-tools";
import { isCanvasImageNodeType, isPanoramaNodeType } from "../utils/canvas-panorama";
import { canvasNodePrompt } from "../utils/canvas-resource-references";
import { groupImageToolbarSubmenuTools, IMAGE_TOOLS_SUBMENU_IDS, buildImageToolbarTools, type ImageNodeActionToolId, type ImageToolbarSubmenuTool } from "./canvas-image-toolbar-tools";
import { placeCanvasNodeToolbar, observeCanvasOverlayBounds, canvasNodePanelBounds, subscribeCanvasNodePanelBounds, type CanvasOverlayBounds, resolveCanvasToolbarLevel } from "@/features/canvas/lib/canvas-overlay-layout";
import { getCanvasLiveViewport, subscribeCanvasGraphicsViewportPreview } from "@/features/canvas/viewport/live";
import { useCanvasNodeResizeMotion } from "./canvas-node-resize-motion";
import { useCanvasOverlayLayer } from "./canvas-overlay-layer";
import { nodeToolAvailability, nodeToolCommand } from "./canvas-tool-commands";
import { CanvasNodeToolbarMoreMenu, type CanvasNodeMoreMenuHandlers, type CanvasNodeOverflowMenuItem } from "./canvas-node-more-menu";
import {
    generationEntryOnPrimaryToolbar,
    primaryToolbarDownload,
    primaryToolbarPreview,
    shouldShowGenerationToolbarButton,
} from "./canvas-node-toolbar-by-type";

type CanvasNodeHoverToolbarProps = {
    node: CanvasNodeData | null;
    nodes: CanvasNodeData[];
    viewport: ViewportTransform;
    containerRef?: RefObject<HTMLDivElement | null>;
    onKeep: (nodeId: string) => void;
    onLeave: () => void;
    onInfo: (node: CanvasNodeData) => void;
    onToggleDialog: (node: CanvasNodeData) => void;
    onOpenTextEditor: (node: CanvasNodeData) => void;
    onGenerateImage: (node: CanvasNodeData) => void;
    onUpload: (node: CanvasNodeData) => void;
    onExtractAudio: (node: CanvasNodeData) => void;
    onTrimAudio: (node: CanvasNodeData) => void;
    onSeparateAudio: (node: CanvasNodeData) => void;
    onDownload: (node: CanvasNodeData) => void;
    onSaveAsset: (node: CanvasNodeData) => void;
    onMaskEdit: (node: CanvasNodeData) => void;
    onTextEdit: (node: CanvasNodeData) => void;
    onLayerDecomposition: (node: CanvasNodeData) => void;
    onCrop: (node: CanvasNodeData) => void;
    onSplit: (node: CanvasNodeData) => void;
    onUpscale: (node: CanvasNodeData) => void;
    onAngle: (node: CanvasNodeData) => void;
    onViewImage: (node: CanvasNodeData) => void;
    onReversePrompt: (node: CanvasNodeData) => void;
    onRotateImage: (node: CanvasNodeData, direction: -1 | 0 | 1) => void;
    onRetry: (node: CanvasNodeData) => void;
    onToggleFreeResize: (node: CanvasNodeData) => void;
    onToggleLock: (node: CanvasNodeData) => void;
    onDelete: (node: CanvasNodeData) => void;
    videoToolReasons?: Partial<Record<VideoToolId, string>>;
    onExtractVideoFrames?: (node: CanvasNodeData) => void;
    onTrimVideoSegment?: (node: CanvasNodeData) => void;
    onEnhanceVideo?: (node: CanvasNodeData) => void;
    onDepthVideo?: (node: CanvasNodeData) => void;
    onDownloadSubtitles?: (node: CanvasNodeData) => void;
    onOpenMediaVersions?: (node: CanvasNodeData) => void;
    imageToolReasons?: Partial<Record<ImageNodeActionToolId, string>>;
    /** 仅测试或临时回滚浮动条时使用。 */
    enabled?: boolean;
};

type ToolbarTool = {
    id: string;
    title: string;
    label: string;
    icon: ReactNode;
    onClick: () => void;
    active?: boolean;
    danger?: boolean;
    disabled?: boolean;
    disabledReason?: string;
};

type HoverToolbarView = ToolbarTool & {
    command?: ReturnType<typeof nodeToolCommand>;
    availability?: ReturnType<typeof nodeToolAvailability>;
};

const NODE_TIER1_HIDDEN = new Set([
    "reversePrompt", "maskEdit", "textEdit", "layerDecomposition", "upscale", "angle",
    "extractAudio", "separateAudio", "trimAudio", "editText", "generateImage",
    "enhanceVideo", "depthVideo", "downloadSubtitles", "saveAsset", "download", "preview",
    "uploadImage", "uploadVideo", "uploadAudio",
]);
const NODE_TIER2_HIDDEN = new Set([...NODE_TIER1_HIDDEN, "extractFrames", "trimVideo", "retry", "failures", "config"]);

/** 节点次要操作收敛到工具条末端三点菜单。 */
const CANVAS_FLOATING_NODE_TOOLBAR_ENABLED = true;

const NODE_MORE_MENU_PRIMARY_IDS = new Set([
    "reversePrompt", "replace", "config", "info", "lock", "delete", "saveAsset", "downloadSubtitles",
]);
const NODE_LOCKED_TOOLBAR_ALLOW = new Set(["download", "preview", "view", "failures"]);
const NODE_LOCKED_REASON = "节点已锁定，请先解锁";

function applyNodeLockToToolbarTool(tool: ToolbarTool, blocked: boolean): ToolbarTool {
    if (!blocked || NODE_LOCKED_TOOLBAR_ALLOW.has(tool.id) || tool.disabled) return tool;
    return { ...tool, disabled: true, disabledReason: NODE_LOCKED_REASON };
}

export function CanvasNodeHoverToolbar({
    node,
    nodes,
    containerRef,
    enabled = CANVAS_FLOATING_NODE_TOOLBAR_ENABLED,
    onKeep,
    onLeave,
    onInfo,
    onToggleDialog,
    onOpenTextEditor,
    onGenerateImage,
    onUpload,
    onExtractAudio,
    onTrimAudio,
    onSeparateAudio,
    onDownload,
    onSaveAsset,
    onMaskEdit,
    onTextEdit,
    onLayerDecomposition,
    onCrop,
    onSplit,
    onUpscale,
    onAngle,
    onViewImage,
    onReversePrompt,
    onRotateImage,
    onRetry,
    onToggleFreeResize,
    onToggleLock,
    onDelete,
    videoToolReasons = {},
    onExtractVideoFrames,
    onTrimVideoSegment,
    onEnhanceVideo,
    onDepthVideo,
    onDownloadSubtitles,
    onOpenMediaVersions,
    imageToolReasons = {},
}: CanvasNodeHoverToolbarProps) {
    const isPanorama = isPanoramaNodeType(node?.type);
    const colorTheme = useThemeStore((state) => state.theme);
    const toolbarRef = useRef<HTMLDivElement>(null);
    const overlayLayer = useCanvasOverlayLayer("node-hover-toolbar");
    const resizeMotion = useCanvasNodeResizeMotion();
    const [layoutLevel, setLayoutLevel] = useState(0);
    const widthCacheRef = useRef<Record<string, number>>({});
    const allToolIdsRef = useRef<string[]>([]);

    useLayoutEffect(() => {
        const container = containerRef?.current;
        const element = toolbarRef.current;
        if (!container || !element || !node) return;
        let bounds: CanvasOverlayBounds;
        let size: { width: number; height: number };
        let liveViewport = getCanvasLiveViewport(container);
        let queued = false;
        let disposed = false;
        const update = () => {
            const visualNode = resizeMotion?.resolveNode(node) ?? node;
            const { left, top } = placeCanvasNodeToolbar(visualNode, liveViewport, bounds, size, canvasNodePanelBounds(container));
            element.style.transform = `translate3d(${left}px, ${top}px, 0)`;
        };
        const computeLevel = () => {
            const available = bounds ? Math.max(120, bounds.right - bounds.left - 12) : Math.max(120, window.innerWidth - 32);
            element.querySelectorAll<HTMLElement>("[data-hover-toolbar-item]").forEach((item) => {
                const id = item.dataset.hoverToolbarItem;
                if (id) widthCacheRef.current[id] = Math.max(item.getBoundingClientRect().width, widthCacheRef.current[id] || 0);
            });
            const activeIds = allToolIdsRef.current;
            if (!activeIds.length) return;
            const widthForLevel = (hidden: Set<string>) => {
                const visible = activeIds.filter((id) => !hidden.has(id));
                const itemWidth = visible.reduce((sum, id) => sum + (widthCacheRef.current[id] || (id === "tools" ? 64 : id === "more" ? 34 : 74)) + 3, 0);
                const moreWidth = activeIds.some((id) => hidden.has(id)) ? 38 : 0;
                return itemWidth + moreWidth + 16;
            };
            const tierWidths = [widthForLevel(new Set()), widthForLevel(NODE_TIER1_HIDDEN), widthForLevel(NODE_TIER2_HIDDEN)];
            setLayoutLevel((current) => {
                const next = resolveCanvasToolbarLevel(available, tierWidths, current);
                return next === current ? current : next;
            });
        };
        // 同一帧内面板和工具条的订阅顺序不固定，待面板发布最新边界后再定位。
        const schedule = () => {
            if (queued || disposed) return;
            queued = true;
            queueMicrotask(() => {
                queued = false;
                if (!disposed) update();
            });
        };
        const stopBounds = observeCanvasOverlayBounds(container, (next) => {
            const width = next.right - next.left;
            if (!bounds || width !== bounds.right - bounds.left) element.style.maxWidth = `${width}px`;
            bounds = next;
            computeLevel();
            schedule();
        });
        size = element.getBoundingClientRect();
        computeLevel();
        update();
        const observer = new ResizeObserver(([entry]) => {
            size = entry.contentRect;
            computeLevel();
            schedule();
        });
        observer.observe(element);
        window.addEventListener("resize", computeLevel);
        const stopPanels = subscribeCanvasNodePanelBounds(container, schedule);
        const stopViewport = subscribeCanvasGraphicsViewportPreview(container, (next) => {
            liveViewport = next;
            schedule();
        });
        const stopResize = resizeMotion?.subscribeNode(node.id, schedule);
        return () => {
            disposed = true;
            window.removeEventListener("resize", computeLevel);
            observer.disconnect();
            stopBounds();
            stopPanels();
            stopViewport();
            stopResize?.();
        };
    }, [containerRef, node, resizeMotion]);

    if (!node) return null;
    if (!enabled) return null;
    const isImage = isCanvasImageNodeType(node.type);
    const isVideo = node.type === CanvasNodeType.Video;
    const isAudio = node.type === CanvasNodeType.Audio;
    const { hasSource } = nodeMediaTools(node);
    const nodeLocked = Boolean(node.metadata?.locked);
    const mutatingBlocked = nodeLocked || Boolean(node.metadata?.fileUpload);
    const hasImage = isImage && hasSource;
    const hasVideo = isVideo && hasSource;
    const hasAudio = isAudio && hasSource;
    const isText = node.type === CanvasNodeType.Text;
    const editableText = isText && node.metadata?.workflowKind !== "character";
    const isConfig = node.type === CanvasNodeType.Config;
    const showGenerationToolbarEntry = shouldShowGenerationToolbarButton(node);
    const batch = node.metadata?.isBatchRoot ? summarizeBatch(node, nodes) : undefined;
    const canRetry = batch ? batch.retryable.length > 0 : node.metadata?.status === "error" && canRetryGeneration(node);
    const imageToolsSubmenuIdSet = new Set<string>(IMAGE_TOOLS_SUBMENU_IDS);
    const imageTools = buildImageToolbarTools(node, { onUpload, onToggleFreeResize, onMaskEdit, onTextEdit, onLayerDecomposition, onCrop, onSplit, onUpscale, onAngle, onViewImage, onReversePrompt, onRotateImage, imageToolReasons }).filter((tool) => !isPanorama || (tool.id !== "replace" && tool.id !== "rotateClockwise" && tool.id !== "rotateCounterclockwise" && tool.id !== "restoreImageOrientation"));
    const imageToolsSubmenu = imageTools.filter((tool) => imageToolsSubmenuIdSet.has(tool.id));
    const imageToolsPrimary = imageTools.filter((tool) => !imageToolsSubmenuIdSet.has(tool.id) && !NODE_MORE_MENU_PRIMARY_IDS.has(tool.id));

    const videoTools: ToolbarTool[] = isVideo ? [
        ...(onExtractVideoFrames ? [{ id: "extractFrames", title: videoToolReasons.frames || "提取一个或多个视频画面", label: "提取画面", icon: <Images className="size-4" />, onClick: () => onExtractVideoFrames(node), disabled: Boolean(videoToolReasons.frames), disabledReason: videoToolReasons.frames }] : []),
        ...(onTrimVideoSegment ? [{ id: "trimVideo", title: videoToolReasons.segment || "选择用于生成的参考片段", label: "参考片段", icon: <Scissors className="size-4" />, onClick: () => onTrimVideoSegment(node), disabled: Boolean(videoToolReasons.segment), disabledReason: videoToolReasons.segment }] : []),
        ...(onEnhanceVideo ? [{ id: "enhanceVideo", title: videoToolReasons.enhance || "画质增强：提升视频分辨率与细节，生成新视频节点", label: "画质增强", icon: <Sparkles className="size-4" />, onClick: () => onEnhanceVideo(node), disabled: Boolean(videoToolReasons.enhance), disabledReason: videoToolReasons.enhance }] : []),
        ...(onDepthVideo ? [{ id: "depthVideo", title: videoToolReasons.depth || "生成逐帧相对深度视频，用于动作与运镜参考", label: "相对深度", icon: <Layers className="size-4" />, onClick: () => onDepthVideo(node), disabled: Boolean(videoToolReasons.depth), disabledReason: videoToolReasons.depth }] : []),
    ] : [];
    const nodeToolbarTools: ToolbarTool[] = [
        ...(batch?.failed ? [{ id: "failures", title: `共 ${batch.total} 项，失败 ${batch.failed} 项，可重试 ${batch.retryable.length} 项`, label: `失败 ${batch.failed}/${batch.total}`, icon: <Info />, onClick: () => onInfo(node) }] : []),
        ...(canRetry ? [{ id: "retry", title: batch ? `仅重试 ${batch.retryable.length} 个失败项` : "重新生成", label: batch ? "仅重试失败项" : "重试", icon: <RefreshCw />, onClick: () => onRetry(node) }] : []),
        ...(hasImage ? imageToolsPrimary : []),
        ...(hasVideo ? [{ id: "extractAudio", title: "分离音频", label: "分离音频", icon: <Music2 />, onClick: () => onExtractAudio(node) }] : []),
        ...(hasAudio ? [{ id: "separateAudio", title: "在本机分离人声和伴奏，保留原音频", label: "人声 / 伴奏", icon: <AudioLines />, onClick: () => onSeparateAudio(node) }] : []),
        ...(hasAudio ? [{ id: "trimAudio", title: "截取音频", label: "截取", icon: <Scissors />, onClick: () => onTrimAudio(node) }] : []),
        ...(editableText ? [{ id: "editText", title: "放大编辑文本", label: "放大编辑", icon: <Maximize2 />, onClick: () => onOpenTextEditor(node) }] : []),
        ...(editableText ? [{ id: "generateImage", title: "用文本生图", label: "生图", icon: <ImageIcon />, onClick: () => onGenerateImage(node) }] : []),
        ...(showGenerationToolbarEntry ? [{
            id: "config",
            title: isText ? "调用文本模型生成内容" : isConfig ? "生成配置" : "生成设置",
            label: isText ? "文本生成" : isConfig ? "生成配置" : "生成设置",
            icon: <Settings2 />,
            onClick: () => onToggleDialog(node),
        }] : []),
        ...(isImage && !isPanorama && !hasImage ? [{ id: "uploadImage", title: "上传图片", label: "上传图片", icon: <Upload />, onClick: () => onUpload(node) }] : []),
        ...(isVideo && !hasVideo ? [{ id: "uploadVideo", title: "上传视频", label: "上传视频", icon: <Video />, onClick: () => onUpload(node) }] : []),
        ...(isAudio && !hasAudio ? [{ id: "uploadAudio", title: "上传音频", label: "上传音频", icon: <Music2 />, onClick: () => onUpload(node) }] : []),
    ].filter((tool) => {
        if (generationEntryOnPrimaryToolbar(node) && tool.id === "config") return true;
        return !NODE_MORE_MENU_PRIMARY_IDS.has(tool.id);
    });
    const baseToolbarTools: ToolbarTool[] = [
        ...(primaryToolbarDownload(node) ? [{ id: "download", title: hasAudio ? "下载音频" : hasVideo ? "下载视频" : "下载图片", label: "下载", icon: <Download />, onClick: () => onDownload(node) }] : []),
        ...(primaryToolbarPreview(node) ? [{ id: "preview", title: "全屏预览", label: "预览", icon: <Maximize2 />, onClick: () => onViewImage(node) }] : []),
    ];

    const nodeMoreMenuHandlers: CanvasNodeMoreMenuHandlers = {
        onInfo,
        onToggleLock,
        onToggleFreeResize,
        onReversePrompt,
        onReplaceMedia: onUpload,
        onSaveAsset,
        onDelete,
        onGenerationSettings: onToggleDialog,
        onOpenMediaVersions,
        onDownloadSubtitles,
    };

    const withCommand = (tool: ToolbarTool): HoverToolbarView => ({
        ...tool,
        command: nodeToolCommand(tool.id, tool.label, tool.title),
        availability: nodeToolAvailability({ disabledReason: tool.disabled ? tool.disabledReason || tool.title : undefined, canOpen: Boolean(tool.disabledReason) }),
    });
    const lockToolbarTool = (tool: ToolbarTool) => withCommand(applyNodeLockToToolbarTool(tool, mutatingBlocked));
    const videoToolViews = videoTools.map(lockToolbarTool);
    const nodeToolViews = nodeToolbarTools.map(lockToolbarTool);
    const baseToolViews = baseToolbarTools.map(withCommand);
    const imageToolsSubmenuLocked = imageToolsSubmenu.map((item) =>
        mutatingBlocked && item.id !== "view"
            ? { ...item, disabled: true, disabledReason: item.disabledReason || NODE_LOCKED_REASON }
            : item,
    );
    const orderedToolViews = [...videoToolViews, ...nodeToolViews, ...baseToolViews];
    const hasImageToolsMenu = hasImage && imageToolsSubmenu.length > 0;
    allToolIdsRef.current = [...orderedToolViews.map((tool) => tool.id), ...(hasImageToolsMenu ? ["tools"] : []), "more"];
    const hiddenIds = layoutLevel >= 2 ? NODE_TIER2_HIDDEN : layoutLevel === 1 ? NODE_TIER1_HIDDEN : new Set<string>();
    const visibleVideoTools = videoToolViews.filter((tool) => !hiddenIds.has(tool.id));
    const visibleNodeTools = nodeToolViews.filter((tool) => !hiddenIds.has(tool.id));
    const visibleBaseTools = baseToolViews.filter((tool) => !hiddenIds.has(tool.id));
    const hiddenTools = orderedToolViews.filter((tool) => hiddenIds.has(tool.id));
    // 窄宽度折叠出的主工具统一并入末端唯一三点菜单，避免并排渲染两个三点按钮。
    const overflowMoreItems: CanvasNodeOverflowMenuItem[] = hiddenTools.map((tool) => {
        const blocked = !(tool.availability?.canExecute ?? !tool.disabled);
        return {
            key: `overflow:${tool.id}`,
            label: tool.label,
            title: blocked ? tool.availability?.disabledReason || tool.title : tool.command?.presentation.tooltip || tool.title,
            icon: tool.icon,
            onClick: tool.onClick,
            checked: tool.active,
            danger: tool.danger,
            disabled: blocked,
        };
    });

    return (
        <div
            ref={toolbarRef}
            data-canvas-node-toolbar
            data-toolbar-level={layoutLevel}
            className="canvas-node-hover-toolbar absolute w-max -translate-x-1/2 -translate-y-full"
            style={{ left: 0, top: 0, zIndex: overlayLayer.zIndex }}
            onPointerDownCapture={overlayLayer.activate}
            onMouseEnter={() => onKeep(node.id)}
            onMouseLeave={() => onLeave()}
            onMouseDown={(event) => event.stopPropagation()}
            onPointerDown={(event) => event.stopPropagation()}
        >
            <div
                key={node.id}
                className={`canvas-node-toolbar-surface flex flex-wrap items-center justify-center gap-0.5 rounded-xl border p-1 text-[13px] leading-none ${CANVAS_GLASS_FROSTED_CLASS}`}
                style={canvasGlassFrostedSurface(colorTheme)}
            >
                {visibleVideoTools.map((tool) => <ToolbarAction key={tool.id} {...tool} />)}
                {visibleNodeTools.map((tool) => <ToolbarAction key={tool.id} {...tool} />)}
                {hasImageToolsMenu ? (
                    <ToolbarToolsMenu items={imageToolsSubmenuLocked} colorTheme={colorTheme} onOpen={() => onKeep(node.id)} />
                ) : null}
                {visibleBaseTools.map((tool) => <ToolbarAction key={tool.id} {...tool} />)}
                <CanvasNodeToolbarMoreMenu node={node} handlers={nodeMoreMenuHandlers} overflowItems={overflowMoreItems} colorTheme={colorTheme} onOpen={() => onKeep(node.id)} />
            </div>
        </div>
    );
}

export function CanvasNodeInfoModal({ node, open, onClose }: { node: CanvasNodeData | null; open: boolean; onClose: () => void }) {
    const theme = canvasThemes[useThemeStore((state) => state.theme)];
    const [view, setView] = useState<"info" | "json">("info");
    const imageBytes = isCanvasImageNodeType(node?.type) && node?.metadata?.content ? getDataUrlByteSize(node.metadata.content) : 0;
    const batchCount = isCanvasImageNodeType(node?.type) ? node?.metadata?.batchChildIds?.length || 0 : 0;
    const json = useMemo(() => {
        if (!node) return "";
        return JSON.stringify(
            node,
            (key, value) => {
                if (key === "panoramaFinalPrompt") return undefined;
                if (key === "content" && typeof value === "string" && value.startsWith("data:image/")) {
                    return "[base64 image]";
                }
                return value;
            },
            2,
        );
    }, [node]);

    useEffect(() => {
        if (open) setView("info");
    }, [node?.id, open]);

    const title = (
        <div className="flex items-center justify-between gap-4 pr-12">
            <span>节点信息</span>
            <Segmented
                size="small"
                value={view}
                onChange={(value) => setView(value as "info" | "json")}
                options={[
                    { label: "信息", value: "info" },
                    { label: "JSON", value: "json" },
                ]}
            />
        </div>
    );

    return (
        <Modal className="canvas-node-info-modal" title={title} open={open && Boolean(node)} centered footer={null} onCancel={onClose}>
            {node ? (
                <div className="h-[56vh] min-h-[360px] text-sm">
                    {view === "info" ? (
                        <div className="h-full space-y-3 overflow-auto pr-1">
                            <InfoRow label="ID" value={node.id} />
                            <InfoRow label="名称" value={node.title || "未命名节点"} />
                            <InfoRow label="类型" value={node.type === CanvasNodeType.Text ? "文本" : node.type === CanvasNodeType.Image ? "图片" : node.type === CanvasNodeType.Panorama ? "全景图" : node.type === CanvasNodeType.Video ? "视频" : node.type === CanvasNodeType.Audio ? "音频" : node.type === CanvasNodeType.Director ? "导演台" : node.type === CanvasNodeType.Group ? "组" : "生成配置"} />
                            <InfoRow label="尺寸" value={`${Math.round(node.width)} x ${Math.round(node.height)}`} />
                            <InfoRow label="位置" value={`${Math.round(node.position.x)}, ${Math.round(node.position.y)}`} />
                            <InfoRow label="状态" value={node.metadata?.status || "idle"} />
                            {batchCount > 1 ? <InfoRow label="图片组" value={`${batchCount} 张`} /> : null}
                            {(isPanoramaNodeType(node.type) ? node.metadata?.panoramaSourcePrompt : canvasNodePrompt(node)) ? <InfoRow label="提示词" value={isPanoramaNodeType(node.type) ? node.metadata?.panoramaSourcePrompt : canvasNodePrompt(node)} /> : null}
                            {imageBytes ? <InfoRow label="图片大小" value={formatBytes(imageBytes)} /> : null}
                            {node.metadata?.errorDetails ? (
                                <div className="rounded-lg border p-3 text-destructive" style={{ borderColor: theme.node.stroke }}>
                                    {node.metadata.errorDetails}
                                </div>
                            ) : null}
                        </div>
                    ) : (
                        <pre className="h-full overflow-auto rounded-lg border p-3 text-xs leading-5" style={{ background: theme.node.fill, borderColor: theme.node.stroke, color: theme.node.text }}>
                            {json}
                        </pre>
                    )}
                </div>
            ) : null}
        </Modal>
    );
}

const toolbarButtonClass = "inline-flex h-8 items-center gap-1.5 rounded-lg px-2 text-[13px] transition-colors duration-150 hover:bg-(--canvas-tool-hover) aria-expanded:bg-(--canvas-tool-hover) aria-pressed:bg-(--canvas-tool-hover) focus-visible:outline focus-visible:outline-1 focus-visible:-outline-offset-1 motion-reduce:transition-none [.no-motion_&]:transition-none [&_svg]:size-4 [&_svg]:shrink-0 [&_svg]:stroke-[1.75]";

function ToolbarToolsMenu({ items, colorTheme, onOpen }: {
    items: ImageToolbarSubmenuTool[];
    colorTheme: CanvasColorTheme;
    onOpen: () => void;
}) {
    const [open, setOpen] = useState(false);
    const panelTheme = canvasThemes[colorTheme];
    const groupedItems = groupImageToolbarSubmenuTools(items);

    return (
        <Dropdown
            trigger={["click"]}
            placement="top"
            open={open}
            onOpenChange={(nextOpen) => {
                setOpen(nextOpen);
                if (nextOpen) onOpen();
            }}
            popupRender={() => (
                <div
                    className={`canvas-node-tools-menu grid w-[340px] max-w-[calc(100vw-24px)] grid-cols-2 gap-x-3 gap-y-3 rounded-xl border p-2.5 ${CANVAS_GLASS_FROSTED_CLASS}`}
                    style={canvasGlassFrostedSurface(colorTheme)}
                    onMouseDown={(event) => event.stopPropagation()}
                    onPointerDown={(event) => event.stopPropagation()}
                >
                    {groupedItems.map((group) => (
                        <div key={group.label} className="flex min-w-0 flex-col gap-0.5">
                            <div className="px-2 text-xs leading-5" style={{ color: panelTheme.node.muted }}>
                                {group.label}
                            </div>
                            {group.items.map((item) => (
                                <button
                                    key={item.id}
                                    type="button"
                                    className={`${toolbarButtonClass} w-full min-w-0 text-left disabled:cursor-not-allowed disabled:opacity-40`}
                                    aria-pressed={item.active}
                                    title={item.disabled ? item.disabledReason || item.title : item.title}
                                    disabled={item.disabled}
                                    onClick={() => {
                                        if (item.disabled) return;
                                        setOpen(false);
                                        item.onClick();
                                    }}
                                >
                                    {item.icon}
                                    <span className="truncate">{item.label}</span>
                                </button>
                            ))}
                        </div>
                    ))}
                </div>
            )}
        >
            <button
                type="button"
                data-hover-toolbar-item="tools"
                className={`${toolbarButtonClass} shrink-0 whitespace-nowrap`}
                aria-expanded={open}
                title="比例、裁剪、切图、放大、旋转与查看大图"
                onClick={(event) => event.stopPropagation()}
            >
                <Wrench aria-hidden="true" />
                工具
                <ChevronDown className={`opacity-60 transition-transform duration-150 motion-reduce:transition-none [.no-motion_&]:transition-none ${open ? "rotate-180" : ""}`} aria-hidden="true" />
            </button>
        </Dropdown>
    );
}

function ToolbarAction({ id, title, label, icon, onClick, active, danger, disabled = false, disabledReason, command, availability }: ToolbarTool & {
    command?: ReturnType<typeof nodeToolCommand>;
    availability?: ReturnType<typeof nodeToolAvailability>;
}) {
    if (availability && !availability.visible) return null;
    const blocked = disabled || availability?.canExecute === false;
    return (
        <button
            type="button"
            data-hover-toolbar-item={id}
            data-command-id={command?.definition.id}
            data-command-group={command?.layout.group}
            data-command-available={availability?.canExecute === false ? "false" : "true"}
            className={`${toolbarButtonClass} shrink-0 whitespace-nowrap ${id === "info" ? "not-first:ml-1.5" : ""} ${danger ? "hover:text-destructive focus-visible:text-destructive" : ""} disabled:cursor-not-allowed disabled:opacity-40`}
            onClick={blocked ? undefined : onClick}
            disabled={blocked}
            aria-label={title}
            aria-pressed={active}
            title={blocked ? disabledReason || title : title}
        >
            {icon}
            {label}
        </button>
    );
}

function InfoRow({ label, value }: { label: string; value: ReactNode }) {
    return (
        <div className="grid grid-cols-[72px_minmax(0,1fr)] gap-3">
            <span className="opacity-50">{label}</span>
            <span className="min-w-0 whitespace-pre-wrap break-words">{value}</span>
        </div>
    );
}