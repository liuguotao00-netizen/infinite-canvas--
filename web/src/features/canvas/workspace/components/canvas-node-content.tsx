"use client";

import React, { useEffect, useState } from "react";
import type { ReactNode } from "react";


import { Pencil } from "lucide-react";

import { useResourceAccessUrl } from "@/shared/hooks/use-resource-access-url";

import { type CanvasTheme } from "@/shared/lib/canvas-theme";




import { CanvasResourceMentionTextarea } from "./canvas-resource-mention-textarea";
import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";
import { isCanvasImageNodeType } from "../utils/canvas-panorama";



import { hydrateCanvasVideoPreview } from "@/features/canvas/services/canvas-video-preview";
import { CanvasTextLeaseIndicator } from "./use-canvas-text-lease";
import { CanvasFileUploadContent } from "./canvas-file-upload-content";


import { NodeTypeIcon } from "./canvas-node-parts";




import type { NodeContentRendererProps } from "./canvas-node-types";
import { AudioNodeContent, EmptyImageContent, ErrorContent, ImageContent, ImageNodeContent, LoadingContent, PanoramaNodeContent, UnknownNodeContent, VideoNodeContent } from "./canvas-node-media-content";

export function NodeContent(props: NodeContentRendererProps): React.JSX.Element | null {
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


const NODE_EXTERNAL_HEADER_MIN_SCALE = 0.35;

export function formatMediaDimensionLabel(node: CanvasNodeData, hasVisualMediaContent: boolean) {
    const width = node.metadata?.naturalWidth;
    const height = node.metadata?.naturalHeight;
    if (!hasVisualMediaContent || !Number.isFinite(width) || !Number.isFinite(height) || !width || !height || width <= 0 || height <= 0) return null;
    return `${Math.round(width)}*${Math.round(height)}`;
}

export function NodeExternalHeader({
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

export function CanvasNodeLodContent({ node, theme, scale, now }: { node: CanvasNodeData; theme: CanvasTheme; scale: number; now?: number }) {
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
    const [posterUrl, setPosterUrl] = useState("");
    useEffect(() => {
        if (!videoSrc) return;
        let cancelled = false;
        void hydrateCanvasVideoPreview(node, videoSrc)
            .then((url) => {
                if (!cancelled && url) setPosterUrl(url);
            })
            .catch(() => undefined);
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

