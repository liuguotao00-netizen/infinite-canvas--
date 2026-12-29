import { useEffect, useMemo, useState } from "react";
import { Alert, Button, InputNumber, Modal, Segmented, Select, Tooltip } from "antd";
import { ChevronDown, ChevronRight, Coins } from "lucide-react";

import { billingQuoteLabel, useBillingQuote } from "@/shared/hooks/use-billing-quote";
import { modelDisplayName, type AiConfig } from "@/shared/lib/model-config-pure";
import { useConfigStore } from "@/shared/stores/use-config-store";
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
        () =>
            profile.resolutions.map((value) => {
                const edge = videoEnhanceResolutionShortEdge(value);
                const disabled = sourceShortEdge > 0 && edge > 0 && edge < sourceShortEdge;
                const upper = value.toUpperCase();
                return {
                    value,
                    disabled,
                    label: disabled ? (
                        <Tooltip title="低于源视频分辨率">
                            <span className="inline-block w-full">{upper}</span>
                        </Tooltip>
                    ) : (
                        upper
                    ),
                };
            }),
        [profile.resolutions, sourceShortEdge],
    );
    const defaultResolution = useMemo(
        () =>
            resolutionOptions.find((item) => item.value.toLowerCase() === profile.defaultResolution.toLowerCase() && !item.disabled)?.value ||
            resolutionOptions.find((item) => !item.disabled)?.value ||
            "",
        [profile.defaultResolution, resolutionOptions],
    );
    const [resolution, setResolution] = useState(defaultResolution);
    const [fps, setFps] = useState<number | undefined>(profile.processing.fpsOptions[0]);
    const [bitrateLevel, setBitrateLevel] = useState<VideoEnhanceBitrateLevel>("medium");
    const [bitrate, setBitrate] = useState<number | null>(null);
    const [advancedOpen, setAdvancedOpen] = useState(false);

    useEffect(() => {
        setResolution(defaultResolution);
        setFps(profile.processing.fpsOptions[0]);
    }, [defaultResolution, profile.processing.fpsOptions, model]);

    const creditsEnabled = useConfigStore((state) => state.publicSettings?.features?.creditsEnabled !== false);
    const userSelectFps = profile.processing.fpsPolicy === "user_select";
    const sourceError = videoEnhanceSourceError(node, profile.maxSourceSeconds);
    const durationMs = node.metadata?.durationMs && node.metadata.durationMs > 0 ? node.metadata.durationMs : undefined;
    const durationSeconds = durationMs ? Math.max(1, Math.ceil(durationMs / 1000)) : undefined;
    const quote = useBillingQuote({
        model: creditsEnabled ? model : "",
        config,
        capability: "video",
        operation: "enhance",
        vquality: resolution,
        videoCount: 1,
        videoSeconds: durationSeconds,
        referenceVideoDurationsMs: durationMs ? [durationMs] : undefined,
        context: userSelectFps && fps ? { fps: String(fps) } : undefined,
    });

    const quoteBlocked = creditsEnabled && Boolean(model) && (quote.loading || Boolean(quote.error) || quote.tone === "unavailable");
    const quoteAlertMessage =
        creditsEnabled && Boolean(model)
            ? quote.error || (quote.tone === "unavailable" && !quote.loading ? "当前模型暂未获取到有效积分报价，请检查模型计费配置或稍后重试。" : "")
            : "";
    const ready = Boolean(model && resolution && !sourceError && (!userSelectFps || fps) && !quoteBlocked);
    const params: VideoEnhanceParams = {
        model,
        resolution,
        ...(userSelectFps && fps ? { fps } : {}),
        ...(bitrate ? { bitrate } : { bitrateLevel }),
    };

    const showAdvanced = advancedOpen || bitrate !== null;

    return (
        <Modal
            title="视频画质增强"
            open
            centered
            width={520}
            onCancel={onClose}
            footer={
                <div className="flex flex-wrap items-center justify-between gap-3 pt-1">
                    <div className="text-xs opacity-80">
                        {creditsEnabled && model && (quote.credits !== null || quote.tone === "loading" || quote.tone === "usage") ? (
                            <Tooltip title="按源视频时长预扣，完成后按实际输出时长结算，多退少补">
                                <span className="inline-flex cursor-help items-center gap-1.5">
                                    <Coins className="size-3.5 opacity-75" />
                                    <span>{quote.credits !== null ? `${billingQuoteLabel(quote)} 积分` : billingQuoteLabel(quote)}</span>
                                </span>
                            </Tooltip>
                        ) : null}
                    </div>
                    <div className="flex items-center gap-2">
                        <Button onClick={onClose}>取消</Button>
                        <Button type="primary" disabled={!ready} onClick={() => ready && onConfirm(params)}>
                            开始增强
                        </Button>
                    </div>
                </div>
            }
        >
            <p className="mb-4 text-sm opacity-65">生成式画质增强，结果另存为新视频节点，原视频保留。处理耗时约为视频时长的 15–20 倍。</p>
            <div className="mb-4 flex flex-wrap gap-2 text-xs opacity-70">
                {node.metadata?.naturalWidth && node.metadata?.naturalHeight ? (
                    <span>
                        {node.metadata.naturalWidth} × {node.metadata.naturalHeight}
                    </span>
                ) : (
                    <span>尺寸未知</span>
                )}
                {durationSeconds ? <span>{durationSeconds} 秒</span> : null}
                <span>上限 {profile.maxSourceSeconds} 秒</span>
            </div>
            {!models.length ? (
                <Alert type="warning" showIcon title="管理员尚未配置可用的画质增强模型。" />
            ) : (
                <div className="flex flex-col gap-4">
                    {models.length > 1 ? (
                        <label className="grid grid-cols-[80px_minmax(0,1fr)] items-center gap-3 text-sm">
                            <span className="opacity-70">增强模型</span>
                            <Select
                                aria-label="增强模型"
                                value={model}
                                onChange={setModel}
                                options={models.map((value) => ({ value, label: modelDisplayName(config, value) }))}
                            />
                        </label>
                    ) : null}
                    <div className="grid grid-cols-[80px_minmax(0,1fr)] items-center gap-3 text-sm">
                        <span className="opacity-70">目标分辨率</span>
                        <Segmented block value={resolution} onChange={(value) => setResolution(String(value))} options={resolutionOptions} />
                    </div>
                    <div className="grid grid-cols-[80px_minmax(0,1fr)] items-center gap-3 text-sm">
                        <span className="opacity-70">输出帧率</span>
                        {userSelectFps ? (
                            <Segmented
                                block
                                value={fps ? String(fps) : undefined}
                                onChange={(value) => setFps(Number(value))}
                                options={profile.processing.fpsOptions.map((value) => ({ value: String(value), label: `${value} fps` }))}
                            />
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
                    <div>
                        <button
                            type="button"
                            className="inline-flex items-center gap-1 text-xs opacity-65 transition-opacity hover:opacity-100"
                            aria-expanded={showAdvanced}
                            onClick={() => setAdvancedOpen((prev) => !prev)}
                        >
                            {showAdvanced ? <ChevronDown className="size-3.5" /> : <ChevronRight className="size-3.5" />}
                            <span>高级参数（精确码率）</span>
                        </button>
                        {showAdvanced ? (
                            <label className="mt-2 grid grid-cols-[80px_minmax(0,1fr)] items-center gap-3 text-sm">
                                <span className="opacity-70">精确码率</span>
                                <InputNumber
                                    aria-label="精确码率（kbps）"
                                    className="w-full"
                                    min={10}
                                    max={150000}
                                    step={500}
                                    precision={0}
                                    value={bitrate}
                                    suffix="kbps"
                                    placeholder="留空使用码率档位"
                                    onChange={(value) => setBitrate(typeof value === "number" ? value : null)}
                                />
                            </label>
                        ) : null}
                    </div>
                </div>
            )}
            {quoteAlertMessage ? <Alert className="mt-4" type="warning" showIcon title={quoteAlertMessage} /> : null}
            {sourceError ? <Alert className="mt-4" type="warning" showIcon title={sourceError} /> : null}
        </Modal>
    );
}
