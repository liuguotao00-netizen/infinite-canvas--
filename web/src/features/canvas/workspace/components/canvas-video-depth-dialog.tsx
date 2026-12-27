import { useEffect, useMemo, useState } from "react";
import { Alert, Modal, Select } from "antd";

import type { AiConfig } from "@/shared/lib/model-config-pure";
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
    const maxSeconds = model ? videoDepthMaxSourceSeconds(config, model) : 600;
    const sourceError = videoDepthSourceError(node, maxSeconds);
    const ready = Boolean(models.includes(model) && !sourceError);

    return (
        <Modal
            title="相对深度视频"
            open
            centered
            width={520}
            onCancel={onClose}
            okText="开始处理"
            okButtonProps={{ disabled: !ready }}
            onOk={() => ready && onConfirm({ model })}
        >
            <p className="mb-4 text-sm opacity-65">逐帧生成相对深度视频，用于动作与运镜参考。确认后创建连接原视频的结果节点，原视频保留。</p>
            <p className="mb-4 text-sm opacity-65">源视频最长 {maxSeconds} 秒。输出为 HEVC 视频，部分浏览器可能无法直接播放，可下载使用。</p>
            {node.metadata?.durationMs ? <p className="mb-4 text-sm">源视频：{(node.metadata.durationMs / 1000).toFixed(1)} 秒</p> : null}
            {models.length > 1 ? (
                <Select aria-label="深度处理模型" className="mb-4 w-full" value={model} onChange={setModel} options={models.map((value) => ({ value, label: value }))} />
            ) : null}
            {!models.length ? <Alert type="warning" showIcon title="管理员尚未配置可用的相对深度模型。" /> : null}
            {sourceError ? <Alert className="mt-3" type="warning" showIcon title={sourceError} /> : null}
        </Modal>
    );
}
