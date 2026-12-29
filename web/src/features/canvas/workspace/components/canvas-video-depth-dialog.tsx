import { useEffect, useMemo, useState } from "react";
import { Alert, Button, Modal, Select, Tooltip } from "antd";
import { Coins } from "lucide-react";

import { billingQuoteLabel, useBillingQuote } from "@/shared/hooks/use-billing-quote";
import { modelDisplayName, type AiConfig } from "@/shared/lib/model-config-pure";
import { useConfigStore } from "@/shared/stores/use-config-store";
import type { CanvasNodeData } from "@/shared/types/canvas";
import { videoDepthMaxSourceSeconds, videoDepthSourceError, videoProcessingModels, type VideoDepthParams } from "../../media/domain/video-processing";

export function CanvasVideoDepthDialog({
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
    onConfirm: (params: VideoDepthParams) => void;
}) {
    return open ? <DepthEditor key={node.id} node={node} config={config} onClose={onClose} onConfirm={onConfirm} /> : null;
}

function DepthEditor({ node, config, onClose, onConfirm }: { node: CanvasNodeData; config: AiConfig; onClose: () => void; onConfirm: (params: VideoDepthParams) => void }) {
    const models = useMemo(() => videoProcessingModels(config, "depth"), [config]);
    const [model, setModel] = useState(models[0] || "");
    useEffect(() => {
        if (!models.includes(model)) setModel(models[0] || "");
    }, [model, models]);
    const creditsEnabled = useConfigStore((state) => state.publicSettings?.features?.creditsEnabled !== false);
    const maxSeconds = model ? videoDepthMaxSourceSeconds(config, model) : 600;
    const sourceError = videoDepthSourceError(node, maxSeconds);
    const durationMs = node.metadata?.durationMs && node.metadata.durationMs > 0 ? node.metadata.durationMs : undefined;
    const durationSeconds = durationMs ? Math.max(1, Math.ceil(durationMs / 1000)) : undefined;
    const quote = useBillingQuote({
        model: creditsEnabled ? model : "",
        config,
        capability: "video",
        operation: "depth",
        videoCount: 1,
        videoSeconds: durationSeconds,
        referenceVideoDurationsMs: durationMs ? [durationMs] : undefined,
    });
    const quoteBlocked = creditsEnabled && Boolean(model) && (quote.loading || Boolean(quote.error) || quote.tone === "unavailable");
    const quoteAlertMessage =
        creditsEnabled && Boolean(model)
            ? quote.error || (quote.tone === "unavailable" && !quote.loading ? "当前模型暂未获取到有效积分报价，请检查模型计费配置或稍后重试。" : "")
            : "";
    const ready = Boolean(models.includes(model) && !sourceError && !quoteBlocked);

    return (
        <Modal
            title="相对深度视频"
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
                        <Button type="primary" disabled={!ready} onClick={() => ready && onConfirm({ model })}>
                            开始处理
                        </Button>
                    </div>
                </div>
            }
        >
            <p className="mb-4 text-sm opacity-65">逐帧生成相对深度视频，用于动作与运镜参考。确认后创建连接原视频的结果节点，原视频保留。</p>
            <p className="mb-4 text-sm opacity-65">
                源视频最长 {maxSeconds} 秒，建议分辨率不超过 2K。输出为 HEVC 视频，部分浏览器可能无法直接播放，可下载使用。
            </p>
            {durationMs ? <p className="mb-4 text-sm">源视频：{(durationMs / 1000).toFixed(1)} 秒</p> : null}
            {models.length > 1 ? (
                <Select
                    aria-label="深度处理模型"
                    className="mb-4 w-full"
                    value={model}
                    onChange={setModel}
                    options={models.map((value) => ({ value, label: modelDisplayName(config, value) }))}
                />
            ) : null}
            {!models.length ? <Alert type="warning" showIcon title="管理员尚未配置可用的相对深度模型。" /> : null}
            {quoteAlertMessage ? <Alert className="mt-3" type="warning" showIcon title={quoteAlertMessage} /> : null}
            {sourceError ? <Alert className="mt-3" type="warning" showIcon title={sourceError} /> : null}
        </Modal>
    );
}
