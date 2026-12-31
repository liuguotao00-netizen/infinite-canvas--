import { useMemo, type CSSProperties } from "react";
import { Image as ImageIcon, LoaderCircle, MessageSquare, Music2, Play, Settings2, Video } from "lucide-react";
import { Button, Segmented } from "antd";

import { ModelPicker } from "@/shared/components/workbench/model-picker";
import { resolveVideoOperation } from "@/shared/lib/catalog-capability";
import { canvasModelSelectionPatch, modelRequestOptions } from "@/shared/lib/model-selection";
import { isWorkflowProviderProtocol } from "@/shared/lib/model-channel";
import { catalogModelCostFor, catalogModelProtocol, channelIdForActiveModel, type AiConfig } from "@/shared/lib/model-config-pure";
import { getCustomExposedWorkflowFields } from "@/shared/lib/workflow-fields";
import { useConfigStore, useEffectiveConfig } from "@/shared/stores/use-config-store";
import { buildGenerationConfig } from "../../generation/domain/config";
import { coalesceCanvasImageConfigChange } from "../image-config-change";
import { CreditSymbol } from "@/shared/constant/credits";
import { billingQuoteCompactAmount, billingQuoteLabel, useBillingQuote } from "@/shared/hooks/use-billing-quote";
import { canvasThemes } from "@/shared/lib/canvas-theme";
import { useThemeStore } from "@/shared/stores/use-theme-store";
import { CanvasImageSettingsPopover } from "./canvas-image-settings-popover";
import { CanvasCameraControl } from "./canvas-camera-control";
import { CanvasAudioSettingsPopover, type CanvasAudioSettingKey } from "./canvas-audio-settings-popover";
import { CanvasVideoSettingsPopover, type CanvasVideoFrameOption, type CanvasVideoResourceOption } from "./canvas-video-settings-popover";
import { WorkflowCustomFieldsPopover } from "@/shared/components/workbench/workflow-custom-fields-popover";
import type { CanvasGenerationMode, CanvasNodeData, CanvasNodeMetadata } from "@/shared/types/canvas";
import { useIsCanvasNodeRunning } from "../[id]/hooks/use-canvas-generation-store";

const EMPTY_VIDEO_FRAME_OPTIONS: CanvasVideoFrameOption[] = [];
const EMPTY_VIDEO_RESOURCE_OPTIONS: CanvasVideoResourceOption[] = [];

type CanvasConfigNodePanelProps = {
    node: CanvasNodeData;
    inputs: CanvasNodeData[];
    projectId?: string;
    isRunning?: boolean;
    inputSummary: { textCount: number; imageCount: number; videoCount: number; audioCount: number };
    videoFrameOptions?: CanvasVideoFrameOption[];
    videoResourceOptions?: CanvasVideoResourceOption[];
    onConfigChange: (nodeId: string, patch: Partial<CanvasNodeMetadata>) => void;
    onGenerate: (nodeId: string) => void;
    onComposerToggle: () => void;
};

export function CanvasConfigNodePanel({ node, inputs, projectId = "", isRunning, inputSummary, videoFrameOptions = EMPTY_VIDEO_FRAME_OPTIONS, videoResourceOptions = EMPTY_VIDEO_RESOURCE_OPTIONS, onConfigChange, onGenerate, onComposerToggle }: CanvasConfigNodePanelProps) {
    const subscribedRunning = useIsCanvasNodeRunning(projectId, node.id);
    const effectiveRunning = isRunning ?? subscribedRunning;
    const globalConfig = useEffectiveConfig();
    const openConfigDialog = useConfigStore((state) => state.openConfigDialog);
    const theme = canvasThemes[useThemeStore((state) => state.theme)];
    const mode = node.metadata?.generationMode || "image";
    const config = buildGenerationConfig(globalConfig, node, mode, inputs);
    const count = Math.max(1, Math.min(15, Math.floor(Math.abs(Number(config.count)) || 1)));
    const videoOperation = mode === "video"
        ? resolveVideoOperation(
            {
                imageCount: inputSummary.imageCount,
                videoCount: inputSummary.videoCount,
                audioCount: inputSummary.audioCount,
                characterCount: 0,
            },
            config.videoMode,
        )
        : undefined;
    const billingQuote = useBillingQuote({
        config,
        capability: mode,
        model: config.model,
        channelId: channelIdForActiveModel(config),
        vquality: mode === "video" ? config.vquality : undefined,
        count: mode === "image" ? count : 1,
        videoSeconds: mode === "video" ? config.videoSeconds : undefined,
        operation: mode === "image"
            ? (inputSummary.imageCount > 0 ? "image_to_image" : "text_to_image")
            : videoOperation,
        imageCount: inputSummary.imageCount,
        videoCount: inputSummary.videoCount,
        audioCount: inputSummary.audioCount,
        videoGenerateAudio: mode === "video" ? config.videoGenerateAudio : undefined,
    });
    const quoteLabel = billingQuoteLabel(billingQuote);
    const compactQuoteNumber = billingQuoteCompactAmount(billingQuote);
    const handleImageConfigChange = useMemo(() => coalesceCanvasImageConfigChange((patch) => onConfigChange(node.id, patch)), [node.id, onConfigChange]);
    const chipStyle = { background: theme.node.fill, borderColor: theme.node.stroke, color: theme.node.text };
    const hasAnyInput = Boolean(inputSummary.textCount || inputSummary.imageCount || inputSummary.videoCount || inputSummary.audioCount);
    const hasComposerContent = Boolean(node.metadata?.composerContent?.trim());
    const workflowModel = mode !== "text" && isWorkflowProviderProtocol(catalogModelProtocol(config, config.model, modelChannelId(config, mode)));
    const customWorkflowFields = useMemo(() => {
        if (!workflowModel) return [];
        const cost = catalogModelCostFor(config, config.model, modelChannelId(config, mode));
        return getCustomExposedWorkflowFields(cost?.capabilityConfig);
    }, [config, mode, workflowModel]);
    const canGenerate = workflowModel || hasComposerContent || (mode === "audio" ? inputSummary.textCount > 0 : hasAnyInput);

    return (
        <div className="flex h-full w-full cursor-move flex-col px-3 pb-3 pt-7 text-sm" style={{ color: theme.node.text }} onWheel={(event) => event.stopPropagation()}>
            <div className="mb-2 flex items-center justify-between gap-3">
                <div className="shrink-0 text-sm font-semibold">生成配置</div>
                <div className="cursor-default" onMouseDown={(event) => event.stopPropagation()}>
                    <Segmented
                        size="small"
                        className="!rounded-md !p-0.5"
                        value={mode}
                        onChange={(value) => onConfigChange(node.id, modePatch(globalConfig, value as CanvasGenerationMode))}
                        options={[
                            {
                                value: "image",
                                label: (
                                    <span className="inline-flex items-center gap-1">
                                        <ImageIcon className="size-3.5" />
                                        生图
                                    </span>
                                ),
                            },
                            {
                                value: "text",
                                label: (
                                    <span className="inline-flex items-center gap-1">
                                        <MessageSquare className="size-3.5" />
                                        文本
                                    </span>
                                ),
                            },
                            {
                                value: "video",
                                label: (
                                    <span className="inline-flex items-center gap-1">
                                        <Video className="size-3.5" />
                                        视频
                                    </span>
                                ),
                            },
                            {
                                value: "audio",
                                label: (
                                    <span className="inline-flex items-center gap-1">
                                        <Music2 className="size-3.5" />
                                        音频
                                    </span>
                                ),
                            },
                        ]}
                    />
                </div>
            </div>

            <div className="mb-2 flex flex-wrap items-center gap-1.5">
                {inputSummary.textCount > 0 ? <InputChip label="提示词" value={`${inputSummary.textCount} 个`} style={chipStyle} /> : null}
                {inputSummary.imageCount > 0 ? <InputChip label="参考图" value={`${inputSummary.imageCount} 张`} style={chipStyle} /> : null}
                {inputSummary.videoCount > 0 ? <InputChip label="参考视频" value={`${inputSummary.videoCount} 个`} style={chipStyle} /> : null}
                {inputSummary.audioCount > 0 ? <InputChip label="参考音频" value={`${inputSummary.audioCount} 个`} style={chipStyle} /> : null}
                <button type="button" className="inline-flex h-7 cursor-pointer items-center gap-1 rounded-md border px-2 text-[11px]" style={chipStyle} onMouseDown={(event) => event.stopPropagation()} onClick={onComposerToggle}>
                    <Settings2 className="size-3.5" />
                    组装提示词
                </button>
                {workflowModel && customWorkflowFields.length > 0 ? (
                    <WorkflowCustomFieldsPopover
                        fields={customWorkflowFields}
                        values={node.metadata?.workflowFieldValues}
                        onChange={(workflowFieldValues) => onConfigChange(node.id, { workflowFieldValues })}
                    />
                ) : null}
            </div>

            <div className={`mb-2 grid min-w-0 cursor-default items-center gap-2 ${mode === "image" ? "grid-cols-[minmax(0,1fr)_148px_92px]" : mode === "video" || mode === "audio" ? "grid-cols-[minmax(0,1fr)_148px]" : "grid-cols-1"}`} onMouseDown={(event) => event.stopPropagation()}>
                <ModelPicker
                    className="h-10"
                    config={config}
                    value={config.model}
                    channelId={modelChannelId(config, mode)}
                    onChange={(model, channelId) => onConfigChange(node.id, { model, channelId, ...(mode === "image" || mode === "video" ? canvasModelSelectionPatch(config, model, channelId, mode) : {}) })}
                    requirements={
                        mode === "image"
                            ? { capability: "image", imageSize: config.size, options: modelRequestOptions(config, "image") }
                            : mode === "video"
                              ? { capability: "video", videoOperation }
                              : undefined
                    }
                    videoDraftMode={mode === "video" && config.videoMode === "draft"}
                    onVideoDraftModeChange={
                        mode === "video"
                            ? (enabled) => onConfigChange(node.id, { videoDraft: enabled, mode: enabled ? "draft" : undefined })
                            : undefined
                    }
                    capability={mode}
                    showSelectedPrice={false}
                    onMissingConfig={() => openConfigDialog(true)}
                    fullWidth
                />
                {mode === "video" ? (
                    <CanvasVideoSettingsPopover config={config} operation={videoOperation} placement="topRight" buttonClassName="!h-10 !w-full !justify-start !rounded-lg !px-2" frameOptions={videoFrameOptions} resourceOptions={videoResourceOptions} metadata={node.metadata} firstFrameNodeId={node.metadata?.firstFrameNodeId} firstFrameSlotId={node.metadata?.firstFrameSlotId} lastFrameNodeId={node.metadata?.lastFrameNodeId} lastFrameSlotId={node.metadata?.lastFrameSlotId} onFrameChange={(patch) => onConfigChange(node.id, patch)} onMetadataChange={(patch) => onConfigChange(node.id, patch)} onConfigChange={(key, value) => onConfigChange(node.id, videoConfigPatch(key, value))} />
                ) : mode === "image" ? (
                    <CanvasImageSettingsPopover config={config} placement="topRight" autoAdjustOverflow={false} buttonClassName="!h-10 !w-full !justify-start !rounded-lg !px-2" onConfigChange={handleImageConfigChange} />
                ) : mode === "audio" ? (
                    <CanvasAudioSettingsPopover config={config} resourceOptions={videoResourceOptions} metadata={node.metadata} onMetadataChange={(patch) => onConfigChange(node.id, patch)} placement="topRight" buttonClassName="!h-10 !w-full !justify-start !rounded-lg !px-2" onConfigChange={(key, value) => onConfigChange(node.id, audioConfigPatch(key, value))} />
                ) : null}
                {mode === "image" ? (
                    <CanvasCameraControl value={node.metadata?.cameraControl} onChange={(cameraControl) => onConfigChange(node.id, { cameraControl })} buttonClassName="!h-10 !w-full !justify-start !rounded-lg !px-2" />
                ) : null}
            </div>

            <Button
                type="primary"
                className="mt-auto !h-9 !w-full !cursor-pointer !rounded-lg"
                disabled={effectiveRunning || !canGenerate}
                title={workflowModel ? "工作流生成" : compactQuoteNumber ? quoteLabel : undefined}
                onMouseDown={(event) => event.stopPropagation()}
                onClick={() => onGenerate(node.id)}
            >
                <span className="inline-flex items-center gap-1.5">
                    {effectiveRunning ? <LoaderCircle className="size-4 animate-spin" /> : <Play className="size-4" />}
                    <span>开始生成</span>
                    {!workflowModel && compactQuoteNumber ? (
                        <span className="inline-flex items-center gap-0.5 tabular-nums opacity-90">
                            <CreditSymbol />
                            <span>{compactQuoteNumber}</span>
                        </span>
                    ) : null}
                </span>
            </Button>
        </div>
    );
}

function InputChip({ label, value, style }: { label: string; value: string; style: CSSProperties }) {
    return (
        <div className="inline-flex h-7 items-center gap-1 rounded-md border px-2 text-[11px]" style={style}>
            <span>{label}</span>
            <span className="font-medium">{value}</span>
        </div>
    );
}

function modelChannelId(config: AiConfig, mode: CanvasGenerationMode) {
    if (mode === "image") return config.imageChannelId;
    if (mode === "video") return config.videoChannelId;
    if (mode === "text") return config.textChannelId;
    return config.audioChannelId || config.activeChannelId;
}

function modePatch(config: AiConfig, mode: CanvasGenerationMode): Partial<CanvasNodeMetadata> {
    if (mode === "image") return { generationMode: mode, model: config.imageModel, channelId: config.imageChannelId };
    if (mode === "video") return { generationMode: mode, model: config.videoModel, channelId: config.videoChannelId };
    if (mode === "text") return { generationMode: mode, model: config.textModel, channelId: config.textChannelId };
    return { generationMode: mode, model: config.audioModel, channelId: config.audioChannelId || config.activeChannelId };
}

function videoConfigPatch(key: keyof AiConfig, value: string) {
    if (key === "videoSeconds") return { seconds: value };
    if (key === "videoMode") return { mode: value };
    if (key === "videoNegativePrompt") return { negativePrompt: value };
    if (key === "videoMultiShot") return { multiShot: value };
    if (key === "videoShotType") return { shotType: value };
    if (key === "videoGenerateAudio") return { generateAudio: value };
    if (key === "videoCharacterOrientation") return { characterOrientation: value };
    if (key === "videoWatermark") return { watermark: value };
    return { [key]: value };
}

function audioConfigPatch(key: CanvasAudioSettingKey, value: string): Partial<CanvasNodeMetadata> {
    return { [key]: value } as Partial<CanvasNodeMetadata>;
}
