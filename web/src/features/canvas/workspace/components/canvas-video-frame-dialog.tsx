import { useEffect, useRef, useState } from "react";
import { App, Button, InputNumber, Modal } from "antd";
import { Check, Images, Loader2, SkipBack, SkipForward, Trash2 } from "lucide-react";
import { nanoid } from "nanoid";

import { ResourceVideo } from "@/shared/components/media/resource-media";
import { useResourceAccessUrl } from "@/shared/hooks/use-resource-access-url";
import type { CanvasNodeData } from "@/shared/types/canvas";
import { MAX_VIDEO_FRAME_COUNT, clampVideoFrameTime, formatVideoFrameTime, normalizeVideoFrameTimes } from "../../media/domain/video-frame";

type CanvasVideoFrameParams = { timesMs: number[] };

type SelectedFrame = { id: string; timeMs: number };

export function CanvasVideoFrameDialog({
    node,
    open,
    onClose,
    onConfirm,
}: {
    node: CanvasNodeData;
    open: boolean;
    onClose: () => void;
    onConfirm: (params: CanvasVideoFrameParams) => void;
}) {
    const { message } = App.useApp();
    const videoRef = useRef<HTMLVideoElement | null>(null);
    const [durationMs, setDurationMs] = useState(0);
    const [currentTimeMs, setCurrentTimeMs] = useState(0);
    const [videoError, setVideoError] = useState(false);
    const [frames, setFrames] = useState<SelectedFrame[]>([]);
    const rawContent = node.metadata?.content || "";
    const storageKey = node.metadata?.storageKey;
    const hasVideoSource = Boolean(rawContent || storageKey);
    const videoUrl = useResourceAccessUrl(storageKey, rawContent, {
        variant: "playback",
        enabled: open,
        fallbackWhileLoading: !storageKey,
    });

    useEffect(() => {
        if (!open) return;
        setDurationMs(node.metadata?.durationMs && node.metadata.durationMs > 0 ? node.metadata.durationMs : 0);
        setCurrentTimeMs(0);
        setVideoError(false);
        setFrames([]);
    }, [node.id, node.metadata?.durationMs, open]);

    const seekTo = (timeMs: number) => {
        if (durationMs <= 0) return;
        const normalized = clampVideoFrameTime(timeMs, durationMs);
        setCurrentTimeMs(normalized);
        if (videoRef.current) videoRef.current.currentTime = normalized / 1000;
    };

    const addFrame = (timeMs: number) => {
        if (durationMs <= 0) {
            message.warning("视频时长尚未加载完成，请稍候");
            return;
        }
        const normalized = clampVideoFrameTime(timeMs, durationMs);
        if (frames.some((frame) => frame.timeMs === normalized)) {
            message.info("该时间点画面已在提取列表中");
            return;
        }
        if (frames.length >= MAX_VIDEO_FRAME_COUNT) {
            message.warning(`单次最多提取 ${MAX_VIDEO_FRAME_COUNT} 帧画面`);
            return;
        }
        setFrames((current) => [...current, { id: nanoid(), timeMs: normalized }].sort((left, right) => left.timeMs - right.timeMs));
    };

    const lastFrameMs = Math.max(0, durationMs - 1);
    const timesMs = normalizeVideoFrameTimes(frames.map((frame) => frame.timeMs), durationMs);

    return (
        <Modal title={`提取视频画面 · ${node.title || "视频"}`} open={open && hasVideoSource} onCancel={onClose} footer={null} width={760} centered destroyOnHidden>
            <div className="space-y-4">
                <div className="flex min-h-[200px] items-center justify-center overflow-hidden rounded-xl bg-black">
                    {videoUrl ? (
                        <ResourceVideo
                            ref={videoRef}
                            src={videoUrl}
                            controls
                            playsInline
                            preload="metadata"
                            className="block max-h-[42vh] w-full"
                            onLoadedMetadata={(event) => {
                                const video = event.currentTarget;
                                if (Number.isFinite(video.duration) && video.duration > 0) {
                                    setDurationMs(Math.round(video.duration * 1000));
                                    setCurrentTimeMs(Math.round(video.currentTime * 1000));
                                }
                            }}
                            onTimeUpdate={(event) => setCurrentTimeMs(Math.round(event.currentTarget.currentTime * 1000))}
                            onSeeked={(event) => setCurrentTimeMs(Math.round(event.currentTarget.currentTime * 1000))}
                            onError={() => setVideoError(true)}
                        />
                    ) : (
                        <div className="flex items-center gap-2 text-xs text-white/70">
                            <Loader2 className="size-4 animate-spin" />
                            <span>正在加载视频…</span>
                        </div>
                    )}
                </div>
                {videoError ? <p role="alert" className="text-xs text-destructive">视频预览加载失败，请检查素材是否仍然可用</p> : null}

                <div className="flex flex-wrap items-center gap-2 rounded-xl bg-muted/50 px-3 py-2">
                    <span className="text-xs font-medium opacity-60">当前时间</span>
                    <InputNumber
                        size="small"
                        min={0}
                        max={Math.max(0, lastFrameMs / 1000)}
                        step={0.001}
                        precision={3}
                        value={currentTimeMs / 1000}
                        className="w-28"
                        aria-label="当前取帧时间（秒）"
                        onChange={(value) => seekTo(Math.round((value || 0) * 1000))}
                    />
                    <span className="mr-auto text-xs opacity-45">/ {durationMs ? formatVideoFrameTime(durationMs) : "--:--.---"}</span>
                    <Button
                        size="small"
                        icon={<SkipBack className="size-3.5" />}
                        disabled={!durationMs}
                        onClick={() => {
                            seekTo(0);
                            addFrame(0);
                        }}
                    >
                        首帧
                    </Button>
                    <Button size="small" type="primary" icon={<Images className="size-3.5" />} disabled={!durationMs} onClick={() => addFrame(currentTimeMs)}>
                        添加当前画面
                    </Button>
                    <Button
                        size="small"
                        icon={<SkipForward className="size-3.5" />}
                        disabled={!durationMs}
                        onClick={() => {
                            seekTo(lastFrameMs);
                            addFrame(lastFrameMs);
                        }}
                    >
                        尾帧
                    </Button>
                </div>

                <section aria-label="已选画面">
                    <div className="mb-2 flex items-center justify-between gap-3">
                        <span className="text-sm font-medium">已选画面</span>
                        <span className="text-xs opacity-45">{frames.length}/{MAX_VIDEO_FRAME_COUNT}</span>
                    </div>
                    {frames.length ? (
                        <div className="grid max-h-52 grid-cols-2 gap-2 overflow-y-auto pr-1 sm:grid-cols-3">
                            {frames.map((frame, index) => (
                                <div key={frame.id} className="flex min-w-0 items-center gap-2 rounded-lg bg-muted/50 px-2 py-2">
                                    <button type="button" className="min-w-0 flex-1 text-left outline-none" onClick={() => seekTo(frame.timeMs)}>
                                        <span className="block text-[11px] opacity-45">画面 {index + 1}</span>
                                        <span className="block truncate font-mono text-xs font-medium">{formatVideoFrameTime(frame.timeMs)}</span>
                                    </button>
                                    <Button type="text" size="small" danger icon={<Trash2 className="size-3.5" />} aria-label={`删除画面 ${index + 1}`} onClick={() => setFrames((current) => current.filter((item) => item.id !== frame.id))} />
                                </div>
                            ))}
                        </div>
                    ) : (
                        <div className="rounded-lg bg-muted/50 px-3 py-5 text-center text-xs opacity-50">播放或拖动到需要的位置后添加当前画面，可连续添加多个时间点。</div>
                    )}
                </section>

                <div className="flex items-center justify-between gap-3">
                    <div className="text-xs opacity-45">提取后只创建图片节点，不会自动发起生成任务。</div>
                    <div className="flex shrink-0 items-center gap-2">
                        <Button onClick={onClose}>取消</Button>
                        <Button type="primary" icon={<Check className="size-4" />} disabled={!timesMs.length} onClick={() => onConfirm({ timesMs })}>
                            {timesMs.length ? `提取 ${timesMs.length} 帧` : "提取画面"}
                        </Button>
                    </div>
                </div>
            </div>
        </Modal>
    );
}
