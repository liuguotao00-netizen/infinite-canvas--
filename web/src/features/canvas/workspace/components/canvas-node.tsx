import React, { useCallback, useEffect, useLayoutEffect, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { useParams } from "react-router";







import { Check, ChevronDown, ChevronRight, Maximize2, Palette, Pencil } from "lucide-react";

import { canvasThemes, type CanvasTheme } from "@/shared/lib/canvas-theme";



import { useThemeStore } from "@/shared/stores/use-theme-store";

import { nodeSupportsBottomPanel } from "@/features/canvas/editor/node-registry";
import { CanvasNodeType, type CanvasGroupAccentColor, type CanvasGroupFolderStyle } from "@/shared/types/canvas";
import {
    CANVAS_GROUP_ACCENT_ORDER,
    CANVAS_GROUP_ACCENT_STYLES,
    CANVAS_GROUP_FOLDER_STYLE_ORDER,
    CANVAS_GROUP_FOLDER_STYLES,
    resolveCanvasGroupAccentPalette,
    resolveGroupFolderStyle,
} from "../utils/canvas-group";
import { CanvasGroupFolderPreview } from "./canvas-group-folder-preview";
import { CanvasStackPreview } from "./canvas-stack-preview";
import { isStackGroupNode } from "@/features/canvas/lib/canvas-stack";
import { isCanvasImageNodeType } from "../utils/canvas-panorama";

import type { CanvasNodeRenderLOD } from "@/features/canvas/lib/canvas-node-lod";



import { hasMediaVersionHistory } from "@/features/canvas/lib/canvas-media-versions";
import { resolveCanvasNodeHighlight } from "@/features/canvas/lib/canvas-node-highlight";
import { ConnectionHandleDot, MediaVersionBadge, ResizeHandle } from "./canvas-node-parts";



import type { CanvasNodeProps } from "./canvas-node-types";
import { formatFileUploadStatusLabel } from "@/features/canvas/lib/canvas-file-upload";
import { useCanvasNodeUploadProgress } from "../[id]/hooks/use-canvas-generation-store";
import { CanvasNodeLodContent, MediaBottomInfoOverlay, NodeContent, NodeExternalHeader, formatMediaDimensionLabel, headerIncludesNaturalDimensions } from "./canvas-node-content";
import { useCanvasNodeResize } from "./use-canvas-node-resize";
import { useCanvasNodeResizeMotion, useCanvasNodeResizeStyle } from "./canvas-node-resize-motion";
import { placeCanvasNodePanel, resolveCanvasNodePanelWidth, type CanvasOverlayBounds } from "@/features/canvas/lib/canvas-overlay-layout";
import { getCanvasLiveViewport, subscribeCanvasGraphicsViewportPreview, subscribeCanvasNodeDragPreview } from "@/features/canvas/viewport/live";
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
    mediaActive = false,
    onMediaPlayRequest,
    onMediaDeactivate,
    isSelected,
    isRelated,
    isFocusRelated,
    isConnectionTarget,
    connectionApproach,
    isConnecting,
    referenceSelectionState,
    showPanel,
    panelWidth,
    showImageInfo,
    readOnly = false,
    connectedNodes,
    mentionReferences = EMPTY_MENTION_REFERENCES,
    now,
    renderPanel,
    renderNodeContent,
    batchCount = 0,
    groupChildCount = 0,
    groupCoverNodes,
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
    onUpdateNodeMetadata,
    onTitleChange,
    onToggleGroupCollapsed,
    onOpenStackFocus,
    onConvertNoteToText,
    onChangeGroupAccentColor,
    onChangeGroupFolderStyle,
    onToggleBatch,
    onSetBatchPrimary,
    onRetry,
    onUpload,
    onViewImage,
    onEditAnchorCard,
    anchorCardRemoteRevision,
    onCapturePanoramaView,
    onExportPanoramaFourViews,
    onOpenMediaVersions,
    onOpenTextEditor,
    onSelectReference,
    onContextMenu,
}: CanvasNodeProps) {
    const colorTheme = useThemeStore((state) => state.theme);
    const theme = canvasThemes[colorTheme];
    const [hovered, setHovered] = useState(false);
    const [isEditingContent, setIsEditingContent] = useState(false);
    const [isEditingTitle, setIsEditingTitle] = useState(false);
    const [titleDraft, setTitleDraft] = useState(data.title || "");
    const isGroup = data.type === CanvasNodeType.Group;
    const isStack = isStackGroupNode(data);
    const isFrameGroup = isGroup && !isStack;
    const isNote = data.type === CanvasNodeType.Note;
    const isGroupCollapsed = isFrameGroup && Boolean(data.metadata?.collapsed);
    const groupAccentColor = isFrameGroup ? data.metadata?.accentColor : undefined;
    const groupAccentPalette = isFrameGroup ? resolveCanvasGroupAccentPalette(groupAccentColor, colorTheme) : null;
    const groupFolderStyle = isFrameGroup ? resolveGroupFolderStyle(data.metadata?.groupFolderStyle) : "glass";
    const isGroupVisualFolder = isGroupCollapsed && groupFolderStyle !== "compact";
    const groupFolderPalette = isGroupVisualFolder ? CANVAS_GROUP_FOLDER_STYLES[groupFolderStyle][colorTheme] : null;
    // 正在激活播放的视频节点强制保持 full LOD，避免微远视口降级中断播放。
    const effectiveRenderLOD: CanvasNodeRenderLOD =
        data.metadata?.fileUpload || renderLOD === "full" || hovered || isEditingContent || isEditingTitle || mediaActive
            ? "full"
            : renderLOD;
    const hasImageContent = isCanvasImageNodeType(data.type) && Boolean(data.metadata?.content || data.metadata?.storageKey || data.metadata?.previewContent);
    const hasVideoContent = data.type === CanvasNodeType.Video && Boolean(data.metadata?.content || data.metadata?.storageKey || data.metadata?.previewContent);
    const hasAudioContent = data.type === CanvasNodeType.Audio && Boolean(data.metadata?.content || data.metadata?.storageKey);
    const hasMediaContent = hasImageContent || hasVideoContent || hasAudioContent;
    const isBatchRoot = isCanvasImageNodeType(data.type) && Boolean(data.metadata?.isBatchRoot) && batchCount > 1;
    const showChrome = effectiveRenderLOD === "full";
    // 节点高亮态：判定集中在纯函数中，外壳与 LOD 壳共用同一结果。
    const { nodeState, dataState, highlightShadow } = resolveCanvasNodeHighlight({
        isSelected,
        isRelated,
        isFocusRelated,
        isConnectionTarget,
        isHovered: hovered,
        isGroupDropTarget,
        baseStroke: isFrameGroup && groupAccentPalette ? groupAccentPalette.border : isStack || isNote || hasImageContent || hasVideoContent ? "transparent" : theme.node.stroke,
        activeStroke: theme.node.activeStroke,
        status: data.metadata?.status,
    });
    const projectId = useParams<{ id: string }>().id ?? "";
    const uploadProgress = useCanvasNodeUploadProgress(
        projectId,
        data.metadata?.fileUpload === "uploading" ? data.id : "",
    );
    const isVisualMediaNode = isCanvasImageNodeType(data.type) || data.type === CanvasNodeType.Video;
    const uploadStatusLabel = formatFileUploadStatusLabel(data, uploadProgress);
    const mediaDimensionLabel = formatMediaDimensionLabel(
        data,
        headerIncludesNaturalDimensions(data, hasImageContent || hasVideoContent),
    );
    // 分组标题与节点计数统一收敛到内部 GroupHeaderBar，外置顶栏仅用于非分组节点。
    const isUploadingMedia = !readOnly && Boolean(data.metadata?.fileUpload);
    const showMediaBottomInfo =
        isVisualMediaNode &&
        !referenceSelectionState &&
        (isUploadingMedia || (showImageInfo && (hasImageContent || hasVideoContent) && (!readOnly || Boolean(mediaDimensionLabel)))) &&
        data.metadata?.status !== "loading" &&
        data.metadata?.status !== "stopping";
    const mediaBottomInfoVisible = isUploadingMedia || hovered;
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
    const panelVisible = Boolean(showPanel && !referenceSelectionState && nodeSupportsBottomPanel(data.type) && renderPanel);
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
        let liveDragOffset: { x: number; y: number } | null = null;
        const bounds: CanvasOverlayBounds = { left: 12, top: 12, right: panelContainer.clientWidth - 12, bottom: panelContainer.clientHeight - 12 };
        let height = 190;
        // 面板固定锚定在节点正下方居中（不按视口压缩宽高，支持节点拖拽帧 60fps 紧贴同步移动）。
        const update = () => {
            const node = resizeMotion?.resolveNode(data) ?? data;
            const width = panelWidth ?? resolveCanvasNodePanelWidth(node, viewport);
            const { left, top } = placeCanvasNodePanel(node, viewport, bounds, { width, height }, liveDragOffset);
            panel.style.width = `${width}px`;
            panel.style.maxHeight = "none";
            panel.style.transform = `translate3d(${left}px, ${top}px, 0)`;
        };
        const measure = () => {
            height = panel.scrollHeight || 190;
            update();
        };
        measure();
        const observer = new ResizeObserver(measure);
        observer.observe(panel);
        if (panel.firstElementChild) observer.observe(panel.firstElementChild);
        const stopViewport = subscribeCanvasGraphicsViewportPreview(panelContainer, (next) => {
            viewport = next;
            update();
        });
        const stopDrag = subscribeCanvasNodeDragPreview(panelContainer, (preview) => {
            const nextOffset = preview?.nodeIds.has(data.id) ? { x: preview.x, y: preview.y } : null;
            if (liveDragOffset?.x === nextOffset?.x && liveDragOffset?.y === nextOffset?.y) return;
            liveDragOffset = nextOffset;
            update();
        });
        const stopResize = resizeMotion?.subscribeNode(data.id, update);
        return () => {
            observer.disconnect();
            stopViewport();
            stopDrag();
            stopResize?.();
        };
    }, [panelVisible, panelContainer, data, panelWidth, resizeMotion]);

    useEffect(() => {
        setTitleDraft(data.title || "");
    }, [data.title]);

    useEffect(() => {
        if (!isEditingTitle || !titleInputRef.current) return;
        const input = titleInputRef.current;
        input.focus();
        input.setSelectionRange(0, input.value.length, "backward");
        input.scrollLeft = 0;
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
        if (readOnly || data.metadata?.locked) return;
        setIsEditingTitle(true);
    }, [data.metadata?.locked, readOnly]);

    const handleCancelTitle = useCallback(() => {
        setTitleDraft(data.title || "");
        setIsEditingTitle(false);
    }, [data.title]);

    const handleStopEditing = useCallback(() => setIsEditingContent(false), []);
    const handleToggleBatch = useCallback(() => onToggleBatch?.(data.id), [data.id, onToggleBatch]);
    const handleToggleGroupCollapsed = useCallback(() => {
        if (readOnly || data.metadata?.locked) return;
        onToggleGroupCollapsed?.(data.id);
    }, [data.id, data.metadata?.locked, onToggleGroupCollapsed, readOnly]);
    const handleChangeGroupAccentColor = useCallback((color: CanvasGroupAccentColor) => {
        if (readOnly || data.metadata?.locked) return;
        onChangeGroupAccentColor?.(data.id, color);
    }, [data.id, data.metadata?.locked, onChangeGroupAccentColor, readOnly]);
    const handleChangeGroupFolderStyle = useCallback((style: CanvasGroupFolderStyle) => {
        if (readOnly || data.metadata?.locked) return;
        onChangeGroupFolderStyle?.(data.id, style);
    }, [data.id, data.metadata?.locked, onChangeGroupFolderStyle, readOnly]);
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
        if ((data.type === CanvasNodeType.Character || data.type === CanvasNodeType.Product) && (readOnly || !data.metadata?.locked) && onEditAnchorCard) {
            event.preventDefault();
            event.stopPropagation();
            onEditAnchorCard(data);
            return;
        }
        if (isStack && onOpenStackFocus) {
            event.stopPropagation();
            onOpenStackFocus(data.id);
            return;
        }
        if (isFrameGroup && !readOnly && !data.metadata?.locked && onToggleGroupCollapsed) {
            event.stopPropagation();
            onToggleGroupCollapsed(data.id);
            return;
        }
        if (readOnly || data.type !== CanvasNodeType.Text) return;
        event.stopPropagation();
        setIsEditingContent(true);
    }, [data, hasImageContent, hasVideoContent, isBatchRoot, isFrameGroup, isStack, onEditAnchorCard, onOpenStackFocus, onToggleBatch, onToggleGroupCollapsed, onViewImage, readOnly, referenceSelectionState]);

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
                data-node-type={data.type}
                data-node-lod={effectiveRenderLOD}
                data-agent-entrance={entranceDelay !== null ? "true" : undefined}
                data-node-state={nodeState}
                data-state={dataState}
                aria-readonly={readOnly || undefined}
                className={`node-element node-frame absolute overflow-hidden rounded-2xl ${isFrameGroup ? "z-[5]" : isSelected ? "z-50" : "z-10"}`}
                style={{ transform: `translate(${data.position.x}px, ${data.position.y}px)`, width: data.width, height: data.height, background: isFrameGroup ? (groupAccentPalette?.bg ?? theme.node.panel) : hasMediaContent ? "transparent" : theme.node.fill, color: theme.node.text, boxShadow: highlightShadow, ...(entranceDelay !== null ? ({ "--agent-entrance-delay": `${entranceDelay}ms` } as React.CSSProperties) : {}) }}
                onMouseEnter={handleMouseEnter}
                onMouseLeave={handleMouseLeave}
                onMouseDownCapture={handleMouseDownCapture}
                onPointerDown={handlePointerDown}
                onContextMenu={handleContextMenu}
            >
                <div ref={shellRef} data-connection-tilt={connectionTilt ? "true" : undefined} className="canvas-node-shell relative h-full w-full rounded-2xl">
                    <CanvasNodeLodContent node={data} theme={theme} scale={scale} renderLOD={effectiveRenderLOD} now={now} />
                    {!readOnly && !referenceSelectionState && hasMediaVersionHistory(data) && onOpenMediaVersions ? <MediaVersionBadge node={data} theme={theme} onOpen={handleOpenMediaVersions} /> : null}
                </div>
            </div>
        );
    }

    return (
        <div
            ref={nodeRef}
            data-node-id={data.id}
            data-node-type={data.type}
            data-agent-entrance={entranceDelay !== null ? "true" : undefined}
            className={`node-element absolute flex select-none flex-col ${isFrameGroup ? "z-[5]" : isSelected ? "z-50" : "z-10"} ${referenceSelectionState === "available" ? "cursor-pointer" : referenceSelectionState ? "cursor-not-allowed" : ""}`}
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
            {showChrome && !referenceSelectionState && !isFrameGroup && !isNote ? (
                <NodeExternalHeader
                    node={data}
                    scale={scale}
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
                data-group-collapsed={isFrameGroup ? (isGroupCollapsed ? "true" : "false") : undefined}
                data-group-accent={groupAccentColor}
                data-group-folder-style={isFrameGroup ? groupFolderStyle : undefined}
                data-stack-node={isStack ? "true" : undefined}
                data-connection-tilt={connectionTilt ? "true" : undefined}
                className={`node-frame canvas-node-shell relative h-full w-full overflow-visible ${isFrameGroup ? "rounded-xl" : "rounded-2xl"}`}
                style={{
                    background: isFrameGroup
                        ? (groupFolderPalette?.surface ?? groupAccentPalette?.bg ?? theme.node.panel)
                        : isStack || isNote || hasImageContent || hasVideoContent
                          ? "transparent"
                          : theme.node.fill,
                    boxShadow: highlightShadow,
                }}
                onPointerDown={handlePointerDown}
                onDoubleClick={handleShellDoubleClick}
            >
                <div
                    className={`relative flex h-full w-full items-center justify-center rounded-[inherit] ${isBatchRoot || isStack ? "overflow-visible" : "overflow-hidden"}`}
                    style={
                        {
                            background: isGroup || isNote ? "transparent" : hasImageContent || hasVideoContent ? "transparent" : theme.node.fill,
                            "--batch-from-x": `${batchMotion?.x || 0}px`,
                            "--batch-from-y": `${batchMotion?.y || 0}px`,
                            "--batch-from-rotate": `${6 + (batchMotion?.index || 0) * 4}deg`,
                            animation: data.metadata?.batchRootId ? (batchClosing ? "canvas-batch-child-out 260ms cubic-bezier(.4,0,.2,1) both" : "canvas-batch-child-in 340ms cubic-bezier(.2,.85,.18,1) both") : undefined,
                            animationDelay: data.metadata?.batchRootId ? `${batchClosing ? 0 : 45 + (batchMotion?.index || 0) * 24}ms` : undefined,
                        } as React.CSSProperties
                    }
                >
                    {isStack ? (
                        <CanvasStackPreview
                            stack={data}
                            coverNodes={groupCoverNodes ?? []}
                            memberCount={groupChildCount}
                            hovered={hovered}
                            isDropTarget={isGroupDropTarget}
                        />
                    ) : isFrameGroup ? (
                        <div className="flex h-full w-full flex-col">
                            <GroupHeaderBar
                                title={data.title || "组"}
                                childCount={groupChildCount}
                                collapsed={isGroupCollapsed}
                                visualFolder={isGroupVisualFolder}
                                folderStyle={groupFolderStyle}
                                accentColor={groupAccentColor}
                                palette={groupAccentPalette}
                                folderPalette={groupFolderPalette}
                                theme={theme}
                                readOnly={readOnly || Boolean(data.metadata?.locked)}
                                editing={isEditingTitle}
                                draft={titleDraft}
                                titleInputRef={titleInputRef}
                                onDraftChange={setTitleDraft}
                                onEditTitle={handleEditTitle}
                                onCommitTitle={finishTitleEditing}
                                onCancelTitle={handleCancelTitle}
                                onToggleCollapsed={handleToggleGroupCollapsed}
                                onChangeAccentColor={handleChangeGroupAccentColor}
                                onChangeFolderStyle={onChangeGroupFolderStyle ? handleChangeGroupFolderStyle : undefined}
                            />
                            {isGroupVisualFolder ? (
                                <CanvasGroupFolderPreview
                                    style={groupFolderStyle}
                                    coverNodes={groupCoverNodes ?? []}
                                    childCount={groupChildCount}
                                />
                            ) : null}
                        </div>
                    ) : (
                        <NodeContent
                            node={data}
                            scale={scale}
                            renderLOD={effectiveRenderLOD}
                            hoverPreviewAllowed={renderLOD === "full" && !referenceSelectionState}
                            mediaActive={mediaActive}
                            onMediaPlayRequest={onMediaPlayRequest}
                            onMediaDeactivate={onMediaDeactivate}
                            theme={theme}
                            readOnly={readOnly}
                            connectedNodes={connectedNodes}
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
                            onUpdateNodeMetadata={onUpdateNodeMetadata}
                            onConvertNoteToText={onConvertNoteToText ? () => onConvertNoteToText(data.id) : undefined}
                            onEditingChange={setIsEditingContent}
                            onStopEditing={handleStopEditing}
                            onRetry={onRetry}
                            onUpload={onUpload}
                            onViewImage={onViewImage}
                            onEditAnchorCard={onEditAnchorCard}
                            anchorCardRemoteRevision={anchorCardRemoteRevision}
                            onCapturePanoramaView={onCapturePanoramaView}
                            onExportPanoramaFourViews={onExportPanoramaFourViews}
                            onToggleBatch={handleToggleBatch}
                            onSetBatchPrimary={handleSetBatchPrimary}
                            onMoveStart={handlePointerDown}
                        />
                    )}
                </div>

                {data.type === CanvasNodeType.Text && !hasMediaContent && Boolean(data.metadata?.content || data.metadata?.richText) ? <div className="pointer-events-none absolute inset-x-0 bottom-0 h-12" style={{ background: `linear-gradient(to top, ${theme.canvas.background}66, transparent)` }} /> : null}
                {showMediaBottomInfo ? (
                    <MediaBottomInfoOverlay
                        node={data}
                        dimensionLabel={mediaDimensionLabel}
                        uploadStatusLabel={uploadStatusLabel}
                        visible={mediaBottomInfoVisible}
                        hideUploadStatus={readOnly}
                    />
                ) : null}

                {showChrome && data.type === CanvasNodeType.Text && !referenceSelectionState && isSelected && onOpenTextEditor ? (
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

                {!readOnly && !referenceSelectionState && !isGroupCollapsed ? <ResizeHandle corner="top-left" onPointerDown={handleResizePointerDown} /> : null}
                {!readOnly && !referenceSelectionState && !isGroupCollapsed ? <ResizeHandle corner="top-right" onPointerDown={handleResizePointerDown} /> : null}
                {!readOnly && !referenceSelectionState && !isGroupCollapsed ? <ResizeHandle corner="bottom-left" onPointerDown={handleResizePointerDown} /> : null}
                {!readOnly && !referenceSelectionState && !isGroupCollapsed ? <ResizeHandle corner="bottom-right" onPointerDown={handleResizePointerDown} /> : null}
                {hasMediaVersionHistory(data) && onOpenMediaVersions && !referenceSelectionState ? <MediaVersionBadge node={data} theme={theme} onOpen={handleOpenMediaVersions} /> : null}
            </div>

            {!readOnly && !referenceSelectionState && !isGroup && !isNote ? (
                <>
                    <ConnectionHandleDot
                        side="left"
                        visible={data.type !== CanvasNodeType.Character && data.type !== CanvasNodeType.Product && (hovered || isSelected || isConnecting)}
                        onPointerDown={handleConnectTargetStart}
                    />
                    <ConnectionHandleDot side="right" visible={data.type !== CanvasNodeType.Config && (hovered || isSelected || isConnecting)} onPointerDown={handleConnectSourceStart} />
                </>
            ) : null}

            {panelPortal}
        </div>
    );
}, areCanvasNodePropsEqual);

function canvasNodeUsesCustomContent(type: CanvasNodeType) {
    return type === CanvasNodeType.Config || type === CanvasNodeType.Director;
}

/**
 * 显式 React.memo 比较函数：
 * - 对 batchMotion / connectionApproach 按值比较，避免临时对象引用击穿 memo；
 * - 图片/视频/文本等节点不调用 renderNodeContent，无面板节点不调用 renderPanel，跳过对应函数引用变动避免整屏重渲染。
 */
function areCanvasNodePropsEqual(previous: CanvasNodeProps, next: CanvasNodeProps) {
    return (
        previous.data === next.data &&
        previous.scale === next.scale &&
        previous.renderLOD === next.renderLOD &&
        previous.mediaActive === next.mediaActive &&
        previous.onMediaPlayRequest === next.onMediaPlayRequest &&
        previous.onMediaDeactivate === next.onMediaDeactivate &&
        previous.isSelected === next.isSelected &&
        previous.isRelated === next.isRelated &&
        previous.isFocusRelated === next.isFocusRelated &&
        previous.isConnectionTarget === next.isConnectionTarget &&
        previous.connectionApproach?.x === next.connectionApproach?.x &&
        previous.connectionApproach?.y === next.connectionApproach?.y &&
        previous.isConnecting === next.isConnecting &&
        previous.referenceSelectionState === next.referenceSelectionState &&
        previous.showPanel === next.showPanel &&
        (previous.panelWidth === next.panelWidth || (!previous.showPanel && !next.showPanel)) &&
        previous.showImageInfo === next.showImageInfo &&
        previous.readOnly === next.readOnly &&
        previous.connectedNodes === next.connectedNodes &&
        previous.mentionReferences === next.mentionReferences &&
        previous.now === next.now &&
        (previous.renderPanel === next.renderPanel || (!previous.showPanel && !next.showPanel)) &&
        (previous.renderNodeContent === next.renderNodeContent || !canvasNodeUsesCustomContent(next.data.type)) &&
        previous.batchCount === next.batchCount &&
        previous.groupChildCount === next.groupChildCount &&
        previous.groupCoverNodes === next.groupCoverNodes &&
        previous.isGroupDropTarget === next.isGroupDropTarget &&
        previous.batchExpanded === next.batchExpanded &&
        previous.batchClosing === next.batchClosing &&
        previous.batchOpening === next.batchOpening &&
        previous.batchRecovering === next.batchRecovering &&
        previous.batchMotion?.x === next.batchMotion?.x &&
        previous.batchMotion?.y === next.batchMotion?.y &&
        previous.batchMotion?.index === next.batchMotion?.index &&
        previous.onMouseDown === next.onMouseDown &&
        previous.onHoverStart === next.onHoverStart &&
        previous.onHoverEnd === next.onHoverEnd &&
        previous.onConnectStart === next.onConnectStart &&
        previous.onResize === next.onResize &&
        previous.onContentChange === next.onContentChange &&
        previous.onUpdateNodeMetadata === next.onUpdateNodeMetadata &&
        previous.onTitleChange === next.onTitleChange &&
        previous.onToggleGroupCollapsed === next.onToggleGroupCollapsed &&
        previous.onOpenStackFocus === next.onOpenStackFocus &&
        previous.onConvertNoteToText === next.onConvertNoteToText &&
        previous.onChangeGroupAccentColor === next.onChangeGroupAccentColor &&
        previous.onChangeGroupFolderStyle === next.onChangeGroupFolderStyle &&
        previous.onToggleBatch === next.onToggleBatch &&
        previous.onSetBatchPrimary === next.onSetBatchPrimary &&
        previous.onRetry === next.onRetry &&
        previous.onUpload === next.onUpload &&
        previous.onViewImage === next.onViewImage &&
        previous.onEditAnchorCard === next.onEditAnchorCard &&
        previous.anchorCardRemoteRevision === next.anchorCardRemoteRevision &&
        previous.onCapturePanoramaView === next.onCapturePanoramaView &&
        previous.onExportPanoramaFourViews === next.onExportPanoramaFourViews &&
        previous.onOpenMediaVersions === next.onOpenMediaVersions &&
        previous.onOpenTextEditor === next.onOpenTextEditor &&
        previous.onSelectReference === next.onSelectReference &&
        previous.onContextMenu === next.onContextMenu
    );
}

/** 分组节点唯一权威标题控制条：展开态与折叠态共用，提供折叠切换、唯一可编辑标题（双击/铅笔按钮）、子节点计数徽章与 7 色圆点色盘。 */
function GroupHeaderBar({
    title,
    childCount,
    collapsed,
    visualFolder,
    folderStyle,
    accentColor,
    palette,
    folderPalette,
    theme,
    readOnly,
    editing,
    draft,
    titleInputRef,
    onDraftChange,
    onEditTitle,
    onCommitTitle,
    onCancelTitle,
    onToggleCollapsed,
    onChangeAccentColor,
    onChangeFolderStyle,
}: {
    title: string;
    childCount: number;
    collapsed: boolean;
    visualFolder: boolean;
    folderStyle: CanvasGroupFolderStyle;
    accentColor?: CanvasGroupAccentColor;
    palette: ReturnType<typeof resolveCanvasGroupAccentPalette>;
    folderPalette: (typeof CANVAS_GROUP_FOLDER_STYLES)[CanvasGroupFolderStyle]["light"] | null;
    theme: CanvasTheme;
    readOnly: boolean;
    editing: boolean;
    draft: string;
    titleInputRef: React.RefObject<HTMLInputElement | null>;
    onDraftChange: (value: string) => void;
    onEditTitle: () => void;
    onCommitTitle: () => void;
    onCancelTitle: () => void;
    onToggleCollapsed: () => void;
    onChangeAccentColor: (color: CanvasGroupAccentColor) => void;
    onChangeFolderStyle?: (style: CanvasGroupFolderStyle) => void;
}) {
    const [paletteOpen, setPaletteOpen] = useState(false);
    const popoverRef = useRef<HTMLDivElement>(null);

    useEffect(() => {
        if (!paletteOpen) return;
        const handleOutside = (event: PointerEvent) => {
            if (event.target instanceof Node && popoverRef.current?.contains(event.target)) return;
            setPaletteOpen(false);
        };
        const handleKeyDown = (event: KeyboardEvent) => {
            if (event.key === "Escape") setPaletteOpen(false);
        };
        window.addEventListener("pointerdown", handleOutside, true);
        window.addEventListener("keydown", handleKeyDown);
        return () => {
            window.removeEventListener("pointerdown", handleOutside, true);
            window.removeEventListener("keydown", handleKeyDown);
        };
    }, [paletteOpen]);

    const currentDot = accentColor ? CANVAS_GROUP_ACCENT_STYLES[accentColor]?.dot : theme.node.muted;

    return (
        <div
            data-group-header
            className={`flex w-full shrink-0 items-center justify-between gap-2 px-3 ${collapsed && !visualFolder ? "h-full" : "self-start border-b py-2"}`}
            style={{
                background: folderPalette?.tabBg ?? palette?.headerBg ?? "transparent",
                borderColor: folderPalette?.border ?? palette?.border ?? theme.node.stroke,
                color: folderPalette?.text ?? palette?.title ?? theme.node.text,
            }}
        >
            <div className="flex min-w-0 flex-1 items-center gap-2">
                <button
                    type="button"
                    data-canvas-no-drag
                    data-group-collapse-toggle
                    disabled={readOnly}
                    aria-label={collapsed ? "展开分组" : "折叠分组"}
                    title={collapsed ? "展开分组" : "折叠分组"}
                    className="inline-flex size-6 shrink-0 items-center justify-center rounded-md transition-colors hover:bg-black/10 disabled:cursor-not-allowed disabled:opacity-40 dark:hover:bg-white/10"
                    onMouseDown={stopEventPropagation}
                    onPointerDown={stopEventPropagation}
                    onDoubleClick={stopEventPropagation}
                    onClick={(event) => {
                        event.stopPropagation();
                        onToggleCollapsed();
                    }}
                >
                    {collapsed ? <ChevronRight className="size-4" /> : <ChevronDown className="size-4" />}
                </button>
                {editing ? (
                    <input
                        ref={titleInputRef}
                        autoFocus
                        data-canvas-no-drag
                        value={draft}
                        maxLength={64}
                        aria-label="分组名称"
                        className="h-6 min-w-16 flex-1 rounded bg-black/5 px-1.5 text-xs font-semibold outline-none ring-1 ring-current/30 dark:bg-white/10"
                        style={{ color: palette?.title ?? theme.node.text }}
                        onMouseDown={stopEventPropagation}
                        onPointerDown={stopEventPropagation}
                        onDoubleClick={stopEventPropagation}
                        onChange={(event) => onDraftChange(event.target.value)}
                        onFocus={(event) => {
                            const input = event.currentTarget;
                            input.setSelectionRange(0, input.value.length, "backward");
                            input.scrollLeft = 0;
                        }}
                        onBlur={onCommitTitle}
                        onKeyDown={(event) => {
                            if (event.key === "Enter") event.currentTarget.blur();
                            if (event.key === "Escape") onCancelTitle();
                        }}
                    />
                ) : (
                    <div
                        className="group/title flex min-w-0 items-center gap-1"
                        onDoubleClick={(event) => {
                            if (readOnly) return;
                            event.stopPropagation();
                            onEditTitle();
                        }}
                    >
                        <span className="truncate text-xs font-semibold" title={title}>
                            {title}
                        </span>
                        {!readOnly ? (
                            <button
                                type="button"
                                data-canvas-no-drag
                                data-group-rename-trigger
                                aria-label={`编辑分组名称：${title}`}
                                title="重命名分组"
                                className="inline-flex size-5 shrink-0 items-center justify-center rounded opacity-55 transition-opacity hover:bg-black/10 hover:opacity-100 group-hover/title:opacity-100 dark:hover:bg-white/10"
                                onMouseDown={stopEventPropagation}
                                onPointerDown={stopEventPropagation}
                                onDoubleClick={stopEventPropagation}
                                onClick={(event) => {
                                    event.stopPropagation();
                                    onEditTitle();
                                }}
                            >
                                <Pencil className="size-3" />
                            </button>
                        ) : null}
                    </div>
                )}
                <span
                    data-group-child-badge
                    className="inline-flex shrink-0 items-center rounded-full px-2 py-0.5 text-[11px] font-medium tabular-nums"
                    style={{
                        background: palette?.badgeBg ?? theme.toolbar.panel,
                        color: palette?.badgeText ?? theme.node.muted,
                    }}
                >
                    {childCount} 个节点
                </span>
            </div>
            {!readOnly ? (
                <div ref={popoverRef} className="relative shrink-0" data-canvas-no-drag>
                    <button
                        type="button"
                        data-canvas-no-drag
                        data-group-accent-trigger
                        aria-label="切换分组颜色"
                        aria-expanded={paletteOpen}
                        title="切换分组颜色"
                        className="inline-flex h-6 items-center gap-1.5 rounded-md px-1.5 text-xs transition-colors hover:bg-black/10 dark:hover:bg-white/10"
                        onMouseDown={stopEventPropagation}
                        onPointerDown={stopEventPropagation}
                        onClick={(event) => {
                            event.stopPropagation();
                            setPaletteOpen((open) => !open);
                        }}
                    >
                        <span className="size-3 rounded-full border border-black/15" style={{ background: currentDot }} />
                        <Palette className="size-3.5 opacity-75" />
                    </button>
                    {paletteOpen ? (
                        <div
                            data-canvas-no-drag
                            data-group-accent-popover
                            role="dialog"
                            aria-label="分组外观与语义色盘"
                            className="absolute right-0 top-full z-[90] mt-1.5 w-52 space-y-2.5 rounded-xl border p-2.5 shadow-lg backdrop-blur-xl"
                            style={{ background: theme.toolbar.panel, borderColor: theme.toolbar.border, color: theme.node.text }}
                            onMouseDown={stopEventPropagation}
                            onPointerDown={stopEventPropagation}
                        >
                            <div>
                                <div className="mb-1.5 text-[11px] font-medium opacity-60">分组配色</div>
                                <div role="listbox" aria-label="分组语义色盘" className="flex items-center gap-1.5">
                                    {CANVAS_GROUP_ACCENT_ORDER.map((color) => {
                                        const info = CANVAS_GROUP_ACCENT_STYLES[color];
                                        const active = accentColor === color;
                                        return (
                                            <button
                                                key={color}
                                                type="button"
                                                role="option"
                                                aria-selected={active}
                                                aria-label={info.label}
                                                title={info.label}
                                                data-group-accent-option={color}
                                                className="relative flex size-6 items-center justify-center rounded-full border transition-transform hover:scale-110 focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-2"
                                                style={{
                                                    background: info.dot,
                                                    borderColor: active ? theme.node.text : "rgba(255,255,255,0.4)",
                                                }}
                                                onClick={(event) => {
                                                    event.stopPropagation();
                                                    onChangeAccentColor(color);
                                                    setPaletteOpen(false);
                                                }}
                                            >
                                                {active ? <Check className="size-3.5 text-white stroke-[2.5]" /> : null}
                                            </button>
                                        );
                                    })}
                                </div>
                            </div>
                            {onChangeFolderStyle ? (
                                <div className="border-t pt-2" style={{ borderColor: theme.toolbar.border }}>
                                    <div className="mb-1.5 text-[11px] font-medium opacity-60">折叠外观</div>
                                    <div className="grid grid-cols-3 gap-1">
                                        {CANVAS_GROUP_FOLDER_STYLE_ORDER.map((styleId) => {
                                            const info = CANVAS_GROUP_FOLDER_STYLES[styleId];
                                            const active = folderStyle === styleId;
                                            return (
                                                <button
                                                    key={styleId}
                                                    type="button"
                                                    aria-pressed={active}
                                                    data-group-folder-style-option={styleId}
                                                    title={info.description}
                                                    className="h-6 cursor-pointer rounded-md border px-1.5 text-[11px] font-medium transition-colors"
                                                    style={{
                                                        borderColor: active ? theme.node.activeStroke : theme.toolbar.border,
                                                        background: active ? theme.toolbar.activeBg : "transparent",
                                                        color: active ? theme.toolbar.activeText : theme.node.text,
                                                    }}
                                                    onClick={(event) => {
                                                        event.stopPropagation();
                                                        onChangeFolderStyle(styleId);
                                                        setPaletteOpen(false);
                                                    }}
                                                >
                                                    {info.label}
                                                </button>
                                            );
                                        })}
                                    </div>
                                </div>
                            ) : null}
                        </div>
                    ) : null}
                </div>
            ) : null}
        </div>
    );
}

