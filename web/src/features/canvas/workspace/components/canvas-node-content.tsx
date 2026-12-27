import React, { useEffect, useMemo, useState } from "react";
import type { ReactNode } from "react";


import { Pencil } from "lucide-react";

import { useResourceAccessUrl } from "@/shared/hooks/use-resource-access-url";

import { type CanvasTheme } from "@/shared/lib/canvas-theme";
import { resourceStorageLabel, resourceStorageLocation, resourceStorageTitle } from "@/shared/lib/resource-storage-status";

import { canvasRichTextHTML } from "@/features/canvas/lib/canvas-rich-text";
import { isMarkdownText, resolveCanvasTextContent } from "@/features/canvas/lib/canvas-text-format";
import { canvasTextFontSize } from "@/features/canvas/lib/canvas-text-scale";

import { MarkdownTextPreview } from "./canvas-markdown-text-preview";
import { CanvasResourceMentionTextarea } from "./canvas-resource-mention-textarea";
import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";
import { isCanvasImageNodeType } from "../utils/canvas-panorama";



import { hydrateCanvasVideoPreview } from "@/features/canvas/services/canvas-video-preview";
import { CanvasTextLeaseIndicator } from "./use-canvas-text-lease";
import { formatFileUploadStatusLabel } from "@/features/canvas/lib/canvas-file-upload";
import { CanvasFileUploadContent } from "./canvas-file-upload-content";


import { NodeTypeIcon } from "./canvas-node-parts";




import type { NodeContentRendererProps } from "./canvas-node-types";
import { AudioNodeContent, EmptyImageContent, ErrorContent, ImageContent, ImageNodeContent, LoadingContent, PanoramaNodeContent, UnknownNodeContent, VideoNodeContent } from "./canvas-node-media-content";

export function NodeContent(props: NodeContentRendererProps): React.JSX.Element | null {
    if (props.node.type === CanvasNodeType.Group) return null;
    if (props.node.metadata?.fileUpload) {
        return (
            <CanvasFileUploadContent
                node={props.node}
                theme={props.theme}
                onRetry={props.onUpload}
                showInlineProgress={!formatFileUploadStatusLabel(props.node)}
            />
        );
    }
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


const CANVAS_RICH_TEXT_CLASS = "block h-full w-full select-text overflow-y-auto break-words bg-transparent px-4 py-4 font-mono [&_a]:underline [&_blockquote]:my-2 [&_blockquote]:rounded-md [&_blockquote]:border-l-2 [&_blockquote]:pl-3 [&_blockquote]:opacity-75 [&_code]:rounded [&_code]:bg-black/6 [&_code]:px-1 dark:[&_code]:bg-white/10 [&_h1]:my-2 [&_h1]:text-[1.55em] [&_h1]:font-semibold [&_h2]:my-2 [&_h2]:text-[1.3em] [&_h2]:font-semibold [&_h3]:my-2 [&_h3]:text-[1.12em] [&_h3]:font-semibold [&_hr]:my-3 [&_hr]:border-0 [&_hr]:border-t [&_hr]:border-current [&_hr]:opacity-20 [&_li]:my-0.5 [&_ol]:my-2 [&_ol]:list-decimal [&_ol]:pl-5 [&_p]:my-1 [&_pre]:my-2 [&_pre]:overflow-x-auto [&_pre]:rounded-md [&_pre]:bg-black/90 [&_pre]:p-2 [&_pre]:text-white [&_ul]:my-2 [&_ul]:list-disc [&_ul]:pl-5";

function TextContent({ node, theme, isEditingContent, textareaRef, mentionReferences, onContentChange, onStopEditing }: NodeContentRendererProps) {
    const fontSize = canvasTextFontSize(node.width, node.height, node.metadata?.fontSize);
    const textStyle = { fontSize: `${fontSize}px`, lineHeight: `${Math.round(fontSize * 1.65)}px`, color: theme.node.text, boxSizing: "border-box" } as React.CSSProperties;
    const richTextHTML = useMemo(() => canvasRichTextHTML(node.metadata?.richText), [node.metadata?.richText]);
    const markdown = isMarkdownText(node);
    const textContent = resolveCanvasTextContent(node);

    return (
        <div className="flex h-full w-full flex-col overflow-hidden">
            {isEditingContent ? (
                <CanvasResourceMentionTextarea
                    ref={textareaRef}
                    className="block h-full w-full resize-none overflow-y-auto whitespace-pre-wrap break-words border-none bg-transparent p-4 m-0 font-mono outline-none select-text appearance-none"
                    style={textStyle}
                    value={textContent}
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
            ) : markdown ? (
                <MarkdownTextPreview content={textContent} theme={theme} fontSize={fontSize} placeholder="双击编辑 Markdown 文本" />
            ) : richTextHTML ? (
                <div className={CANVAS_RICH_TEXT_CLASS} style={textStyle} onWheelCapture={(event) => event.stopPropagation()} dangerouslySetInnerHTML={{ __html: richTextHTML }} />
            ) : (
                <div
                    className="block h-full w-full select-text overflow-y-auto whitespace-pre-wrap break-words bg-transparent p-4 font-mono"
                    style={textStyle}
                    onWheelCapture={(event) => event.stopPropagation()}
                >
                    {textContent || <span style={{ color: theme.node.placeholder }}>双击编辑文字</span>}
                </div>
            )}
        </div>
    );
}


const NODE_EXTERNAL_HEADER_MIN_SCALE = 0.35;

export function headerIncludesNaturalDimensions(node: CanvasNodeData, hasVisualMediaContent: boolean) {
    if (hasVisualMediaContent) return true;
    if (!node.metadata?.fileUpload) return false;
    return isCanvasImageNodeType(node.type) || node.type === CanvasNodeType.Video;
}

export function formatMediaDimensionLabel(node: CanvasNodeData, includeNaturalSize: boolean) {
    const width = node.metadata?.naturalWidth;
    const height = node.metadata?.naturalHeight;
    if (!includeNaturalSize || !Number.isFinite(width) || !Number.isFinite(height) || !width || !height || width <= 0 || height <= 0) return null;
    return `${Math.round(width)}*${Math.round(height)}`;
}

export function headerMediaStorageMeta(node: CanvasNodeData, hasVisualMedia: boolean, theme: CanvasTheme) {
    if (!hasVisualMedia || node.metadata?.fileUpload) return null;
    if (!isCanvasImageNodeType(node.type) && node.type !== CanvasNodeType.Video) return null;
    const location = resourceStorageLocation(node.metadata?.storageKey);
    const accent = location === "oss" ? "#16a34a" : location === "local" ? "#d97706" : theme.node.muted;
    return {
        label: resourceStorageLabel(node.metadata?.storageKey),
        title: resourceStorageTitle(node.metadata?.storageKey),
        accent,
    };
}

export function NodeExternalHeader({
    node,
    scale,
    dimensionLabel,
    uploadStatusLabel,
    mediaStorageMeta,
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
    uploadStatusLabel?: string | null;
    mediaStorageMeta?: ReturnType<typeof headerMediaStorageMeta>;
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
    const showMetaColumn = Boolean(dimensionLabel || uploadStatusLabel || mediaStorageMeta);
    const spanNodeWidth = showMetaColumn;
    return (
        <div
            className="absolute bottom-full left-0 z-[65] grid min-h-6 grid-cols-[minmax(0,1fr)_auto] items-center gap-x-2 overflow-hidden"
            style={
                {
                    width: spanNodeWidth ? "calc(var(--canvas-node-width) * var(--canvas-live-scale, 1))" : undefined,
                    maxWidth: spanNodeWidth ? undefined : maxHeaderWidth,
                    "--canvas-node-width": `${node.width}px`,
                    color: active ? theme.node.text : theme.node.label,
                    transform: `scale(var(--canvas-live-inverse-scale, ${inverseScale}))`,
                    transformOrigin: "left bottom",
                } as React.CSSProperties
            }
            onMouseDown={(event) => event.stopPropagation()}
            onPointerDown={(event) => event.stopPropagation()}
        >
            <div className="flex min-w-0 items-center gap-1 overflow-hidden" style={{ maxWidth: spanNodeWidth ? undefined : maxHeaderWidth }}>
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
            {showMetaColumn ? (
                <div className="inline-flex max-w-full flex-nowrap items-center justify-end gap-2 whitespace-nowrap text-[10px] font-medium tabular-nums leading-none" style={{ color: theme.node.muted }}>
                    {uploadStatusLabel ? (
                        <span className="inline-flex shrink-0 items-center gap-1" style={{ color: uploadStatusLabel === "上传失败" ? "#f87171" : theme.node.muted }}>
                            {node.metadata?.fileUpload === "uploading" ? <span className="size-1.5 shrink-0 rounded-full bg-current opacity-70" aria-hidden /> : null}
                            {uploadStatusLabel}
                        </span>
                    ) : mediaStorageMeta ? (
                        <span
                            className="inline-flex size-3.5 shrink-0 items-center justify-center"
                            title={mediaStorageMeta.title}
                            aria-label={mediaStorageMeta.label}
                        >
                            <span className="size-1.5 rounded-full" style={{ background: mediaStorageMeta.accent }} aria-hidden />
                        </span>
                    ) : null}
                    {dimensionLabel ? <span className="shrink-0">{dimensionLabel}</span> : null}
                </div>
            ) : null}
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

