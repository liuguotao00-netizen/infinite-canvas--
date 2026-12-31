import { useEffect, useLayoutEffect, useMemo, useRef, useState, type ReactNode, type RefObject } from "react";
import { Dropdown, Modal, Segmented } from "antd";
import { canRetryGeneration, summarizeBatch } from "../../generation/domain/batch";
import { nodeMediaTools } from "@/features/canvas/editor/media-tools";
import { CANVAS_NODE_REGISTRY } from "@/features/canvas/editor/node-registry";
import { BookmarkPlus, Camera, ChevronDown, ChevronRight, Download, FastForward, Image as ImageIcon, Images, Info, Layers, Maximize2, Music2, Pencil, RefreshCw, Scissors, Settings2, SlidersHorizontal, Sparkles, Upload, Video, Volume2, Wrench, AudioLines } from "lucide-react";

import { type CanvasColorTheme, canvasGlassFrostedSurface, CANVAS_GLASS_FROSTED_CLASS, canvasThemes } from "@/shared/lib/canvas-theme";
import { formatBytes, getDataUrlByteSize } from "@/shared/lib/image-utils";
import { useThemeStore } from "@/shared/stores/use-theme-store";
import { CanvasNodeType, type CanvasNodeData, type ViewportTransform } from "@/shared/types/canvas";
import type { GridSplitSize } from "../../media/domain/grid-split";
import type { VideoToolId } from "../../media/domain/video-tools";
import { isCanvasImageNodeType, isPanoramaNodeType } from "../utils/canvas-panorama";
import { canvasNodePrompt } from "../utils/canvas-resource-references";
import { CanvasGridSplitPicker } from "./canvas-grid-split-picker";
import {
    buildImageToolbarTools,
    groupImageToolbarAdjustTools,
    groupImageToolbarAngleTools,
    groupImageToolbarSubmenuTools,
    IMAGE_ADJUST_SUBMENU_IDS,
    IMAGE_ANGLE_SUBMENU_IDS,
    IMAGE_TOOLS_SUBMENU_IDS,
    type ImageNodeActionToolId,
    type ImageToolbarSubmenuTool,
} from "./canvas-image-toolbar-tools";
import { placeCanvasNodeToolbar, observeCanvasOverlayBounds, type CanvasOverlayBounds } from "@/features/canvas/lib/canvas-overlay-layout";
import { getCanvasLiveViewport, subscribeCanvasGraphicsViewportPreview, subscribeCanvasNodeDragPreview } from "@/features/canvas/viewport/live";
import { useCanvasNodeResizeMotion } from "./canvas-node-resize-motion";
import { useCanvasOverlayLayer } from "./canvas-overlay-layer";
import { nodeToolAvailability, nodeToolCommand } from "./canvas-tool-commands";
import { CanvasNodeToolbarMoreMenu, type CanvasNodeMoreMenuHandlers, type CanvasNodeOverflowMenuItem } from "./canvas-node-more-menu";
import {
    generationEntryOnPrimaryToolbar,
    isAnchorCardNode,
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
    onGenerateAudio?: (node: CanvasNodeData) => void;
    onUpload: (node: CanvasNodeData) => void;
    onExtractAudio: (node: CanvasNodeData) => void;
    onTrimAudio: (node: CanvasNodeData) => void;
    onSeparateAudio: (node: CanvasNodeData) => void;
    onDownload: (node: CanvasNodeData) => void;
    onSaveAsset: (node: CanvasNodeData) => void;
    onRegionEdit: (node: CanvasNodeData) => void;
    onTextEdit: (node: CanvasNodeData) => void;
    onAnnotation: (node: CanvasNodeData) => void;
    onAnnotationEdit: (node: CanvasNodeData) => void;
    onSketchBoard?: (node: CanvasNodeData) => void;
    onCompareSource?: (node: CanvasNodeData) => void;
    onRemoveBackground?: (node: CanvasNodeData) => void;
    onLayerDecomposition: (node: CanvasNodeData) => void;
    onCrop: (node: CanvasNodeData) => void;
    onOutpaint?: (node: CanvasNodeData) => void;
    onSplit: (node: CanvasNodeData) => void;
    onQuickSplit?: (node: CanvasNodeData, params: GridSplitSize) => void;
    onUpscale: (node: CanvasNodeData) => void;
    onAngle: (node: CanvasNodeData) => void;
    onPanorama?: (node: CanvasNodeData) => void;
    onLighting: (node: CanvasNodeData) => void;
    onEmotion?: (node: CanvasNodeData) => void;
    onPortraitTexture?: (node: CanvasNodeData) => void;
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
    onExtendVideo?: (node: CanvasNodeData) => void;
    onExtractVideoAudioSample?: (node: CanvasNodeData) => void;
    onEnhanceVideo?: (node: CanvasNodeData) => void;
    onDepthVideo?: (node: CanvasNodeData) => void;
    onDownloadSubtitles?: (node: CanvasNodeData) => void;
    onOpenMediaVersions?: (node: CanvasNodeData) => void;
    onEditAnchorCard?: (node: CanvasNodeData) => void;
    onUploadAnchorCardImage?: (node: CanvasNodeData) => void;
    onSaveAnchorCardToLibrary?: (node: CanvasNodeData) => void;
    onSyncAnchorCardFromLibrary?: (node: CanvasNodeData) => void;
    onConvertImageToCharacterCard?: (node: CanvasNodeData) => void;
    onConvertImageToProductCard?: (node: CanvasNodeData) => void;
    imageToolReasons?: Partial<Record<ImageNodeActionToolId, string>>;
    /** 仅测试或临时回滚浮动条时使用。 */
    enabled?: boolean;
};

type CanvasToolbarToolPriority = "primary" | "secondary" | "overflow";

type ToolbarTool = {
    id: string;
    title: string;
    label: string;
    icon: ReactNode;
    onClick: () => void;
    priority?: CanvasToolbarToolPriority;
    active?: boolean;
    danger?: boolean;
    disabled?: boolean;
    disabledReason?: string;
};

type HoverToolbarView = ToolbarTool & {
    priority: CanvasToolbarToolPriority;
    command?: ReturnType<typeof nodeToolCommand>;
    availability?: ReturnType<typeof nodeToolAvailability>;
};

const SECONDARY_PRIORITY_TOOL_IDS = new Set([
    "reversePrompt", "regionEdit", "annotationEdit", "textEdit", "layerDecomposition", "upscale", "angle", "lighting",
    "extractAudio", "separateAudio", "trimAudio", "editText", "generateImage", "generateAudio",
    "enhance", "depth", "subtitles", "saveAsset", "download", "preview",
    "uploadImage", "uploadVideo", "uploadAudio",
]);

/** 解析工具按钮的展示优先级：显式 priority 优先，否则按高频核心/次要工具归类。 */
export function resolveToolbarToolPriority(id: string, explicit?: CanvasToolbarToolPriority): CanvasToolbarToolPriority {
    if (explicit) return explicit;
    return SECONDARY_PRIORITY_TOOL_IDS.has(id) ? "secondary" : "primary";
}

/**
 * 悬浮工具条的有效宽度预算以画布容器安全区为准，不按单个节点屏幕宽度裁切，
 * 避免正常桌面视口或缩小画布时将常用主工具过早折叠进末端 ⋯ 菜单。
 */
export function resolveHoverToolbarEffectiveBudget(containerAvailable: number): number {
    return Math.max(120, Math.floor(containerAvailable));
}

type HoverToolbarMeasureMeta = {
    id: string;
    label: string;
    priority: CanvasToolbarToolPriority;
};

const TOOLBAR_EXPAND_HYSTERESIS_PX = 16;
const MAX_TOOLBAR_WIDTH_CACHE_BUCKETS = 32;

/** 构建测量宽度缓存隔离签名（按节点类型 + 可见工具集合与文案隔离，避免跨节点缓存污染）。 */
export function buildHoverToolbarCacheKey(nodeType: CanvasNodeType, tools: readonly HoverToolbarMeasureMeta[]): string {
    return `${nodeType}|${tools.map((item) => `${item.id}:${item.label}:${item.priority}`).join(",")}`;
}

function estimateHoverToolbarItemWidth(id: string, widthCache: Readonly<Record<string, number>>): number {
    return widthCache[id] || (id === "tools" || id === "angleMenu" ? 64 : id === "more" ? 34 : 74);
}

/**
 * 按容器安全区宽度与优先级渐进计算需要折叠进末端 ⋯ 菜单的工具 ID：
 * - 显式 priority === "overflow" 始终收进 ⋯；
 * - 空间不足时优先从 secondary 最右侧逐个溢出，仅当全部 secondary 收完仍超宽时才逐个折叠 primary；
 * - 展开保留 16px 迟滞，避免临界宽度反复跳变；末端唯一 ⋯ 与「工具」常驻外层。
 */
export function resolveHoverToolbarOverflow(
    activeTools: readonly Pick<HoverToolbarMeasureMeta, "id" | "priority">[],
    widthCache: Readonly<Record<string, number>>,
    availableWidth: number,
    currentCollapsedIds: ReadonlySet<string> = new Set(),
): { collapsedIds: string[]; layoutLevel: 0 | 1 | 2 } {
    const fixedOverflowIds: string[] = [];
    const secondaryIds: string[] = [];
    const primaryIds: string[] = [];
    for (const item of activeTools) {
        if (item.id === "more" || item.id === "tools" || item.id === "angleMenu") continue;
        if (item.priority === "overflow") {
            fixedOverflowIds.push(item.id);
        } else if (item.priority === "secondary") {
            secondaryIds.push(item.id);
        } else {
            primaryIds.push(item.id);
        }
    }
    const evictionOrder = [...secondaryIds.reverse(), ...primaryIds.reverse()];
    const fixedOverflowSet = new Set(fixedOverflowIds);

    const widthForEvictedCount = (count: number) => {
        const evicted = new Set(evictionOrder.slice(0, count));
        let sum = 16;
        for (const item of activeTools) {
            if (fixedOverflowSet.has(item.id) || evicted.has(item.id)) continue;
            sum += estimateHoverToolbarItemWidth(item.id, widthCache) + 3;
        }
        return sum;
    };

    let currentCount = 0;
    for (const id of evictionOrder) {
        if (currentCollapsedIds.has(id)) currentCount += 1;
    }
    let nextCount = currentCount;
    while (nextCount < evictionOrder.length && widthForEvictedCount(nextCount) > availableWidth) {
        nextCount += 1;
    }
    while (nextCount > 0 && widthForEvictedCount(nextCount - 1) + TOOLBAR_EXPAND_HYSTERESIS_PX <= availableWidth) {
        nextCount -= 1;
    }

    const evictedSlice = evictionOrder.slice(0, nextCount);
    const collapsedIds = [...fixedOverflowIds, ...evictedSlice];
    const layoutLevel: 0 | 1 | 2 = nextCount === 0 ? 0 : nextCount > secondaryIds.length ? 2 : 1;
    return { collapsedIds, layoutLevel };
}

/** 节点次要操作收敛到工具条末端三点菜单。 */
const CANVAS_FLOATING_NODE_TOOLBAR_ENABLED = true;

const NODE_MORE_MENU_PRIMARY_IDS = new Set([
    "reversePrompt", "replace", "resize", "config", "info", "lock", "delete", "saveAsset", "subtitles",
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
    onGenerateAudio,
    onUpload,
    onExtractAudio,
    onTrimAudio,
    onSeparateAudio,
    onDownload,
    onSaveAsset,
    onRegionEdit,
    onTextEdit,
    onAnnotation,
    onAnnotationEdit,
    onSketchBoard,
    onCompareSource,
    onRemoveBackground,
    onLayerDecomposition,
    onCrop,
    onOutpaint,
    onSplit,
    onQuickSplit,
    onUpscale,
    onAngle,
    onPanorama,
    onLighting,
    onEmotion,
    onPortraitTexture,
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
    onExtendVideo,
    onExtractVideoAudioSample,
    onEnhanceVideo,
    onDepthVideo,
    onDownloadSubtitles,
    onOpenMediaVersions,
    onEditAnchorCard,
    onUploadAnchorCardImage,
    onSaveAnchorCardToLibrary,
    onSyncAnchorCardFromLibrary,
    onConvertImageToCharacterCard,
    onConvertImageToProductCard,
    imageToolReasons = {},
}: CanvasNodeHoverToolbarProps) {
    const isPanorama = isPanoramaNodeType(node?.type);
    const colorTheme = useThemeStore((state) => state.theme);
    const toolbarRef = useRef<HTMLDivElement>(null);
    const overlayLayer = useCanvasOverlayLayer("node-hover-toolbar");
    const resizeMotion = useCanvasNodeResizeMotion();
    const [overflowState, setOverflowState] = useState<{ collapsedIds: string[]; layoutLevel: 0 | 1 | 2 }>({
        collapsedIds: [],
        layoutLevel: 0,
    });
    // 测量缓存严格按「节点类型 + 可见工具签名」分桶隔离，防止宽按钮节点（如批次重试）污染普通窄节点。
    const widthCacheBySignatureRef = useRef<Map<string, Record<string, number>>>(new Map());
    const toolbarMeasureStateRef = useRef<{ cacheKey: string; tools: HoverToolbarMeasureMeta[] }>({
        cacheKey: "",
        tools: [],
    });

    const toolbarData = (() => {
        if (!node || !enabled) return null;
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
        const editableText = isText;
        const hasTextContent = Boolean(isText && node.metadata?.content?.trim());
        const isAnchorCard = isAnchorCardNode(node);
        const hasSourceCardId = Boolean(node.metadata?.sourceCardId?.trim());
        const isConfig = node.type === CanvasNodeType.Config;
        const showGenerationToolbarEntry = shouldShowGenerationToolbarButton(node);
        const batch = node.metadata?.isBatchRoot ? summarizeBatch(node, nodes) : undefined;
        const canRetry = batch ? batch.retryable.length > 0 : node.metadata?.status === "error" && canRetryGeneration(node);
        const imageAdjustSubmenuIdSet = new Set<string>(IMAGE_ADJUST_SUBMENU_IDS);
        const imageToolsSubmenuIdSet = new Set<string>(IMAGE_TOOLS_SUBMENU_IDS);
        const imageAngleSubmenuIdSet = new Set<string>(IMAGE_ANGLE_SUBMENU_IDS);
        const imageTools = buildImageToolbarTools(node, { onUpload, onRegionEdit, onTextEdit, onAnnotation, onAnnotationEdit, onSketchBoard, onCompareSource, onRemoveBackground, onLayerDecomposition, onCrop, onOutpaint, onSplit, onUpscale, onAngle, onPanorama, onLighting, onEmotion, onPortraitTexture, onViewImage, onReversePrompt, onRotateImage, imageToolReasons }).filter((tool) => !isPanorama || (tool.id !== "replace" && tool.id !== "sketchBoard" && tool.id !== "outpaint" && tool.id !== "removeBackground" && tool.id !== "rotateClockwise" && tool.id !== "rotateCounterclockwise" && tool.id !== "restoreImageOrientation"));
        const imageAdjustSubmenu = imageTools.filter((tool) => imageAdjustSubmenuIdSet.has(tool.id));
        const imageToolsSubmenu = imageTools.filter((tool) => imageToolsSubmenuIdSet.has(tool.id));
        const imageAngleSubmenu = imageTools.filter((tool) => imageAngleSubmenuIdSet.has(tool.id));
        const imageToolsPrimary = imageTools.filter(
            (tool) =>
                !imageAdjustSubmenuIdSet.has(tool.id) &&
                !imageToolsSubmenuIdSet.has(tool.id) &&
                !imageAngleSubmenuIdSet.has(tool.id) &&
                !NODE_MORE_MENU_PRIMARY_IDS.has(tool.id),
        );

        // 仅在视频节点已有视频源时展示视频后处理工具（与图片 hasImage / 音频 hasAudio 保持一致），避免空节点露出整排无效操作。
        const videoTools: ToolbarTool[] = hasVideo ? [
            ...(onExtractVideoFrames ? [{ id: "frames", title: videoToolReasons.frames || "提取一个或多个视频画面", label: "提取画面", icon: <Images className="size-4" />, onClick: () => onExtractVideoFrames(node), disabled: Boolean(videoToolReasons.frames), disabledReason: videoToolReasons.frames }] : []),
            ...(onExtendVideo ? [{ id: "extend", title: videoToolReasons.frames || "自动提取尾帧并在右侧创建续写视频节点", label: "延长视频", icon: <FastForward className="size-4" />, onClick: () => onExtendVideo(node), disabled: Boolean(videoToolReasons.frames), disabledReason: videoToolReasons.frames }] : []),
            ...(onTrimVideoSegment ? [{ id: "segment", title: videoToolReasons.segment || "选择用于生成的参考片段", label: "参考片段", icon: <Scissors className="size-4" />, onClick: () => onTrimVideoSegment(node), disabled: Boolean(videoToolReasons.segment), disabledReason: videoToolReasons.segment }] : []),
            ...(onExtractVideoAudioSample ? [{ id: "audioSample", title: videoToolReasons.frames || "按起止时间从视频提取声音样本（WAV），用于配音或音色参考", label: "提取声音样本", icon: <AudioLines className="size-4" />, onClick: () => onExtractVideoAudioSample(node), disabled: Boolean(videoToolReasons.frames), disabledReason: videoToolReasons.frames }] : []),
            ...(onEnhanceVideo ? [{ id: "enhance", title: videoToolReasons.enhance || "画质增强：提升视频分辨率与细节，生成新视频节点", label: "画质增强", icon: <Sparkles className="size-4" />, onClick: () => onEnhanceVideo(node), disabled: Boolean(videoToolReasons.enhance), disabledReason: videoToolReasons.enhance }] : []),
            ...(onDepthVideo ? [{ id: "depth", title: videoToolReasons.depth || "生成逐帧相对深度视频，用于动作与运镜参考", label: "相对深度", icon: <Layers className="size-4" />, onClick: () => onDepthVideo(node), disabled: Boolean(videoToolReasons.depth), disabledReason: videoToolReasons.depth }] : []),
        ] : [];
        const nodeToolbarTools: ToolbarTool[] = [
            ...(batch?.failed ? [{ id: "failures", title: `共 ${batch.total} 项，失败 ${batch.failed} 项，可重试 ${batch.retryable.length} 项`, label: `失败 ${batch.failed}/${batch.total}`, icon: <Info />, onClick: () => onInfo(node) }] : []),
            ...(canRetry ? [{ id: "retry", title: batch ? `仅重试 ${batch.retryable.length} 个失败项` : "重新生成", label: batch ? "仅重试失败项" : "重试", icon: <RefreshCw />, onClick: () => onRetry(node) }] : []),
            ...(hasImage ? imageToolsPrimary : []),
            ...(hasVideo ? [{ id: "extractAudio", title: "分离音频", label: "分离音频", icon: <Music2 />, onClick: () => onExtractAudio(node) }] : []),
            ...(hasAudio ? [{ id: "separateAudio", title: "在本机分离人声和伴奏，保留原音频", label: "人声 / 伴奏", icon: <AudioLines />, onClick: () => onSeparateAudio(node) }] : []),
            ...(hasAudio ? [{ id: "trimAudio", title: "截取音频", label: "截取", icon: <Scissors />, onClick: () => onTrimAudio(node) }] : []),
            ...(isAnchorCard && onEditAnchorCard ? [{ id: "editAnchorCard", title: "编辑卡片详细档案", label: "编辑档案", icon: <Pencil />, onClick: () => onEditAnchorCard(node) }] : []),
            ...(isAnchorCard && onUploadAnchorCardImage ? [{ id: "uploadAnchorCardImage", title: node.type === CanvasNodeType.Character ? "为当前选中服装上传或替换定妆照" : "上传新的商品实拍图并参与生成", label: "上传图片", icon: <Upload />, onClick: () => onUploadAnchorCardImage(node) }] : []),
            ...(isAnchorCard && onSaveAnchorCardToLibrary ? [{ id: "saveAnchorCardToLibrary", title: hasSourceCardId ? "将当前卡片更新至跨画布卡库" : "将当前卡片存入跨画布卡库", label: hasSourceCardId ? "更新卡库" : "存入卡库", icon: <BookmarkPlus />, onClick: () => onSaveAnchorCardToLibrary(node) }] : []),
            ...(isAnchorCard && hasSourceCardId && onSyncAnchorCardFromLibrary ? [{ id: "syncAnchorCardFromLibrary", title: "从卡库拉取最新版本覆盖当前画布快照", label: "同步最新", icon: <RefreshCw />, priority: "secondary" as const, onClick: () => onSyncAnchorCardFromLibrary(node) }] : []),
            ...(editableText ? [{ id: "editText", title: "放大编辑文本", label: "放大编辑", icon: <Maximize2 />, onClick: () => onOpenTextEditor(node) }] : []),
            ...(hasTextContent ? [{ id: "generateImage", title: "用文本生图", label: "生图", icon: <ImageIcon />, onClick: () => onGenerateImage(node) }] : []),
            ...(hasTextContent && onGenerateAudio ? [{ id: "generateAudio", title: "用文本生成语音朗读", label: "转语音", icon: <Volume2 />, onClick: () => onGenerateAudio(node) }] : []),
            ...(showGenerationToolbarEntry ? [{
                id: "config",
                title: isText ? "调用文本模型生成内容" : isConfig ? "生成配置" : isAudio ? "输入台词并配置音色生成音频" : "生成设置",
                label: isText ? "文本生成" : isConfig ? "生成配置" : isAudio ? "文本朗读" : "生成设置",
                icon: isAudio ? <Volume2 /> : <Settings2 />,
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

        const withCommand = (tool: ToolbarTool): HoverToolbarView => ({
            ...tool,
            priority: resolveToolbarToolPriority(tool.id, tool.priority),
            command: nodeToolCommand(tool.id, tool.label, tool.title),
            availability: nodeToolAvailability({ disabledReason: tool.disabled ? tool.disabledReason || tool.title : undefined, canOpen: Boolean(tool.disabledReason) }),
        });
        const lockToolbarTool = (tool: ToolbarTool) => withCommand(applyNodeLockToToolbarTool(tool, mutatingBlocked));
        const videoToolViews = videoTools.map(lockToolbarTool);
        const nodeToolViews = nodeToolbarTools.map(lockToolbarTool);
        const baseToolViews = baseToolbarTools.map(withCommand);
        const imageAdjustSubmenuLocked = imageAdjustSubmenu.map((item) =>
            mutatingBlocked
                ? { ...item, disabled: true, disabledReason: item.disabledReason || NODE_LOCKED_REASON }
                : item,
        );
        const imageToolsSubmenuLocked = imageToolsSubmenu.map((item) =>
            mutatingBlocked && item.id !== "view" && item.id !== "compareSource"
                ? { ...item, disabled: true, disabledReason: item.disabledReason || NODE_LOCKED_REASON }
                : item,
        );
        const imageAngleSubmenuLocked = imageAngleSubmenu.map((item) =>
            mutatingBlocked
                ? { ...item, disabled: true, disabledReason: item.disabledReason || NODE_LOCKED_REASON }
                : item,
        );
        const orderedToolViews = [...videoToolViews, ...nodeToolViews, ...baseToolViews];
        const hasImageAdjustMenu = hasImage && imageAdjustSubmenu.length > 0;
        const hasImageAngleMenu = hasImage && imageAngleSubmenu.length > 0;
        const hasImageToolsMenu = hasImage && imageToolsSubmenu.length > 0;
        const measureTools: HoverToolbarMeasureMeta[] = [
            ...orderedToolViews.map((tool) => ({ id: tool.id, label: tool.label, priority: tool.priority })),
            ...(hasImageAdjustMenu ? [{ id: "adjustMenu", label: "画面调整", priority: "primary" as const }] : []),
            ...(hasImageAngleMenu ? [{ id: "angleMenu", label: "镜头", priority: "primary" as const }] : []),
            ...(hasImageToolsMenu ? [{ id: "tools", label: "工具", priority: "primary" as const }] : []),
            { id: "more", label: "更多", priority: "primary" as const },
        ];
        return {
            videoToolViews,
            nodeToolViews,
            baseToolViews,
            imageAdjustSubmenuLocked,
            imageAngleSubmenuLocked,
            imageToolsSubmenuLocked,
            orderedToolViews,
            hasImageAdjustMenu,
            hasImageAngleMenu,
            hasImageToolsMenu,
            measureState: {
                cacheKey: buildHoverToolbarCacheKey(node.type, measureTools),
                tools: measureTools,
            },
        };
    })();

    // 在定位与宽度测量 effect 之前同步写入最新测量元数据，彻底消除 render 期直接写 ref。
    useLayoutEffect(() => {
        toolbarMeasureStateRef.current = toolbarData?.measureState ?? { cacheKey: "", tools: [] };
    }, [toolbarData?.measureState]);

    useLayoutEffect(() => {
        const container = containerRef?.current;
        const element = toolbarRef.current;
        if (!container || !element || !node) return;
        let bounds: CanvasOverlayBounds;
        let liveViewport = getCanvasLiveViewport(container);
        let liveDragOffset: { x: number; y: number } | null = null;
        let queued = false;
        let disposed = false;
        const update = () => {
            const visualNode = resizeMotion?.resolveNode(node) ?? node;
            const scale = Math.max(liveViewport.k, 0.05);
            const nodeLeft = liveViewport.x + (visualNode.position.x + (liveDragOffset?.x || 0)) * scale;
            const nodeTop = liveViewport.y + (visualNode.position.y + (liveDragOffset?.y || 0)) * scale;
            const nodeRight = nodeLeft + visualNode.width * scale;
            const nodeBottom = nodeTop + visualNode.height * scale;
            const viewWidth = container.clientWidth;
            const viewHeight = container.clientHeight;
            const outOfView =
                viewWidth > 0 &&
                viewHeight > 0 &&
                (nodeRight < 0 || nodeLeft > viewWidth || nodeBottom < 0 || nodeTop - 24 > viewHeight);
            if (outOfView) {
                element.style.visibility = "hidden";
                element.style.pointerEvents = "none";
                return;
            }
            if (element.style.visibility === "hidden") {
                element.style.visibility = "";
                element.style.pointerEvents = "";
            }
            const { left, top, placement } = placeCanvasNodeToolbar(visualNode, liveViewport, liveDragOffset);
            element.style.transform = `translate3d(${left}px, ${top}px, 0)`;
            if (element.dataset.placement !== placement) element.dataset.placement = placement;
        };
        const computeLevel = () => {
            const containerAvailable = bounds ? Math.max(120, bounds.right - bounds.left - 12) : Math.max(120, window.innerWidth - 32);
            const available = resolveHoverToolbarEffectiveBudget(containerAvailable);
            const { cacheKey, tools: activeTools } = toolbarMeasureStateRef.current;
            if (!activeTools.length || !cacheKey) return;
            let widthCache = widthCacheBySignatureRef.current.get(cacheKey);
            if (!widthCache) {
                widthCache = {};
                if (widthCacheBySignatureRef.current.size >= MAX_TOOLBAR_WIDTH_CACHE_BUCKETS) {
                    const oldestKey = widthCacheBySignatureRef.current.keys().next().value;
                    if (oldestKey !== undefined) widthCacheBySignatureRef.current.delete(oldestKey);
                }
                widthCacheBySignatureRef.current.set(cacheKey, widthCache);
            }
            element.querySelectorAll<HTMLElement>("[data-hover-toolbar-item]").forEach((item) => {
                const id = item.dataset.hoverToolbarItem;
                const measuredWidth = item.getBoundingClientRect().width;
                if (id && measuredWidth > 0) {
                    widthCache[id] = measuredWidth;
                }
            });
            setOverflowState((current) => {
                const next = resolveHoverToolbarOverflow(activeTools, widthCache, available, new Set(current.collapsedIds));
                if (
                    next.layoutLevel === current.layoutLevel
                    && next.collapsedIds.length === current.collapsedIds.length
                    && next.collapsedIds.every((id, index) => id === current.collapsedIds[index])
                ) {
                    return current;
                }
                return next;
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
        computeLevel();
        update();
        const observer = new ResizeObserver(() => {
            computeLevel();
            schedule();
        });
        observer.observe(element);
        window.addEventListener("resize", computeLevel);
        const stopViewport = subscribeCanvasGraphicsViewportPreview(container, (next) => {
            liveViewport = next;
            schedule();
        });
        const stopDrag = subscribeCanvasNodeDragPreview(container, (preview) => {
            const nextOffset = preview?.nodeIds.has(node.id) ? { x: preview.x, y: preview.y } : null;
            if (liveDragOffset?.x === nextOffset?.x && liveDragOffset?.y === nextOffset?.y) return;
            liveDragOffset = nextOffset;
            schedule();
        });
        const stopResize = resizeMotion?.subscribeNode(node.id, schedule);
        return () => {
            disposed = true;
            window.removeEventListener("resize", computeLevel);
            observer.disconnect();
            stopBounds();
            stopViewport();
            stopDrag();
            stopResize?.();
        };
    }, [containerRef, node, resizeMotion]);

    if (!node || !toolbarData) return null;

    const { videoToolViews, nodeToolViews, baseToolViews, imageAdjustSubmenuLocked, imageAngleSubmenuLocked, imageToolsSubmenuLocked, orderedToolViews, hasImageAdjustMenu, hasImageAngleMenu, hasImageToolsMenu } = toolbarData;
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
        onEditAnchorCard,
        onSaveAnchorCardToLibrary,
        onSyncAnchorCardFromLibrary,
        onConvertImageToCharacterCard,
        onConvertImageToProductCard,
    };
    const collapsedIdSet = new Set(overflowState.collapsedIds);
    const isCollapsed = (tool: HoverToolbarView) => tool.priority === "overflow" || collapsedIdSet.has(tool.id);
    const visibleVideoTools = videoToolViews.filter((tool) => !isCollapsed(tool));
    const visibleNodeTools = nodeToolViews.filter((tool) => !isCollapsed(tool));
    const visibleBaseTools = baseToolViews.filter((tool) => !isCollapsed(tool));
    const hiddenTools = orderedToolViews.filter((tool) => isCollapsed(tool));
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
            data-toolbar-level={overflowState.layoutLevel}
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
                {hasImageAdjustMenu ? (
                    <ToolbarGroupedMenu
                        itemId="adjustMenu"
                        label="画面调整"
                        title="人像表情、人像质感、AI 打光与分解图层"
                        icon={<SlidersHorizontal aria-hidden="true" />}
                        groups={groupImageToolbarAdjustTools(imageAdjustSubmenuLocked)}
                        widthClass="w-[228px]"
                        colorTheme={colorTheme}
                        onOpen={() => onKeep(node.id)}
                    />
                ) : null}
                {hasImageAngleMenu ? (
                    <ToolbarGroupedMenu
                        itemId="angleMenu"
                        label="镜头"
                        title="多角度与全景图视角参考"
                        icon={<Camera aria-hidden="true" />}
                        groups={groupImageToolbarAngleTools(imageAngleSubmenuLocked)}
                        widthClass="w-[228px]"
                        colorTheme={colorTheme}
                        onOpen={() => onKeep(node.id)}
                    />
                ) : null}
                {hasImageToolsMenu ? (
                    <ToolbarGroupedMenu
                        itemId="tools"
                        label="工具"
                        title="裁剪、旋转、放大、标注、切图与查看大图"
                        icon={<Wrench aria-hidden="true" />}
                        groups={groupImageToolbarSubmenuTools(imageToolsSubmenuLocked)}
                        widthClass="w-[228px]"
                        colorTheme={colorTheme}
                        split={onQuickSplit ? { onQuickSplit: (params) => onQuickSplit(node, params), onOpenDialog: () => onSplit(node) } : undefined}
                        onOpen={() => onKeep(node.id)}
                    />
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
                            <InfoRow label="类型" value={CANVAS_NODE_REGISTRY[node.type]?.label || node.type} />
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

function ToolbarGroupedMenu({
    itemId,
    label,
    title,
    icon,
    groups,
    widthClass,
    colorTheme,
    split,
    onOpen,
}: {
    itemId: string;
    label: string;
    title: string;
    icon: ReactNode;
    groups: { label: string; items: ImageToolbarSubmenuTool[] }[];
    widthClass: string;
    colorTheme: CanvasColorTheme;
    split?: { onQuickSplit: (params: GridSplitSize) => void; onOpenDialog: () => void };
    onOpen: () => void;
}) {
    const [open, setOpen] = useState(false);
    const [splitPanelOpen, setSplitPanelOpen] = useState(false);
    const [hoveredDescription, setHoveredDescription] = useState<string | null>(null);
    const menuRef = useRef<HTMLDivElement>(null);
    const panelTheme = canvasThemes[colorTheme];
    const activeDescription = hoveredDescription || title;

    return (
        <Dropdown
            trigger={["click"]}
            placement="top"
            open={open}
            onOpenChange={(nextOpen) => {
                setOpen(nextOpen);
                if (!nextOpen) {
                    setHoveredDescription(null);
                    setSplitPanelOpen(false);
                }
                if (nextOpen) onOpen();
            }}
            popupRender={() => (
                <div
                    ref={menuRef}
                    className={`canvas-grid-split-host`}
                    onMouseDown={(event) => event.stopPropagation()}
                    onPointerDown={(event) => event.stopPropagation()}
                    onKeyDownCapture={(event) => {
                        if (event.key !== "Escape") return;
                        event.preventDefault();
                        event.stopPropagation();
                        if (splitPanelOpen) {
                            setSplitPanelOpen(false);
                            menuRef.current?.querySelector<HTMLElement>('[aria-haspopup="dialog"]')?.focus({ preventScroll: true });
                            return;
                        }
                        setOpen(false);
                    }}
                >
                    <div
                        className={`flex ${widthClass} max-w-[calc(100vw-24px)] flex-col overflow-hidden rounded-xl border ${CANVAS_GLASS_FROSTED_CLASS}`}
                        style={canvasGlassFrostedSurface(colorTheme)}
                        onMouseLeave={() => setHoveredDescription(null)}
                    >
                        <div className="flex max-h-[min(68vh,460px)] flex-col gap-y-1.5 overflow-y-auto p-2">
                            {groups.map((group, groupIndex) => (
                                <div
                                    key={group.label}
                                    className={`flex min-w-0 flex-col gap-0.5 ${groupIndex > 0 ? "border-t pt-1.5" : ""}`}
                                    style={groupIndex > 0 ? { borderColor: panelTheme.toolbar.border } : undefined}
                                >
                                    <div className="px-2 py-0.5 text-[11px] font-medium leading-4" style={{ color: panelTheme.node.muted }}>
                                        {group.label}
                                    </div>
                                    {group.items.map((item) => {
                                        const isSplitTrigger = Boolean(split && item.id === "split");
                                        const description = item.disabled ? item.disabledReason || item.title : item.title;
                                        return (
                                            <button
                                                key={item.id}
                                                type="button"
                                                className="group inline-flex h-8 w-full min-w-0 cursor-pointer items-center gap-2 rounded-lg px-2 text-left text-[12.5px] font-medium transition-colors duration-150 hover:bg-(--canvas-tool-hover) focus-visible:outline focus-visible:outline-1 focus-visible:-outline-offset-1 disabled:cursor-not-allowed disabled:opacity-40"
                                                style={isSplitTrigger && splitPanelOpen ? { background: panelTheme.toolbar.itemHover } : undefined}
                                                aria-pressed={item.active}
                                                aria-haspopup={isSplitTrigger ? "dialog" : undefined}
                                                aria-expanded={isSplitTrigger ? splitPanelOpen : undefined}
                                                title={description}
                                                disabled={item.disabled}
                                                onMouseEnter={() => setHoveredDescription(description)}
                                                onFocus={() => setHoveredDescription(description)}
                                                onClick={(event) => {
                                                    if (item.disabled) return;
                                                    if (isSplitTrigger) {
                                                        event.preventDefault();
                                                        event.stopPropagation();
                                                        setSplitPanelOpen((current) => !current);
                                                        return;
                                                    }
                                                    setOpen(false);
                                                    setSplitPanelOpen(false);
                                                    setHoveredDescription(null);
                                                    item.onClick();
                                                }}
                                            >
                                                <span
                                                    aria-hidden="true"
                                                    className="inline-flex size-4 shrink-0 items-center justify-center transition-colors [&_svg]:size-4 [&_svg]:stroke-[1.75]"
                                                    style={{
                                                        color: item.active ? panelTheme.node.activeStroke : panelTheme.node.muted,
                                                    }}
                                                >
                                                    {item.icon}
                                                </span>
                                                <span className="min-w-0 flex-1 truncate leading-snug">{item.label}</span>
                                                {isSplitTrigger ? (
                                                    <ChevronRight className="size-3.5 shrink-0 opacity-50" aria-hidden="true" />
                                                ) : null}
                                            </button>
                                        );
                                    })}
                                </div>
                            ))}
                        </div>
                        <div
                            className="flex min-h-[38px] items-center border-t px-3 py-1.5 text-[11px] leading-snug"
                            style={{ borderColor: panelTheme.toolbar.border, color: panelTheme.node.muted }}
                            data-toolbar-menu-detail
                        >
                            <span className="truncate">{activeDescription}</span>
                        </div>
                    </div>
                    {splitPanelOpen && split ? (
                        <CanvasGridSplitPicker
                            colorTheme={colorTheme}
                            onPick={(params) => {
                                setSplitPanelOpen(false);
                                setOpen(false);
                                setHoveredDescription(null);
                                split.onQuickSplit(params);
                            }}
                            onOpenCustomDialog={() => {
                                setSplitPanelOpen(false);
                                setOpen(false);
                                setHoveredDescription(null);
                                split.onOpenDialog();
                            }}
                        />
                    ) : null}
                </div>
            )}
        >
            <button
                type="button"
                data-hover-toolbar-item={itemId}
                className={`${toolbarButtonClass} shrink-0 whitespace-nowrap`}
                aria-expanded={open}
                title={title}
                onClick={(event) => event.stopPropagation()}
            >
                {icon}
                {label}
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