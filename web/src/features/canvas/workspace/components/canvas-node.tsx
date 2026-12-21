"use client";

import React, { useCallback, useEffect, useLayoutEffect, useRef, useState } from "react";







import { canvasThemes } from "@/shared/lib/canvas-theme";



import { useThemeStore } from "@/shared/stores/use-theme-store";

import { CanvasNodeType } from "@/shared/types/canvas";
import { isCanvasImageNodeType } from "../utils/canvas-panorama";

import type { CanvasNodeRenderLOD } from "@/features/canvas/lib/canvas-node-lod";


import { useCanvasTextLease } from "./use-canvas-text-lease";

import { hasMediaVersionHistory } from "@/features/canvas/lib/canvas-media-versions";
import { resolveCanvasNodeHighlight } from "@/features/canvas/lib/canvas-node-highlight";
import { ConnectionHandleDot, MediaInfoBadge, MediaVersionBadge, ResizeHandle, type ResizeCorner } from "./canvas-node-parts";



import type { CanvasNodeProps } from "./canvas-node-types";
import { CanvasNodeLodContent, NodeContent, NodeExternalHeader, formatMediaDimensionLabel } from "./canvas-node-content";


export const CanvasNode = React.memo(function CanvasNode({
    data,
    scale,
    renderLOD = "full",
    isSelected,
    isRelated,
    isFocusRelated,
    isConnectionTarget,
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
    // 节点高亮态与影策对齐：判定集中在纯函数中，外壳与 LOD 壳共用同一结果。
    const { nodeState, dataState, highlightShadow } = resolveCanvasNodeHighlight({
        isSelected,
        isRelated,
        isFocusRelated,
        isConnectionTarget,
        activeStroke: theme.node.activeStroke,
        status: data.metadata?.status,
    });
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
                data-node-state={nodeState}
                data-state={dataState}
                aria-readonly={readOnly || undefined}
                className="node-element absolute overflow-hidden rounded-2xl"
                style={{ transform: `translate(${data.position.x}px, ${data.position.y}px)`, width: data.width, height: data.height, background: hasMediaContent ? "transparent" : theme.node.fill, color: theme.node.text, boxShadow: highlightShadow }}
                onMouseEnter={() => {
                    setHovered(true);
                    onHoverStart(data.id);
                }}
                onMouseLeave={() => {
                    setHovered(false);
                    onHoverEnd(data.id);
                }}
                onMouseDownCapture={(event) => {
                    // 低细节壳层同样支持“添加参考”点选，避免缩小时无法选参考节点。
                    if (!referenceSelectionState) return;
                    event.preventDefault();
                    event.stopPropagation();
                    if (event.button === 0 && referenceSelectionState === "available") onSelectReference?.(data.id);
                }}
                onMouseDown={(event) => onMouseDown(event, data.id)}
                onContextMenu={(event) => {
                    if (referenceSelectionState) event.preventDefault();
                    else onContextMenu(event, data.id);
                }}
            >
                <CanvasNodeLodContent node={data} theme={theme} scale={scale} now={now} />
                {!readOnly && !referenceSelectionState && hasMediaVersionHistory(data) && onOpenMediaVersions ? <MediaVersionBadge node={data} theme={theme} onOpen={() => onOpenMediaVersions(data)} /> : null}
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
                data-node-state={nodeState}
                data-state={dataState}
                className={`relative h-full w-full overflow-visible ${isGroup ? "rounded-lg border" : hasImageContent || hasVideoContent ? "rounded-2xl border-0" : "rounded-2xl border-2"}`}
                style={{
                    background: isGroup ? theme.node.panel : hasImageContent || hasVideoContent ? "transparent" : theme.node.fill,
                    borderColor: isGroupDropTarget || isConnectionTarget || isRelated ? theme.node.activeStroke : isGroup || !(hasImageContent || hasVideoContent) ? theme.node.stroke : "transparent",
                    boxShadow: isGroupDropTarget ? `0 0 0 2px ${theme.node.activeStroke}` : highlightShadow,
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

