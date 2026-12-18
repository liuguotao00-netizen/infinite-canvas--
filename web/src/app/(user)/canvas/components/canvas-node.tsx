"use client";

import React, { lazy, Suspense, useCallback, useEffect, useLayoutEffect, useRef, useState, useSyncExternalStore } from "react";
import type { ReactNode } from "react";
import { useParams } from "react-router";
import { Tooltip } from "antd";
import { ChevronRight, FolderOpen, Globe2, History, Image as ImageIcon, Layers3, Maximize2, Music2, Pause, Pencil, Play, RefreshCw, Settings2, Star, Type, Video } from "lucide-react";

import { useResourceAccessUrl } from "@/hooks/use-resource-access-url";
import { resourceStorageLabel, resourceStorageLocation, resourceStorageTitle } from "@/lib/canvas/resource-storage-status";
import { CANVAS_GLASS_BACKDROP_CLASS, canvasThemes, type CanvasTheme } from "@/lib/canvas-theme";
import { pickImageSource } from "@/lib/image-thumbnail";
import { formatDuration } from "@/lib/image-utils";
import { getImagePreviewRevision, previewUrlFor, subscribeImagePreviews } from "@/services/image-storage";
import { useThemeStore } from "@/stores/use-theme-store";
import { CanvasResourceMentionTextarea } from "./canvas-resource-mention-textarea";
import { CanvasNodeType, type CanvasNodeData, type Position } from "@/types/canvas";
import { isCanvasImageNodeType } from "../utils/canvas-panorama";
import type { CanvasResourceReference } from "../utils/canvas-resource-references";
import type { CanvasNodeRenderLOD } from "@/lib/canvas/canvas-node-lod";
import { prepareCanvasImage } from "@/services/canvas-image-loader";
import { hydrateCanvasVideoPreview } from "@/services/canvas-video-preview";
import { CanvasTextLeaseIndicator, useCanvasTextLease } from "./use-canvas-text-lease";
import { CanvasFileUploadContent } from "./canvas-file-upload-content";
import { currentMediaVersion, hasMediaVersionHistory } from "@/lib/canvas/canvas-media-versions";

type ResizeCorner = "top-left" | "top-right" | "bottom-left" | "bottom-right";
const CanvasPanoramaViewer = lazy(() => import("./canvas-panorama-viewer"));

type CanvasNodeProps = {
    data: CanvasNodeData;
    scale: number;
    renderLOD?: CanvasNodeRenderLOD;
    isSelected: boolean;
    isRelated: boolean;
    isFocusRelated: boolean;
    isConnectionTarget: boolean;
    isConnecting: boolean;
    referenceSelectionState?: "target" | "disabled" | "available";
    showPanel: boolean;
    showImageInfo: boolean;
    readOnly?: boolean;
    mentionReferences?: CanvasResourceReference[];
    now?: number;
    renderPanel?: (node: CanvasNodeData) => ReactNode;
    renderNodeContent?: (node: CanvasNodeData) => ReactNode;
    batchCount?: number;
    groupChildCount?: number;
    isGroupDropTarget?: boolean;
    batchExpanded?: boolean;
    batchClosing?: boolean;
    batchOpening?: boolean;
    batchRecovering?: boolean;
    batchMotion?: { x: number; y: number; index: number };
    onMouseDown: (event: React.MouseEvent, nodeId: string) => void;
    onHoverStart: (nodeId: string) => void;
    onHoverEnd: (nodeId: string) => void;
    onConnectStart: (event: React.MouseEvent, nodeId: string, handleType: "source" | "target") => void;
    onResize: (nodeId: string, width: number, height: number, position?: Position, loadedNode?: CanvasNodeData) => void;
    onContentChange: (nodeId: string, content: string) => void;
    onTitleChange: (nodeId: string, title: string) => void;
    onToggleBatch?: (nodeId: string) => void;
    onSetBatchPrimary?: (node: CanvasNodeData) => void;
    onRetry?: (node: CanvasNodeData) => void;
    onUpload?: (node: CanvasNodeData) => void;
    onConvertDraft?: (node: CanvasNodeData) => Promise<void>;
    isConvertingDraft?: boolean;
    onViewImage?: (node: CanvasNodeData) => void;
    onOpenMediaVersions?: (node: CanvasNodeData) => void;
    onSelectReference?: (nodeId: string) => void;
    onContextMenu: (event: React.MouseEvent, nodeId: string) => void;
};

type NodeContentRendererProps = {
    node: CanvasNodeData;
    scale: number;
    theme: (typeof canvasThemes)[keyof typeof canvasThemes];
    isSelected: boolean;
    isEditingContent: boolean;
    textareaRef: React.RefObject<HTMLTextAreaElement | null>;
    isBatchRoot: boolean;
    batchCount: number;
    batchExpanded: boolean;
    batchOpening: boolean;
    batchRecovering: boolean;
    now?: number;
    renderNodeContent?: (node: CanvasNodeData) => ReactNode;
    onResize: CanvasNodeProps["onResize"];
    onContentChange: (nodeId: string, content: string) => void;
    onStopEditing: () => void;
    mentionReferences: CanvasResourceReference[];
    onRetry?: (node: CanvasNodeData) => void;
    onUpload?: (node: CanvasNodeData) => void;
    onConvertDraft?: (node: CanvasNodeData) => Promise<void>;
    isConvertingDraft?: boolean;
    onViewImage?: (node: CanvasNodeData) => void;
    onToggleBatch?: () => void;
    onSetBatchPrimary?: () => void;
    onMoveStart?: (event: React.MouseEvent<HTMLButtonElement>) => void;
};

export const CanvasNode = React.memo(function CanvasNode({
    data,
    scale,
    renderLOD = "full",
    isSelected,
    isRelated: _isRelated,
    isFocusRelated,
    isConnectionTarget: _isConnectionTarget,
    isConnecting,
    referenceSelectionState,
    showPanel,
    showImageInfo: _showImageInfo,
    readOnly = false,
    mentionReferences = [],
    now,
    renderPanel,
    renderNodeContent,
    batchCount = 0,
    groupChildCount = 0,
    isGroupDropTarget = false,
    batchExpanded = false,
    batchClosing = false,
    batchOpening = false,
    batchRecovering = false,
    batchMotion,
    onMouseDown,
    onHoverStart,
    onHoverEnd,
    onConnectStart,
    onResize,
    onContentChange,
    onTitleChange,
    onToggleBatch,
    onSetBatchPrimary,
    onRetry,
    onUpload,
    onConvertDraft,
    isConvertingDraft,
    onViewImage,
    onOpenMediaVersions,
    onSelectReference,
    onContextMenu,
}: CanvasNodeProps) {
    const theme = canvasThemes[useThemeStore((state) => state.theme)];
    const textLease = useCanvasTextLease(data.id);
    const [hovered, setHovered] = useState(false);
    const [isEditingContent, setIsEditingContent] = useState(false);
    const [isEditingTitle, setIsEditingTitle] = useState(false);
    const [titleDraft, setTitleDraft] = useState(data.title || "");
    const isGroup = data.type === CanvasNodeType.Group;
    const effectiveRenderLOD: CanvasNodeRenderLOD = data.metadata?.fileUpload || renderLOD === "full" || hovered || isEditingContent || isEditingTitle ? "full" : renderLOD;
    const hasImageContent = isCanvasImageNodeType(data.type) && Boolean(data.metadata?.content || data.metadata?.storageKey);
    const hasVideoContent = data.type === CanvasNodeType.Video && Boolean(data.metadata?.content || data.metadata?.storageKey);
    const hasAudioContent = data.type === CanvasNodeType.Audio && Boolean(data.metadata?.content || data.metadata?.storageKey);
    const hasMediaContent = hasImageContent || hasVideoContent || hasAudioContent;
    const isBatchRoot = isCanvasImageNodeType(data.type) && Boolean(data.metadata?.isBatchRoot) && batchCount > 1;
    const showChrome = effectiveRenderLOD === "full";
    const mediaDimensionLabel = formatMediaDimensionLabel(data, hasImageContent || hasVideoContent);
    const headerDimensionLabel = isGroup && groupChildCount > 0 ? `${groupChildCount} 个节点` : mediaDimensionLabel;
    const textareaRef = useRef<HTMLTextAreaElement>(null);
    const titleInputRef = useRef<HTMLInputElement>(null);
    const resizeRef = useRef({
        isResizing: false,
        corner: "bottom-right" as ResizeCorner,
        startX: 0,
        startY: 0,
        startLeft: 0,
        startTop: 0,
        startWidth: 0,
        startHeight: 0,
        keepRatio: false,
        ratio: 1,
    });

    useLayoutEffect(() => {
        const { naturalWidth, naturalHeight, clientTaskId, isBatchRoot, batchRootId } = data.metadata || {};
        if ((data.type === CanvasNodeType.Image || data.type === CanvasNodeType.Video) && clientTaskId && !isBatchRoot && !batchRootId && naturalWidth && naturalHeight) resizeRef.current.ratio = naturalWidth / naturalHeight;
    }, [data.type, data.metadata?.clientTaskId, data.metadata?.isBatchRoot, data.metadata?.batchRootId, data.metadata?.naturalWidth, data.metadata?.naturalHeight]);

    useEffect(() => {
        setTitleDraft(data.title || "");
    }, [data.title]);

    useEffect(() => {
        if (!isEditingTitle) return;
        titleInputRef.current?.focus();
        titleInputRef.current?.select();
    }, [isEditingTitle]);

    const finishTitleEditing = useCallback(() => {
        const title = titleDraft.trim() || data.title || "未命名节点";
        setTitleDraft(title);
        setIsEditingTitle(false);
        if (title !== data.title) onTitleChange(data.id, title);
    }, [data.id, data.title, onTitleChange, titleDraft]);

    useEffect(() => {
        if (!isEditingTitle) return;
        const handleOutsidePointerDown = (event: PointerEvent) => {
            const target = event.target;
            if (target instanceof Node && titleInputRef.current?.contains(target)) return;
            finishTitleEditing();
        };
        window.addEventListener("pointerdown", handleOutsidePointerDown, true);
        return () => window.removeEventListener("pointerdown", handleOutsidePointerDown, true);
    }, [finishTitleEditing, isEditingTitle]);

    useEffect(() => {
        const textarea = textareaRef.current;
        if (!textarea) return;
        const handleWheel = (event: WheelEvent) => event.stopPropagation();
        textarea.addEventListener("wheel", handleWheel, { passive: false });
        return () => textarea.removeEventListener("wheel", handleWheel);
    }, [data.type, isEditingContent]);

    useEffect(() => {
        if (!isEditingContent) return;
        const textarea = textareaRef.current;
        textarea?.focus();
        textarea?.setSelectionRange(textarea.value.length, textarea.value.length);
    }, [isEditingContent]);

    useEffect(() => {
        if (!isEditingContent) return;

        const handleOutsidePointerDown = (event: PointerEvent) => {
            const target = event.target;
            if (!(target instanceof Node)) return;
            if (isEditingContent && textareaRef.current?.contains(target)) return;

            setIsEditingContent(false);
        };

        window.addEventListener("pointerdown", handleOutsidePointerDown, true);
        return () => window.removeEventListener("pointerdown", handleOutsidePointerDown, true);
    }, [isEditingContent]);

    const handleResizeMove = useCallback(
        (event: MouseEvent) => {
            if (!resizeRef.current.isResizing) return;

            const dx = (event.clientX - resizeRef.current.startX) / scale;
            const dy = (event.clientY - resizeRef.current.startY) / scale;
            const minWidth = 220;
            const minHeight = 160;
            const startRight = resizeRef.current.startLeft + resizeRef.current.startWidth;
            const startBottom = resizeRef.current.startTop + resizeRef.current.startHeight;
            const fromLeft = resizeRef.current.corner.includes("left");
            const fromTop = resizeRef.current.corner.includes("top");
            const rawWidth = Math.max(minWidth, resizeRef.current.startWidth + (fromLeft ? -dx : dx));
            const rawHeight = Math.max(minHeight, resizeRef.current.startHeight + (fromTop ? -dy : dy));
            let width = rawWidth;
            let height = rawHeight;
            if (resizeRef.current.keepRatio) {
                const ratio = resizeRef.current.ratio;
                if (Math.abs(dx) >= Math.abs(dy)) {
                    height = width / ratio;
                } else {
                    width = height * ratio;
                }
                if (height < minHeight) {
                    height = minHeight;
                    width = height * ratio;
                }
                if (width < minWidth) {
                    width = minWidth;
                    height = width / ratio;
                }
            }

            onResize(data.id, width, height, {
                x: fromLeft ? startRight - width : resizeRef.current.startLeft,
                y: fromTop ? startBottom - height : resizeRef.current.startTop,
            });
        },
        [data.id, onResize, scale],
    );

    const handleResizeUp = useCallback(() => {
        resizeRef.current.isResizing = false;
        window.removeEventListener("mousemove", handleResizeMove);
        window.removeEventListener("mouseup", handleResizeUp);
    }, [handleResizeMove]);

    const handleResizeMouseDown = (event: React.MouseEvent, corner: ResizeCorner) => {
        event.stopPropagation();
        event.preventDefault();
        resizeRef.current = {
            isResizing: true,
            corner,
            startX: event.clientX,
            startY: event.clientY,
            startLeft: data.position.x,
            startTop: data.position.y,
            startWidth: data.width,
            startHeight: data.height,
            keepRatio: (isCanvasImageNodeType(data.type) && !data.metadata?.freeResize) || data.type === CanvasNodeType.Video,
            ratio: (data.metadata?.naturalWidth || data.width) / (data.metadata?.naturalHeight || data.height || 1),
        };
        window.addEventListener("mousemove", handleResizeMove);
        window.addEventListener("mouseup", handleResizeUp);
    };

    useEffect(() => {
        return () => {
            window.removeEventListener("mousemove", handleResizeMove);
            window.removeEventListener("mouseup", handleResizeUp);
        };
    }, [handleResizeMove, handleResizeUp]);

    if (effectiveRenderLOD !== "full") {
        return (
            <div
                data-node-id={data.id}
                data-node-lod={effectiveRenderLOD}
                className="node-element absolute overflow-hidden rounded-2xl"
                style={{ transform: `translate(${data.position.x}px, ${data.position.y}px)`, width: data.width, height: data.height, background: hasMediaContent ? "transparent" : theme.node.fill, color: theme.node.text }}
                onMouseEnter={() => {
                    setHovered(true);
                    onHoverStart(data.id);
                }}
                onMouseLeave={() => {
                    setHovered(false);
                    onHoverEnd(data.id);
                }}
                onMouseDown={(event) => onMouseDown(event, data.id)}
            >
                <CanvasNodeLodContent node={data} theme={theme} scale={scale} now={now} />
                {hasMediaVersionHistory(data) && onOpenMediaVersions ? <MediaVersionBadge node={data} theme={theme} onOpen={() => onOpenMediaVersions(data)} /> : null}
            </div>
        );
    }

    return (
        <div
            data-node-id={data.id}
            className={`node-element absolute flex select-none flex-col transition-shadow duration-200 ${isGroup ? "z-[5]" : isSelected ? "z-50" : "z-10"} ${referenceSelectionState === "available" ? "cursor-pointer" : referenceSelectionState ? "cursor-not-allowed" : ""}`}
            style={{
                transform: `translate(${data.position.x}px, ${data.position.y}px)`,
                width: data.width,
                height: data.height,
                transition: "box-shadow 200ms ease",
                contain: "layout style",
            }}
            onMouseEnter={() => {
                setHovered(true);
                onHoverStart(data.id);
            }}
            onMouseLeave={() => {
                setHovered(false);
                onHoverEnd(data.id);
            }}
            onMouseDownCapture={(event) => {
                if (!referenceSelectionState) return;
                event.preventDefault();
                event.stopPropagation();
                if (event.button === 0 && referenceSelectionState === "available") onSelectReference?.(data.id);
            }}
            onContextMenu={(event) => {
                if (referenceSelectionState) event.preventDefault();
                else onContextMenu(event, data.id);
            }}
        >
            {showChrome && !referenceSelectionState ? (
                <NodeExternalHeader
                    node={data}
                    scale={scale}
                    dimensionLabel={headerDimensionLabel}
                    active={isSelected || isFocusRelated}
                    editing={isEditingTitle}
                    draft={titleDraft}
                    titleInputRef={titleInputRef}
                    theme={theme}
                    onDraftChange={setTitleDraft}
                    onEdit={() => {
                        if (readOnly) return;
                        textLease.input();
                        setIsEditingTitle(true);
                    }}
                    onCommit={finishTitleEditing}
                    onCancel={() => {
                        setTitleDraft(data.title || "");
                        setIsEditingTitle(false);
                    }}
                />
            ) : null}
            <div
                className={`relative h-full w-full overflow-visible ${isGroup ? "rounded-lg border" : hasImageContent || hasVideoContent ? "rounded-2xl border-0" : "rounded-2xl border-2"}`}
                style={{
                    background: isGroup ? theme.node.panel : hasImageContent || hasVideoContent ? "transparent" : theme.node.fill,
                    borderColor: isGroup || !(hasImageContent || hasVideoContent) ? theme.node.stroke : "transparent",
                    boxShadow: isGroupDropTarget ? `0 0 0 2px ${theme.node.activeStroke}` : undefined,
                }}
                onMouseDown={(event) => onMouseDown(event, data.id)}
                onDoubleClick={(event) => {
                    if (referenceSelectionState) {
                        event.preventDefault();
                        event.stopPropagation();
                        return;
                    }
                    if (isBatchRoot) {
                        event.stopPropagation();
                        onToggleBatch?.(data.id);
                        return;
                    }
                    if ((isCanvasImageNodeType(data.type) && hasImageContent) || (data.type === CanvasNodeType.Video && hasVideoContent)) {
                        event.preventDefault();
                        event.stopPropagation();
                        if (data.type === CanvasNodeType.Video && event.target instanceof HTMLVideoElement) event.target.pause();
                        onViewImage?.(data);
                        return;
                    }
                    if (readOnly || data.type !== CanvasNodeType.Text) return;
                    event.stopPropagation();
                    textLease.input();
                    setIsEditingContent(true);
                }}
            >
                <div
                    className={`relative flex h-full w-full items-center justify-center rounded-[inherit] ${isBatchRoot ? "overflow-visible" : "overflow-hidden"}`}
                    style={
                        {
                            background: isGroup ? "transparent" : hasImageContent || hasVideoContent ? "transparent" : theme.node.fill,
                            "--batch-from-x": `${batchMotion?.x || 0}px`,
                            "--batch-from-y": `${batchMotion?.y || 0}px`,
                            "--batch-from-rotate": `${6 + (batchMotion?.index || 0) * 4}deg`,
                            animation: data.metadata?.batchRootId ? (batchClosing ? "canvas-batch-child-out 260ms cubic-bezier(.4,0,.2,1) both" : "canvas-batch-child-in 340ms cubic-bezier(.2,.85,.18,1) both") : undefined,
                            animationDelay: data.metadata?.batchRootId ? `${batchClosing ? 0 : 45 + (batchMotion?.index || 0) * 24}ms` : undefined,
                        } as React.CSSProperties
                    }
                >
                    {!isGroup ? (
                        <NodeContent
                            node={data}
                            scale={scale}
                            theme={theme}
                            isSelected={isSelected}
                            now={now}
                            isEditingContent={isEditingContent}
                            textareaRef={textareaRef}
                            isBatchRoot={isBatchRoot}
                            batchCount={batchCount}
                            batchExpanded={batchExpanded}
                            batchOpening={batchOpening}
                            batchRecovering={batchRecovering}
                            renderNodeContent={renderNodeContent}
                            mentionReferences={mentionReferences}
                            onResize={onResize}
                            onContentChange={onContentChange}
                            onStopEditing={() => setIsEditingContent(false)}
                            onRetry={onRetry}
                            onUpload={onUpload}
                            onConvertDraft={referenceSelectionState ? undefined : onConvertDraft}
                            isConvertingDraft={isConvertingDraft}
                            onViewImage={onViewImage}
                            onToggleBatch={() => onToggleBatch?.(data.id)}
                            onSetBatchPrimary={() => onSetBatchPrimary?.(data)}
                            onMoveStart={(event) => onMouseDown(event, data.id)}
                        />
                    ) : null}
                </div>

                {!isGroup && !hasMediaContent ? <div className="pointer-events-none absolute inset-x-0 bottom-0 h-12" style={{ background: `linear-gradient(to top, ${theme.canvas.background}66, transparent)` }} /> : null}

                {referenceSelectionState && (referenceSelectionState !== "available" || hovered) ? (
                    <div className="pointer-events-none absolute inset-0 z-[60] grid place-items-center rounded-[inherit]" style={{ background: `color-mix(in srgb, ${theme.canvas.background} ${referenceSelectionState === "target" ? 78 : referenceSelectionState === "disabled" ? 60 : 34}%, transparent)` }}>
                        {referenceSelectionState !== "disabled" ? <span className="rounded-lg px-3 py-2 text-sm font-medium shadow-sm" style={{ background: theme.toolbar.panel, color: theme.node.text }}>{referenceSelectionState === "target" ? "正在添加参考" : "选择"}</span> : null}
                    </div>
                ) : null}

                {!readOnly && !referenceSelectionState ? <ResizeHandle corner="top-left" onMouseDown={handleResizeMouseDown} /> : null}
                {!readOnly && !referenceSelectionState ? <ResizeHandle corner="top-right" onMouseDown={handleResizeMouseDown} /> : null}
                {!readOnly && !referenceSelectionState ? <ResizeHandle corner="bottom-left" onMouseDown={handleResizeMouseDown} /> : null}
                {!readOnly && !referenceSelectionState ? <ResizeHandle corner="bottom-right" onMouseDown={handleResizeMouseDown} /> : null}
                {hasMediaVersionHistory(data) && onOpenMediaVersions && !referenceSelectionState ? <MediaVersionBadge node={data} theme={theme} onOpen={() => onOpenMediaVersions(data)} /> : null}
            </div>

            {hasMediaContent && !referenceSelectionState ? (
                <div className="pointer-events-none absolute right-3 top-[-30px] z-[65] max-w-[min(calc(100%+24px),280px)] text-right">
                    <MediaInfoBadge node={data} theme={theme} />
                </div>
            ) : null}

            {!readOnly && !referenceSelectionState && !isGroup ? (
                <>
                    <ConnectionHandleDot side="left" visible={hovered || isSelected || isConnecting} onMouseDown={(event) => onConnectStart(event, data.id, "target")} />
                    <ConnectionHandleDot side="right" visible={data.type !== CanvasNodeType.Config && (hovered || isSelected || isConnecting)} onMouseDown={(event) => onConnectStart(event, data.id, "source")} />
                </>
            ) : null}

            {!referenceSelectionState && showPanel && !isGroup && renderPanel ? <div className={"absolute left-1/2 top-full z-[70] max-w-[calc(100vw-24px)] -translate-x-1/2 pt-4 " + (isCanvasImageNodeType(data.type) || data.type === CanvasNodeType.Video || data.type === CanvasNodeType.Audio ? "w-[682px]" : "w-[500px]")} style={{ transform: "scale(var(--canvas-inverse-scale))", transformOrigin: "top center" }}>{renderPanel(data)}</div> : null}
        </div>
    );
});

function NodeContent(props: NodeContentRendererProps): React.JSX.Element | null {
    if (props.node.type === CanvasNodeType.Group) return null;
    if (props.node.metadata?.fileUpload) return <CanvasFileUploadContent node={props.node} theme={props.theme} onRetry={props.onUpload} />;
    if ((props.node.type === CanvasNodeType.Config || props.node.type === CanvasNodeType.Director) && props.renderNodeContent) {
        const rendered = props.renderNodeContent(props.node);
        if (rendered == null || rendered === false) return null;
        return <>{rendered}</>;
    }
    if (props.isBatchRoot) return props.node.type === CanvasNodeType.Panorama ? <PanoramaNodeContent {...props} /> : <ImageNodeContent {...props} />;
    if (props.node.metadata?.status === "stopped") return (
        <div className="flex h-full w-full flex-col items-center justify-center gap-3" style={{ color: props.theme.node.muted }}>
            <span className="text-sm">已停止</span>
            <button type="button" className="rounded-full border px-3 py-1.5 text-xs" style={{ color: props.theme.node.text, background: props.theme.toolbar.panel, borderColor: props.theme.toolbar.border }} onMouseDown={(event) => event.stopPropagation()} onClick={(event) => { event.stopPropagation(); props.onRetry?.(props.node); }}>重新生成</button>
        </div>
    );
    if ((props.node.metadata?.status === "loading" || props.node.metadata?.status === "stopping") && (props.node.type !== CanvasNodeType.Text || !props.node.metadata.content)) return <LoadingContent node={props.node} theme={props.theme} now={props.now} />;
    if (props.node.metadata?.status === "error") return <ErrorContent node={props.node} theme={props.theme} onRetry={props.onRetry} />;

    const Renderer = nodeContentRenderers[props.node.type];
    return Renderer ? <Renderer {...props} /> : <UnknownNodeContent theme={props.theme} />;
}

const nodeContentRenderers = {
    [CanvasNodeType.Text]: TextContent,
    [CanvasNodeType.Image]: ImageNodeContent,
    [CanvasNodeType.Panorama]: PanoramaNodeContent,
    [CanvasNodeType.Config]: EmptyImageContent,
    [CanvasNodeType.Video]: VideoNodeContent,
    [CanvasNodeType.Audio]: AudioNodeContent,
    [CanvasNodeType.Director]: EmptyImageContent,
} satisfies Partial<Record<CanvasNodeType, (props: NodeContentRendererProps) => ReactNode>>;

function LoadingContent({ node, theme, now }: Pick<NodeContentRendererProps, "node" | "theme" | "now">) {
    const startTimeRef = useRef(Date.now());
    const [localNow, setLocalNow] = useState(Date.now());
    useEffect(() => {
        if (now !== undefined) return;
        const timer = window.setInterval(() => setLocalNow(Date.now()), 1000);
        return () => window.clearInterval(timer);
    }, [now]);
    const currentNow = now ?? localNow;
    const startedAt = typeof node.metadata?.startedAt === "number" ? node.metadata.startedAt : startTimeRef.current;
    const elapsedMs = Math.max(0, currentNow - startedAt);
    const progress = Math.max(0, Math.min(100, Math.round(node.metadata?.progress || 0)));
    const stopLabel = node.metadata?.status === "stopping" ? node.metadata.errorDetails ? "停止失败，请重试停止" : "正在停止" : "";

    if (node.type === CanvasNodeType.Video) {
        return (
            <div className="flex h-full w-full flex-col justify-between overflow-hidden p-4" style={{ color: theme.node.text }}>
                <div className="flex min-h-0 flex-1 flex-col items-center justify-center gap-3">
                    <div className="size-10 animate-spin rounded-full border-2" style={{ borderColor: theme.node.stroke, borderTopColor: theme.node.activeStroke }} />
                    <div className="text-sm font-semibold" style={{ color: theme.node.activeStroke }}>
                        {stopLabel || `正在创作 ${progress}%`}
                    </div>
                    <span className="rounded-full px-2 py-1 text-xs" style={{ background: theme.toolbar.panel, color: theme.node.text }}>
                        {formatDuration(elapsedMs)}
                    </span>
                </div>
                <div className="space-y-1">
                    <div className="flex items-center justify-between text-[11px]" style={{ color: theme.node.muted }}>
                        <span>当前创作进度</span>
                        <span>{progress}%</span>
                    </div>
                    <div className="h-1.5 overflow-hidden rounded-full" style={{ background: theme.node.stroke }}>
                        <div className="h-full rounded-full transition-all" style={{ width: `${progress}%`, background: theme.node.activeStroke }} />
                    </div>
                </div>
            </div>
        );
    }

    return (
        <div className="flex h-full w-full flex-col items-center justify-center gap-3" style={{ color: theme.node.activeStroke }}>
            <div className="size-10 animate-spin rounded-full border-2" style={{ borderColor: theme.node.stroke, borderTopColor: theme.node.activeStroke }} />
            <span className="text-[10px] tracking-[0.2em]">{stopLabel || (progress > 0 ? `生成中 ${progress}%` : "生成中")}</span>
            <span className="rounded-full border px-2 py-1 text-xs tracking-normal" style={{ borderColor: theme.node.stroke, color: theme.node.text }}>
                {formatDuration(elapsedMs)}
            </span>
            {progress > 0 ? (
                <div className="h-1.5 w-28 overflow-hidden rounded-full" style={{ background: theme.node.stroke }}>
                    <div className="h-full rounded-full transition-all" style={{ width: `${progress}%`, background: theme.node.activeStroke }} />
                </div>
            ) : null}
        </div>
    );
}

function ErrorContent({ node, theme, onRetry }: Pick<NodeContentRendererProps, "node" | "theme" | "onRetry">) {
    return (
        <div className="flex max-w-[260px] flex-col items-center gap-3 px-5 text-center">
            <div className="text-xs leading-5 text-red-300">{node.metadata?.errorDetails || "生成失败"}</div>
            <button
                type="button"
                className="inline-flex h-8 items-center gap-1.5 rounded-full border px-3 text-xs font-medium transition hover:scale-[1.02]"
                style={{ background: theme.toolbar.panel, borderColor: theme.toolbar.border, color: theme.node.text }}
                onClick={(event) => {
                    event.stopPropagation();
                    onRetry?.(node);
                }}
                onMouseDown={(event) => event.stopPropagation()}
            >
                <RefreshCw className="size-3.5" />
                重试
            </button>
        </div>
    );
}

function UnknownNodeContent({ theme }: Pick<NodeContentRendererProps, "theme">) {
    return (
        <div className="flex h-full w-full items-center justify-center text-sm" style={{ color: theme.node.placeholder }}>
            未知节点
        </div>
    );
}

function TextContent({ node, theme, isEditingContent, textareaRef, mentionReferences, onContentChange, onStopEditing }: NodeContentRendererProps) {
    const fontSize = node.metadata?.fontSize || 14;
    const textStyle = { fontSize: `${fontSize}px`, lineHeight: `${Math.round(fontSize * 1.65)}px`, color: theme.node.text, boxSizing: "border-box" } as React.CSSProperties;

    return (
        <div className="flex h-full w-full flex-col overflow-hidden">
            {isEditingContent ? (
                <CanvasResourceMentionTextarea
                    ref={textareaRef}
                    className="thin-scrollbar block h-full w-full resize-none overflow-y-auto whitespace-pre-wrap break-words border-none bg-transparent p-4 m-0 font-mono outline-none select-text appearance-none"
                    style={textStyle}
                    value={node.metadata?.content || ""}
                    references={mentionReferences}
                    highlightLabels={false}
                    onChange={(value) => onContentChange(node.id, value)}
                    onBlur={onStopEditing}
                    onKeyDown={(event) => {
                        if (event.key === "Escape") onStopEditing();
                    }}
                    onMouseDown={(event) => event.stopPropagation()}
                    onPointerDown={(event) => event.stopPropagation()}
                    onWheel={(event) => event.stopPropagation()}
                />
            ) : (
                <div
                    className="thin-scrollbar block h-full w-full overflow-y-auto whitespace-pre-wrap break-words bg-transparent p-4 font-mono"
                    style={textStyle}
                    onWheelCapture={(event) => event.stopPropagation()}
                >
                    {node.metadata?.content || <span style={{ color: theme.node.placeholder }}>双击编辑文字</span>}
                </div>
            )}
        </div>
    );
}

function useDisplayedImageSource(desired: string, previewUrl: string | undefined, originalUrl: string) {
    const [shown, setShown] = useState(() => previewUrl && desired === originalUrl && desired !== previewUrl ? previewUrl : desired);
    const [failedOriginal, setFailedOriginal] = useState("");
    useEffect(() => {
        if (!desired) return;
        const upgrading = Boolean(previewUrl && shown && desired === originalUrl && desired !== previewUrl && desired !== shown && failedOriginal !== originalUrl);
        if (!upgrading) {
            if (!(failedOriginal === originalUrl && desired === originalUrl)) setShown(desired);
            return;
        }
        let cancelled = false;
        const image = new Image();
        image.onload = () => {
            if (!cancelled) setShown(desired);
        };
        image.onerror = () => {
            if (!cancelled) setFailedOriginal(originalUrl);
        };
        image.src = desired;
        return () => {
            cancelled = true;
        };
    }, [desired, failedOriginal, originalUrl, previewUrl, shown]);
    if (failedOriginal === originalUrl && desired === originalUrl && previewUrl) return previewUrl;
    return shown || previewUrl || desired;
}

const NODE_EXTERNAL_HEADER_MIN_SCALE = 0.35;

function formatMediaDimensionLabel(node: CanvasNodeData, hasVisualMediaContent: boolean) {
    const width = node.metadata?.naturalWidth;
    const height = node.metadata?.naturalHeight;
    if (!hasVisualMediaContent || !Number.isFinite(width) || !Number.isFinite(height) || !width || !height || width <= 0 || height <= 0) return null;
    return `${Math.round(width)}*${Math.round(height)}`;
}

function NodeExternalHeader({
    node,
    scale,
    dimensionLabel,
    active,
    editing,
    draft,
    titleInputRef,
    theme,
    onDraftChange,
    onEdit,
    onCommit,
    onCancel,
}: {
    node: CanvasNodeData;
    scale: number;
    dimensionLabel: string | null;
    active: boolean;
    editing: boolean;
    draft: string;
    titleInputRef: React.RefObject<HTMLInputElement | null>;
    theme: CanvasTheme;
    onDraftChange: (value: string) => void;
    onEdit: () => void;
    onCommit: () => void;
    onCancel: () => void;
}) {
    if (scale < NODE_EXTERNAL_HEADER_MIN_SCALE && !editing) return null;
    const inverseScale = 1 / Math.max(scale, 0.05);
    const maxHeaderWidth = Math.min(240, node.width * scale);
    const title = node.title || "未命名节点";
    return (
        <div
            className="absolute bottom-full left-0 z-[65] flex h-6 items-center gap-1 overflow-hidden"
            style={
                {
                    width: dimensionLabel ? "calc(var(--canvas-node-width) * var(--canvas-live-scale, 1))" : undefined,
                    maxWidth: dimensionLabel ? undefined : maxHeaderWidth,
                    "--canvas-node-width": `${node.width}px`,
                    color: active ? theme.node.text : theme.node.label,
                    transform: `scale(var(--canvas-live-inverse-scale, ${inverseScale}))`,
                    transformOrigin: "left bottom",
                } as React.CSSProperties
            }
            onMouseDown={(event) => event.stopPropagation()}
            onPointerDown={(event) => event.stopPropagation()}
        >
            <div className="flex min-w-0 items-center gap-1" style={{ maxWidth: maxHeaderWidth }}>
                <NodeTypeIcon type={node.type} theme={theme} />
                {editing ? (
                    <input
                        ref={titleInputRef}
                        autoFocus
                        value={draft}
                        maxLength={64}
                        className="h-6 min-w-20 max-w-[190px] flex-1 truncate rounded bg-transparent px-2 text-xs font-medium outline-none"
                        style={{ color: theme.node.text }}
                        onChange={(event) => onDraftChange(event.target.value)}
                        onFocus={(event) => event.currentTarget.select()}
                        onBlur={onCommit}
                        onKeyDown={(event) => {
                            if (event.key === "Enter") event.currentTarget.blur();
                            if (event.key === "Escape") onCancel();
                        }}
                        aria-label="节点名称"
                    />
                ) : (
                    <button
                        type="button"
                        className="group flex min-w-0 flex-1 items-center gap-1 rounded px-0.5 text-xs font-medium outline-none transition-opacity hover:opacity-100"
                        style={{ opacity: active ? 1 : 0.78 }}
                        onClick={onEdit}
                        aria-label={`编辑节点名称：${title}`}
                    >
                        <span className="min-w-0 flex-1 truncate text-left" title={title}>
                            {title}
                        </span>
                        <Pencil className="size-2.5 shrink-0 opacity-55 transition-opacity group-hover:opacity-100" />
                    </button>
                )}
                <CanvasTextLeaseIndicator nodeId={node.id} />
            </div>
            {dimensionLabel ? <span className="ml-auto shrink-0 whitespace-nowrap text-[10px] font-medium tabular-nums leading-none" style={{ color: theme.node.muted }}>{dimensionLabel}</span> : null}
        </div>
    );
}

function canvasNodeShowsGenerationStatus(node: CanvasNodeData) {
    const status = node.metadata?.status;
    return (status === "loading" || status === "stopping") && (node.type !== CanvasNodeType.Text || !node.metadata?.content);
}

function CanvasNodeLodContent({ node, theme, scale, now }: { node: CanvasNodeData; theme: CanvasTheme; scale: number; now?: number }) {
    if (canvasNodeShowsGenerationStatus(node)) return <LoadingContent node={node} theme={theme} now={now} />;
    if (isCanvasImageNodeType(node.type) && (node.metadata?.content || node.metadata?.storageKey)) {
        return <ImageContent node={node} scale={scale} isBatchRoot={false} batchCount={0} batchExpanded={false} batchOpening={false} batchRecovering={false} />;
    }
    if (node.type === CanvasNodeType.Video && (node.metadata?.content || node.metadata?.storageKey)) {
        return <CanvasNodeVideoLodPreview node={node} theme={theme} />;
    }
    return (
        <div className="flex h-full w-full items-center justify-center px-3 text-xs opacity-80" style={{ color: theme.node.muted }}>
            {node.title || "节点"}
        </div>
    );
}

function CanvasNodeVideoLodPreview({ node, theme }: { node: CanvasNodeData; theme: CanvasTheme }) {
    const hasVideoStorageKey = Boolean(node.metadata?.storageKey);
    const videoSrc = useResourceAccessUrl(node.metadata?.storageKey, node.metadata?.content || "", { variant: "playback", fallbackWhileLoading: !hasVideoStorageKey });
    const [posterUrl, setPosterUrl] = useState(node.metadata?.videoPreview?.content || node.metadata?.previewContent || "");
    useEffect(() => {
        if (!videoSrc) return;
        let cancelled = false;
        void hydrateCanvasVideoPreview(node, videoSrc).then((url) => {
            if (!cancelled && url) setPosterUrl(url);
        });
        return () => {
            cancelled = true;
        };
    }, [node, videoSrc]);
    if (posterUrl) {
        return <img src={posterUrl} alt={node.title} draggable={false} className="pointer-events-none block h-full w-full select-none object-contain" />;
    }
    return (
        <div className="flex h-full w-full items-center justify-center px-3 text-xs opacity-80" style={{ color: theme.node.muted }}>
            {node.title || "节点"}
        </div>
    );
}

function ImageNodeContent(props: NodeContentRendererProps) {
    if (!props.node.metadata?.content && props.isBatchRoot) {
        const content =
            props.node.metadata?.status === "loading" ? (
                <LoadingContent node={props.node} theme={props.theme} now={props.now} />
            ) : props.node.metadata?.status === "error" ? (
                <ErrorContent node={props.node} theme={props.theme} onRetry={props.onRetry} />
            ) : (
                <EmptyImageContent {...props} isBatchRoot={false} />
            );
        return (
            <BatchFrame batchCount={props.batchCount} batchExpanded={props.batchExpanded} batchOpening={props.batchOpening} batchRecovering={props.batchRecovering} onToggleBatch={props.onToggleBatch}>
                {content}
            </BatchFrame>
        );
    }
    if (!props.node.metadata?.content && !props.node.metadata?.storageKey) return <EmptyImageContent {...props} />;

    return (
        <ImageContent
            node={props.node}
            scale={props.scale}
            isBatchRoot={props.isBatchRoot}
            batchCount={props.batchCount}
            batchExpanded={props.batchExpanded}
            batchOpening={props.batchOpening}
            batchRecovering={props.batchRecovering}
            onToggleBatch={props.onToggleBatch}
            onSetBatchPrimary={props.onSetBatchPrimary}
            onResize={props.onResize}
        />
    );
}

function PanoramaNodeContent(props: NodeContentRendererProps) {
    const content = props.node.metadata?.content;
    const hasStorageKey = Boolean(props.node.metadata?.storageKey);
    const resolvedSrc = useResourceAccessUrl(props.node.metadata?.storageKey, content, { fallbackWhileLoading: !hasStorageKey });
    if (!resolvedSrc) return <ImageNodeContent {...props} />;
    const proxyGeneratedPanorama = Boolean(props.node.metadata?.imageTaskId || props.node.metadata?.imageTaskResultId) && !props.node.metadata?.storageKey;

    return (
        <ImageContent
            node={props.node}
            scale={props.scale}
            isBatchRoot={props.isBatchRoot}
            batchCount={props.batchCount}
            batchExpanded={props.batchExpanded}
            batchOpening={props.batchOpening}
            batchRecovering={props.batchRecovering}
            onToggleBatch={props.onToggleBatch}
            onSetBatchPrimary={props.onSetBatchPrimary}
            media={
                <Suspense fallback={null}>
                    <CanvasPanoramaViewer src={resolvedSrc} alt={props.node.title} proxyGeneratedPanorama={proxyGeneratedPanorama} expandOnDoubleClick={!props.isBatchRoot} onMoveStart={props.onMoveStart} onOpen={props.onViewImage ? () => props.onViewImage?.(props.node) : undefined} />
                </Suspense>
            }
        />
    );
}

function EmptyImageContent({ node, theme, isBatchRoot, batchCount, batchExpanded, batchOpening, batchRecovering, onToggleBatch }: NodeContentRendererProps) {
    const content = (
        <div className="flex h-full w-full flex-col items-center justify-center gap-3" style={{ color: theme.node.placeholder }}>
            <div className="flex size-14 items-center justify-center rounded-2xl" style={{ background: theme.toolbar.activeBg }}>
                <ImageIcon className="size-6 opacity-30" />
            </div>
            <span className="text-[10px] tracking-[0.18em] opacity-50">{node.type === CanvasNodeType.Panorama ? "空全景图节点" : "空图片节点"}</span>
        </div>
    );
    if (isBatchRoot)
        return (
            <BatchFrame batchCount={batchCount} batchExpanded={batchExpanded} batchOpening={batchOpening} batchRecovering={batchRecovering} onToggleBatch={onToggleBatch}>
                {content}
            </BatchFrame>
        );
    return content;
}

function VideoNodeContent({ node, theme, isSelected, onViewImage, onResize, onConvertDraft, isConvertingDraft = false }: NodeContentRendererProps) {
    const videoRef = useRef<HTMLVideoElement>(null);
    const [isPlaying, setIsPlaying] = useState(false);
    const [mediaDurationMs, setMediaDurationMs] = useState(0);
    const [videoTime, setVideoTime] = useState(0);
    const [submittingDraft, setSubmittingDraft] = useState(false);
    const convertingDraft = submittingDraft || isConvertingDraft;
    const videoDuration = mediaDurationMs / 1000;
    const hasVideoStorageKey = Boolean(node.metadata?.storageKey);
    const videoSrc = useResourceAccessUrl(node.metadata?.storageKey, node.metadata?.content || "", { variant: "playback", fallbackWhileLoading: !hasVideoStorageKey });
    const [posterUrl, setPosterUrl] = useState(node.metadata?.videoPreview?.content || node.metadata?.previewContent || "");
    const togglePlayback = () => {
        const video = videoRef.current;
        if (!video) return;
        if (video.paused) void video.play();
        else video.pause();
    };
    useEffect(() => {
        if (!videoSrc) return;
        let cancelled = false;
        void hydrateCanvasVideoPreview(node, videoSrc).then((url) => {
            if (!cancelled && url) setPosterUrl(url);
        });
        return () => {
            cancelled = true;
        };
    }, [node, videoSrc]);
    useEffect(() => {
        if (!isSelected) videoRef.current?.pause();
        if (isSelected) videoRef.current?.focus({ preventScroll: true });
        else if (document.activeElement === videoRef.current) videoRef.current?.blur();
    }, [isSelected, node.metadata?.content]);
    if (!node.metadata?.content && !videoSrc)
        return (
            <div className="flex h-full w-full flex-col items-center justify-center gap-3" style={{ color: theme.node.placeholder }}>
                <Video className="size-7 opacity-35" />
                <span className="text-sm">空视频节点</span>
            </div>
        );
    const controlStyle = { background: theme.toolbar.glass, borderColor: theme.toolbar.glassBorder, color: theme.toolbar.item };
    const controlClassName = `absolute bottom-2 z-20 flex size-7 items-center justify-center rounded-full border opacity-90 ${CANVAS_GLASS_BACKDROP_CLASS} transition-opacity hover:opacity-100`;
    const keepVideoFocus = (event: React.MouseEvent<HTMLButtonElement>) => {
        event.preventDefault();
        event.stopPropagation();
        if (isSelected) videoRef.current?.focus({ preventScroll: true });
    };
    return (
        <div className="relative h-full w-full overflow-hidden rounded-[inherit] bg-black">
            {videoSrc ? <video ref={videoRef} src={videoSrc} poster={posterUrl || undefined} tabIndex={-1} playsInline preload="metadata" className="h-full w-full object-contain outline-none" onLoadStart={() => { setVideoTime(0); setMediaDurationMs(0); }} onLoadedMetadata={(event) => { const video = event.currentTarget; setMediaDurationMs(Number.isFinite(video.duration) ? video.duration * 1000 : 0); if (video.currentSrc === video.src) onResize(node.id, video.videoWidth, video.videoHeight, undefined, node); }} onTimeUpdate={(event) => setVideoTime(event.currentTarget.currentTime)} onPlay={() => setIsPlaying(true)} onPause={() => setIsPlaying(false)} onKeyDown={(event) => { if (isSelected && event.code === "Space") { event.preventDefault(); event.stopPropagation(); togglePlayback(); } }} /> : <div className="h-full w-full" />}
            {mediaDurationMs > 0 ? <span className={`pointer-events-none absolute left-2 top-2 z-20 flex h-7 items-center justify-center rounded-full border px-2 text-[11px] font-medium ${CANVAS_GLASS_BACKDROP_CLASS}`} style={controlStyle}>{new Date(mediaDurationMs).toISOString().slice(mediaDurationMs >= 3_600_000 ? 11 : 14, 19)}</span> : null}
            {onConvertDraft ? (
                <Tooltip title="生成正片 1080P，样片具有时效性，逾期需重新生成" placement="bottom" mouseEnterDelay={0.2} color={theme.node.panel} styles={{ container: { color: theme.node.text } }}>
                    <button type="button" aria-label="生成正片（1080p）" disabled={convertingDraft} className="absolute right-2 top-2 z-20 flex h-7 cursor-pointer items-center justify-center rounded-md bg-foreground/70 px-2 text-[11px] font-medium transition-colors enabled:hover:bg-foreground disabled:cursor-wait" style={{ color: controlStyle.background }} onMouseDown={keepVideoFocus} onPointerDown={(event) => event.stopPropagation()} onDoubleClick={(event) => event.stopPropagation()} onClick={async (event) => {
                        event.stopPropagation();
                        setSubmittingDraft(true);
                        try { await onConvertDraft(node); } finally { setSubmittingDraft(false); }
                    }}>
                        <span className="scale-95">{submittingDraft ? "提交中" : convertingDraft ? "生成中" : "生成正片"}</span>
                    </button>
                </Tooltip>
            ) : null}
            <button type="button" title={isPlaying ? "暂停" : "播放"} aria-label={isPlaying ? "暂停" : "播放"} className={`${controlClassName} left-2`} style={controlStyle} onClick={(event) => { event.stopPropagation(); togglePlayback(); }} onMouseDown={keepVideoFocus} onDoubleClick={(event) => event.stopPropagation()}>
                {isPlaying ? <Pause className="size-3.5" /> : <Play className="size-3.5" />}
            </button>
            <button type="button" title="放大预览" aria-label="放大预览" className={`${controlClassName} right-2`} style={controlStyle} onClick={(event) => { event.stopPropagation(); videoRef.current?.pause(); onViewImage?.(node); }} onMouseDown={keepVideoFocus} onDoubleClick={(event) => event.stopPropagation()}>
                <Maximize2 className="size-3.5" />
            </button>
            <div className="absolute bottom-2 left-11 right-11 z-20 flex h-7 items-center" onPointerDown={(event) => event.stopPropagation()} onMouseDown={(event) => event.stopPropagation()} onClick={(event) => event.stopPropagation()} onDoubleClick={(event) => event.stopPropagation()}>
                <input
                    type="range"
                    min={0}
                    max={videoDuration}
                    step="0.01"
                    value={Math.min(videoTime, videoDuration)}
                    disabled={videoDuration <= 0}
                    aria-label="视频进度"
                    onChange={(event) => {
                        if (!videoRef.current) return;
                        const time = event.currentTarget.valueAsNumber;
                        videoRef.current.currentTime = time;
                        setVideoTime(time);
                    }}
                    onPointerUp={() => videoRef.current?.focus({ preventScroll: true })}
                    className="pointer-events-auto block h-1 w-full cursor-pointer appearance-none rounded-full focus-visible:outline-none [&::-moz-range-thumb]:size-3 [&::-moz-range-thumb]:rounded-full [&::-moz-range-thumb]:border-0 [&::-moz-range-thumb]:bg-white [&::-webkit-slider-thumb]:size-3 [&::-webkit-slider-thumb]:appearance-none [&::-webkit-slider-thumb]:rounded-full [&::-webkit-slider-thumb]:bg-white"
                    style={{ background: `linear-gradient(to right, #67e8f9 ${videoDuration > 0 ? Math.min(videoTime / videoDuration, 1) * 100 : 0}%, rgba(255,255,255,0.35) 0)` }}
                />
            </div>
        </div>
    );
}

function AudioNodeContent({ node, theme }: NodeContentRendererProps) {
    const audioSrc = useResourceAccessUrl(node.metadata?.storageKey, node.metadata?.content || "");
    if (!node.metadata?.content && !audioSrc)
        return (
            <div className="flex h-full w-full flex-col items-center justify-center gap-2" style={{ color: theme.node.placeholder }}>
                <Music2 className="size-7 opacity-35" />
                <span className="text-sm">空音频节点</span>
            </div>
        );
    return (
        <div className="flex h-full w-full flex-col justify-center gap-3 px-4" style={{ background: theme.node.fill, color: theme.node.text }}>
            <div className="flex min-w-0 items-center gap-2 text-sm opacity-70">
                <Music2 className="size-4 shrink-0" />
                <span className="truncate">{node.title || "音频"}</span>
            </div>
            <audio
                src={audioSrc}
                controls
                className="w-full"
                data-canvas-no-zoom
                onPlay={(event) => {
                    document.querySelectorAll("audio").forEach((audio) => {
                        if (audio !== event.currentTarget) audio.pause();
                    });
                }}
            />
        </div>
    );
}

function ImageContent({
    node,
    scale,
    isBatchRoot,
    batchCount,
    batchExpanded,
    batchOpening,
    batchRecovering,
    onToggleBatch,
    onSetBatchPrimary,
    onResize,
    media,
}: {
    node: CanvasNodeData;
    scale: number;
    isBatchRoot: boolean;
    batchCount: number;
    batchExpanded: boolean;
    batchOpening: boolean;
    batchRecovering: boolean;
    onToggleBatch?: () => void;
    onSetBatchPrimary?: () => void;
    onResize?: CanvasNodeProps["onResize"];
    media?: ReactNode;
}) {
    const theme = canvasThemes[useThemeStore((state) => state.theme)];
    const projectId = useParams<{ id: string }>().id;
    const isBatchChild = Boolean(node.metadata?.batchRootId);
    const content = node.metadata?.content || "";
    const storageKey = node.metadata?.storageKey;
    const resolvedContent = useResourceAccessUrl(storageKey, content);
    const previewKey = `canvas-node:${projectId}:${node.id}`;
    const previewSource = `${node.metadata?.primaryImageId || ""}:${node.metadata?.imageTaskResultId || ""}:${storageKey || content}`;
    const hasNaturalSize = Boolean(node.metadata?.naturalWidth && node.metadata?.naturalHeight);

    useSyncExternalStore(subscribeImagePreviews, getImagePreviewRevision, getImagePreviewRevision);

    const previewUrl = hasNaturalSize ? previewUrlFor(previewKey, previewSource) : undefined;
    const desiredSource = pickImageSource({
        previewUrl,
        originalUrl: resolvedContent,
        naturalWidth: node.metadata?.naturalWidth,
        naturalHeight: node.metadata?.naturalHeight,
        renderedWidth: node.width,
        renderedHeight: node.height,
        scale,
    });
    const imageSource = useDisplayedImageSource(desiredSource, previewUrl, resolvedContent);
    useEffect(() => {
        if (!desiredSource) return;
        const controller = new AbortController();
        void prepareCanvasImage(desiredSource, controller.signal).catch(() => undefined);
        return () => controller.abort();
    }, [desiredSource]);

    return (
        <BatchFrame batchCount={isBatchRoot ? batchCount : 0} batchExpanded={batchExpanded} batchOpening={batchOpening} batchRecovering={batchRecovering} onToggleBatch={onToggleBatch}>
            <div className="h-full w-full overflow-hidden rounded-[inherit]">
                {media ?? (
                    <img
                        src={imageSource}
                        alt={node.title}
                        draggable={false}
                        onLoad={(event) => {
                            const image = event.currentTarget;
                            if (imageSource === resolvedContent && image.currentSrc === image.src) onResize?.(node.id, image.naturalWidth, image.naturalHeight, undefined, node);
                        }}
                        onDragStart={(event) => event.preventDefault()}
                        className={`pointer-events-none block h-full w-full select-none ${node.metadata?.freeResize ? "object-fill" : "object-contain"}`}
                    />
                )}
            </div>
            {isBatchRoot ? (
                <button
                    type="button"
                    className="absolute right-2.5 top-2.5 z-30 flex h-8 items-center justify-center gap-1 rounded-full border px-2.5 text-xs font-semibold shadow-[0_6px_18px_rgba(15,23,42,.10)] backdrop-blur-md transition hover:scale-[1.02]"
                    style={{ background: `${theme.toolbar.panel}d9`, borderColor: `${theme.toolbar.border}cc`, color: theme.node.text }}
                    aria-label={batchExpanded ? "图片组已展开" : "图片组已收起"}
                    onClick={(event) => {
                        event.stopPropagation();
                        onToggleBatch?.();
                    }}
                    onMouseDown={(event) => event.stopPropagation()}
                    onPointerDown={(event) => event.stopPropagation()}
                >
                    <span className="leading-none text-[#2f80ff]">{batchCount}</span>
                    <ChevronRight className={`size-3.5 opacity-55 transition-transform ${batchExpanded ? "rotate-90" : ""}`} />
                </button>
            ) : null}
            {isBatchChild ? (
                <button
                    type="button"
                    className="absolute right-3 top-3 z-30 flex h-9 items-center gap-1.5 rounded-xl border px-2.5 text-xs font-medium opacity-0 shadow-[0_8px_20px_rgba(63,63,70,.13)] backdrop-blur-md transition group-hover/batch:opacity-100 hover:scale-[1.02]"
                    style={{ background: theme.toolbar.panel, borderColor: theme.toolbar.border, color: theme.node.text }}
                    onClick={(event) => {
                        event.stopPropagation();
                        onSetBatchPrimary?.();
                    }}
                    onMouseDown={(event) => event.stopPropagation()}
                    onPointerDown={(event) => event.stopPropagation()}
                >
                    <Star className="size-3.5 text-[#2f80ff]" />
                    设为主图
                </button>
            ) : null}
        </BatchFrame>
    );
}

function NodeTypeIcon({ type, theme }: { type: CanvasNodeType; theme: CanvasTheme }) {
    const Icon =
        type === CanvasNodeType.Text
            ? Type
            : type === CanvasNodeType.Video
              ? Video
              : type === CanvasNodeType.Audio
                ? Music2
                : type === CanvasNodeType.Config
                  ? Settings2
                  : type === CanvasNodeType.Director
                    ? Layers3
                    : type === CanvasNodeType.Group
                      ? FolderOpen
                      : type === CanvasNodeType.Panorama
                        ? Globe2
                        : ImageIcon;
    return <Icon className="size-3.5 shrink-0" style={{ color: theme.node.muted }} aria-hidden="true" />;
}

function NodeGlassChip({ theme, title, children, className = "" }: { theme: CanvasTheme; title?: string; children: ReactNode; className?: string }) {
    return (
        <span
            className={`inline-flex max-w-full truncate rounded-full border px-2.5 py-1 text-[11px] font-medium leading-none ${CANVAS_GLASS_BACKDROP_CLASS} ${className}`}
            style={{ background: theme.toolbar.glass, borderColor: theme.toolbar.glassBorder, color: theme.node.text }}
            title={title}
        >
            {children}
        </span>
    );
}

function mediaSpecLabel(node: CanvasNodeData) {
    if (node.type === CanvasNodeType.Audio) {
        return node.metadata?.durationMs ? formatDuration(node.metadata.durationMs) : "";
    }
    const width = Math.round(node.metadata?.naturalWidth || node.width);
    const height = Math.round(node.metadata?.naturalHeight || node.height);
    return width > 0 && height > 0 ? `${width} x ${height}` : "";
}

function MediaInfoBadge({ node, theme }: { node: CanvasNodeData; theme: CanvasTheme }) {
    const storageKey = node.metadata?.storageKey;
    const location = resourceStorageLocation(storageKey);
    const accent = location === "oss" ? "#16a34a" : location === "local" ? "#d97706" : theme.node.muted;
    const hasVisualMedia = isCanvasImageNodeType(node.type) || node.type === CanvasNodeType.Video;
    const specLabel = hasVisualMedia ? "" : mediaSpecLabel(node);
    if (!specLabel && location === "none") return null;

    const title = [resourceStorageTitle(storageKey), specLabel].filter(Boolean).join(" · ");

    return (
        <NodeGlassChip theme={theme} title={title}>
            <span className="inline-flex max-w-full items-center gap-1.5">
                <span className="size-1.5 shrink-0 rounded-full" style={{ background: accent }} aria-label={resourceStorageLabel(storageKey)} />
                {specLabel ? <span className="truncate">{specLabel}</span> : null}
            </span>
        </NodeGlassChip>
    );
}

function BatchFrame({ batchCount, batchExpanded, batchOpening, batchRecovering, onToggleBatch, children }: { batchCount: number; batchExpanded: boolean; batchOpening: boolean; batchRecovering: boolean; onToggleBatch?: () => void; children: ReactNode }) {
    const theme = canvasThemes[useThemeStore((state) => state.theme)];
    const isBatchRoot = batchCount > 1;
    return (
        <div
            className="group/batch relative h-full w-full overflow-visible"
            onDoubleClick={
                isBatchRoot
                    ? (event) => {
                        event.stopPropagation();
                        onToggleBatch?.();
                    }
                    : undefined
            }
        >
            {isBatchRoot ? (
                <div className="pointer-events-none absolute inset-0 overflow-visible">
                    {Array.from({ length: Math.min(batchCount - 1, 5) }).map((_, index) => (
                        <div
                            key={index}
                            className="absolute rounded-[inherit] border shadow-[0_14px_34px_rgba(63,63,70,.16)] transition-all duration-300 group-hover/batch:translate-x-2"
                            style={{
                                inset: 0,
                                background: `linear-gradient(135deg, ${theme.node.panel}, ${theme.node.fill})`,
                                borderColor: theme.node.stroke,
                                opacity: batchExpanded && !batchOpening ? 0.34 : 1,
                                transform:
                                    batchOpening || batchRecovering ? `translate(${54 + index * 22}px, ${20 + index * 12}px) rotate(${8 + index * 5}deg) scale(.98)` : `translate(${34 + index * 18}px, ${14 + index * 10}px) rotate(${6 + index * 4}deg)`,
                                zIndex: -index - 1,
                            }}
                        />
                    ))}
                </div>
            ) : null}
            {children}
        </div>
    );
}
function ResizeHandle({ corner, onMouseDown }: { corner: ResizeCorner; onMouseDown: (event: React.MouseEvent, corner: ResizeCorner) => void }) {
    const positionClass = {
        "top-left": "-left-[14px] -top-[14px] cursor-nwse-resize",
        "top-right": "-right-[14px] -top-[14px] cursor-nesw-resize",
        "bottom-left": "-bottom-[14px] -left-[14px] cursor-nesw-resize",
        "bottom-right": "-bottom-[14px] -right-[14px] cursor-nwse-resize",
    }[corner];

    return <div className={`absolute z-50 size-7 ${positionClass}`} onMouseDown={(event) => onMouseDown(event, corner)} />;
}

function ConnectionHandleDot({ side, visible, onMouseDown }: { side: "left" | "right"; visible: boolean; onMouseDown: (event: React.MouseEvent) => void }) {
    const theme = canvasThemes[useThemeStore((state) => state.theme)];

    return (
        <div
            className={`absolute top-1/2 z-30 flex size-12 -translate-y-1/2 cursor-crosshair items-center justify-center transition-opacity duration-150 ${side === "left" ? "-left-6" : "-right-6"
                } ${visible ? "pointer-events-auto opacity-100" : "pointer-events-none opacity-0"}`}
            onMouseDown={onMouseDown}
        >
            <div className="size-3 rounded-full border-2 transition-all hover:scale-125" style={{ background: theme.node.panel, borderColor: theme.node.muted }} />
        </div>
    );
}

function MediaVersionBadge({ node, theme, onOpen }: { node: CanvasNodeData; theme: CanvasTheme; onOpen: () => void }) {
    const total = node.metadata?.mediaVersions?.length || 0;
    const current = currentMediaVersion(node);
    const label = current ? `当前 V${current.number}，共 ${total} 个版本，打开版本历史` : `共 ${total} 个历史版本，打开版本历史`;
    return (
        <button
            type="button"
            className="pointer-events-auto absolute right-2 top-2 z-[66] inline-flex h-7 items-center gap-1 rounded-md border px-2 text-[11px] font-semibold tabular-nums backdrop-blur-md"
            style={{ background: `${theme.toolbar.panel}d9`, borderColor: `${theme.toolbar.border}cc`, color: theme.node.text }}
            title={label}
            aria-label={label}
            onClick={(event) => {
                event.stopPropagation();
                onOpen();
            }}
            onMouseDown={(event) => event.stopPropagation()}
            onPointerDown={(event) => event.stopPropagation()}
        >
            <History className="size-3 opacity-70" />
            <span className="leading-none">
                {current ? `V${current.number}` : "V–"}
                <span className="opacity-50">/{total}</span>
            </span>
        </button>
    );
}
