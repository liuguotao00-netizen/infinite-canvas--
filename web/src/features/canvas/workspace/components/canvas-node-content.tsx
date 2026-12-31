import React, { useEffect, useMemo, useRef, useState } from "react";
import type { ReactNode } from "react";


import { Pencil, Type } from "lucide-react";

import { type CanvasTheme } from "@/shared/lib/canvas-theme";

import { canvasRichTextHTML } from "@/features/canvas/lib/canvas-rich-text";
import { isMarkdownText, resolveCanvasTextContent } from "@/features/canvas/lib/canvas-text-format";
import { canvasTextFontSize } from "@/features/canvas/lib/canvas-text-scale";

import { MarkdownTextPreview } from "./canvas-markdown-text-preview";
import { CanvasResourceMentionTextarea } from "./canvas-resource-mention-textarea";
import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";
import { isCanvasImageNodeType } from "../utils/canvas-panorama";



import type { CanvasNodeRenderLOD } from "@/features/canvas/lib/canvas-node-lod";
import { CanvasTextLeaseIndicator } from "./use-canvas-text-lease";
import { resolveMediaUploadStatus } from "@/features/canvas/lib/canvas-file-upload";
import { CanvasFileUploadContent } from "./canvas-file-upload-content";
import { CanvasVideoPosterThumb } from "../shared/canvas-video-poster-thumb";


import { NodeTypeIcon } from "./canvas-node-parts";
import { CANVAS_NODE_DRAG_MIME } from "./canvas-node-reference-bar";




import type { NodeContentRendererProps } from "./canvas-node-types";
import { AudioNodeContent, CanvasEmptyNodePlaceholder, EmptyImageContent, ErrorContent, ImageContent, ImageNodeContent, LoadingContent, UnknownNodeContent, VideoNodeContent } from "./canvas-node-media-content";
import { ColorGradeNodeContent } from "./canvas-color-grade-node-content";
import { MediaConversionNodeContent } from "./canvas-media-conversion-node-content";
import { PanoramaNodeContent } from "./canvas-panorama-node-content";
import { AnchorCardNodeContent } from "./canvas-anchor-card-content";
import { CanvasNoteNodeContent } from "./canvas-note-node-content";

export function NodeContent(props: NodeContentRendererProps): React.JSX.Element | null {
    const status = props.node.metadata?.status;
    const isGenerating = status === "loading" || status === "stopping";
    const hasVisualOutput = Boolean(
        props.node.metadata?.content || props.node.metadata?.storageKey || props.node.metadata?.previewContent,
    );
    const prevNodeRef = useRef<{ id: string; wasGenerating: boolean }>({
        id: props.node.id,
        wasGenerating: isGenerating,
    });
    const [revealing, setRevealing] = useState(false);

    // 首帧同步判定是否刚由生成态成功切入成图态，彻底消除成图首帧闪现后再柔焦的 1 帧跳变。
    const justFinished =
        prevNodeRef.current.id === props.node.id &&
        prevNodeRef.current.wasGenerating &&
        !isGenerating &&
        status !== "error" &&
        status !== "stopped" &&
        hasVisualOutput;
    const revealOnMount = justFinished || revealing;

    useEffect(() => {
        const prev = prevNodeRef.current;
        const finishedNow =
            prev.id === props.node.id &&
            prev.wasGenerating &&
            !isGenerating &&
            status !== "error" &&
            status !== "stopped" &&
            hasVisualOutput;
        prevNodeRef.current = { id: props.node.id, wasGenerating: isGenerating };

        if (finishedNow) {
            setRevealing(true);
            const timer = window.setTimeout(() => setRevealing(false), 1400);
            return () => window.clearTimeout(timer);
        }
        if (isGenerating || prev.id !== props.node.id) {
            setRevealing(false);
        }
    }, [hasVisualOutput, isGenerating, props.node.id, status]);

    if (props.node.type === CanvasNodeType.Group) return null;
    if (props.node.metadata?.fileUpload) {
        // 视觉媒体上传进度统一由底部 MediaBottomInfoOverlay 承接，音频上传状态由卡片居中文字承接。
        return (
            <CanvasFileUploadContent
                node={props.node}
                theme={props.theme}
                onRetry={props.onUpload}
            />
        );
    }
    if ((props.node.type === CanvasNodeType.Config || props.node.type === CanvasNodeType.Director) && props.renderNodeContent) {
        const rendered = props.renderNodeContent(props.node);
        if (rendered == null || rendered === false) return null;
        return <>{rendered}</>;
    }
    if (props.isBatchRoot) {
        return props.node.type === CanvasNodeType.Panorama ? (
            <PanoramaNodeContent {...props} revealOnMount={revealOnMount} />
        ) : (
            <ImageNodeContent {...props} revealOnMount={revealOnMount} />
        );
    }
    if (status === "stopped") return (
        <div className="flex h-full w-full flex-col items-center justify-center gap-3" style={{ color: props.theme.node.muted }}>
            <span className="text-sm">已停止</span>
            <button type="button" className="rounded-full border px-3 py-1.5 text-xs" style={{ color: props.theme.node.text, background: props.theme.toolbar.panel, borderColor: props.theme.toolbar.border }} onMouseDown={(event) => event.stopPropagation()} onClick={(event) => { event.stopPropagation(); props.onRetry?.(props.node); }}>重新生成</button>
        </div>
    );
    if (isGenerating && (props.node.type !== CanvasNodeType.Text || !props.node.metadata?.content)) return <LoadingContent node={props.node} theme={props.theme} now={props.now} />;
    if (status === "error") return <ErrorContent node={props.node} theme={props.theme} onRetry={props.onRetry} />;

    const Renderer = nodeContentRenderers[props.node.type];
    return Renderer ? <Renderer {...props} revealOnMount={revealOnMount} /> : <UnknownNodeContent theme={props.theme} />;
}

const nodeContentRenderers = {
    [CanvasNodeType.Text]: TextContent,
    [CanvasNodeType.Note]: NoteContentAdapter,
    [CanvasNodeType.Image]: ImageNodeContent,
    [CanvasNodeType.Panorama]: PanoramaNodeContent,
    [CanvasNodeType.Character]: AnchorCardNodeContent,
    [CanvasNodeType.Product]: AnchorCardNodeContent,
    [CanvasNodeType.ColorGrade]: ColorGradeNodeContent,
    [CanvasNodeType.MediaConversion]: MediaConversionNodeContent,
    [CanvasNodeType.Config]: EmptyImageContent,
    [CanvasNodeType.Video]: VideoNodeContent,
    [CanvasNodeType.Audio]: AudioNodeContent,
    [CanvasNodeType.Director]: EmptyImageContent,
} satisfies Partial<Record<CanvasNodeType, (props: NodeContentRendererProps) => ReactNode>>;


function NoteContentAdapter(props: NodeContentRendererProps) {
    return (
        <CanvasNoteNodeContent
            node={props.node}
            isSelected={props.isSelected}
            readOnly={props.readOnly}
            onContentChange={(content) => props.onContentChange(props.node.id, content)}
            onUpdateMetadata={props.onUpdateNodeMetadata ? (patch) => props.onUpdateNodeMetadata?.(props.node.id, patch) : undefined}
            onConvertNoteToText={props.onConvertNoteToText}
            onEditingChange={props.onEditingChange}
        />
    );
}

const CANVAS_RICH_TEXT_CLASS = "block h-full w-full select-text overflow-y-auto break-words bg-transparent px-4 py-4 font-mono [&_a]:underline [&_blockquote]:my-2 [&_blockquote]:rounded-md [&_blockquote]:border-l-2 [&_blockquote]:pl-3 [&_blockquote]:opacity-75 [&_code]:rounded [&_code]:bg-black/6 [&_code]:px-1 dark:[&_code]:bg-white/10 [&_h1]:my-2 [&_h1]:text-[1.55em] [&_h1]:font-semibold [&_h2]:my-2 [&_h2]:text-[1.3em] [&_h2]:font-semibold [&_h3]:my-2 [&_h3]:text-[1.12em] [&_h3]:font-semibold [&_hr]:my-3 [&_hr]:border-0 [&_hr]:border-t [&_hr]:border-current [&_hr]:opacity-20 [&_li]:my-0.5 [&_ol]:my-2 [&_ol]:list-decimal [&_ol]:pl-5 [&_p]:my-1 [&_pre]:my-2 [&_pre]:overflow-x-auto [&_pre]:rounded-md [&_pre]:bg-black/90 [&_pre]:p-2 [&_pre]:text-white [&_ul]:my-2 [&_ul]:list-disc [&_ul]:pl-5";

function TextContent({ node, theme, isEditingContent, textareaRef, mentionReferences, onContentChange, onStopEditing }: NodeContentRendererProps) {
    const fontSize = canvasTextFontSize(node.width, node.height, node.metadata?.fontSize);
    const textStyle = { fontSize: `${fontSize}px`, lineHeight: `${Math.round(fontSize * 1.65)}px`, color: theme.node.text, boxSizing: "border-box" } as React.CSSProperties;
    const richTextHTML = useMemo(() => canvasRichTextHTML(node.metadata?.richText), [node.metadata?.richText]);
    const markdown = isMarkdownText(node);
    const textContent = resolveCanvasTextContent(node);

    const isEmpty = !textContent && !richTextHTML;

    return (
        <div className="flex h-full w-full flex-col overflow-hidden">
            {isEditingContent ? (
                <CanvasResourceMentionTextarea
                    ref={textareaRef}
                    className="block h-full w-full resize-none overflow-y-auto whitespace-pre-wrap break-words border-none bg-transparent p-4 m-0 font-mono outline-none select-text appearance-none"
                    style={textStyle}
                    value={textContent}
                    references={mentionReferences}
                    onChange={(value) => onContentChange(node.id, value)}
                    onBlur={onStopEditing}
                    onKeyDown={(event) => {
                        if (event.key === "Escape") onStopEditing();
                    }}
                    onMouseDown={(event) => event.stopPropagation()}
                    onPointerDown={(event) => event.stopPropagation()}
                    onWheel={(event) => event.stopPropagation()}
                />
            ) : isEmpty ? (
                <CanvasEmptyNodePlaceholder
                    icon={Type}
                    hint={markdown ? "双击输入 Markdown" : "双击输入文字"}
                    theme={theme}
                />
            ) : markdown ? (
                <MarkdownTextPreview content={textContent} theme={theme} fontSize={fontSize} placeholder="双击编辑 Markdown 文本" />
            ) : richTextHTML ? (
                <div className={CANVAS_RICH_TEXT_CLASS} style={textStyle} data-canvas-wheel-intent dangerouslySetInnerHTML={{ __html: richTextHTML }} />
            ) : (
                <div
                    className="block h-full w-full select-text overflow-y-auto whitespace-pre-wrap break-words bg-transparent p-4 font-mono"
                    style={textStyle}
                    data-canvas-wheel-intent
                >
                    {textContent}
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
    return `${Math.round(width)}x${Math.round(height)}`;
}

/**
 * 视觉媒体节点（图片/视频/全景图）内部底部黑色渐变悬浮信息条：
 * - 常规状态下仅悬停柔和显现，上传中/上传失败常驻可见；
 * - 左侧展示自然尺寸（如「尺寸：1024x1024」），右侧展示上传/云端存储状态；
 * - 层级置于画面之上、视频播放栏与全景图按钮（z-20）之下，并按节点类型抬高信息行零遮挡避让底部控件。
 */
export function MediaBottomInfoOverlay({
    node,
    dimensionLabel,
    uploadStatusLabel,
    visible,
    hideUploadStatus = false,
}: {
    node: CanvasNodeData;
    dimensionLabel: string | null;
    uploadStatusLabel?: string | null;
    visible: boolean;
    /** 只读公开分享页隐藏「已上传/仅本机/未上传」状态，避免因安全剥离 storageKey 误报「未上传」。 */
    hideUploadStatus?: boolean;
}) {
    if (hideUploadStatus && !dimensionLabel) return null;
    const status = hideUploadStatus ? null : resolveMediaUploadStatus(node, uploadStatusLabel);
    const hasBottomControls = !node.metadata?.fileUpload && (node.type === CanvasNodeType.Video || node.type === CanvasNodeType.Panorama);
    const paddingClass =
        !hasBottomControls
            ? "pb-2 pt-7"
            : node.type === CanvasNodeType.Panorama
              ? "pb-12 pt-8"
              : "pb-11 pt-8";

    return (
        <div
            data-media-bottom-info-overlay
            aria-hidden={!visible || undefined}
            className={`pointer-events-none absolute inset-x-0 bottom-0 z-[15] flex items-end justify-between gap-2 rounded-b-[inherit] px-3 text-[11px] font-medium tabular-nums leading-none text-white transition-opacity duration-200 motion-reduce:transition-none ${paddingClass} ${
                visible ? "opacity-100" : "opacity-0"
            }`}
            style={{
                background: hasBottomControls
                    ? "linear-gradient(to top, rgba(0, 0, 0, 0.76) 0%, rgba(0, 0, 0, 0.42) 60%, rgba(0, 0, 0, 0) 100%)"
                    : "linear-gradient(to top, rgba(0, 0, 0, 0.72) 0%, rgba(0, 0, 0, 0.32) 55%, rgba(0, 0, 0, 0) 100%)",
                textShadow: "0 1px 2px rgba(0, 0, 0, 0.48)",
            }}
        >
            <span className="min-w-0 truncate">{dimensionLabel ? `尺寸：${dimensionLabel}` : ""}</span>
            {status ? (
                <span
                    className="inline-flex shrink-0 items-center gap-1.5 whitespace-nowrap"
                    style={{ color: status.onDarkTextColor }}
                    title={status.title}
                >
                    <span
                        className={`size-1.5 shrink-0 rounded-full ${status.pulse ? "animate-pulse" : ""}`}
                        style={{ background: status.dotColor }}
                        aria-hidden="true"
                    />
                    <span>{status.text}</span>
                </span>
            ) : null}
        </div>
    );
}

export function NodeExternalHeader({
    node,
    scale,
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
    const title = node.title || "未命名节点";
    const headerWidth = editing
        ? "max(calc(var(--canvas-node-width) * var(--canvas-live-scale, 1)), 280px)"
        : undefined;
    const headerMaxWidth = editing ? undefined : "max(180px, calc(var(--canvas-node-width) * var(--canvas-live-scale, 1)))";
    return (
        <div
            className="absolute bottom-full left-0 z-[65] flex min-h-6 items-center overflow-hidden"
            style={
                {
                    width: headerWidth,
                    maxWidth: headerMaxWidth,
                    "--canvas-node-width": `${node.width}px`,
                    color: active ? theme.node.text : theme.node.label,
                    transform: `scale(var(--canvas-live-inverse-scale, ${inverseScale}))`,
                    transformOrigin: "left bottom",
                } as React.CSSProperties
            }
            onMouseDown={(event) => event.stopPropagation()}
            onPointerDown={(event) => event.stopPropagation()}
            draggable={!editing}
            onDragStart={
                editing
                    ? undefined
                    : (event) => {
                          event.dataTransfer.setData(CANVAS_NODE_DRAG_MIME, node.id);
                          event.dataTransfer.effectAllowed = "linkMove";
                      }
            }
        >
            <div className="flex min-w-0 items-center gap-1 overflow-hidden" style={{ maxWidth: headerMaxWidth }}>
                <NodeTypeIcon type={node.type} theme={theme} />
                {editing ? (
                    <input
                        ref={titleInputRef}
                        autoFocus
                        value={draft}
                        maxLength={64}
                        className="h-6 w-full min-w-20 flex-1 rounded bg-transparent px-1.5 text-xs font-medium outline-none"
                        style={{ color: theme.node.text }}
                        onChange={(event) => onDraftChange(event.target.value)}
                        onFocus={(event) => {
                            const input = event.currentTarget;
                            input.setSelectionRange(0, input.value.length, "backward");
                            input.scrollLeft = 0;
                        }}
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
        </div>
    );
}

function canvasNodeShowsGenerationStatus(node: CanvasNodeData) {
    const status = node.metadata?.status;
    return (status === "loading" || status === "stopping") && (node.type !== CanvasNodeType.Text || !node.metadata?.content);
}

export function CanvasNodeLodContent({ node, theme, scale, renderLOD, now }: { node: CanvasNodeData; theme: CanvasTheme; scale: number; renderLOD?: CanvasNodeRenderLOD; now?: number }) {
    if (canvasNodeShowsGenerationStatus(node)) return <LoadingContent node={node} theme={theme} now={now} />;
    if (isCanvasImageNodeType(node.type) && (node.metadata?.content || node.metadata?.storageKey || node.metadata?.previewContent)) {
        return <ImageContent node={node} scale={scale} renderLOD={renderLOD} isBatchRoot={false} batchCount={0} batchExpanded={false} batchOpening={false} batchRecovering={false} />;
    }
    if (node.type === CanvasNodeType.Video && (node.metadata?.content || node.metadata?.storageKey || node.metadata?.previewContent)) {
        return (
            <CanvasVideoPosterThumb
                storageKey={node.metadata?.storageKey}
                fallbackUrl={node.metadata?.content}
                previewContent={node.metadata?.previewContent}
                alt={node.title}
                draggable={false}
                className="pointer-events-none block h-full w-full select-none object-contain"
                fallbackIcon={
                    <div className="flex h-full w-full items-center justify-center px-3 text-xs opacity-80" style={{ color: theme.node.muted }}>
                        {node.title || "节点"}
                    </div>
                }
            />
        );
    }
    return (
        <div className="flex h-full w-full items-center justify-center px-3 text-xs opacity-80" style={{ color: theme.node.muted }}>
            {node.title || "节点"}
        </div>
    );
}

