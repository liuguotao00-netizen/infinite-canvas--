import React, { useEffect, useRef, useState, useSyncExternalStore } from "react";
import type { ReactNode } from "react";
import { useParams } from "react-router";
import { ChevronRight, Image as ImageIcon, ImageOff, Maximize2, Music2, Pause, Play, RefreshCw, Star, Video, VideoOff } from "lucide-react";
import { canRetryGeneration } from "../../generation/domain/batch";
import { resolveResourceDisplayUrl } from "@/shared/api/resource-access";
import { ResourceVideo } from "@/shared/components/media/resource-media";
import { useResourceAccessState } from "@/shared/hooks/use-resource-access-url";

import { CANVAS_GLASS_BACKDROP_CLASS, canvasThemes } from "@/shared/lib/canvas-theme";
import { pickImageSource } from "@/shared/lib/image-thumbnail";
import { formatDuration } from "@/shared/lib/image-utils";
import { getImagePreviewRevision, previewUrlFor, subscribeImagePreviews } from "@/shared/media/image-storage";
import { useThemeStore } from "@/shared/stores/use-theme-store";

import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";



import { prepareCanvasImage } from "@/features/canvas/services/canvas-image-loader";
import { hydrateCanvasVideoPreview, peekCanvasVideoPreview } from "@/features/canvas/services/canvas-video-preview";
import {
    readCanvasVideoTime,
    rememberCanvasVideoTime,
} from "@/features/canvas/lib/canvas-video-playback-memory";
import {
    bindCanvasVideoHoverPreview,
    stopCanvasVideoHoverPreview,
} from "@/features/canvas/lib/canvas-video-hover-preview";
import type { CanvasNodeRenderLOD } from "@/features/canvas/lib/canvas-node-lod";




import { BatchFrame } from "./canvas-node-parts";
import { CanvasAudioPlayer } from "./canvas-audio-player";
import { useCanvasMediaRuntime } from "./canvas-media-runtime";
import { CanvasVideoSubtitleOverlay } from "./canvas-video-subtitle-overlay";
import { DEFAULT_SUBTITLE_STYLE } from "../../media/domain/video-subtitle";
import { useCanvasNodeTaskProgress, useSharedCanvasNow } from "../[id]/hooks/use-canvas-generation-store";

import type { CanvasNodeProps, NodeContentRendererProps } from "./canvas-node-types";



export function LoadingContent({ node, theme, now }: Pick<NodeContentRendererProps, "node" | "theme" | "now">) {
    const projectId = useParams<{ id: string }>().id ?? "";
    const startTimeRef = useRef(Date.now());
    const sharedNow = useSharedCanvasNow(now === undefined);
    const currentNow = now ?? sharedNow;
    const startedAt = typeof node.metadata?.startedAt === "number" ? node.metadata.startedAt : startTimeRef.current;
    const elapsedMs = Math.max(0, currentNow - startedAt);
    const transientProgress = useCanvasNodeTaskProgress(projectId, node.id);
    const progress = Math.max(0, Math.min(100, Math.round(transientProgress ?? 0)));
    const stopLabel = node.metadata?.status === "stopping" ? node.metadata.errorDetails ? "停止失败，请重试停止" : "正在停止" : "";

    if (node.type === CanvasNodeType.Video) {
        return (
            <div className="flex h-full w-full flex-col justify-between overflow-hidden p-4" style={{ color: theme.node.text }}>
                <div className="flex min-h-0 flex-1 flex-col items-center justify-center gap-3">
                    <div className="size-10 animate-spin rounded-full border-2" style={{ borderColor: theme.node.stroke, borderTopColor: theme.node.activeStroke }} />
                    <div className="text-sm font-medium" style={{ color: theme.node.text }}>
                        {stopLabel || (progress > 0 ? `生成中 ${progress}%` : "生成中")}
                    </div>
                    <span className="rounded-full px-2.5 py-0.5 text-xs tabular-nums" style={{ background: theme.toolbar.panel, color: theme.node.muted }}>
                        {formatDuration(elapsedMs)}
                    </span>
                </div>
                {progress > 0 ? (
                    <div className="space-y-1">
                        <div className="flex items-center justify-between text-[11px] tabular-nums" style={{ color: theme.node.muted }}>
                            <span>进度</span>
                            <span>{progress}%</span>
                        </div>
                        <div className="h-1.5 overflow-hidden rounded-full" style={{ background: theme.node.stroke }}>
                            <div className="h-full rounded-full transition-all" style={{ width: `${progress}%`, background: theme.node.activeStroke }} />
                        </div>
                    </div>
                ) : null}
            </div>
        );
    }

    return (
        <div className="flex h-full w-full flex-col items-center justify-center gap-3" style={{ color: theme.node.text }}>
            <div className="size-10 animate-spin rounded-full border-2" style={{ borderColor: theme.node.stroke, borderTopColor: theme.node.activeStroke }} />
            <span className="text-xs font-medium">{stopLabel || (progress > 0 ? `生成中 ${progress}%` : "生成中")}</span>
            <span className="rounded-full border px-2.5 py-0.5 text-xs tabular-nums" style={{ borderColor: theme.node.stroke, color: theme.node.muted }}>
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
            <div className="text-xs leading-5 text-red-600 dark:text-red-300">{node.metadata?.errorDetails || "生成失败"}</div>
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
            renderLOD={props.renderLOD}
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

/**
 * 画布视频节点内容（单实例按需激活）：
 * - 受控模式下默认未激活且不挂载 <video>，仅渲染静态封面与控制条；
 * - 未激活且 hoverPreviewAllowed 为真时，挂载 350ms 延迟 / 3s 静音悬停速览（按需签发 playback URL）；
 * - 点击播放、拖动进度条、放大预览或选中态按 Space 时立即同步归还悬停解码器并激活主播放槽位；
 * - 失活/卸载时由唯一权威 ResourceVideo 在硬释放硬件解码器前同步保存 currentTime。
 */
export function VideoNodeContent({
    node,
    theme,
    isSelected,
    hoverPreviewAllowed = false,
    mediaActive,
    onMediaPlayRequest,
    onMediaDeactivate,
    onViewImage,
    onResize,
}: NodeContentRendererProps) {
    const containerRef = useRef<HTMLDivElement>(null);
    const videoRef = useRef<HTMLVideoElement>(null);
    const autoPlayPendingRef = useRef(false);
    // 标记当前挂载的 <video> 是否已就绪（恢复完历史进度或用户交互过），防止 loadedmetadata 完成前失活把 currentTime===0 抹零历史进度。
    const seekRestoredRef = useRef(false);
    const prevSelectedRef = useRef(isSelected);
    const { playback, persistNodeMetadata } = useCanvasMediaRuntime();
    const playbackOwner = `video:${node.id}`;
    // 外部传入 onMediaPlayRequest 或显式 mediaActive 时走单实例受控模式；独立渲染（如旧单测）默认激活兼容。
    const isControlled = onMediaPlayRequest !== undefined || mediaActive !== undefined;
    const [localActive, setLocalActive] = useState(true);
    const effectiveMediaActive = isControlled ? Boolean(mediaActive) : localActive;
    const [isPlaying, setIsPlaying] = useState(false);
    const [mediaDurationMs, setMediaDurationMs] = useState(0);
    const [readyVideoSrc, setReadyVideoSrc] = useState("");
    const hasVideoStorageKey = Boolean(node.metadata?.storageKey);
    const previewContent = node.metadata?.previewContent?.trim() || "";
    const rawContent = node.metadata?.content?.trim() || "";
    const cachedRawPoster = !previewContent && rawContent ? peekCanvasVideoPreview(rawContent) : undefined;
    // 未激活视频已有静态封面或缓存封面时，延迟到激活再签发 playback URL，避免大画布批量签发播放链接。
    const needPlaybackAccess = effectiveMediaActive || (!previewContent && !cachedRawPoster);
    const { url: videoSrc, missing: videoResourceMissing } = useResourceAccessState(node.metadata?.storageKey, rawContent, {
        variant: "playback",
        enabled: needPlaybackAccess,
        fallbackWhileLoading: !hasVideoStorageKey,
    });
    const hasMediaSource = Boolean(rawContent || hasVideoStorageKey || videoSrc);
    const sourceIdentity = node.metadata?.storageKey?.trim() || rawContent || videoSrc;
    const rememberedTime = readCanvasVideoTime(node.id, sourceIdentity);
    const [videoTime, setVideoTime] = useState(() => rememberedTime);
    const [videoLoadErrorSrc, setVideoLoadErrorSrc] = useState("");
    const videoBroken = videoResourceMissing || (Boolean(videoSrc) && videoLoadErrorSrc === videoSrc);
    const cachedPoster = previewContent ? undefined : (cachedRawPoster || (videoSrc ? peekCanvasVideoPreview(videoSrc) : undefined));
    const [capturedPoster, setCapturedPoster] = useState<{ source: string; url: string } | null>(null);
    const [posterRetry, setPosterRetry] = useState<{ source: string; attempt: number }>({ source: "", attempt: 0 });
    const [brokenPosterSrc, setBrokenPosterSrc] = useState("");
    const rawPosterUrl = previewContent || cachedPoster || (capturedPoster?.source === videoSrc ? capturedPoster.url : "");
    const resolvedPosterUrl = rawPosterUrl && brokenPosterSrc !== rawPosterUrl ? rawPosterUrl : "";
    const effectiveDurationMs =
        mediaDurationMs > 0
            ? mediaDurationMs
            : typeof node.metadata?.durationMs === "number" && node.metadata.durationMs > 0
              ? node.metadata.durationMs
              : 0;
    const videoDuration = effectiveDurationMs / 1000;
    const displayTime = effectiveMediaActive ? videoTime : rememberedTime;
    const videoReady = effectiveMediaActive && Boolean(videoSrc) && readyVideoSrc === videoSrc;
    const draftStage = node.metadata?.videoDraftStage;
    const draftBadgeLabel =
        draftStage === "final_generating"
            ? "升成片中"
            : draftStage === "draft_ready" ||
                (node.metadata?.videoDraft === true &&
                    draftStage !== "final_ready" &&
                    draftStage !== "draft_generating" &&
                    Boolean(rawContent || hasVideoStorageKey))
              ? "样片"
              : "";

    useEffect(
        () =>
            playback.registerExternal(playbackOwner, () => {
                stopCanvasVideoHoverPreview();
                videoRef.current?.pause();
            }),
        [playback, playbackOwner],
    );

    // 未激活视频节点在 hoverPreviewAllowed 且非断链态挂载 350ms 延迟 / 3s 静音悬停速览，失活或卸载时自动硬释放。
    useEffect(() => {
        if (effectiveMediaActive) {
            stopCanvasVideoHoverPreview();
            return;
        }
        const container = containerRef.current;
        if (!container || !hoverPreviewAllowed || videoBroken || !hasMediaSource) return;
        return bindCanvasVideoHoverPreview(container, {
            resolveSource: () => {
                if (videoSrc) return videoSrc;
                return resolveResourceDisplayUrl(node.metadata?.storageKey, rawContent, "playback").then((url) => url || null);
            },
            canStart: () => !playback.hasActiveAudio(),
        });
    }, [effectiveMediaActive, hasMediaSource, hoverPreviewAllowed, node.metadata?.storageKey, playback, rawContent, videoBroken, videoSrc]);

    const togglePlayback = () => {
        const video = videoRef.current;
        if (!video) return;
        if (video.paused) void video.play?.().catch(() => undefined);
        else video.pause?.();
    };

    const requestPlay = () => {
        stopCanvasVideoHoverPreview();
        if (effectiveMediaActive) {
            togglePlayback();
            return;
        }
        autoPlayPendingRef.current = true;
        if (isControlled) onMediaPlayRequest?.(node.id);
        else setLocalActive(true);
    };

    const handlePosterError = (failedUrl: string) => {
        if (failedUrl.startsWith("blob:") && videoSrc && (posterRetry.source !== videoSrc || posterRetry.attempt < 1)) {
            setCapturedPoster(null);
            setBrokenPosterSrc("");
            setPosterRetry({ source: videoSrc, attempt: posterRetry.source === videoSrc ? posterRetry.attempt + 1 : 1 });
            return;
        }
        setBrokenPosterSrc(failedUrl);
    };

    useEffect(() => {
        const retrying = posterRetry.source === videoSrc && posterRetry.attempt > 0;
        if (previewContent || !videoSrc || videoBroken || (cachedPoster && !retrying)) return;
        let cancelled = false;
        void hydrateCanvasVideoPreview(node, videoSrc)
            .then((url) => {
                if (!cancelled && url) setCapturedPoster({ source: videoSrc, url });
            })
            .catch(() => undefined);
        return () => {
            cancelled = true;
        };
    }, [cachedPoster, node, posterRetry.attempt, posterRetry.source, previewContent, videoBroken, videoSrc]);

    useEffect(() => {
        const wasSelected = prevSelectedRef.current;
        prevSelectedRef.current = isSelected;
        if (isSelected) {
            if (effectiveMediaActive) {
                videoRef.current?.focus({ preventScroll: true });
            } else {
                containerRef.current?.focus({ preventScroll: true });
            }
            return;
        }
        if (document.activeElement === videoRef.current) videoRef.current?.blur();
        if (document.activeElement === containerRef.current) containerRef.current?.blur();
        if (wasSelected && effectiveMediaActive) {
            const video = videoRef.current;
            if (video && !video.paused) {
                try {
                    video.pause();
                } catch {
                    // 容错 jsdom 等测试环境。
                }
            }
            if (!video || video.paused) {
                onMediaDeactivate?.(node.id);
            }
        }
    }, [effectiveMediaActive, isSelected, node.id, onMediaDeactivate]);

    if (videoBroken) {
        return <CleanedMediaPlaceholder kind="video" theme={theme} />;
    }
    if (!rawContent && !hasVideoStorageKey && !videoSrc && !previewContent)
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
        if (isSelected) {
            (effectiveMediaActive ? videoRef.current : containerRef.current)?.focus({ preventScroll: true });
        }
    };

    return (
        <div
            ref={containerRef}
            tabIndex={-1}
            className="relative h-full w-full overflow-hidden rounded-[inherit] bg-black outline-none"
            onKeyDown={(event) => {
                if (!isSelected || event.code !== "Space") return;
                if (event.target instanceof HTMLButtonElement || event.target instanceof HTMLInputElement) return;
                event.preventDefault();
                event.stopPropagation();
                requestPlay();
            }}
        >
            {effectiveMediaActive && videoSrc ? (
                <>
                    <ResourceVideo
                        ref={videoRef}
                        src={videoSrc}
                        resetToken={`${node.id}:${sourceIdentity}`}
                        onAttach={() => {
                            seekRestoredRef.current = false;
                            setVideoTime(readCanvasVideoTime(node.id, sourceIdentity));
                        }}
                        onBeforeRelease={(video) => {
                            setReadyVideoSrc("");
                            setIsPlaying(false);
                            if (seekRestoredRef.current || video.readyState >= 1 || video.currentTime > 0) {
                                rememberCanvasVideoTime(node.id, sourceIdentity, video.currentTime);
                            }
                            seekRestoredRef.current = false;
                        }}
                        poster={resolvedPosterUrl || undefined}
                        autoPlay={autoPlayPendingRef.current}
                        tabIndex={-1}
                        playsInline
                        preload="metadata"
                        className="h-full w-full object-contain outline-none"
                        onLoadStart={() => {
                            setReadyVideoSrc("");
                            setMediaDurationMs(0);
                        }}
                        onCanPlay={() => setReadyVideoSrc(videoSrc)}
                        onError={() => setVideoLoadErrorSrc(videoSrc)}
                        onLoadedMetadata={(event) => {
                            const video = event.currentTarget;
                            const durationMs = Number.isFinite(video.duration) ? Math.round(video.duration * 1000) : 0;
                            setMediaDurationMs(durationMs);
                            const savedTime = readCanvasVideoTime(node.id, sourceIdentity);
                            if (savedTime > 0 && (!Number.isFinite(video.duration) || savedTime < video.duration - 0.1)) {
                                try {
                                    video.currentTime = savedTime;
                                    setVideoTime(savedTime);
                                } catch {
                                    // 尚未可 seek 时忽略。
                                }
                            }
                            seekRestoredRef.current = true;
                            if (video.currentSrc === video.src) {
                                onResize(node.id, video.videoWidth, video.videoHeight, undefined, node);
                                if (durationMs > 0 && durationMs !== node.metadata?.durationMs) {
                                    persistNodeMetadata(node.id, { durationMs }, { storageKey: node.metadata?.storageKey, content: node.metadata?.content });
                                }
                            }
                            if (autoPlayPendingRef.current) {
                                autoPlayPendingRef.current = false;
                                void video.play?.().catch(() => undefined);
                            }
                        }}
                        onTimeUpdate={(event) => {
                            seekRestoredRef.current = true;
                            const nextTime = event.currentTarget.currentTime;
                            setVideoTime(nextTime);
                            rememberCanvasVideoTime(node.id, sourceIdentity, nextTime);
                        }}
                        onPlay={() => {
                            seekRestoredRef.current = true;
                            playback.claimExternal(playbackOwner);
                            setIsPlaying(true);
                        }}
                        onPause={() => {
                            if (videoRef.current && (seekRestoredRef.current || videoRef.current.readyState >= 1 || videoRef.current.currentTime > 0)) {
                                rememberCanvasVideoTime(node.id, sourceIdentity, videoRef.current.currentTime);
                            }
                            setIsPlaying(false);
                        }}
                        onEnded={() => {
                            seekRestoredRef.current = true;
                            setIsPlaying(false);
                            rememberCanvasVideoTime(node.id, sourceIdentity, 0);
                        }}
                    />
                    {resolvedPosterUrl ? (
                        <img
                            src={resolvedPosterUrl}
                            alt=""
                            aria-hidden="true"
                            draggable={false}
                            onError={() => handlePosterError(resolvedPosterUrl)}
                            className={`pointer-events-none absolute inset-0 h-full w-full object-contain transition-opacity duration-150 ${videoReady ? "opacity-0" : "opacity-100"}`}
                        />
                    ) : null}
                </>
            ) : resolvedPosterUrl ? (
                <img
                    src={resolvedPosterUrl}
                    alt={node.title}
                    draggable={false}
                    onError={() => handlePosterError(resolvedPosterUrl)}
                    className="h-full w-full object-contain"
                />
            ) : (
                <div className="flex h-full w-full items-center justify-center">
                    <Video className="size-7 opacity-35" style={{ color: theme.node.placeholder }} />
                </div>
            )}
            <CanvasVideoSubtitleOverlay entries={node.metadata?.subtitleEntries} style={node.metadata?.subtitleStyle || DEFAULT_SUBTITLE_STYLE} timeMs={displayTime * 1000} />
            {effectiveDurationMs > 0 || draftBadgeLabel ? (
                <div className="pointer-events-none absolute left-2 top-2 z-20 flex items-center gap-1.5">
                    {effectiveDurationMs > 0 ? (
                        <span className={`flex h-7 items-center justify-center rounded-full border px-2 text-[11px] font-medium ${CANVAS_GLASS_BACKDROP_CLASS}`} style={controlStyle}>
                            {new Date(effectiveDurationMs).toISOString().slice(effectiveDurationMs >= 3_600_000 ? 11 : 14, 19)}
                        </span>
                    ) : null}
                    {draftBadgeLabel ? (
                        <span
                            data-video-draft-badge={draftStage === "final_generating" ? "final_generating" : "draft"}
                            className={`flex h-7 items-center justify-center rounded-full border px-2 text-[11px] font-medium ${CANVAS_GLASS_BACKDROP_CLASS}`}
                            style={controlStyle}
                        >
                            {draftBadgeLabel}
                        </span>
                    ) : null}
                </div>
            ) : null}
            <button type="button" title={effectiveMediaActive && isPlaying ? "暂停" : "播放"} aria-label={effectiveMediaActive && isPlaying ? "暂停" : "播放"} className={`${controlClassName} left-2`} style={controlStyle} onClick={(event) => { event.stopPropagation(); requestPlay(); }} onMouseDown={keepVideoFocus} onDoubleClick={(event) => event.stopPropagation()}>
                {effectiveMediaActive && isPlaying ? <Pause className="size-3.5" /> : <Play className="size-3.5" />}
            </button>
            <button type="button" title="放大预览" aria-label="放大预览" className={`${controlClassName} right-2`} style={controlStyle} onClick={(event) => { event.stopPropagation(); stopCanvasVideoHoverPreview(); videoRef.current?.pause?.(); onViewImage?.(node); }} onMouseDown={keepVideoFocus} onDoubleClick={(event) => event.stopPropagation()}>
                <Maximize2 className="size-3.5" />
            </button>
            <div className="absolute bottom-2 left-11 right-11 z-20 flex h-7 items-center" onPointerDown={(event) => event.stopPropagation()} onMouseDown={(event) => event.stopPropagation()} onClick={(event) => event.stopPropagation()} onDoubleClick={(event) => event.stopPropagation()}>
                <input
                    type="range"
                    min={0}
                    max={videoDuration}
                    step="0.01"
                    value={Math.min(displayTime, videoDuration)}
                    disabled={videoDuration <= 0}
                    aria-label="视频进度"
                    onChange={(event) => {
                        const time = event.currentTarget.valueAsNumber;
                        seekRestoredRef.current = true;
                        setVideoTime(time);
                        rememberCanvasVideoTime(node.id, sourceIdentity, time);
                        if (effectiveMediaActive && videoRef.current) {
                            videoRef.current.currentTime = time;
                        } else if (!effectiveMediaActive) {
                            requestPlay();
                        }
                    }}
                    onPointerUp={() => (effectiveMediaActive ? videoRef.current : containerRef.current)?.focus({ preventScroll: true })}
                    className="pointer-events-auto block h-1 w-full cursor-pointer appearance-none rounded-full focus-visible:outline-none [&::-moz-range-thumb]:size-3 [&::-moz-range-thumb]:rounded-full [&::-moz-range-thumb]:border-0 [&::-moz-range-thumb]:bg-white [&::-webkit-slider-thumb]:size-3 [&::-webkit-slider-thumb]:appearance-none [&::-webkit-slider-thumb]:rounded-full [&::-webkit-slider-thumb]:bg-white"
                    style={{ background: `linear-gradient(to right, #67e8f9 ${videoDuration > 0 ? Math.min(displayTime / videoDuration, 1) * 100 : 0}%, rgba(255,255,255,0.35) 0)` }}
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
    renderLOD,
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
    renderLOD?: CanvasNodeRenderLOD;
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
    // 远景 preview LOD 展示级缩略图护栏：有缩略图时直接锁用并跳过高清原图预热，绝不改写 node.metadata。
    const lockPreviewInLod = renderLOD === "preview" && Boolean(previewUrl);
    const desiredSource = lockPreviewInLod
        ? previewUrl!
        : pickImageSource({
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
        if (!desiredSource || resourceMissing || lockPreviewInLod) return;
        const controller = new AbortController();
        void prepareCanvasImage(desiredSource, controller.signal).catch(() => undefined);
        return () => controller.abort();
    }, [desiredSource, lockPreviewInLod, resourceMissing]);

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
