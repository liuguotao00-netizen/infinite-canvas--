import React, { lazy, Suspense, useEffect, useRef, useState, useSyncExternalStore } from "react";
import type { ReactNode } from "react";
import { useParams } from "react-router";
import { Tooltip } from "antd";
import { ChevronRight, Image as ImageIcon, ImageOff, Maximize2, Music2, Pause, Play, RefreshCw, Star, Video, VideoOff } from "lucide-react";
import { canRetryGeneration } from "../../generation/domain/batch";
import { useResourceAccessState, useResourceAccessUrl } from "@/shared/hooks/use-resource-access-url";

import { CANVAS_GLASS_BACKDROP_CLASS, canvasThemes } from "@/shared/lib/canvas-theme";
import { pickImageSource } from "@/shared/lib/image-thumbnail";
import { formatDuration } from "@/shared/lib/image-utils";
import { getImagePreviewRevision, previewUrlFor, subscribeImagePreviews } from "@/shared/media/image-storage";
import { useThemeStore } from "@/shared/stores/use-theme-store";

import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";



import { prepareCanvasImage } from "@/features/canvas/services/canvas-image-loader";
import { hydrateCanvasVideoPreview } from "@/features/canvas/services/canvas-video-preview";




import { BatchFrame } from "./canvas-node-parts";
import { CanvasAudioPlayer } from "./canvas-audio-player";
import { useCanvasMediaRuntime } from "./canvas-media-runtime";
import { CanvasVideoSubtitleOverlay } from "./canvas-video-subtitle-overlay";
import { DEFAULT_SUBTITLE_STYLE } from "../../media/domain/video-subtitle";
import { useSharedCanvasNow } from "../[id]/hooks/use-canvas-generation-store";

const CanvasPanoramaViewer = lazy(() => import("./canvas-panorama-viewer"));

import type { CanvasNodeProps, NodeContentRendererProps } from "./canvas-node-types";



export function LoadingContent({ node, theme, now }: Pick<NodeContentRendererProps, "node" | "theme" | "now">) {
    const startTimeRef = useRef(Date.now());
    const sharedNow = useSharedCanvasNow(now === undefined);
    const currentNow = now ?? sharedNow;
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

export function ErrorContent({ node, theme, onRetry }: Pick<NodeContentRendererProps, "node" | "theme" | "onRetry">) {
    return (
        <div className="flex max-w-[260px] flex-col items-center gap-3 px-5 text-center">
            <div className="text-xs leading-5 text-red-300">{node.metadata?.errorDetails || "生成失败"}</div>
            {canRetryGeneration(node) && <button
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
            </button>}
        </div>
    );
}

export function UnknownNodeContent({ theme }: Pick<NodeContentRendererProps, "theme">) {
    return (
        <div className="flex h-full w-full items-center justify-center text-sm" style={{ color: theme.node.placeholder }}>
            未知节点
        </div>
    );
}

/** 媒体资源 404 或已被清理时的统一占位视图（不依赖后端 GET 内存改写）。 */
function CleanedMediaPlaceholder({ kind, theme }: { kind: "image" | "video"; theme: NodeContentRendererProps["theme"] }) {
    const Icon = kind === "video" ? VideoOff : ImageOff;
    return (
        <div
            role="status"
            aria-label="素材已清理"
            className="flex h-full w-full flex-col items-center justify-center gap-2 px-4 text-center"
            style={{ background: theme.node.fill, color: theme.node.placeholder }}
        >
            <div className="flex size-12 items-center justify-center rounded-2xl" style={{ background: theme.toolbar.activeBg }}>
                <Icon className="size-5 opacity-60" aria-hidden="true" />
            </div>
            <span className="text-xs font-medium" style={{ color: theme.node.text }}>
                素材已清理
            </span>
            <span className="text-[11px] opacity-60">原素材已过期清理或无法访问</span>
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

export function ImageNodeContent(props: NodeContentRendererProps) {
    if (!props.node.metadata?.content && !props.node.metadata?.storageKey && !props.node.metadata?.previewContent && props.isBatchRoot) {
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
    if (!props.node.metadata?.content && !props.node.metadata?.storageKey && !props.node.metadata?.previewContent) return <EmptyImageContent {...props} />;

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

export function PanoramaNodeContent(props: NodeContentRendererProps) {
    const content = props.node.metadata?.content || props.node.metadata?.previewContent;
    const hasStorageKey = Boolean(props.node.metadata?.storageKey);
    const resolvedSrc = useResourceAccessUrl(props.node.metadata?.storageKey, content, { fallbackWhileLoading: !hasStorageKey });
    if (!resolvedSrc) return <ImageNodeContent {...props} />;
    const proxyGeneratedPanorama = Boolean(props.node.metadata?.taskId) && !props.node.metadata?.storageKey;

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

export function EmptyImageContent({ node, theme, isBatchRoot, batchCount, batchExpanded, batchOpening, batchRecovering, onToggleBatch }: NodeContentRendererProps) {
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

export function VideoNodeContent({ node, theme, isSelected, onViewImage, onResize, onConvertDraft, isConvertingDraft = false }: NodeContentRendererProps) {
    const videoRef = useRef<HTMLVideoElement>(null);
    const { playback, persistNodeMetadata } = useCanvasMediaRuntime();
    const playbackOwner = `video:${node.id}`;
    const [isPlaying, setIsPlaying] = useState(false);
    const [mediaDurationMs, setMediaDurationMs] = useState(0);
    const [videoTime, setVideoTime] = useState(0);
    const [submittingDraft, setSubmittingDraft] = useState(false);
    const convertingDraft = submittingDraft || isConvertingDraft;
    const videoDuration = mediaDurationMs / 1000;
    const hasVideoStorageKey = Boolean(node.metadata?.storageKey);
    const previewContent = node.metadata?.previewContent?.trim() || "";
    const { url: videoSrc, missing: videoResourceMissing } = useResourceAccessState(node.metadata?.storageKey, node.metadata?.content || "", {
        variant: "playback",
        fallbackWhileLoading: !hasVideoStorageKey,
    });
    const [videoLoadErrorSrc, setVideoLoadErrorSrc] = useState("");
    const videoBroken = videoResourceMissing || (Boolean(videoSrc) && videoLoadErrorSrc === videoSrc);
    const [posterUrl, setPosterUrl] = useState("");
    useEffect(() => playback.registerExternal(playbackOwner, () => videoRef.current?.pause()), [playback, playbackOwner]);
    const togglePlayback = () => {
        const video = videoRef.current;
        if (!video) return;
        if (video.paused) void video.play().catch(() => undefined);
        else video.pause();
    };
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
    useEffect(() => {
        if (!isSelected) videoRef.current?.pause();
        if (isSelected) videoRef.current?.focus({ preventScroll: true });
        else if (document.activeElement === videoRef.current) videoRef.current?.blur();
    }, [isSelected, node.metadata?.content]);
    if (videoBroken) {
        return <CleanedMediaPlaceholder kind="video" theme={theme} />;
    }
    if (!node.metadata?.content && !videoSrc && !previewContent)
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
            {videoSrc ? <video ref={videoRef} src={videoSrc} poster={posterUrl || previewContent || undefined} tabIndex={-1} playsInline preload="metadata" className="h-full w-full object-contain outline-none" onLoadStart={() => { setVideoTime(0); setMediaDurationMs(0); }} onError={() => setVideoLoadErrorSrc(videoSrc)} onLoadedMetadata={(event) => { const video = event.currentTarget; const durationMs = Number.isFinite(video.duration) ? Math.round(video.duration * 1000) : 0; setMediaDurationMs(durationMs); if (video.currentSrc === video.src) { onResize(node.id, video.videoWidth, video.videoHeight, undefined, node); if (durationMs > 0 && durationMs !== node.metadata?.durationMs) persistNodeMetadata(node.id, { durationMs }, { storageKey: node.metadata?.storageKey, content: node.metadata?.content }); } }} onTimeUpdate={(event) => setVideoTime(event.currentTarget.currentTime)} onPlay={() => { playback.claimExternal(playbackOwner); setIsPlaying(true); }} onPause={() => setIsPlaying(false)} onKeyDown={(event) => { if (isSelected && event.code === "Space") { event.preventDefault(); event.stopPropagation(); togglePlayback(); } }} /> : previewContent ? <img src={previewContent} alt={node.title} draggable={false} className="h-full w-full object-contain" /> : <div className="h-full w-full" />}
            <CanvasVideoSubtitleOverlay entries={node.metadata?.subtitleEntries} style={node.metadata?.subtitleStyle || DEFAULT_SUBTITLE_STYLE} timeMs={videoTime * 1000} />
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

export function AudioNodeContent({ node, theme }: NodeContentRendererProps) {
    const hasSource = Boolean(node.metadata?.storageKey?.trim() || node.metadata?.content?.trim());
    if (!hasSource)
        return (
            <div className="flex h-full w-full flex-col items-center justify-center gap-2" style={{ color: theme.node.placeholder }}>
                <Music2 className="size-7 opacity-35" />
                <span className="text-sm">空音频节点</span>
            </div>
        );
    return (
        <div className="h-full w-full overflow-hidden rounded-[inherit]">
            <CanvasAudioPlayer node={node} theme={theme} />
        </div>
    );
}

export function ImageContent({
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
    const content = node.metadata?.content || node.metadata?.previewContent || "";
    const storageKey = node.metadata?.storageKey;
    const { url: resolvedContent, missing: resourceMissing } = useResourceAccessState(storageKey, content);
    const [loadErrorSrc, setLoadErrorSrc] = useState("");
    const previewKey = `canvas-node:${projectId}:${node.id}`;
    const previewSource = `${node.metadata?.primaryImageId || ""}:${node.metadata?.taskId || ""}:${storageKey || content}`;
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
    const imageBroken = resourceMissing || (Boolean(imageSource) && loadErrorSrc === imageSource);
    useEffect(() => {
        if (!desiredSource || resourceMissing) return;
        const controller = new AbortController();
        void prepareCanvasImage(desiredSource, controller.signal).catch(() => undefined);
        return () => controller.abort();
    }, [desiredSource, resourceMissing]);

    return (
        <BatchFrame batchCount={isBatchRoot ? batchCount : 0} batchExpanded={batchExpanded} batchOpening={batchOpening} batchRecovering={batchRecovering} onToggleBatch={onToggleBatch}>
            <div className="h-full w-full overflow-hidden rounded-[inherit]">
                {imageBroken ? (
                    <CleanedMediaPlaceholder kind="image" theme={theme} />
                ) : (
                    media ?? (
                        <img
                            src={imageSource}
                            alt={node.title}
                            draggable={false}
                            onLoad={(event) => {
                                const image = event.currentTarget;
                                if (loadErrorSrc === imageSource) setLoadErrorSrc("");
                                if (imageSource === resolvedContent && image.currentSrc === image.src) onResize?.(node.id, image.naturalWidth, image.naturalHeight, undefined, node);
                            }}
                            onError={() => {
                                if (imageSource) setLoadErrorSrc(imageSource);
                            }}
                            onDragStart={(event) => event.preventDefault()}
                            className={`pointer-events-none block h-full w-full select-none ${node.metadata?.freeResize ? "object-fill" : "object-contain"}`}
                        />
                    )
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
