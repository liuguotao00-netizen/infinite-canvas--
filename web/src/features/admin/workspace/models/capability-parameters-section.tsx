import { InputNumber, Switch, Typography } from "antd";
import { memo } from "react";

import { isWorkflowProviderProtocol } from "@/shared/lib/model-channel";
import type { ImageParameter } from "@/shared/types/image-capability";

import { AdminImageParametersPanel } from "./admin-image-parameter-fields";
import { AdminVideoCapabilityFields } from "./admin-video-capability-fields";
import {
    WorkflowContractEditor,
    getPath,
    sanitizeCapabilityConfig,
    setPath,
    type CapabilityConfigRecord,
    type VideoModeSpec,
    type VideoOutputSpec,
} from "./capability-config-utils";
import { TextThinkingEditor } from "./text-thinking-editor";
import { buildTextThinkingConfig, type TextThinkingConfig } from "./text-thinking-presets";

type CapabilityParametersSectionProps = {
    capability: string;
    protocol: string;
    modelKey?: string;
    channelId?: string;
    bridgeId?: string;
    channelBaseUrl?: string;
    valueText: string;
    config: CapabilityConfigRecord;
    patch: (mutator: (draft: CapabilityConfigRecord) => void) => void;
    onChangeText: (next: string) => void;
    videoModes?: Record<string, Record<string, VideoModeSpec>>;
    videoOutputs?: Record<string, VideoOutputSpec>;
    protocolImageParameters?: ImageParameter[];
    imageMatrixToolsHost?: HTMLElement | null;
    videoPresetFor: (protocol: string, modelKey: string) => Record<string, unknown> | undefined;
};

/** 输出规格编辑区（单轨：工作流协议独占可视化映射器；常规协议展示对应能力规格）。 */
export const CapabilityParametersSection = memo(function CapabilityParametersSection(props: CapabilityParametersSectionProps) {
    const {
        capability,
        protocol,
        modelKey,
        channelId,
        bridgeId,
        channelBaseUrl,
        valueText,
        config,
        patch,
        onChangeText,
        videoModes,
        videoOutputs,
        protocolImageParameters,
        imageMatrixToolsHost,
        videoPresetFor,
    } = props;

    // ComfyUI / RunningHub 工作流协议只渲染可视化工作流映射器，隐藏下方不生效的常规图像/视频/音频规格面板。
    if (isWorkflowProviderProtocol(protocol)) {
        return (
            <div className="min-w-0">
                <div className="amd-panel-body">
                    <WorkflowContractEditor
                        valueText={valueText}
                        onChangeText={onChangeText}
                        protocol={protocol}
                        capability={capability}
                        channelId={channelId}
                        bridgeId={bridgeId}
                        channelBaseUrl={channelBaseUrl}
                        modelKey={modelKey}
                    />
                </div>
            </div>
        );
    }

    return (
        <div className="min-w-0">

            {capability === "image" ? (
                <AdminImageParametersPanel
                    config={config}
                    protocol={protocol}
                    modelKey={modelKey}
                    protocolImageParameters={protocolImageParameters}
                    imageMatrixToolsHost={imageMatrixToolsHost}
                    onPatchRoot={(next) => {
                        const merged = sanitizeCapabilityConfig(capability, next, modelKey, videoModes);
                        onChangeText(JSON.stringify(merged, null, 2));
                    }}
                />
            ) : null}

            {capability === "video" ? (
                <AdminVideoCapabilityFields
                    protocol={protocol}
                    modelKey={modelKey}
                    config={config}
                    patch={patch}
                    videoModes={videoModes}
                    videoOutputs={videoOutputs}
                    videoPresetFor={videoPresetFor}
                />
            ) : null}

            {capability === "text" ? (
                <div className="amd-rows">
                    <div className="amd-row">
                        <span className="amd-row-k">上下文与输出</span>
                        <div className="amd-row-v">
                            <span className="amd-inline-kv">
                                上下文窗口
                                <InputNumber
                                    size="small"
                                    min={0}
                                    style={{ width: 108 }}
                                    value={Number(getPath(config, ["text", "contextWindowTokens"], 0))}
                                    onChange={(value) => patch((draft) => setPath(draft, ["text", "contextWindowTokens"], value || 0))}
                                />
                                Tokens
                            </span>
                            <span className="amd-sep-dot">·</span>
                            <span className="amd-inline-kv">
                                最大输出
                                <InputNumber
                                    size="small"
                                    min={0}
                                    style={{ width: 108 }}
                                    value={Number(getPath(config, ["text", "maxOutputTokens"], 0))}
                                    onChange={(value) => patch((draft) => setPath(draft, ["text", "maxOutputTokens"], value || 0))}
                                />
                                Tokens
                            </span>
                        </div>
                    </div>
                    <div className="amd-row">
                        <span className="amd-row-k">SSE 流式输出</span>
                        <div className="amd-row-v">
                            <Switch
                                size="small"
                                checked={getPath(config, ["text", "streaming"], true) !== false}
                                onChange={(checked) => patch((draft) => setPath(draft, ["text", "streaming"], checked))}
                            />
                            <span className="text-xs opacity-55">
                                {getPath(config, ["text", "streaming"], true) !== false ? "向上游请求流式增量" : "关闭流式"}
                            </span>
                        </div>
                    </div>
                    <div className="amd-row">
                        <span className="amd-row-k">思考配置</span>
                        <div className="amd-row-v">
                            <div className="w-full">
                                <TextThinkingEditor
                                    value={getPath(config, ["text", "thinking"], undefined) as TextThinkingConfig | undefined}
                                    onChange={(thinking) =>
                                        patch((draft) => {
                                            if (thinking) setPath(draft, ["text", "thinking"], buildTextThinkingConfig(thinking));
                                            else setPath(draft, ["text", "thinking"], undefined);
                                        })
                                    }
                                />
                            </div>
                        </div>
                    </div>
                </div>
            ) : null}

            {capability === "audio" && !isWorkflowProviderProtocol(protocol) ? (
                <div className="amd-panel-body">
                    <Typography.Text type="secondary" className="text-xs">
                        音频能力暂无额外生成参数字段。
                    </Typography.Text>
                </div>
            ) : null}
        </div>
    );
});
