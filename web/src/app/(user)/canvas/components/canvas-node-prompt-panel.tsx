"use client";

import { useEffect, useMemo, useState } from "react";
import { ArrowUp, LoaderCircle, Maximize2, Square } from "lucide-react";
import { Button, Modal, Tooltip } from "antd";

import { ModelPicker } from "@/components/model-picker";
import { catalogVideoCapability, resolveVideoOperation, videoSupportsFrameReferences } from "@/lib/catalog-capability";
import { canvasModelSelectionPatch, modelRequestOptions, type ModelRequirements } from "@/lib/model-selection";
import { canvasThemes } from "@/lib/canvas-theme";
import { channelIdForActiveModel, resolveChannelMode, useConfigStore, useEffectiveConfig, type AiConfig } from "@/stores/use-config-store";
import { CreditSymbol } from "@/constant/credits";
import { useBillingQuote } from "@/hooks/use-billing-quote";
import { useThemeStore } from "@/stores/use-theme-store";
import { buildNodeConfig, coalesceCanvasImageConfigChange, defaultMode, type CanvasNodeGenerationMode } from "./canvas-node-prompt-config";
import { CanvasImageSettingsPopover } from "./canvas-image-settings-popover";
import { CanvasCameraControl } from "./canvas-camera-control";
import { CanvasPromptLibrary } from "./canvas-prompt-library";
import { CanvasAudioSettingsPopover, type CanvasAudioSettingKey } from "./canvas-audio-settings-popover";
import { CanvasPromptChipInput } from "./canvas-prompt-chip-input";
import { CanvasNodeReferenceBar } from "./canvas-node-reference-bar";
import { CanvasVideoSettingsPopover, FrameReferencePicker, type CanvasVideoFrameOption, type CanvasVideoResourceOption } from "./canvas-video-settings-popover";
import { CanvasImageLayerControls } from "./canvas-image-layer-controls";
import { CanvasNodeType, type CanvasNodeData, type CanvasNodeMetadata } from "../types";
import { isCanvasImageNodeType, isPanoramaNodeType } from "../utils/canvas-panorama";
import type { CanvasResourceReference } from "../utils/canvas-resource-references";

export type { CanvasVideoFrameOption, CanvasNodeGenerationMode };

type CanvasNodePromptPanelProps = {
    node: CanvasNodeData;
    isRunning: boolean;
    onPromptChange: (nodeId: string, prompt: string) => void;
    onConfigChange: (nodeId: string, patch: Partial<CanvasNodeData["metadata"]>) => void;
    onGenerate: (nodeId: string, mode: CanvasNodeGenerationMode, prompt: string) => void;
    onStop: (nodeId: string) => void;
    mentionReferences?: CanvasResourceReference[];
    connectedNodes?: CanvasNodeData[];
    onDisconnectReference?: (fromNodeId: string, toNodeId: string) => void;
    movableReferenceIds?: ReadonlySet<string>;
    onMoveReference?: (nodeId: string, movedId: string, targetId: string) => void;
    onStartReferenceSelection?: (nodeId: string) => void;
    videoFrameOptions?: CanvasVideoFrameOption[];
    videoResourceOptions?: CanvasVideoResourceOption[];
    onImageSettingsOpenChange?: (open: boolean) => void;
};

export function CanvasNodePromptPanel({ node, isRunning, onPromptChange, onConfigChange, onGenerate, onStop, mentionReferences = [], connectedNodes = [], videoFrameOptions = [], videoResourceOptions = [], onDisconnectReference, movableReferenceIds, onMoveReference, onStartReferenceSelection, onImageSettingsOpenChange }: CanvasNodePromptPanelProps) {
    const globalConfig = useEffectiveConfig();
    const openConfigDialog = useConfigStore((state) => state.openConfigDialog);
    const theme = canvasThemes[useThemeStore((state) => state.theme)];
    const mode = defaultMode(node.type);
    const config = buildNodeConfig(globalConfig, node, mode);
    const isPanorama = isPanoramaNodeType(node.type);
    const textOverwrite = node.type === CanvasNodeType.Text && globalConfig.nodeRegenerateBehavior === "overwrite" && Boolean(node.metadata?.clientTaskId);
    const mediaLoading = (isCanvasImageNodeType(node.type) || node.type === CanvasNodeType.Video || node.type === CanvasNodeType.Audio || textOverwrite) && node.metadata?.status === "loading";
    const isStopping = node.metadata?.status === "stopping";
    const stopFailed = isStopping && Boolean(node.metadata?.errorDetails);
    const canStop = Boolean(node.metadata?.clientTaskId) && !node.metadata?.isBatchRoot && (mediaLoading || stopFailed);
    const generating = (isRunning && node.metadata?.status !== "stopped") || mediaLoading;
    const showStop = canStop || isStopping;
    const hasTextContent = node.type === CanvasNodeType.Text && Boolean(node.metadata?.content?.trim());
    const hasImageContent = isCanvasImageNodeType(node.type) && Boolean(node.metadata?.content);
    const sourcePrompt = isPanorama ? node.metadata?.panoramaSourcePrompt || "" : node.metadata?.prompt || "";
    const [prompt, setPrompt] = useState(sourcePrompt);
    const [expanded, setExpanded] = useState(false);
    const imageCount = mentionReferences.filter((item) => item.kind === "image").length
        + connectedNodes.filter((item) => isCanvasImageNodeType(item.type)).length;
    const videoCount = mentionReferences.filter((item) => item.kind === "video").length
        + connectedNodes.filter((item) => item.type === CanvasNodeType.Video).length;
    const audioCount = mentionReferences.filter((item) => item.kind === "audio").length
        + connectedNodes.filter((item) => item.type === CanvasNodeType.Audio).length;
    const billingQuote = useBillingQuote({
        channelMode: resolveChannelMode(config),
        config,
        capability: mode,
        model: config.model,
        channelId: channelIdForActiveModel(config),
        resolution: mode === "video" ? config.vquality : undefined,
        vquality: mode === "video" ? config.vquality : undefined,
        size: config.size,
        quality: mode === "image" ? config.quality : undefined,
        imageResolution: mode === "image" ? config.imageResolution : undefined,
        count: mode === "image" ? config.count : 1,
        seconds: mode === "video" ? config.videoSeconds : undefined,
        operation: mode === "video"
            ? resolveVideoOperation({ imageCount, videoCount, audioCount, characterCount: 0 }, config.videoMode)
            : undefined,
        videoGenerateAudio: mode === "video" ? config.videoGenerateAudio : undefined,
    });
    const credits = billingQuote.credits;
    const imageRequirements = useMemo(
        () => ({ capability: "image", imageSize: config.size, options: modelRequestOptions(config, "image") }) satisfies ModelRequirements,
        [config],
    );
    const handleImageConfigChange = useMemo(() => coalesceCanvasImageConfigChange((patch) => onConfigChange(node.id, patch)), [node.id, onConfigChange]);

    useEffect(() => {
        setPrompt(sourcePrompt);
    }, [node.id, sourcePrompt]);

    const updatePrompt = (value: string) => {
        setPrompt(value);
        onPromptChange(node.id, value);
    };

    const canSubmit = node.metadata?.status === "stopped" || Boolean(prompt.trim()) || (isPanorama && (hasImageContent || mentionReferences.length > 0));

    const submit = () => {
        const text = prompt.trim();
        if (!canSubmit || generating || isStopping) return;
        onGenerate(node.id, mode, text);
    };

    return (
        <div
            data-canvas-no-zoom
            className="rounded-2xl border p-3 shadow-2xl backdrop-blur"
            style={{ background: theme.toolbar.panel, borderColor: theme.toolbar.border, color: theme.node.text }}
            onMouseDown={(event) => event.stopPropagation()}
            onPointerDown={(event) => event.stopPropagation()}
            onWheel={(event) => event.stopPropagation()}
        >
            <CanvasNodeReferenceBar nodeId={node.id} connectedNodes={connectedNodes} onDisconnect={onDisconnectReference} movableIds={movableReferenceIds} onMove={onMoveReference} onStartSelection={onStartReferenceSelection} />
            <CanvasPromptChipInput
                value={prompt}
                references={mentionReferences}
                onChange={updatePrompt}
                onSubmit={submit}
                className="thin-scrollbar h-32 w-full resize-none rounded-xl px-3 py-2 text-sm leading-5 outline-none"
                style={{ background: "transparent", color: theme.node.text }}
                placeholder={isPanorama ? "描述想生成的全景，或上传/连接图片作为参考" : promptPlaceholder(mode, hasImageContent, hasTextContent)}
            />

            <div className="mt-2 flex min-w-0 items-center justify-between gap-2">
                <div className="flex min-w-0 items-center gap-2">
                    <Tooltip title="放大编辑">
                        <Button type="text" className="!h-8 !w-8 !min-w-8 shrink-0 !rounded-full !bg-transparent !p-0" style={{ color: theme.node.text }} icon={<Maximize2 className="size-3.5" />} onClick={() => setExpanded(true)} aria-label="放大编辑" />
                    </Tooltip>
                    <CanvasPromptLibrary onSelect={updatePrompt} />
                    {mode === "image" ? (
                        <>
                            <ModelPicker className="!w-[180px] !min-w-0 !shrink-0" config={config} value={config.model} channelId={config.imageChannelId} requirements={imageRequirements} onChange={(model, channelId) => onConfigChange(node.id, { model, channelId, ...canvasModelSelectionPatch(config, model, channelId, "image") })} capability="image" onMissingConfig={() => openConfigDialog(true)} />
                            <CanvasImageSettingsPopover
                                config={config}
                                placement="topLeft"
                                buttonClassName="!h-10 !w-[148px] !shrink-0 !justify-start !rounded-full !px-3"
                                onConfigChange={handleImageConfigChange}
                                onMissingConfig={() => openConfigDialog(true)}
                                onOpenChange={onImageSettingsOpenChange}
                                showSize={!isPanorama}
                            />
                            {node.metadata?.imageLayerGroup ? <CanvasImageLayerControls node={node} onChange={(patch) => onConfigChange(node.id, patch)} /> : null}
                        </>
                    ) : mode === "video" ? (
                        <>
                            <ModelPicker className="!w-[180px] !min-w-0 !shrink-0" config={config} value={config.model} channelId={config.videoChannelId} requirements={{ capability: "video", videoOperation: resolveVideoOperation({ imageCount, videoCount, audioCount, characterCount: 0 }, config.videoMode) } satisfies ModelRequirements} videoDraftMode={Boolean(node.metadata?.videoDraftMode || node.metadata?.videoDraft || config.videoMode === "draft")} onVideoDraftModeChange={(enabled) => onConfigChange(node.id, { videoDraftMode: enabled, videoDraft: enabled, mode: enabled ? "draft" : undefined })} onChange={(model, channelId) => onConfigChange(node.id, { model, channelId, ...canvasModelSelectionPatch(config, model, channelId, "video") })} capability="video" onMissingConfig={() => openConfigDialog(true)} />
                            {videoSupportsFrameReferences(catalogVideoCapability(config, config.model, config.videoChannelId)) ? (
                                <div className="flex min-w-0 items-center gap-1">
                                    <FrameReferencePicker label="首帧" value={node.metadata?.firstFrameNodeId && videoFrameOptions.some((item) => item.nodeId === node.metadata?.firstFrameNodeId) ? node.metadata.firstFrameNodeId : ""} options={videoFrameOptions} theme={theme} onChange={(value) => onConfigChange(node.id, { firstFrameNodeId: value || undefined })} />
                                    <FrameReferencePicker label="尾帧" value={node.metadata?.lastFrameNodeId && videoFrameOptions.some((item) => item.nodeId === node.metadata?.lastFrameNodeId) ? node.metadata.lastFrameNodeId : ""} options={videoFrameOptions} theme={theme} onChange={(value) => onConfigChange(node.id, { lastFrameNodeId: value || undefined })} />
                                </div>
                            ) : null}
                            <CanvasVideoSettingsPopover config={config} visualOnly buttonClassName="!h-10 !w-[148px] !shrink-0 !justify-start !rounded-full !px-3" resourceOptions={videoResourceOptions} metadata={node.metadata} onMetadataChange={(patch) => onConfigChange(node.id, patch)} onConfigChange={(key, value) => onConfigChange(node.id, videoConfigPatch(key, value))} />
                        </>
                    ) : mode === "audio" ? (
                        <>
                            <ModelPicker className="!w-[180px] !min-w-0 !shrink-0" config={config} value={config.model} channelId={config.audioChannelId || config.activeChannelId} onChange={(model, channelId) => onConfigChange(node.id, { model, channelId })} capability="audio" onMissingConfig={() => openConfigDialog(true)} />
                            <CanvasAudioSettingsPopover config={config} resourceOptions={videoResourceOptions} metadata={node.metadata} onMetadataChange={(patch) => onConfigChange(node.id, patch)} buttonClassName="!h-10 !w-[148px] !shrink-0 !justify-start !rounded-full !px-3" onConfigChange={(key, value) => onConfigChange(node.id, audioConfigPatch(key, value))} />
                        </>
                    ) : (
                        <ModelPicker config={config} value={config.model} channelId={config.textChannelId} onChange={(model, channelId) => onConfigChange(node.id, { model, channelId })} capability="text" onMissingConfig={() => openConfigDialog(true)} />
                    )}
                </div>
                <div className="flex shrink-0 items-center gap-2">
                    {mode === "video" || (mode === "image" && !isPanorama) ? (
                        <CanvasCameraControl value={node.metadata?.cameraControl} onChange={(cameraControl) => onConfigChange(node.id, { cameraControl })} buttonClassName="!h-10 !min-w-[92px] !justify-start !rounded-full !px-3" />
                    ) : null}
                <Button
                    type="primary"
                    danger={showStop}
                    className="!h-10 !min-w-16 shrink-0 !rounded-full !px-3"
                    disabled={(isStopping && !stopFailed) || (!canStop && (generating || !canSubmit))}
                    onClick={canStop ? () => onStop(node.id) : submit}
                    aria-label={canStop ? stopFailed ? "重试停止" : "停止" : isStopping ? "停止中" : "生成"}
                >
                    <span className="relative inline-flex">
                        <span className={`flex items-center gap-1.5${showStop ? " invisible" : ""}`}>
                            <span className="inline-flex items-center gap-1 text-xs font-medium tabular-nums"><CreditSymbol />{credits.toLocaleString()}</span>
                            {generating ? <LoaderCircle className="size-4 animate-spin" /> : <ArrowUp className="size-4" />}
                        </span>
                        {showStop ? <span className="absolute inset-0 flex items-center justify-center">
                            {isStopping && !stopFailed ? <LoaderCircle className="size-4 animate-spin" /> : <Square className="size-3.5" fill="currentColor" />}
                        </span> : null}
                    </span>
                </Button>
                </div>
            </div>
            <Modal title="编辑提示词" open={expanded} centered width={760} footer={null} onCancel={() => setExpanded(false)} destroyOnHidden>
                <div data-canvas-no-zoom className="pt-2" onWheelCapture={(event) => event.stopPropagation()}>
                    <CanvasNodeReferenceBar nodeId={node.id} connectedNodes={connectedNodes} onDisconnect={onDisconnectReference} movableIds={movableReferenceIds} onMove={onMoveReference} onStartSelection={(nodeId) => { setExpanded(false); onStartReferenceSelection?.(nodeId); }} />
                    <CanvasPromptChipInput
                        value={prompt}
                        references={mentionReferences}
                        onChange={updatePrompt}
                        className="thin-scrollbar h-[52dvh] min-h-80 w-full cursor-text overflow-y-auto rounded-2xl border p-4 text-[15px] leading-6 outline-none"
                        style={{ background: "transparent", borderColor: theme.toolbar.border, color: theme.node.text }}
                        placeholder={isPanorama ? "描述想生成的全景，或上传/连接图片作为参考" : promptPlaceholder(mode, hasImageContent, hasTextContent)}
                    />
                </div>
            </Modal>
        </div>
    );
}

function promptPlaceholder(mode: CanvasNodeGenerationMode, hasImageContent: boolean, hasTextContent: boolean) {
    if (mode === "video") return "描述要生成的视频内容";
    if (mode === "audio") return "描述要生成的音频内容";
    if (mode === "image") return hasImageContent ? "请输入你想要把这张图修改成什么" : "描述要生成的图片内容";
    return hasTextContent ? "请输入你想要将本段文本修改成什么" : "请输入你想要生成的文本内容";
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
