"use client";

import { BookOpen, FolderPlus, Sparkles } from "lucide-react";

import { Button, Input } from "antd";
import { ModelPicker } from "@/shared/components/workbench/model-picker";
import { CompactOptionBar, CompactOptionSelect, type CompactOption } from "@/shared/components/workbench/compact-option-select";
import { MediaUploadZone, type MediaUploadCount } from "@/shared/components/workbench/media-upload-zone";
import { videoResolutionOptions, videoSizeLabel } from "@/shared/components/workbench/video-settings-panel";

import { catalogHasPricedSelector, catalogPriceTiersForModel, catalogVideoCapability, resolveVideoOperation, videoDurationOptions, videoGenerateAudioSupported, videoProfileForOperation, videoSupportsFrameReferences } from "@/shared/lib/catalog-capability";
import { preserveVideoSettings } from "@/shared/lib/media-settings";
import { boolConfig } from "@/shared/lib/seedance-video";
import { CreditSymbol } from "@/shared/constant/credits";
import { billingQuoteLabel, useBillingQuote } from "@/shared/hooks/use-billing-quote";
import { applyModelSelection } from "@/shared/lib/model-selection";
import { catalogModelProtocol, channelIdForActiveModel, type AiConfig } from "@/shared/lib/model-config-pure";

import type { ReferenceImage } from "@/shared/types/image";
import type { ReferenceAudio, ReferenceVideo } from "@/shared/types/media";
import type { AssetPickerTarget, UpdateAiConfig } from "@/features/workbench/services/generation-history/video-workbench-types";
import { normalizeVideoCount, referenceLimitsFor, videoUsesWorkflowProvider } from "@/features/workbench/services/generation-history/video-history";
import { WorkbenchHeader, WorkbenchSection, FrameReferenceStrip, ReferenceImageStrip, ReferenceVideoStrip, ReferenceAudioStrip } from "./video-composer-parts";

export function WorkbenchPanel({
    prompt,
    references,
    firstFrame,
    lastFrame,
    videoReferences,
    audioReferences,
    config,
    model,
    canGenerate,
    running,
    pendingCount,
    taskCount,
    onTaskCountChange,
    updateConfig,
    openConfigDialog,
    onPromptChange,
    onOpenPromptLibrary,
    onOpenAssetPicker,
    onUploadReferences,
    onUploadFrame,
    onRemoveFrame,
    onRemoveReference,
    onMoveReference,
    onRemoveVideoReference,
    onMoveVideoReference,
    onRemoveAudioReference,
    onMoveAudioReference,
    onGenerate,
}: {
    prompt: string;
    references: ReferenceImage[];
    firstFrame: ReferenceImage | null;
    lastFrame: ReferenceImage | null;
    videoReferences: ReferenceVideo[];
    audioReferences: ReferenceAudio[];
    config: AiConfig;
    model: string;
    canGenerate: boolean;
    running: boolean;
    pendingCount: number;
    taskCount: number;
    onTaskCountChange: (value: number) => void;
    updateConfig: UpdateAiConfig;
    openConfigDialog: (shouldPromptContinue?: boolean) => void;
    onPromptChange: (value: string) => void;
    onOpenPromptLibrary: () => void;
    onOpenAssetPicker: (target?: AssetPickerTarget) => void;
    onUploadReferences: () => void;
    onUploadFrame: (slot: "first" | "last") => void;
    onRemoveFrame: (slot: "first" | "last") => void;
    onRemoveReference: (id: string) => void;
    onMoveReference: (index: number, offset: number) => void;
    onRemoveVideoReference: (id: string) => void;
    onMoveVideoReference: (index: number, offset: number) => void;
    onRemoveAudioReference: (id: string) => void;
    onMoveAudioReference: (index: number, offset: number) => void;
    onGenerate: () => void;
}) {
    const workflowSelected = videoUsesWorkflowProvider(config, model);
    const videoCapability = catalogVideoCapability(config, model, config.videoChannelId || config.activeChannelId);
    const frameReferencesEnabled = workflowSelected || videoSupportsFrameReferences(videoCapability);
    const referenceLimits = referenceLimitsFor(config, model);
    const supportCounts: MediaUploadCount[] = [
        ...(referenceLimits.images > 0 ? [{ label: "图片", current: references.length, max: referenceLimits.images }] : []),
        ...(referenceLimits.videos > 0 ? [{ label: "视频", current: videoReferences.length, max: referenceLimits.videos }] : []),
        ...(referenceLimits.audios > 0 ? [{ label: "音频", current: audioReferences.length, max: referenceLimits.audios }] : []),
    ];
    const audioGenerationEnabled = videoGenerateAudioSupported(videoCapability);
    const generateAudio = boolConfig(config.videoGenerateAudio, false);
    const quoteOperation = resolveVideoOperation(
        {
            imageCount: references.length + (firstFrame ? 1 : 0) + (lastFrame ? 1 : 0),
            videoCount: videoReferences.length,
            audioCount: audioReferences.length,
            characterCount: 0,
        },
        config.videoMode,
    );
    const billingQuote = useBillingQuote({
        config,
        capability: "video",
        model,
        channelId: channelIdForActiveModel({ ...config, model, videoModel: model }),
        videoSeconds: config.videoSeconds,
        size: videoCapability?.ratios?.length ? config.size : undefined,
        vquality: config.vquality,
        videoGenerateAudio: config.videoGenerateAudio,
        operation: quoteOperation,
        imageCount: references.length + (firstFrame ? 1 : 0) + (lastFrame ? 1 : 0),
        videoCount: videoReferences.length,
        audioCount: audioReferences.length,
        referenceVideoCount: videoReferences.length || undefined,
        referenceVideoSeconds:
            videoReferences.reduce((sum, item) => {
                const ms = Number(item.durationMs);
                return sum + (Number.isFinite(ms) && ms > 0 ? Math.ceil(ms / 1000) : 0);
            }, 0) || undefined,
    });
    const quoteLabel = billingQuoteLabel(billingQuote);
    const generateSideLabel = pendingCount ? (
        `生成中（${pendingCount}）`
    ) : workflowSelected ? (
        "开始生成"
    ) : (
        <span className="inline-flex items-center justify-center gap-1">
            开始生成
            <CreditSymbol />
            {quoteLabel}
        </span>
    );

    const modelBar = (
        <div className="rounded-xl border border-zinc-200 bg-background p-1 dark:border-zinc-800">
            <ModelPicker
                config={config}
                value={model}
                channelId={config.videoChannelId}
                requirements={{ capability: "video" }}
                videoDraftMode={config.videoMode === "draft"}
                onVideoDraftModeChange={(enabled) => updateConfig("videoMode", enabled ? "draft" : "")}
                onChange={(value, channelId) => {
                    updateConfig("videoModel", value);
                    if (channelId) updateConfig("videoChannelId", channelId);
                    const defaults = applyModelSelection(config, value, channelId, "video");
                    (Object.entries(defaults) as Array<[keyof AiConfig, AiConfig[keyof AiConfig]]>).forEach(([key, next]) => updateConfig(key, next));
                }}
                capability="video"
                className="canvas-compact-control !h-10 !rounded-lg"
                showSelectedPrice={false}
                onMissingConfig={() => openConfigDialog(false)}
                fullWidth
            />
        </div>
    );

    const optionsBar = (
        <VideoOptionsBar
            config={config}
            model={model}
            operation={quoteOperation}
            taskCount={taskCount}
            onTaskCountChange={onTaskCountChange}
            updateConfig={updateConfig}
        />
    );

    const soundBar = audioGenerationEnabled ? (
        <div className="flex items-center justify-between gap-3 text-sm">
            <span className="text-zinc-600 dark:text-zinc-400">声音配置</span>
            <div className="inline-flex items-center gap-0.5 rounded-xl border border-zinc-200 bg-background p-1 dark:border-zinc-800">
                <button
                    type="button"
                    className={`rounded-lg px-3.5 py-1.5 text-sm transition ${!generateAudio ? "" : "text-zinc-500 hover:bg-zinc-100 hover:text-zinc-900 dark:text-zinc-400 dark:hover:bg-zinc-800 dark:hover:text-zinc-100"}`}
                    style={!generateAudio ? { backgroundColor: "var(--primary)", color: "var(--primary-foreground)" } : undefined}
                    onClick={() => updateConfig("videoGenerateAudio", "false")}
                >
                    声音关闭
                </button>
                <button
                    type="button"
                    className={`rounded-lg px-3.5 py-1.5 text-sm transition ${generateAudio ? "" : "text-zinc-500 hover:bg-zinc-100 hover:text-zinc-900 dark:text-zinc-400 dark:hover:bg-zinc-800 dark:hover:text-zinc-100"}`}
                    style={generateAudio ? { backgroundColor: "var(--primary)", color: "var(--primary-foreground)" } : undefined}
                    onClick={() => updateConfig("videoGenerateAudio", "true")}
                >
                    生成音频
                </button>
            </div>
        </div>
    ) : null;

    const referenceStrips = references.length || videoReferences.length || audioReferences.length ? (
        <div className="grid gap-2">
            {references.length ? <ReferenceImageStrip references={references} compact onRemoveReference={onRemoveReference} onMoveReference={onMoveReference} /> : null}
            {videoReferences.length ? <ReferenceVideoStrip references={videoReferences} compact onRemoveReference={onRemoveVideoReference} onMoveReference={onMoveVideoReference} /> : null}
            {audioReferences.length ? <ReferenceAudioStrip references={audioReferences} compact onRemoveReference={onRemoveAudioReference} onMoveReference={onMoveAudioReference} /> : null}
        </div>
    ) : null;

    const uploadZone = supportCounts.length ? (
        <MediaUploadZone
            onUpload={onUploadReferences}
            onOpenAssets={() => onOpenAssetPicker()}
            counts={supportCounts}
        />
    ) : null;

    return (
        <div className="flex min-h-[420px] flex-col overflow-hidden rounded-lg border border-zinc-200 bg-card shadow-sm dark:border-zinc-800 lg:min-h-0">
            <div className="shrink-0 p-4 pb-3">
                <WorkbenchHeader />
            </div>
            <div className="thin-scrollbar min-h-0 flex-1 space-y-3 overflow-y-auto px-4 pb-3">
                {modelBar}
                {uploadZone ? (
                    <div className="space-y-2">
                        {uploadZone}
                        {referenceStrips}
                    </div>
                ) : null}
                <WorkbenchSection title="提示词">
                    <div className="space-y-2">
                        <div className="flex flex-wrap gap-1">
                            <Button size="small" icon={<BookOpen className="size-3.5" />} onClick={onOpenPromptLibrary}>
                                提示词库
                            </Button>
                            <Button size="small" icon={<FolderPlus className="size-3.5" />} onClick={() => onOpenAssetPicker()}>
                                我的素材
                            </Button>
                        </div>
                        <Input.TextArea value={prompt} onChange={(event) => onPromptChange(event.target.value)} rows={6} placeholder="描述镜头运动、主体动作、场景氛围和画面风格" />
                    </div>
                </WorkbenchSection>
                {frameReferencesEnabled ? (
                    <WorkbenchSection title="首尾帧" count={[firstFrame, lastFrame].filter(Boolean).length}>
                        <FrameReferenceStrip firstFrame={firstFrame} lastFrame={lastFrame} onUploadFrame={onUploadFrame} onOpenAssetPicker={onOpenAssetPicker} onRemoveFrame={onRemoveFrame} />
                    </WorkbenchSection>
                ) : null}
            </div>
            <div className="shrink-0 space-y-3 border-t border-zinc-200 p-4 dark:border-zinc-800">
                {soundBar}
                <div className="rounded-2xl border border-zinc-200 bg-background p-2 dark:border-zinc-800">{optionsBar}</div>
                <Button type="primary" size="large" block icon={<Sparkles className="size-4" />} disabled={!canGenerate} onClick={onGenerate}>
                    {generateSideLabel}
                </Button>
            </div>
        </div>
    );
}

function VideoOptionsBar({
    config,
    model,
    operation,
    taskCount,
    onTaskCountChange,
    updateConfig,
}: {
    config: AiConfig;
    model: string;
    operation: string;
    taskCount: number;
    onTaskCountChange: (value: number) => void;
    updateConfig: UpdateAiConfig;
}) {
    const videoCapability = catalogVideoCapability(config, model, config.videoChannelId || config.activeChannelId);
    const contract = videoProfileForOperation(videoCapability, operation) || videoCapability;
    const protocol = catalogModelProtocol(config, model, config.videoChannelId) || undefined;
    const preserved = contract ? preserveVideoSettings(contract, { seconds: config.videoSeconds, ratio: config.size, resolution: config.vquality }, protocol) : null;
    const tiers = catalogPriceTiersForModel(config, model, config.videoChannelId);
    const priced = (override: Record<string, string>) =>
        !tiers.length ||
        catalogHasPricedSelector(tiers, {
            operation,
            vquality: preserved?.resolution || config.vquality,
            size: preserved?.ratio || config.size,
            videoSeconds: preserved?.seconds || config.videoSeconds,
            videoGenerateAudio: config.videoGenerateAudio,
            ...override,
        });

    const resolutionValues = contract?.resolutions?.length ? contract.resolutions.map(String) : videoResolutionOptions.map((item) => item.value);
    const resolutionValue = preserved?.resolution || resolutionValues[0] || config.vquality;
    const resolutionOptions: CompactOption[] = resolutionValues.map((value) => ({
        value,
        label: videoResolutionOptions.find((item) => item.value === value)?.label || value,
        disabled: !priced({ vquality: value }),
    }));

    const ratioValues = contract?.ratios?.length ? contract.ratios.map(String) : [];
    const ratioValue = preserved?.ratio || ratioValues[0] || config.size;
    const ratioOptions: CompactOption[] = ratioValues.map((value) => ({
        value,
        label: value === "adaptive" ? "自适应" : videoSizeLabel(value),
        disabled: !priced({ size: value }),
    }));

    const durationValues = videoDurationOptions(contract);
    const durationValue = preserved?.seconds || config.videoSeconds;
    const durationOptions: CompactOption[] = durationValues.map((value) => ({
        value: String(value),
        label: value === -1 ? "智能" : `${value}s`,
        disabled: !priced({ videoSeconds: String(value) }),
    }));

    const watermarkSupported = contract?.watermark?.supported === true;
    const countOptions: CompactOption[] = Array.from({ length: 6 }, (_, index) => ({ value: String(index + 1), label: `${index + 1}个` }));

    return (
        <CompactOptionBar columns={5}>
            {resolutionOptions.length ? <CompactOptionSelect label="分辨率" title="分辨率" value={resolutionValue} options={resolutionOptions} onChange={(value) => updateConfig("vquality", value)} /> : null}
            {ratioOptions.length ? <CompactOptionSelect label="画幅" title="画幅" value={ratioValue} options={ratioOptions} onChange={(value) => updateConfig("size", value)} /> : null}
            {durationOptions.length ? <CompactOptionSelect label="时长" title="时长" value={durationValue} options={durationOptions} onChange={(value) => updateConfig("videoSeconds", value)} /> : null}
            {watermarkSupported ? (
                <CompactOptionSelect
                    label="水印"
                    title="水印"
                    value={config.videoWatermark === "true" ? "true" : "false"}
                    options={[
                        { value: "false", label: "无水印" },
                        { value: "true", label: "水印" },
                    ]}
                    onChange={(value) => updateConfig("videoWatermark", value)}
                />
            ) : null}
            <CompactOptionSelect label="数量" title="任务数量" value={String(normalizeVideoCount(taskCount))} options={countOptions} onChange={(value) => onTaskCountChange(normalizeVideoCount(value))} />
        </CompactOptionBar>
    );
}
