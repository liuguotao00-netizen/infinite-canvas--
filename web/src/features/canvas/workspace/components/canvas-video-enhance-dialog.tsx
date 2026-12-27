import { useEffect, useMemo, useState } from "react";
import { Alert, InputNumber, Modal, Segmented, Select } from "antd";

import type { AiConfig } from "@/shared/lib/model-config-pure";
import type { CanvasNodeData } from "@/shared/types/canvas";
import {
    VIDEO_ENHANCE_BITRATE_LEVELS,
    videoEnhanceProfile,
    videoEnhanceResolutionShortEdge,
    videoEnhanceSourceError,
    videoProcessingModels,
    type VideoEnhanceBitrateLevel,
    type VideoEnhanceParams,
} from "../../media/domain/video-processing";

const bitrateLabels: Record<VideoEnhanceBitrateLevel, string> = { low: "低", medium: "中", high: "高" };

export function CanvasVideoEnhanceDialog({
    node,
    open,
    config,
    onClose,
    onConfirm,
}: {
    node: CanvasNodeData;
    open: boolean;
    config: AiConfig;
    onClose: () => void;
    onConfirm: (params: VideoEnhanceParams) => void;
}) {
    return open ? <EnhanceEditor key={node.id} node={node} config={config} onClose={onClose} onConfirm={onConfirm} /> : null;
}

function EnhanceEditor({ node, config, onClose, onConfirm }: { node: CanvasNodeData; config: AiConfig; onClose: () => void; onConfirm: (params: VideoEnhanceParams) => void }) {
    const models = useMemo(() => videoProcessingModels(config, "enhance"), [config]);
    const [model, setModel] = useState(models[0] || "");
    const profile = useMemo(() => videoEnhanceProfile(config, model), [config, model]);
    const sourceShortEdge = Math.min(node.metadata?.naturalWidth || 0, node.metadata?.naturalHeight || 0);
    const resolutionOptions = useMemo(
        () => profile.resolutions.map((value) => {
            const edge = videoEnhanceResolutionShortEdge(value);
            const disabled = sourceShortEdge > 0 && edge > 0 && edge < sourceShortEdge;
            return { value, label: value.toUpperCase(), disabled };
        }),
        [profile.resolutions, sourceShortEdge],
    );
    const defaultResolution = useMemo(
        () => resolutionOptions.find((item) => item.value.toLowerCase() === profile.defaultResolution.toLowerCase() && !item.disabled)?.value || resolutionOptions.find((item) => !item.disabled)?.value || "",
        [profile.defaultResolution, resolutionOptions],
    );
    const [resolution, setResolution] = useState(defaultResolution);
    const [fps, setFps] = useState<number | undefined>(profile.processing.fpsOptions[0]);
    const [bitrateLevel, setBitrateLevel] = useState<VideoEnhanceBitrateLevel>("medium");
    const [bitrate, setBitrate] = useState<number | null>(null);

    useEffect(() => {
        setResolution(defaultResolution);
        setFps(profile.processing.fpsOptions[0]);
    }, [defaultResolution, profile.processing.fpsOptions, model]);

    const userSelectFps = profile.processing.fpsPolicy === "user_select";
    const sourceError = videoEnhanceSourceError(node, profile.maxSourceSeconds);
    const ready = Boolean(model && resolution && !sourceError && (!userSelectFps || fps));
    const params: VideoEnhanceParams = {
        model,
        resolution,
        ...(userSelectFps && fps ? { fps } : {}),
        ...(bitrate ? { bitrate } : { bitrateLevel }),
    };

    return (
        <Modal
            title="视频画质增强"
            open
            centered
            width={520}
            onCancel={onClose}
            okText="开始增强"
            okButtonProps={{ disabled: !ready }}
            onOk={() => ready && onConfirm(params)}
        >
            <p className="mb-4 text-sm opacity-65">生成式画质增强，结果另存为新视频节点，原视频保留。处理耗时约为视频时长的 15–20 倍。</p>
            <div className="mb-4 flex flex-wrap gap-2 text-xs opacity-70">
                {node.metadata?.naturalWidth && node.metadata?.naturalHeight ? <span>{node.metadata.naturalWidth} × {node.metadata.naturalHeight}</span> : <span>尺寸未知</span>}
                {node.metadata?.durationMs ? <span>{Math.ceil(node.metadata.durationMs / 1000)} 秒</span> : null}
                <span>上限 {profile.maxSourceSeconds} 秒</span>
            </div>
            {!models.length ? (
                <Alert type="warning" showIcon title="管理员尚未配置可用的画质增强模型。" />
            ) : (
                <div className="flex flex-col gap-4">
                    {models.length > 1 ? (
                        <label className="grid grid-cols-[80px_minmax(0,1fr)] items-center gap-3 text-sm">
                            <span className="opacity-70">增强模型</span>
                            <Select aria-label="增强模型" value={model} onChange={setModel} options={models.map((value) => ({ value, label: value }))} />
                        </label>
                    ) : null}
                    <div className="grid grid-cols-[80px_minmax(0,1fr)] items-center gap-3 text-sm">
                        <span className="opacity-70">目标分辨率</span>
                        <Segmented block value={resolution} onChange={(value) => setResolution(String(value))} options={resolutionOptions} />
                    </div>
                    <div className="grid grid-cols-[80px_minmax(0,1fr)] items-center gap-3 text-sm">
                        <span className="opacity-70">输出帧率</span>
                        {userSelectFps ? (
                            <Segmented block value={fps ? String(fps) : undefined} onChange={(value) => setFps(Number(value))} options={profile.processing.fpsOptions.map((value) => ({ value: String(value), label: `${value} fps` }))} />
                        ) : (
                            <span className="text-sm opacity-60">保持原视频帧率</span>
                        )}
                    </div>
                    <div className="grid grid-cols-[80px_minmax(0,1fr)] items-center gap-3 text-sm">
                        <span className="opacity-70">码率</span>
                        <Segmented
                            block
                            disabled={Boolean(bitrate)}
                            value={bitrateLevel}
                            onChange={(value) => setBitrateLevel(value as VideoEnhanceBitrateLevel)}
                            options={VIDEO_ENHANCE_BITRATE_LEVELS.map((value) => ({ value, label: bitrateLabels[value] }))}
                        />
                    </div>
                    <label className="grid grid-cols-[80px_minmax(0,1fr)] items-center gap-3 text-sm">
                        <span className="opacity-70">精确码率</span>
                        <InputNumber aria-label="精确码率（kbps）" className="w-full" min={10} max={150000} step={500} precision={0} value={bitrate} suffix="kbps" placeholder="留空使用码率档位" onChange={(value) => setBitrate(typeof value === "number" ? value : null)} />
                    </label>
                </div>
            )}
            {sourceError ? <Alert className="mt-4" type="warning" showIcon title={sourceError} /> : null}
        </Modal>
    );
}
