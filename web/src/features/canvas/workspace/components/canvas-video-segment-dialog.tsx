import { useEffect, useMemo, useRef, useState } from "react";
import { Alert, Button, Input, InputNumber, Modal, Select } from "antd";
import { Loader2 } from "lucide-react";

import { ResourceVideo } from "@/shared/components/media/resource-media";
import { useResourceAccessUrl } from "@/shared/hooks/use-resource-access-url";
import { modelDisplayName, type AiConfig } from "@/shared/lib/model-config-pure";
import type { CanvasNodeData } from "@/shared/types/canvas";
import type { VideoSegmentRequest } from "../../media/application/video-segment";
import {
    VIDEO_SEGMENT_OPERATION_LABELS,
    validateVideoClipRange,
    videoSegmentModels,
    videoSegmentOperations,
    type VideoSegmentOperation,
} from "../../media/domain/video-clip";

export type CanvasVideoSegmentDialogMode = "video" | "audio";

type CanvasVideoAudioSampleRequest = {
    startMs: number;
    endMs: number;
    durationMs: number;
};

/** 统一视频时间段截取弹窗：支持「参考片段（video）」与「按时段提取声音样本（audio）」两种模式。 */
export function CanvasVideoSegmentDialog({
    node,
    open,
    mode = "video",
    config,
    onClose,
    onConfirm,
    onConfirmAudio,
}: {
    node: CanvasNodeData;
    open: boolean;
    mode?: CanvasVideoSegmentDialogMode;
    config: AiConfig;
    onClose: () => void;
    onConfirm?: (request: VideoSegmentRequest) => void;
    onConfirmAudio?: (request: CanvasVideoAudioSampleRequest) => void;
}) {
    const isAudioMode = mode === "audio";
    const player = useRef<HTMLVideoElement | null>(null);
    const rawContent = node.metadata?.content || "";
    const storageKey = node.metadata?.storageKey;
    const hasVideoSource = Boolean(rawContent || storageKey);
    const videoUrl = useResourceAccessUrl(storageKey, rawContent, {
        variant: "playback",
        enabled: open,
        fallbackWhileLoading: !storageKey,
    });
    const models = useMemo(() => (isAudioMode ? [] : videoSegmentModels(config)), [config, isAudioMode]);
    const [durationMs, setDurationMs] = useState(0);
    const [startMs, setStartMs] = useState(0);
    const [endMs, setEndMs] = useState(0);
    const [model, setModel] = useState("");
    const [operation, setOperation] = useState<VideoSegmentOperation>("reference_to_video");
    const [prompt, setPrompt] = useState("");
    const [previewError, setPreviewError] = useState("");
    const submittedRef = useRef(false);

    useEffect(() => {
        if (!open) return;
        submittedRef.current = false;
        const metadataDuration = node.metadata?.durationMs && node.metadata.durationMs > 0 ? node.metadata.durationMs : 0;
        const initialModel = models.includes(config.videoModel) ? config.videoModel : models.includes(config.model) ? config.model : models[0] || "";
        const operations = initialModel ? videoSegmentOperations(config, initialModel) : [];
        setDurationMs(metadataDuration);
        setStartMs(0);
        setEndMs(metadataDuration);
        setModel(initialModel);
        setOperation(operations.includes("reference_to_video") ? "reference_to_video" : operations[0] || "reference_to_video");
        setPrompt("");
        setPreviewError("");
    }, [config, isAudioMode, models, node.id, node.metadata?.durationMs, open]);

    useEffect(() => {
        if (!open || isAudioMode || !model) return;
        const operations = videoSegmentOperations(config, model);
        if (!operations.includes(operation)) setOperation(operations[0] || operation);
    }, [config, isAudioMode, model, open, operation]);

    const operations = useMemo(() => (isAudioMode ? [] : videoSegmentOperations(config, model)), [config, isAudioMode, model]);
    let rangeError = "";
    try {
        validateVideoClipRange({ startMs, endMs }, durationMs > 0 ? durationMs : undefined);
        if (isAudioMode && endMs - startMs < 500) {
            rangeError = "声音样本时长至少 0.5 秒";
        }
    } catch (error) {
        rangeError = error instanceof Error ? error.message : "片段范围无效";
    }
    const durationError = durationMs > 0 ? "" : "无法读取视频时长，请先播放或重新上传视频";
    const modelError = !isAudioMode && !models.length ? "没有可用的视频参考生成模型" : "";
    const error = previewError || durationError || modelError || rangeError;
    const valid = isAudioMode
        ? Boolean(videoUrl && !error)
        : Boolean(videoUrl && model && operations.includes(operation) && !error);
    const selectedSeconds = Math.max(0, (endMs - startMs) / 1000);

    const setFromPlayhead = (target: "start" | "end") => {
        if (!player.current || !durationMs) return;
        const currentMs = Math.max(0, Math.min(durationMs, Math.round(player.current.currentTime * 1000)));
        if (target === "start") {
            setStartMs(currentMs);
            if (endMs <= currentMs) setEndMs(Math.min(durationMs, currentMs + 1000));
        } else {
            setEndMs(currentMs);
            if (startMs >= currentMs) setStartMs(Math.max(0, currentMs - 1000));
        }
    };

    const confirm = () => {
        if (!valid || submittedRef.current) return;
        submittedRef.current = true;
        if (isAudioMode) {
            onConfirmAudio?.({ startMs, endMs, durationMs });
            return;
        }
        onConfirm?.({ range: { startMs, endMs }, model, operation, prompt: prompt.trim(), durationMs });
    };

    return (
        <Modal
            title={isAudioMode ? `提取声音样本 · ${node.title || "视频"}` : `选择参考片段 · ${node.title || "视频"}`}
            open={open && hasVideoSource}
            onCancel={onClose}
            footer={null}
            width={640}
            centered
            destroyOnHidden
        >
            <div className="space-y-4">
                {videoUrl && !previewError ? (
                    <ResourceVideo
                        ref={player}
                        src={videoUrl}
                        controls
                        playsInline
                        preload="metadata"
                        className="max-h-[40vh] w-full rounded-xl bg-black"
                        onLoadedMetadata={(event) => {
                            const value = event.currentTarget.duration;
                            if (Number.isFinite(value) && value > 0) {
                                const nextDuration = Math.round(value * 1000);
                                setDurationMs(nextDuration);
                                setEndMs(nextDuration);
                            } else setPreviewError("无法读取视频时长");
                        }}
                        onError={() => setPreviewError("视频预览失败，请检查素材")}
                    />
                ) : !previewError ? (
                    <div className="flex min-h-[180px] items-center justify-center gap-2 rounded-xl bg-black text-xs text-white/70">
                        <Loader2 className="size-4 animate-spin" />
                        <span>正在加载视频…</span>
                    </div>
                ) : null}

                <div className="flex flex-wrap items-end gap-2.5">
                    <label className="flex flex-col gap-1 text-xs">
                        起点（秒）
                        <InputNumber
                            aria-label="参考片段起点（秒）"
                            min={0}
                            max={durationMs / 1000}
                            step={0.1}
                            value={startMs / 1000}
                            onChange={(value) => setStartMs(Math.round((value || 0) * 1000))}
                        />
                    </label>
                    <label className="flex flex-col gap-1 text-xs">
                        终点（秒）
                        <InputNumber
                            aria-label="参考片段终点（秒）"
                            min={0}
                            max={durationMs / 1000}
                            step={0.1}
                            value={endMs / 1000}
                            onChange={(value) => setEndMs(Math.round((value || 0) * 1000))}
                        />
                    </label>
                    <Button disabled={!durationMs} onClick={() => setFromPlayhead("start")}>
                        设为起点
                    </Button>
                    <Button disabled={!durationMs} onClick={() => setFromPlayhead("end")}>
                        设为终点
                    </Button>
                    <Button
                        disabled={!durationMs}
                        onClick={() => {
                            if (!player.current) return;
                            player.current.currentTime = startMs / 1000;
                            void player.current.play().catch(() => undefined);
                        }}
                    >
                        预览起点
                    </Button>
                    <Button
                        disabled={!durationMs}
                        onClick={() => {
                            setStartMs(0);
                            setEndMs(durationMs);
                        }}
                    >
                        使用全部
                    </Button>
                </div>

                {isAudioMode ? (
                    <p className="text-xs opacity-65">
                        已选 {selectedSeconds.toFixed(1)} 秒片段，将在浏览器本地提取为 WAV 音频节点并连接到原视频，可直接用作配音或音色克隆参考。
                    </p>
                ) : (
                    <>
                        <div className="grid grid-cols-2 gap-3">
                            <label className="flex flex-col gap-1 text-xs">
                                生成模型
                                <Select
                                    aria-label="参考片段生成模型"
                                    value={model || undefined}
                                    placeholder={models.length ? "选择模型" : "没有可用模型"}
                                    disabled={!models.length}
                                    onChange={setModel}
                                    options={models.map((value) => ({ value, label: modelDisplayName(config, value) }))}
                                />
                            </label>
                            <label className="flex flex-col gap-1 text-xs">
                                生成模式
                                <Select
                                    aria-label="参考片段生成模式"
                                    value={operation}
                                    disabled={!operations.length}
                                    onChange={(value) => setOperation(value as VideoSegmentOperation)}
                                    options={operations.map((value) => ({ value, label: VIDEO_SEGMENT_OPERATION_LABELS[value] }))}
                                />
                            </label>
                        </div>
                        <Input.TextArea
                            aria-label="参考片段生成提示词"
                            value={prompt}
                            onChange={(event) => setPrompt(event.target.value)}
                            autoSize={{ minRows: 2, maxRows: 4 }}
                            placeholder="描述希望生成的内容…"
                        />
                        <p className="text-xs opacity-60">保存参考片段并连接一个待生成视频节点，确认后仍由你手动提交生成。</p>
                    </>
                )}

                {error ? <Alert type="warning" showIcon title={error} /> : null}
                <div className="flex justify-end gap-2">
                    <Button onClick={onClose}>取消</Button>
                    <Button type="primary" disabled={!valid} onClick={confirm}>
                        {isAudioMode ? "提取声音样本" : "创建参考与生成节点"}
                    </Button>
                </div>
            </div>
        </Modal>
    );
}
