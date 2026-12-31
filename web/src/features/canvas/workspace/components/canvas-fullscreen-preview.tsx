import { lazy, Suspense, useEffect, useRef, useState, type PointerEvent as ReactPointerEvent } from "react";
import { ChevronLeft, ChevronRight, Download, Loader2, Maximize, Pause, Play, RefreshCw, VideoOff, Volume2, VolumeX, X } from "lucide-react";

import { resourceFileUrl, resourceIdFromStorageKey } from "@/shared/api/resources";
import { ResourceVideo } from "@/shared/components/media/resource-media";
import { useResourceAccessState } from "@/shared/hooks/use-resource-access-url";
import { formatPreviewTime } from "@/features/canvas/workspace/utils/canvas-node-helpers";
import type { PanoramaProjection } from "@/features/canvas/workspace/utils/canvas-panorama";
import type { PanoramaFourViewItem } from "./canvas-panorama-viewer";
import { useCanvasMediaRuntime } from "./canvas-media-runtime";

const CanvasPanoramaViewer = lazy(() => import("@/features/canvas/workspace/components/canvas-panorama-viewer"));
const VIDEO_PREVIEW_CONTROL_CLASS = "flex size-9 items-center justify-center rounded-lg text-white transition-colors hover:bg-white/10";

export function FullscreenPreview({ src, storageKey, alt, isVideo, isPanorama, proxyGeneratedPanorama = false, panoramaProjection, onPanoramaProjectionChange, onDownload, onClose, hasPrev, hasNext, onPrev, onNext, onCapturePanoramaView, onExportPanoramaFourViews }: { src: string; storageKey?: string; alt: string; isVideo?: boolean; isPanorama?: boolean; proxyGeneratedPanorama?: boolean; panoramaProjection?: PanoramaProjection; onPanoramaProjectionChange?: (next: PanoramaProjection) => void; onDownload: () => void; onClose: () => void; hasPrev?: boolean; hasNext?: boolean; onPrev?: () => void; onNext?: () => void; onCapturePanoramaView?: (blob: Blob) => void | Promise<void>; onExportPanoramaFourViews?: (views: PanoramaFourViewItem[]) => void | Promise<void> }) {
    const { playback } = useCanvasMediaRuntime();
    const previewOwner = "fullscreen-preview";
    const panoramaResourceId = isPanorama ? resourceIdFromStorageKey(storageKey) : null;
    const { url: resolvedAccessSrc, missing: resourceMissing } = useResourceAccessState(storageKey, src, {
        variant: isVideo ? "playback" : "original",
        enabled: !panoramaResourceId,
        fallbackWhileLoading: !isVideo || !storageKey,
    });
    const resolvedSrc = panoramaResourceId ? resourceFileUrl(panoramaResourceId, undefined, { proxy: true }) : resolvedAccessSrc;
    const [zoom, setZoom] = useState<number>(1);
    const [panOffset, setPanOffset] = useState<{ x: number; y: number }>({ x: 0, y: 0 });
    const [isDragging, setIsDragging] = useState<boolean>(false);
    const [videoDuration, setVideoDuration] = useState(0);
    const [videoTime, setVideoTime] = useState(0);
    const [isVideoPlaying, setIsVideoPlaying] = useState(false);
    const [videoVolume, setVideoVolume] = useState(1);
    const [videoLoadErrorSrc, setVideoLoadErrorSrc] = useState("");
    const [videoRetryCount, setVideoRetryCount] = useState(0);
    const dragStartRef = useRef<{ x: number; y: number; panX: number; panY: number }>({ x: 0, y: 0, panX: 0, panY: 0 });
    const imgContainerRef = useRef<HTMLDivElement>(null);
    const videoRef = useRef<HTMLVideoElement>(null);
    const videoPlayerRef = useRef<HTMLDivElement>(null);

    const videoBroken = isVideo && (resourceMissing || (Boolean(resolvedSrc) && videoLoadErrorSrc === resolvedSrc));
    const videoLoading = isVideo && !resolvedSrc && !videoBroken;

    useEffect(() => playback.registerExternal(previewOwner, () => videoRef.current?.pause()), [playback, previewOwner]);

    const toggleVideoPlayback = () => {
        const video = videoRef.current;
        if (!video) return;
        if (video.paused) void video.play().catch(() => undefined);
        else video.pause();
    };

    useEffect(() => {
        if (!isVideo) return;
        const previousFocus = document.activeElement instanceof HTMLElement ? document.activeElement : null;
        videoRef.current?.focus({ preventScroll: true });
        return () => previousFocus?.focus({ preventScroll: true });
    }, [isVideo]);

    useEffect(() => {
        const el = imgContainerRef.current;
        if (!el) return;
        el.addEventListener("wheel", handleWheel, { passive: false });
        return () => el.removeEventListener("wheel", handleWheel);
    });

    const handleWheel = (e: WheelEvent) => {
        e.stopPropagation();
        e.preventDefault();
        setZoom((z) => {
            const next = Math.max(0.2, Math.min(8, z - e.deltaY * 0.001));
            if (next <= 1) setPanOffset({ x: 0, y: 0 });
            return next;
        });
    };

    const handlePointerDown = (e: ReactPointerEvent) => {
        e.stopPropagation();
        e.preventDefault();
        e.currentTarget.setPointerCapture(e.pointerId);
        setIsDragging(true);
        dragStartRef.current = { x: e.clientX, y: e.clientY, panX: panOffset.x, panY: panOffset.y };
    };

    const handlePointerMove = (e: ReactPointerEvent) => {
        if (!isDragging) return;
        e.preventDefault();
        setPanOffset({
            x: dragStartRef.current.panX + (e.clientX - dragStartRef.current.x),
            y: dragStartRef.current.panY + (e.clientY - dragStartRef.current.y),
        });
    };

    const handlePointerUp = (e: ReactPointerEvent) => {
        setIsDragging(false);
        e.currentTarget.releasePointerCapture(e.pointerId);
    };

    return (
        <div className="fixed inset-0 z-[2000] flex items-center justify-center bg-black/80 backdrop-blur-sm" data-canvas-no-zoom={isPanorama ? "" : undefined} onClick={onClose}>
            {hasPrev || hasNext ? (
                <>
                    <button
                        type="button"
                        disabled={!hasPrev}
                        onClick={(e) => { e.stopPropagation(); onPrev?.(); }}
                        onPointerDown={(e) => e.stopPropagation()}
                        className="absolute left-4 top-1/2 z-[2010] -translate-y-1/2 flex size-10 items-center justify-center rounded-full border border-white/10 bg-white/5 text-white transition-all hover:bg-white/10 hover:scale-105 active:scale-95 disabled:opacity-20 disabled:cursor-not-allowed"
                    >
                        <ChevronLeft className="size-6" />
                    </button>
                    <button
                        type="button"
                        disabled={!hasNext}
                        onClick={(e) => { e.stopPropagation(); onNext?.(); }}
                        onPointerDown={(e) => e.stopPropagation()}
                        className="absolute right-4 top-1/2 z-[2010] -translate-y-1/2 flex size-10 items-center justify-center rounded-full border border-white/10 bg-white/5 text-white transition-all hover:bg-white/10 hover:scale-105 active:scale-95 disabled:opacity-20 disabled:cursor-not-allowed"
                    >
                        <ChevronRight className="size-6" />
                    </button>
                </>
            ) : null}
            {isPanorama ? (
                <div
                    className="flex h-[min(88vh,920px)] w-[min(94vw,1440px)] flex-col overflow-hidden rounded-2xl border border-white/15 bg-black shadow-[0_24px_72px_rgba(0,0,0,0.5)]"
                    onClick={(event) => event.stopPropagation()}
                    onMouseDown={(event) => event.stopPropagation()}
                >
                    <div className="flex shrink-0 items-center justify-between border-b border-white/10 px-4 py-2.5">
                        <div className="min-w-0">
                            <div className="truncate text-sm font-semibold text-white">{alt || "全景环视"}</div>
                            <div className="mt-0.5 text-[11px] text-white/50">
                                {panoramaProjection === "cylinder" ? "360° 柱面" : "720° 球面"} · 拖拽环视 · 方向键旋转 · 滚轮缩放
                            </div>
                        </div>
                        <button
                            type="button"
                            aria-label="退出全屏"
                            title="退出全屏"
                            onClick={onClose}
                            className="flex size-8 shrink-0 items-center justify-center rounded-lg text-white/70 transition-colors hover:bg-white/10 hover:text-white"
                        >
                            <X className="size-4" />
                        </button>
                    </div>
                    <div className="relative min-h-0 flex-1">
                        <Suspense fallback={null}>
                            <CanvasPanoramaViewer
                                src={resolvedSrc}
                                alt={alt}
                                proxyGeneratedPanorama={proxyGeneratedPanorama}
                                projection={panoramaProjection}
                                onProjectionChange={onPanoramaProjectionChange}
                                immersive
                                onCaptureCurrentView={onCapturePanoramaView}
                                onExportFourViews={onExportPanoramaFourViews}
                            />
                        </Suspense>
                    </div>
                </div>
            ) : isVideo ? (
                <div
                    ref={videoPlayerRef}
                    className={`relative flex max-h-[85vh] max-w-[85vw] items-center justify-center overflow-hidden rounded-2xl bg-black shadow-[0_24px_72px_rgba(0,0,0,0.4)] fullscreen:h-screen fullscreen:w-screen fullscreen:max-h-none fullscreen:max-w-none fullscreen:rounded-none [&:fullscreen>video]:h-screen [&:fullscreen>video]:w-screen [&:fullscreen>video]:max-h-none [&:fullscreen>video]:max-w-none ${videoLoading || videoBroken ? "min-h-[280px] min-w-[420px]" : ""}`}
                    onClick={(event) => event.stopPropagation()}
                    onKeyDownCapture={(event) => {
                        if (event.code !== "Space") return;
                        event.preventDefault();
                        event.stopPropagation();
                        toggleVideoPlayback();
                    }}
                    data-canvas-no-zoom
                >
                    <ResourceVideo
                        ref={videoRef}
                        src={videoBroken ? "" : resolvedSrc}
                        resetToken={String(videoRetryCount)}
                        aria-label={alt}
                        tabIndex={-1}
                        playsInline
                        preload="metadata"
                        onLoadStart={() => { setVideoDuration(0); setVideoTime(0); setIsVideoPlaying(false); }}
                        onDurationChange={(event) => setVideoDuration(event.currentTarget.duration)}
                        onTimeUpdate={(event) => setVideoTime(event.currentTarget.currentTime)}
                        onPlay={() => { playback.claimExternal(previewOwner); setIsVideoPlaying(true); }}
                        onPause={() => setIsVideoPlaying(false)}
                        onError={() => { if (resolvedSrc) setVideoLoadErrorSrc(resolvedSrc); }}
                        onVolumeChange={(event) => setVideoVolume(event.currentTarget.muted ? 0 : event.currentTarget.volume)}
                        onDoubleClick={(event) => { event.preventDefault(); event.stopPropagation(); }}
                        className="block max-h-[85vh] max-w-[85vw] object-contain outline-none"
                    />
                    {videoLoading ? (
                        <div className="pointer-events-none absolute inset-0 z-10 flex flex-col items-center justify-center gap-2 text-white/70">
                            <Loader2 className="size-6 animate-spin" />
                            <span className="text-xs">正在加载视频…</span>
                        </div>
                    ) : null}
                    {videoBroken ? (
                        <div className="absolute inset-0 z-10 flex flex-col items-center justify-center gap-3 px-6 text-center text-white/75">
                            <VideoOff className="size-7 opacity-60" />
                            <span className="text-sm">{resourceMissing ? "视频素材已清理" : "视频加载失败"}</span>
                            {!resourceMissing && resolvedSrc ? (
                                <button
                                    type="button"
                                    onClick={() => {
                                        setVideoLoadErrorSrc("");
                                        setVideoRetryCount((count) => count + 1);
                                    }}
                                    className="inline-flex items-center gap-1.5 rounded-lg border border-white/15 bg-white/10 px-3 py-1.5 text-xs text-white transition-colors hover:bg-white/15"
                                >
                                    <RefreshCw className="size-3.5" />
                                    重试加载
                                </button>
                            ) : null}
                        </div>
                    ) : null}
                    <button type="button" aria-label="关闭预览" onClick={onClose} className="absolute right-4 top-4 z-20 flex size-9 items-center justify-center rounded-lg text-white transition-colors hover:bg-black/25">
                        <X className="size-6" />
                    </button>
                    <div className="pointer-events-none absolute inset-x-0 bottom-0 z-10 bg-gradient-to-t from-black/85 via-black/40 to-transparent px-5 pb-3 pt-24">
                        <div className="mb-2 flex justify-between text-xs font-medium tabular-nums text-white">
                            <span>{formatPreviewTime(videoTime)}</span>
                            <span>{formatPreviewTime(videoDuration)}</span>
                        </div>
                        <input
                            type="range"
                            min={0}
                            max={videoDuration || 0}
                            step="0.01"
                            value={Math.min(videoTime, videoDuration || 0)}
                            aria-label="视频进度"
                            onChange={(event) => {
                                const time = Number(event.currentTarget.value);
                                if (videoRef.current) videoRef.current.currentTime = time;
                                setVideoTime(time);
                            }}
                            onPointerUp={() => videoRef.current?.focus({ preventScroll: true })}
                            className="pointer-events-auto block h-1 w-full cursor-pointer appearance-none rounded-full focus-visible:outline-none [&::-moz-range-thumb]:size-3 [&::-moz-range-thumb]:rounded-full [&::-moz-range-thumb]:border-0 [&::-moz-range-thumb]:bg-white [&::-webkit-slider-thumb]:size-3 [&::-webkit-slider-thumb]:appearance-none [&::-webkit-slider-thumb]:rounded-full [&::-webkit-slider-thumb]:bg-white"
                            style={{ background: `linear-gradient(to right, #67e8f9 ${videoDuration ? Math.min(videoTime / videoDuration, 1) * 100 : 0}%, rgba(255,255,255,0.35) 0)` }}
                        />
                        <div className="pointer-events-auto mt-2 flex items-center justify-between">
                            <div className="flex items-center gap-1">
                                <button type="button" aria-label={isVideoPlaying ? "暂停" : "播放"} onPointerDown={(event) => event.preventDefault()} onClick={toggleVideoPlayback} className={VIDEO_PREVIEW_CONTROL_CLASS}>
                                    {isVideoPlaying ? <Pause className="size-5" /> : <Play className="size-5" />}
                                </button>
                                <div className="group/volume flex items-center">
                                    <button type="button" aria-label={videoVolume === 0 ? "恢复声音" : "静音"} onPointerDown={(event) => event.preventDefault()} onClick={() => { if (videoRef.current) videoRef.current.muted = !videoRef.current.muted; }} className={VIDEO_PREVIEW_CONTROL_CLASS}>
                                        {videoVolume === 0 ? <VolumeX className="size-5" /> : <Volume2 className="size-5" />}
                                    </button>
                                    <input type="range" min={0} max={1} step="0.01" value={videoVolume} aria-label="音量" onChange={(event) => { const volume = Number(event.currentTarget.value); if (!videoRef.current) return; if (volume === 0) videoRef.current.muted = true; else { videoRef.current.volume = volume; videoRef.current.muted = false; } }} onPointerUp={() => videoRef.current?.focus({ preventScroll: true })} className="h-1 w-0 pointer-events-none cursor-pointer appearance-none rounded-full opacity-0 transition-[width,opacity] duration-200 focus-visible:outline-none group-hover/volume:mx-1 group-hover/volume:w-20 group-hover/volume:pointer-events-auto group-hover/volume:opacity-100 [&::-moz-range-thumb]:size-2 [&::-moz-range-thumb]:rounded-full [&::-moz-range-thumb]:border-0 [&::-moz-range-thumb]:bg-white [&::-webkit-slider-thumb]:size-2 [&::-webkit-slider-thumb]:appearance-none [&::-webkit-slider-thumb]:rounded-full [&::-webkit-slider-thumb]:bg-white" style={{ background: `linear-gradient(to right, white ${videoVolume * 100}%, rgba(255,255,255,0.35) 0)` }} />
                                </div>
                            </div>
                            <div className="flex items-center gap-1">
                                <button type="button" aria-label="下载视频" onPointerDown={(event) => event.preventDefault()} onClick={onDownload} className={VIDEO_PREVIEW_CONTROL_CLASS}>
                                    <Download className="size-5" />
                                </button>
                                <button type="button" aria-label="全屏播放" onPointerDown={(event) => event.preventDefault()} onClick={() => { if (document.fullscreenElement) void document.exitFullscreen(); else void videoPlayerRef.current?.requestFullscreen(); }} className={VIDEO_PREVIEW_CONTROL_CLASS}>
                                    <Maximize className="size-5" />
                                </button>
                            </div>
                        </div>
                    </div>
                </div>
            ) : (
                <div
                    ref={imgContainerRef}
                    onPointerDown={handlePointerDown}
                    onPointerMove={handlePointerMove}
                    onPointerUp={handlePointerUp}
                    onClick={(e) => e.stopPropagation()}
                    className={`relative inline-flex max-h-[85vh] max-w-[85vw] select-none items-center justify-center overflow-hidden rounded-2xl shadow-[0_24px_72px_rgba(0,0,0,0.4)] ${zoom > 1 ? "cursor-grab active:cursor-grabbing" : "cursor-default"}`}
                    style={{
                        transform: `translate(${panOffset.x}px, ${panOffset.y}px) scale(${zoom})`,
                        transition: isDragging ? "none" : "transform 0.12s cubic-bezier(0.25, 0.46, 0.45, 0.94)",
                    }}
                >
                    <img
                        src={resolvedSrc}
                        alt={alt}
                        draggable={false}
                        className="block max-h-[85vh] max-w-[85vw] object-contain"
                        onDragStart={(e) => e.preventDefault()}
                    />
                </div>
            )}
        </div>
    );
}
