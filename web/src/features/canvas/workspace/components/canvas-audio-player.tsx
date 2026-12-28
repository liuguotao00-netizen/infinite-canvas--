import { useCallback, useEffect, useMemo, useRef, useState, useSyncExternalStore, type KeyboardEvent as ReactKeyboardEvent, type PointerEvent as ReactPointerEvent } from "react";
import { AlertCircle, LoaderCircle, Music2, Pause, Play } from "lucide-react";
import type { CanvasTheme } from "@/shared/lib/canvas-theme";
import { useResourceAccessState } from "@/shared/hooks/use-resource-access-url";
import { resolveResourceUrl } from "@/shared/api/resources";
import { resolveMediaUploadStatus } from "@/features/canvas/lib/canvas-file-upload";
import type { CanvasNodeData } from "@/shared/types/canvas";
import { AUDIO_WAVEFORM_BARS, createFallbackWaveform, isCurrentWaveform } from "../../media/domain/audio-waveform";
import { clampAudioTimeMs, formatAudioPlaybackTime, type AudioPlaybackSource } from "../../media/domain/audio-playback";
import { useCanvasMediaRuntime } from "./canvas-media-runtime";

const STOP = (event: { stopPropagation: () => void }) => event.stopPropagation();

export function CanvasAudioPlayer({ node, theme }: { node: CanvasNodeData; theme: CanvasTheme }) {
    const runtime = useCanvasMediaRuntime();
    const storageKey = node.metadata?.storageKey?.trim() || undefined;
    const content = node.metadata?.content?.trim() || undefined;
    const fallbackSrc = content || (storageKey ? resolveResourceUrl(storageKey) : "");
    const { url: audioSrc, missing: audioResourceMissing } = useResourceAccessState(storageKey, fallbackSrc, { fallbackWhileLoading: true });
    const source = useMemo<AudioPlaybackSource>(
        () => ({
            nodeId: node.id,
            url: audioSrc,
            storageKey,
            content,
            mimeType: node.metadata?.mimeType,
            durationMs: node.metadata?.durationMs,
        }),
        [node.id, audioSrc, storageKey, content, node.metadata?.mimeType, node.metadata?.durationMs],
    );

    const subscribe = useCallback((listener: () => void) => runtime.playback.subscribe(node.id, listener), [runtime.playback, node.id]);
    const getSnapshot = useCallback(() => runtime.playback.getSnapshot(node.id), [runtime.playback, node.id]);
    const snapshot = useSyncExternalStore(subscribe, getSnapshot, getSnapshot);

    // 换源或卸载时释放该节点的播放通道，避免已卸载节点继续占用唯一播放实例。
    const sourceIdentity = `${storageKey ?? ""}\u0000${content ?? ""}`;
    useEffect(
        () => () => {
            runtime.playback.stop(node.id);
        },
        [runtime.playback, node.id, sourceIdentity],
    );

    const waveformKey = storageKey || content || "";
    const mimeType = node.metadata?.mimeType;
    const metadataWaveform = isCurrentWaveform(node.metadata?.waveform, node.metadata?.waveformVersion) ? node.metadata!.waveform! : null;
    const hasMetadataWaveform = Boolean(metadataWaveform);
    const metadataRef = useRef(node.metadata);
    metadataRef.current = node.metadata;
    const [loadedWaveform, setLoadedWaveform] = useState<{ key: string; peaks: number[] } | null>(null);
    useEffect(() => {
        if (!waveformKey || hasMetadataWaveform || !audioSrc) return;
        const controller = new AbortController();
        let cancelled = false;
        void runtime.waveform
            .load({ key: waveformKey, url: audioSrc, storageKey, content, mimeType }, metadataRef.current, controller.signal)
            .then((result) => {
                if (cancelled) return;
                setLoadedWaveform({ key: waveformKey, peaks: result.peaks });
                runtime.persistNodeMetadata(
                    node.id,
                    { waveform: result.peaks, waveformVersion: 2, ...(result.durationMs ? { durationMs: result.durationMs } : {}) },
                    { storageKey, content },
                );
            })
            .catch(() => {
                // 解码失败时保留稳定占位波形，不阻断正常播放。
            });
        return () => {
            cancelled = true;
            controller.abort();
        };
    }, [audioSrc, content, hasMetadataWaveform, mimeType, node.id, runtime, storageKey, waveformKey]);

    const fallbackWaveform = useMemo(() => createFallbackWaveform(node.id, AUDIO_WAVEFORM_BARS), [node.id]);
    const waveform = metadataWaveform ?? (loadedWaveform?.key === waveformKey ? loadedWaveform.peaks : null) ?? fallbackWaveform;
    const durationMs = snapshot.durationMs || node.metadata?.durationMs || 0;
    const currentTimeMs = clampAudioTimeMs(snapshot.currentTimeMs, durationMs);
    const progress = durationMs > 0 ? currentTimeMs / durationMs : 0;
    const hasSource = Boolean(storageKey || content);
    const sourceMissing = hasSource && !audioSrc && !audioResourceMissing;
    const isPlaying = snapshot.phase === "playing";
    const isLoading = snapshot.phase === "loading";
    const isError = audioResourceMissing || snapshot.phase === "error" || sourceMissing;
    const errorMessage = audioResourceMissing ? "素材已清理" : sourceMissing ? "找不到音频原件" : snapshot.error;
    const canPlay = Boolean(audioSrc) && !sourceMissing && !audioResourceMissing;
    const label = node.title || "音频";
    const storageStatus = resolveMediaUploadStatus(node);
    const storageDotColor = storageStatus.tone === "none" ? theme.node.muted : storageStatus.dotColor;

    const sliderRef = useRef<HTMLDivElement>(null);
    const draggingRef = useRef(false);

    const seekTo = useCallback(
        (targetMs: number) => {
            if (!audioSrc || durationMs <= 0) return;
            void runtime.playback.seek(node.id, clampAudioTimeMs(targetMs, durationMs), source);
        },
        [audioSrc, durationMs, node.id, runtime.playback, source],
    );

    const seekFromClientX = useCallback(
        (clientX: number) => {
            const rect = sliderRef.current?.getBoundingClientRect();
            if (!rect || rect.width <= 0 || durationMs <= 0) return;
            const ratio = Math.min(1, Math.max(0, (clientX - rect.left) / rect.width));
            seekTo(ratio * durationMs);
        },
        [durationMs, seekTo],
    );

    const handlePointerDown = (event: ReactPointerEvent<HTMLDivElement>) => {
        event.stopPropagation();
        if (!canPlay || durationMs <= 0) return;
        draggingRef.current = true;
        try {
            event.currentTarget.setPointerCapture?.(event.pointerId);
        } catch {
            // 部分环境不支持指针捕获，仍可通过拖动回调跳转。
        }
        event.currentTarget.focus({ preventScroll: true });
        seekFromClientX(event.clientX);
    };

    const handlePointerMove = (event: ReactPointerEvent<HTMLDivElement>) => {
        if (!draggingRef.current) return;
        event.stopPropagation();
        seekFromClientX(event.clientX);
    };

    const finishDragging = (event: ReactPointerEvent<HTMLDivElement>) => {
        if (!draggingRef.current) return;
        draggingRef.current = false;
        try {
            if (event.currentTarget.hasPointerCapture?.(event.pointerId)) event.currentTarget.releasePointerCapture(event.pointerId);
        } catch {
            // 指针捕获已由浏览器释放。
        }
    };

    const togglePlayback = () => {
        if (!canPlay) return;
        void runtime.playback.toggle(source);
    };

    const handleSliderKeyDown = (event: ReactKeyboardEvent<HTMLDivElement>) => {
        if (!canPlay) return;
        const step = 5_000;
        let target: number | null = null;
        if (event.key === "ArrowRight" || event.key === "ArrowUp") target = currentTimeMs + step;
        else if (event.key === "ArrowLeft" || event.key === "ArrowDown") target = currentTimeMs - step;
        else if (event.key === "PageUp") target = currentTimeMs + 15_000;
        else if (event.key === "PageDown") target = currentTimeMs - 15_000;
        else if (event.key === "Home") target = 0;
        else if (event.key === "End") target = durationMs;
        else if (event.key === " " || event.key === "Enter") {
            event.preventDefault();
            event.stopPropagation();
            togglePlayback();
            return;
        }
        if (target === null) return;
        event.preventDefault();
        event.stopPropagation();
        seekTo(target);
    };

    const statusText = sourceMissing
        ? "找不到音频原件"
        : isLoading
          ? "正在加载音频…"
          : `${formatAudioPlaybackTime(currentTimeMs)} / ${formatAudioPlaybackTime(durationMs)}`;

    return (
        <div
            role="group"
            aria-label={`${label} 音频播放器`}
            data-canvas-no-zoom
            className="flex h-full w-full min-w-0 select-none flex-col justify-between gap-2 rounded-[inherit] p-3"
            style={{ background: theme.node.fill, color: theme.node.text }}
            onWheel={STOP}
        >
            <div className="flex min-w-0 items-center gap-2 text-xs font-medium opacity-80">
                <Music2 className="size-3.5 shrink-0" aria-hidden="true" />
                <span className="truncate" title={label}>
                    {label}
                </span>
                <div className="ml-auto flex shrink-0 items-center gap-2 text-[11px] tabular-nums">
                    <span
                        data-audio-storage-status
                        className="inline-flex items-center gap-1 opacity-85"
                        style={{ color: theme.node.muted }}
                        title={storageStatus.title}
                    >
                        <span className="size-1.5 shrink-0 rounded-full" style={{ background: storageDotColor }} aria-hidden="true" />
                        <span>{storageStatus.text}</span>
                    </span>
                    {durationMs > 0 ? <span className="opacity-70">{formatAudioPlaybackTime(durationMs)}</span> : null}
                </div>
            </div>

            <div
                ref={sliderRef}
                role="slider"
                tabIndex={canPlay ? 0 : -1}
                aria-label={`${label} 波形进度`}
                aria-valuemin={0}
                aria-valuemax={Math.max(1, Math.round(durationMs))}
                aria-valuenow={Math.round(currentTimeMs)}
                aria-valuetext={`${formatAudioPlaybackTime(currentTimeMs)} / ${formatAudioPlaybackTime(durationMs)}`}
                aria-disabled={!canPlay || durationMs <= 0}
                aria-busy={isLoading || undefined}
                className="relative flex min-h-[52px] w-full min-w-0 flex-1 cursor-pointer touch-none items-center overflow-hidden rounded-xl border px-1 outline-none focus-visible:ring-2"
                style={{
                    background: theme.node.panel,
                    borderColor: theme.node.stroke,
                }}
                onPointerDown={handlePointerDown}
                onPointerMove={handlePointerMove}
                onPointerUp={finishDragging}
                onPointerCancel={finishDragging}
                onKeyDown={handleSliderKeyDown}
                onMouseDown={STOP}
                onClick={STOP}
            >
                <div className="pointer-events-none absolute inset-x-2 top-1/2 border-b border-dashed" style={{ borderColor: theme.node.stroke }} />
                <div className="pointer-events-none relative z-10 flex h-full w-full items-center justify-between gap-[1.5px] px-1">
                    {waveform.map((height, index) => {
                        const isPassed = durationMs > 0 && index / waveform.length <= progress;
                        return (
                            <div key={`${node.id}-${index}`} className="flex h-full max-w-[3px] flex-1 items-center justify-center">
                                {height > 0 ? (
                                    <span
                                        className="w-full rounded-full"
                                        style={{
                                            height: `${Math.max(6, Math.round(height * 86))}%`,
                                            backgroundColor: isPassed ? theme.node.activeStroke : theme.node.muted,
                                            opacity: isPassed ? 1 : 0.45,
                                        }}
                                    />
                                ) : null}
                            </div>
                        );
                    })}
                </div>
                <div
                    className="pointer-events-none absolute bottom-1.5 top-1.5 z-20 w-[2px] rounded-full"
                    style={{
                        left: `${Math.min(1, Math.max(0, progress)) * 100}%`,
                        transform: "translateX(-50%)",
                        background: theme.node.activeStroke,
                    }}
                />
            </div>

            <div className="relative flex h-8 w-full items-center justify-between px-1">
                <div className="flex min-w-0 items-center gap-1 text-[11px] font-medium tabular-nums" aria-live="polite">
                    {isError ? (
                        <span role="alert" className="flex min-w-0 items-center gap-1 text-[#ef4444]" title={errorMessage}>
                            <AlertCircle className="size-3.5 shrink-0" aria-hidden="true" />
                            <span className="max-w-[180px] truncate">{errorMessage || "音频播放失败"}</span>
                        </span>
                    ) : (
                        <span className="truncate opacity-85">{statusText}</span>
                    )}
                </div>
                <button
                    type="button"
                    aria-label={isPlaying ? `暂停 ${label}` : `播放 ${label}`}
                    title={isPlaying ? "暂停" : "播放"}
                    disabled={!canPlay || isLoading}
                    className="grid size-8 shrink-0 place-items-center rounded-full border transition-opacity hover:opacity-85 disabled:cursor-not-allowed disabled:opacity-45"
                    style={{ background: theme.toolbar.panel, borderColor: theme.node.stroke, color: theme.node.text }}
                    onPointerDown={STOP}
                    onMouseDown={STOP}
                    onClick={(event) => {
                        event.stopPropagation();
                        togglePlayback();
                    }}
                >
                    {isLoading ? (
                        <LoaderCircle className="size-3.5 animate-spin" aria-hidden="true" />
                    ) : isPlaying ? (
                        <Pause className="size-3.5 fill-current" aria-hidden="true" />
                    ) : (
                        <Play className="ml-0.5 size-3.5 fill-current" aria-hidden="true" />
                    )}
                </button>
            </div>
        </div>
    );
}
