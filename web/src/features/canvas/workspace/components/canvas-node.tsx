import React, { useCallback, useEffect, useLayoutEffect, useRef, useState } from "react";
import { createPortal } from "react-dom";







import { Maximize2 } from "lucide-react";

import { canvasThemes } from "@/shared/lib/canvas-theme";



import { useThemeStore } from "@/shared/stores/use-theme-store";

import { CanvasNodeType } from "@/shared/types/canvas";
import { isCanvasImageNodeType } from "../utils/canvas-panorama";

import type { CanvasNodeRenderLOD } from "@/features/canvas/lib/canvas-node-lod";



import { hasMediaVersionHistory } from "@/features/canvas/lib/canvas-media-versions";
import { resolveCanvasNodeHighlight } from "@/features/canvas/lib/canvas-node-highlight";
import { ConnectionHandleDot, MediaInfoBadge, MediaVersionBadge, ResizeHandle } from "./canvas-node-parts";



import type { CanvasNodeProps } from "./canvas-node-types";
import { formatFileUploadStatusLabel } from "@/features/canvas/lib/canvas-file-upload";
import { CanvasNodeLodContent, NodeContent, NodeExternalHeader, formatMediaDimensionLabel, headerIncludesNaturalDimensions, headerMediaStorageMeta } from "./canvas-node-content";
import { useCanvasNodeResize } from "./use-canvas-node-resize";
import { useCanvasNodeResizeMotion, useCanvasNodeResizeStyle } from "./canvas-node-resize-motion";
import { observeCanvasOverlayBounds, placeCanvasNodePanel, resolveCanvasNodePanelWidth, updateCanvasNodePanelBounds, type CanvasOverlayBounds } from "@/features/canvas/lib/canvas-overlay-layout";
import { getCanvasLiveViewport, subscribeCanvasGraphicsViewportPreview } from "@/features/canvas/viewport/live";
import { canvasConnectionTilt } from "@/features/canvas/lib/canvas-connection-tilt";
import { agentNodeEntranceDelay, prefersReducedMotion } from "@/features/canvas/lib/canvas-agent-entrance";
import { useCanvasOverlayLayer } from "./canvas-overlay-layer";
import { useCanvasConnectionTilt } from "./use-canvas-connection-tilt";
import type { CanvasResourceReference } from "../utils/canvas-resource-references";

const EMPTY_MENTION_REFERENCES: CanvasResourceReference[] = [];
const stopEventPropagation = (event: { stopPropagation: () => void }) => event.stopPropagation();

export const CanvasNode = React.memo(function CanvasNode({
    data,
    scale,
    renderLOD = "full",
    isSelected,
    isRelated,
    isFocusRelated,
    isConnectionTarget,
    connectionApproach,
    isConnecting,
    referenceSelectionState,
    showPanel,
    showImageInfo: _showImageInfo,
    readOnly = false,
    mentionReferences = EMPTY_MENTION_REFERENCES,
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
    onOpenTextEditor,
    onSelectReference,
    onContextMenu,
}: CanvasNodeProps) {
    const theme = canvasThemes[useThemeStore((state) => state.theme)];
    const [hovered, setHovered] = useState(false);
    const [isEditingContent, setIsEditingContent] = useState(false);
    const [isEditingTitle, setIsEditingTitle] = useState(false);
    const [titleDraft, setTitleDraft] = useState(data.title || "");
    const isGroup = data.type === CanvasNodeType.Group;
    const effectiveRenderLOD: CanvasNodeRenderLOD = data.metadata?.fileUpload || renderLOD === "full" || hovered || isEditingContent || isEditingTitle ? "full" : renderLOD;
    const hasImageContent = isCanvasImageNodeType(data.type) && Boolean(data.metadata?.content || data.metadata?.storageKey || data.metadata?.previewContent);
    const hasVideoContent = data.type === CanvasNodeType.Video && Boolean(data.metadata?.content || data.metadata?.storageKey || data.metadata?.previewContent);
    const hasAudioContent = data.type === CanvasNodeType.Audio && Boolean(data.metadata?.content || data.metadata?.storageKey);
    const hasMediaContent = hasImageContent || hasVideoContent || hasAudioContent;
    const isBatchRoot = isCanvasImageNodeType(data.type) && Boolean(data.metadata?.isBatchRoot) && batchCount > 1;
    const showChrome = effectiveRenderLOD === "full";
    // 节点高亮态与影策对齐：判定集中在纯函数中，外壳与 LOD 壳共用同一结果。
    const { nodeState, dataState, highlightShadow } = resolveCanvasNodeHighlight({
        isSelected,
        isRelated,
        isFocusRelated,
        isConnectionTarget,
        isHovered: hovered,
        isGroupDropTarget,
        baseStroke: hasImageContent || hasVideoContent ? "transparent" : theme.node.stroke,
        activeStroke: theme.node.activeStroke,
        status: data.metadata?.status,
    });
    const headerUploadStatusLabel = formatFileUploadStatusLabel(data);
    const mediaDimensionLabel = formatMediaDimensionLabel(
        data,
        headerIncludesNaturalDimensions(data, hasImageContent || hasVideoContent),
    );
    const headerDimensionLabel = isGroup && groupChildCount > 0 ? `${groupChildCount} 个节点` : mediaDimensionLabel;
    const headerStorageMeta = headerMediaStorageMeta(data, hasImageContent || hasVideoContent, theme);
    const textareaRef = useRef<HTMLTextAreaElement>(null);
    const titleInputRef = useRef<HTMLInputElement>(null);
    const nodeRef = useRef<HTMLDivElement>(null);
    const shellRef = useRef<HTMLDivElement>(null);
    const panelWrapperRef = useRef<HTMLDivElement>(null);
    const resizeMotion = useCanvasNodeResizeMotion();
    const [entranceDelay, setEntranceDelay] = useState<number | null>(() => (prefersReducedMotion() ? null : agentNodeEntranceDelay(data.id)));
    const connectionTilt = isConnectionTarget && connectionApproach ? canvasConnectionTilt(data, connectionApproach) : undefined;
    useCanvasConnectionTilt(nodeRef, shellRef, connectionTilt);
    useEffect(() => {
        if (entranceDelay === null) return;
        const timer = window.setTimeout(() => setEntranceDelay(null), entranceDelay + 420);
        return () => window.clearTimeout(timer);
    }, [entranceDelay]);
    const [panelContainer, setPanelContainer] = useState<HTMLDivElement | null>(null);
    const panelVisible = Boolean(showPanel && !referenceSelectionState && !isGroup && renderPanel);
    const panelOverlayLayer = useCanvasOverlayLayer(`node-panel:${data.id}`);
    useCanvasNodeResizeStyle(nodeRef, data);
    const handleResizePointerDown = useCanvasNodeResize(data, scale, onResize, readOnly);

    useLayoutEffect(() => {
        if (panelVisible) setPanelContainer(nodeRef.current?.closest<HTMLDivElement>("[data-canvas-viewport]") ?? null);
    }, [panelVisible]);

    useLayoutEffect(() => {
        const panel = panelWrapperRef.current;
        if (!panelVisible || !panelContainer || !panel) return;
        let viewport = getCanvasLiveViewport(panelContainer);
        let bounds: CanvasOverlayBounds;
        let height = 190;
        // 定位与发布使用同一份屏幕坐标；缩放、平移帧不读取节点或面板布局。
        const update = () => {
            const node = resizeMotion?.resolveNode(data) ?? data;
            const width = Math.min(resolveCanvasNodePanelWidth(node, viewport), bounds.right - bounds.left);
            const maxHeight = bounds.bottom - bounds.top;
            const { left, top } = placeCanvasNodePanel(node, viewport, bounds, { width, height });
            panel.style.width = `${width}px`;
            panel.style.maxHeight = `${maxHeight}px`;
            panel.style.transform = `translate3d(${left}px, ${top}px, 0)`;
            updateCanvasNodePanelBounds(panelContainer, panel, { left, top, right: left + width, bottom: top + Math.min(height, maxHeight) });
        };
        const measure = () => {
            height = panel.scrollHeight || 190;
            update();
        };
        const stopBounds = observeCanvasOverlayBounds(panelContainer, (next) => {
            if (bounds && bounds.left === next.left && bounds.top === next.top && bounds.right === next.right && bounds.bottom === next.bottom) return;
            bounds = next;
            update();
        });
        // observeCanvasOverlayBounds 同步提供可用宽度，按最终宽度测量换行后的高度。
        measure();
        const observer = new ResizeObserver(measure);
        observer.observe(panel);
        if (panel.firstElementChild) observer.observe(panel.firstElementChild);
        const stopViewport = subscribeCanvasGraphicsViewportPreview(panelContainer, (next) => {
            viewport = next;
            update();
        });
        const stopResize = resizeMotion?.subscribeNode(data.id, update);
        return () => {
            observer.disconnect();
            stopBounds();
            stopViewport();
            stopResize?.();
            updateCanvasNodePanelBounds(panelContainer, panel, null);
        };
    }, [panelVisible, panelContainer, data, resizeMotion]);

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

    const handleMouseEnter = useCallback(() => {
        setHovered(true);
        onHoverStart(data.id);
    }, [data.id, onHoverStart]);

    const handleMouseLeave = useCallback(() => {
        setHovered(false);
        onHoverEnd(data.id);
    }, [data.id, onHoverEnd]);

    const handleMouseDownCapture = useCallback((event: React.MouseEvent) => {
        if (!referenceSelectionState) return;
        event.preventDefault();
        event.stopPropagation();
        if (event.button === 0 && referenceSelectionState === "available") onSelectReference?.(data.id);
    }, [data.id, onSelectReference, referenceSelectionState]);

    const handlePointerDown = useCallback((event: React.PointerEvent) => {
        onMouseDown(event, data.id);
    }, [data.id, onMouseDown]);

    const handleContextMenu = useCallback((event: React.MouseEvent) => {
        if (referenceSelectionState) event.preventDefault();
        else onContextMenu(event, data.id);
    }, [data.id, onContextMenu, referenceSelectionState]);

    const handleEditTitle = useCallback(() => {
        if (readOnly) return;
        setIsEditingTitle(true);
    }, [readOnly]);

    const handleCancelTitle = useCallback(() => {
        setTitleDraft(data.title || "");
        setIsEditingTitle(false);
    }, [data.title]);

    const handleStopEditing = useCallback(() => setIsEditingContent(false), []);
    const handleToggleBatch = useCallback(() => onToggleBatch?.(data.id), [data.id, onToggleBatch]);
    const handleSetBatchPrimary = useCallback(() => onSetBatchPrimary?.(data), [data, onSetBatchPrimary]);
    const handleOpenMediaVersions = useCallback(() => onOpenMediaVersions?.(data), [data, onOpenMediaVersions]);
    const handleOpenTextEditorClick = useCallback((event: React.MouseEvent) => {
        event.stopPropagation();
        onOpenTextEditor?.(data);
    }, [data, onOpenTextEditor]);
    const handleConnectTargetStart = useCallback((event: React.PointerEvent) => onConnectStart(event, data.id, "target"), [data.id, onConnectStart]);
    const handleConnectSourceStart = useCallback((event: React.PointerEvent) => onConnectStart(event, data.id, "source"), [data.id, onConnectStart]);

    const handleShellDoubleClick = useCallback((event: React.MouseEvent) => {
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
        setIsEditingContent(true);
    }, [data, hasImageContent, hasVideoContent, isBatchRoot, onToggleBatch, onViewImage, readOnly, referenceSelectionState]);

    const panelPortal = panelContainer && panelVisible && renderPanel
        ? createPortal(
            <div
                ref={panelWrapperRef}
                data-canvas-node-panel
                data-canvas-no-zoom
                data-canvas-wheel-scroll
                className="absolute"
                style={{
                    left: 0,
                    top: 0,
                    overflowY: "auto",
                    zIndex: panelOverlayLayer.zIndex,
                }}
                onPointerDownCapture={panelOverlayLayer.activate}
                onFocusCapture={panelOverlayLayer.activate}
                onPointerDown={stopEventPropagation}
                onMouseDown={stopEventPropagation}
                onWheel={stopEventPropagation}
            >
                {renderPanel(data)}
            </div>,
            panelContainer,
        )
        : null;

    if (effectiveRenderLOD !== "full") {
        return (
            <div
                ref={nodeRef}
                data-node-id={data.id}
                data-node-lod={effectiveRenderLOD}
                data-agent-entrance={entranceDelay !== null ? "true" : undefined}
                data-node-state={nodeState}
                data-state={dataState}
                aria-readonly={readOnly || undefined}
                className="node-element node-frame absolute overflow-hidden rounded-2xl"
                style={{ transform: `translate(${data.position.x}px, ${data.position.y}px)`, width: data.width, height: data.height, background: hasMediaContent ? "transparent" : theme.node.fill, color: theme.node.text, boxShadow: highlightShadow, ...(entranceDelay !== null ? ({ "--agent-entrance-delay": `${entranceDelay}ms` } as React.CSSProperties) : {}) }}
                onMouseEnter={handleMouseEnter}
                onMouseLeave={handleMouseLeave}
                onMouseDownCapture={handleMouseDownCapture}
                onPointerDown={handlePointerDown}
                onContextMenu={handleContextMenu}
            >
                <div ref={shellRef} data-connection-tilt={connectionTilt ? "true" : undefined} className="canvas-node-shell relative h-full w-full rounded-2xl">
                    <CanvasNodeLodContent node={data} theme={theme} scale={scale} now={now} />
                    {!readOnly && !referenceSelectionState && hasMediaVersionHistory(data) && onOpenMediaVersions ? <MediaVersionBadge node={data} theme={theme} onOpen={handleOpenMediaVersions} /> : null}
                </div>
            </div>
        );
    }

    return (
        <div
            ref={nodeRef}
            data-node-id={data.id}
            data-agent-entrance={entranceDelay !== null ? "true" : undefined}
            className={`node-element absolute flex select-none flex-col ${isGroup ? "z-[5]" : isSelected ? "z-50" : "z-10"} ${referenceSelectionState === "available" ? "cursor-pointer" : referenceSelectionState ? "cursor-not-allowed" : ""}`}
            style={{
                transform: `translate(${data.position.x}px, ${data.position.y}px)`,
                width: data.width,
                height: data.height,
                contain: "layout style",
                ...(entranceDelay !== null ? ({ "--agent-entrance-delay": `${entranceDelay}ms` } as React.CSSProperties) : {}),
            }}
            onMouseEnter={handleMouseEnter}
            onMouseLeave={handleMouseLeave}
            onMouseDownCapture={handleMouseDownCapture}
            onContextMenu={handleContextMenu}
        >
            {showChrome && !referenceSelectionState ? (
                <NodeExternalHeader
                    node={data}
                    scale={scale}
                    dimensionLabel={headerDimensionLabel}
                    uploadStatusLabel={headerUploadStatusLabel}
                    mediaStorageMeta={headerStorageMeta}
                    active={isSelected || isFocusRelated}
                    editing={isEditingTitle}
                    draft={titleDraft}
                    titleInputRef={titleInputRef}
                    theme={theme}
                    onDraftChange={setTitleDraft}
                    onEdit={handleEditTitle}
                    onCommit={finishTitleEditing}
                    onCancel={handleCancelTitle}
                />
            ) : null}
            <div
                ref={shellRef}
                data-node-state={nodeState}
                data-state={dataState}
                data-connection-tilt={connectionTilt ? "true" : undefined}
                className={`node-frame canvas-node-shell relative h-full w-full overflow-visible ${isGroup ? "rounded-lg" : "rounded-2xl"}`}
                style={{
                    background: isGroup ? theme.node.panel : hasImageContent || hasVideoContent ? "transparent" : theme.node.fill,
                    boxShadow: highlightShadow,
                }}
                onPointerDown={handlePointerDown}
                onDoubleClick={handleShellDoubleClick}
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
                            onStopEditing={handleStopEditing}
                            onRetry={onRetry}
                            onUpload={onUpload}
                            onConvertDraft={referenceSelectionState ? undefined : onConvertDraft}
                            isConvertingDraft={isConvertingDraft}
                            onViewImage={onViewImage}
                            onToggleBatch={handleToggleBatch}
                            onSetBatchPrimary={handleSetBatchPrimary}
                            onMoveStart={handlePointerDown}
                        />
                    ) : null}
                </div>

                {!isGroup && !hasMediaContent ? <div className="pointer-events-none absolute inset-x-0 bottom-0 h-12" style={{ background: `linear-gradient(to top, ${theme.canvas.background}66, transparent)` }} /> : null}

                {showChrome && data.type === CanvasNodeType.Text && data.metadata?.workflowKind !== "character" && !referenceSelectionState && isSelected && onOpenTextEditor ? (
                    <button
                        type="button"
                        className="absolute bottom-3 left-1/2 z-[60] inline-flex h-8 -translate-x-1/2 items-center gap-1.5 rounded-full border px-3 text-xs font-medium shadow-lg backdrop-blur-xl transition hover:opacity-90 focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-2"
                        style={{ background: theme.toolbar.panel, borderColor: theme.toolbar.border, color: theme.node.text, outlineColor: theme.node.activeStroke }}
                        onMouseDown={stopEventPropagation}
                        onPointerDown={stopEventPropagation}
                        onClick={handleOpenTextEditorClick}
                        aria-label="放大编辑文本"
                    >
                        <Maximize2 className="size-3.5" />
                        放大编辑
                    </button>
                ) : null}

                {referenceSelectionState && (referenceSelectionState !== "available" || hovered) ? (
                    <div className="pointer-events-none absolute inset-0 z-[60] grid place-items-center rounded-[inherit]" style={{ background: `color-mix(in srgb, ${theme.canvas.background} ${referenceSelectionState === "target" ? 78 : referenceSelectionState === "disabled" ? 60 : 34}%, transparent)` }}>
                        {referenceSelectionState !== "disabled" ? <span className="rounded-lg px-3 py-2 text-sm font-medium shadow-sm" style={{ background: theme.toolbar.panel, color: theme.node.text }}>{referenceSelectionState === "target" ? "正在添加参考" : "选择"}</span> : null}
                    </div>
                ) : null}

                {!readOnly && !referenceSelectionState ? <ResizeHandle corner="top-left" onPointerDown={handleResizePointerDown} /> : null}
                {!readOnly && !referenceSelectionState ? <ResizeHandle corner="top-right" onPointerDown={handleResizePointerDown} /> : null}
                {!readOnly && !referenceSelectionState ? <ResizeHandle corner="bottom-left" onPointerDown={handleResizePointerDown} /> : null}
                {!readOnly && !referenceSelectionState ? <ResizeHandle corner="bottom-right" onPointerDown={handleResizePointerDown} /> : null}
                {hasMediaVersionHistory(data) && onOpenMediaVersions && !referenceSelectionState ? <MediaVersionBadge node={data} theme={theme} onOpen={handleOpenMediaVersions} /> : null}
                {hasMediaContent && !referenceSelectionState && !data.metadata?.fileUpload && !hasImageContent && !hasVideoContent ? (
                    <div className="pointer-events-none absolute right-3 top-3 z-[60] max-w-[min(calc(100%-24px),200px)]">
                        <MediaInfoBadge node={data} theme={theme} />
                    </div>
                ) : null}
            </div>

            {!readOnly && !referenceSelectionState && !isGroup ? (
                <>
                    <ConnectionHandleDot side="left" visible={hovered || isSelected || isConnecting} onPointerDown={handleConnectTargetStart} />
                    <ConnectionHandleDot side="right" visible={data.type !== CanvasNodeType.Config && (hovered || isSelected || isConnecting)} onPointerDown={handleConnectSourceStart} />
                </>
            ) : null}

            {panelPortal}
        </div>
    );
});

