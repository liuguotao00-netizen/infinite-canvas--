"use client";

import { ArrowLeft, ArrowRight, BookOpen, ClipboardPaste, FolderPlus, Music2, PanelBottom, PanelLeft, SlidersHorizontal, Sparkles, Trash2, Upload } from "lucide-react";
import type { ReactNode } from "react";
import { Button, Input, Switch, Tag } from "antd";
import { ModelPicker } from "@/components/model-picker";
import { ResourceAudio, ResourceImage, ResourceVideo } from "@/components/resource-media";
import { VideoSettingsPanel, normalizeVideoResolutionValue, videoResolutionOptions, videoSizeForResolution, videoSizeOptions } from "@/components/video-settings-panel";
import { canvasThemes } from "@/lib/canvas-theme";
import { catalogVideoCapability, resolveVideoOperation, videoDurationOptions, videoGenerateAudioSupported, videoSupportsFrameReferences } from "@/lib/catalog-capability";
import { boolConfig } from "@/lib/seedance-video";
import { CreditSymbol } from "@/constant/credits";
import { billingQuoteLabel, useBillingQuote } from "@/hooks/use-billing-quote";
import { applyModelSelection } from "@/lib/model-selection";
import { channelIdForActiveModel, resolveChannelMode, type AiConfig } from "@/stores/use-config-store";
import { useThemeStore } from "@/stores/use-theme-store";
import type { ReferenceImage } from "@/types/image";
import type { ReferenceAudio, ReferenceVideo } from "@/types/media";
import type { AssetPickerTarget, UpdateAiConfig, WorkbenchLayout } from "@/services/generation-history/video-workbench-types";
import { GENERIC_REFERENCE_LIMITS, normalizeVideoCount, referenceLimitsFor, videoUsesWorkflowProvider } from "@/services/generation-history/video-history";

export function WorkbenchPanel({
    layout,
    currentLayout,
    prompt,
    negativePrompt = "",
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
    onLayoutChange,
    onPromptChange,
    onNegativePromptChange,
    onOpenPromptLibrary,
    onOpenAssetPicker,
    onPastePrompt,
    onClearPrompt,
    onPasteReferences,
    onPasteFrame,
    onPasteVideoReferences,
    onPasteAudioReferences,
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
    bottomSettingsCollapsed = true,
    setBottomSettingsCollapsed,
}: {
    layout: WorkbenchLayout;
    currentLayout: WorkbenchLayout;
    prompt: string;
    negativePrompt?: string;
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
    onLayoutChange: (layout: WorkbenchLayout) => void;
    onPromptChange: (value: string) => void;
    onNegativePromptChange?: (value: string) => void;
    onOpenPromptLibrary: () => void;
    onOpenAssetPicker: (target?: AssetPickerTarget) => void;
    onPastePrompt: () => void;
    onClearPrompt: () => void;
    onPasteReferences: () => void;
    onPasteFrame: (slot: "first" | "last") => void;
    onPasteVideoReferences: () => void;
    onPasteAudioReferences: () => void;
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
    bottomSettingsCollapsed?: boolean;
    setBottomSettingsCollapsed?: (value: boolean) => void;
}) {
    const workflowSelected = videoUsesWorkflowProvider(config, model);
    const videoCapability = catalogVideoCapability(config, model, config.videoChannelId || config.activeChannelId);
    const frameReferencesEnabled = workflowSelected || videoSupportsFrameReferences(videoCapability);
    const referenceLimits = referenceLimitsFor(config, model);
    const durationValues = videoDurationOptions(videoCapability);
    const durationSelect = videoCapability?.duration?.selection !== "range" && durationValues.length > 0 && durationValues.length <= 12;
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
    const generateLabel = pendingCount ? (
        `${pendingCount} 生成中`
    ) : workflowSelected ? (
        "开始创作"
    ) : (
        <span className="inline-flex items-center gap-1">
            开始创作
            <CreditSymbol />
            {quoteLabel}
        </span>
    );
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
    const resolutionChoices = (videoCapability?.resolutions?.length ? videoCapability.resolutions : videoResolutionOptions.map((item) => item.value)).map((value) => videoResolutionOptions.find((item) => item.value === value) || { value, label: value });
    const ratioChoices = videoCapability?.ratios?.length ? videoCapability.ratios.map((value) => ({ value, label: value })) : videoSizeOptions(config.vquality);
    const bottomSettingsGridClass = audioGenerationEnabled ? "lg:grid-cols-[1.3fr_0.8fr_0.8fr_0.7fr_0.8fr_0.7fr_auto_auto]" : "lg:grid-cols-[1.3fr_0.8fr_0.8fr_0.7fr_0.7fr_auto_auto]";

    if (layout === "bottom") {
        return (
            <div className="pointer-events-none fixed inset-x-0 bottom-5 z-40 flex justify-center px-5 sm:bottom-7 sm:px-10 lg:px-16">
                <div className="pointer-events-auto w-full max-w-5xl rounded-[24px] bg-white/65 p-4 shadow-[0_32px_100px_rgba(15,23,42,.22),0_10px_34px_rgba(15,23,42,.10)] ring-1 ring-white/50 backdrop-blur-2xl dark:bg-zinc-950/60 dark:ring-white/10 dark:shadow-[0_34px_110px_rgba(0,0,0,.58)]">
                    <div className="flex flex-col gap-3">
                        <div className="grid gap-2 lg:grid-cols-[minmax(0,1fr)_auto] lg:items-start">
                            <Input.TextArea
                                value={prompt}
                                onChange={(event) => onPromptChange(event.target.value)}
                                placeholder="描述镜头运动、主体动作、场景氛围和画面风格"
                                autoSize={{ minRows: 2, maxRows: 4 }}
                                className="rounded-2xl"
                                onPressEnter={(event) => {
                                    if (!event.shiftKey && canGenerate) onGenerate();
                                }}
                            />
                            <div className="flex shrink-0 flex-wrap items-center justify-end gap-2">
                                <Button title="清空输入" icon={<Trash2 className="size-4" />} onClick={onClearPrompt} />
                                <Button title="提示词库" icon={<BookOpen className="size-4" />} onClick={onOpenPromptLibrary} />
                                <Button title="我的素材" icon={<FolderPlus className="size-4" />} onClick={() => onOpenAssetPicker()} />
                                <Button
                                    title="参数配置"
                                    className={`lg:hidden ${!bottomSettingsCollapsed ? "!border-sky-500/30 !bg-sky-500/10 !text-sky-500" : ""}`}
                                    icon={<SlidersHorizontal className="size-4" />}
                                    onClick={() => setBottomSettingsCollapsed?.(!bottomSettingsCollapsed)}
                                />
                                <Button title="切换到侧边工作台" icon={<PanelLeft className="size-4" />} onClick={() => onLayoutChange("side")} />
                                <Button type="primary" className="h-9 rounded-xl px-4 font-medium lg:!hidden" icon={<Sparkles className="size-4" />} disabled={!canGenerate} onClick={onGenerate}>
                                    {generateLabel}
                                </Button>
                            </div>
                        </div>
                        <div className={`grid grid-cols-2 gap-2 sm:grid-cols-3 ${bottomSettingsGridClass} ${bottomSettingsCollapsed ? "hidden lg:grid" : "grid"}`}>
                            <label className="grid gap-1 text-xs text-zinc-500 dark:text-zinc-400">
                                模型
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
                                    className="canvas-compact-control !h-11 !rounded-xl"
                                    showSelectedPrice={false}
                                    onMissingConfig={() => openConfigDialog(false)}
                                    fullWidth
                                />
                            </label>
                            <QuickSelect
                                label="清晰度"
                                value={normalizeVideoResolutionValue(config.vquality)}
                                options={resolutionChoices}
                                onChange={(value) => {
                                    updateConfig("vquality", value.endsWith("p") || /k$/i.test(value) ? value : `${value}p`);
                                    // 无 ratios 合同时账户路径不写像素 size；本地 OpenAI 边缘才映射像素。
                                    if (!videoCapability?.ratios?.length && resolveChannelMode(config) === "local") {
                                        updateConfig("size", videoSizeForResolution(value, config.size));
                                    }
                                }}
                            />
                            <QuickSelect
                                label="尺寸"
                                value={
                                    videoCapability?.ratios?.length
                                        ? videoCapability.ratios.includes(config.size)
                                            ? config.size
                                            : videoCapability.defaultRatio || videoCapability.ratios[0] || config.size
                                        : resolveChannelMode(config) === "local"
                                          ? videoSizeForResolution(config.vquality, config.size)
                                          : config.size
                                }
                                options={ratioChoices}
                                onChange={(value) => updateConfig("size", value)}
                            />
                            {durationValues.length ? (
                                durationSelect ? (
                                    <QuickSelect
                                        label="秒数"
                                        value={config.videoSeconds}
                                        options={durationValues.map((value) => ({ value: String(value), label: value === -1 ? "智能" : `${value}s` }))}
                                        onChange={(value) => updateConfig("videoSeconds", value)}
                                    />
                                ) : (
                                    <QuickNumber label="秒数" value={config.videoSeconds} min={Math.min(...durationValues)} max={Math.max(...durationValues)} onChange={(value) => updateConfig("videoSeconds", value)} />
                                )
                            ) : null}
                            {audioGenerationEnabled ? <QuickSwitch label="生成音频" checked={generateAudio} onChange={(checked) => updateConfig("videoGenerateAudio", String(checked))} /> : null}
                            <QuickNumber label="任务" value={String(taskCount)} min={1} max={6} onChange={(value) => onTaskCountChange(normalizeVideoCount(value))} />
                            <ReferenceQuickActions imageCount={references.length} videoCount={videoReferences.length} audioCount={audioReferences.length} onPasteReferences={onPasteReferences} onUploadReferences={onUploadReferences} />
                            <Button type="primary" className="hidden h-11 min-w-28 items-center justify-center gap-1.5 rounded-xl lg:flex" icon={<Sparkles className="size-4" />} disabled={!canGenerate} onClick={onGenerate}>
                                {generateLabel}
                            </Button>
                        </div>
                        {firstFrame || lastFrame || references.length || videoReferences.length || audioReferences.length ? (
                            <div className="grid gap-2">
                                {firstFrame || lastFrame ? <FrameReferenceStrip firstFrame={firstFrame} lastFrame={lastFrame} compact onUploadFrame={onUploadFrame} onRemoveFrame={onRemoveFrame} /> : null}
                                {references.length ? <ReferenceImageStrip references={references} compact onRemoveReference={onRemoveReference} onMoveReference={onMoveReference} /> : null}
                                {videoReferences.length ? <ReferenceVideoStrip references={videoReferences} compact onRemoveReference={onRemoveVideoReference} onMoveReference={onMoveVideoReference} /> : null}
                                {audioReferences.length ? <ReferenceAudioStrip references={audioReferences} compact onRemoveReference={onRemoveAudioReference} onMoveReference={onMoveAudioReference} /> : null}
                            </div>
                        ) : null}
                    </div>
                </div>
            </div>
        );
    }

    return (
        <div className="flex min-h-[420px] flex-col overflow-hidden rounded-lg border border-zinc-200 bg-card shadow-sm dark:border-zinc-800 lg:min-h-0">
            <div className="shrink-0 p-4 pb-3">
                <WorkbenchHeader currentLayout={currentLayout} onLayoutChange={onLayoutChange} />
            </div>
            <div className="thin-scrollbar min-h-0 flex-1 space-y-3 overflow-y-auto px-4 pb-3">
                <WorkbenchSection title="提示词">
                    <div className="space-y-2">
                        <div className="flex flex-wrap gap-1">
                            <Button size="small" icon={<ClipboardPaste className="size-3.5" />} onClick={onPastePrompt}>
                                读取剪贴板
                            </Button>
                            <Button size="small" icon={<Trash2 className="size-3.5" />} onClick={onClearPrompt}>
                                清空
                            </Button>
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
                        <FrameReferenceStrip firstFrame={firstFrame} lastFrame={lastFrame} onPasteFrame={onPasteFrame} onUploadFrame={onUploadFrame} onOpenAssetPicker={onOpenAssetPicker} onRemoveFrame={onRemoveFrame} />
                    </WorkbenchSection>
                ) : null}
                {referenceLimits.images > 0 ? (
                    <WorkbenchSection title="参考图" count={references.length}>
                        <div className="space-y-2">
                            <div className="flex flex-wrap gap-1">
                                <Button size="small" icon={<ClipboardPaste className="size-3.5" />} onClick={onPasteReferences}>
                                    剪切板
                                </Button>
                                <Button size="small" icon={<Upload className="size-3.5" />} onClick={onUploadReferences}>
                                    上传
                                </Button>
                                <Button size="small" icon={<FolderPlus className="size-3.5" />} onClick={() => onOpenAssetPicker("image")}>
                                    从素材库选择
                                </Button>
                            </div>
                            <ReferenceImageStrip references={references} maxCount={referenceLimits.images} onRemoveReference={onRemoveReference} onMoveReference={onMoveReference} />
                        </div>
                    </WorkbenchSection>
                ) : null}
                {referenceLimits.videos > 0 ? (
                    <WorkbenchSection title="参考视频" count={videoReferences.length}>
                        <div className="space-y-2">
                            <div className="flex flex-wrap gap-1">
                                <Button size="small" icon={<ClipboardPaste className="size-3.5" />} onClick={onPasteVideoReferences}>
                                    剪贴板
                                </Button>
                                <Button size="small" icon={<Upload className="size-3.5" />} onClick={onUploadReferences}>
                                    上传
                                </Button>
                                <Button size="small" icon={<FolderPlus className="size-3.5" />} onClick={() => onOpenAssetPicker("video")}>
                                    从素材库选择
                                </Button>
                            </div>
                            <ReferenceVideoStrip references={videoReferences} maxCount={referenceLimits.videos} onRemoveReference={onRemoveVideoReference} onMoveReference={onMoveVideoReference} />
                        </div>
                    </WorkbenchSection>
                ) : null}
                {referenceLimits.audios > 0 ? (
                    <WorkbenchSection title="参考音频" count={audioReferences.length}>
                        <div className="space-y-2">
                            <div className="flex flex-wrap gap-1">
                                <Button size="small" icon={<ClipboardPaste className="size-3.5" />} onClick={onPasteAudioReferences}>
                                    剪贴板
                                </Button>
                                <Button size="small" icon={<Upload className="size-3.5" />} onClick={onUploadReferences}>
                                    上传
                                </Button>
                                <Button size="small" icon={<FolderPlus className="size-3.5" />} onClick={() => onOpenAssetPicker("audio")}>
                                    从素材库选择
                                </Button>
                            </div>
                            <ReferenceAudioStrip references={audioReferences} maxCount={referenceLimits.audios} onRemoveReference={onRemoveAudioReference} onMoveReference={onMoveAudioReference} />
                        </div>
                    </WorkbenchSection>
                ) : null}
                <GenerationSettings config={config} model={model} updateConfig={updateConfig} openConfigDialog={openConfigDialog} />
                <WorkbenchSection title="任务数量">
                    <TaskCountControl value={taskCount} onChange={onTaskCountChange} />
                </WorkbenchSection>
            </div>
            <div className="shrink-0 border-t border-zinc-200 p-4 dark:border-zinc-800">
                <Button type="primary" size="large" block icon={<Sparkles className="size-4" />} disabled={!canGenerate} onClick={onGenerate}>
                    {generateSideLabel}
                </Button>
            </div>
        </div>
    );
}

export function WorkbenchHeader({ currentLayout, onLayoutChange }: { currentLayout: WorkbenchLayout; onLayoutChange: (layout: WorkbenchLayout) => void }) {
    return (
        <div className="flex items-center justify-between gap-3">
            <h1 className="text-2xl font-semibold text-zinc-950 dark:text-zinc-100">视频创作台</h1>
            <div className="flex shrink-0 rounded-lg border border-zinc-200 bg-zinc-50 p-1 dark:border-zinc-800 dark:bg-zinc-900">
                <Button size="small" type={currentLayout === "side" ? "primary" : "text"} icon={<PanelLeft className="size-3.5" />} onClick={() => onLayoutChange("side")}>
                    侧边
                </Button>
                <Button size="small" type={currentLayout === "bottom" ? "primary" : "text"} icon={<PanelBottom className="size-3.5" />} onClick={() => onLayoutChange("bottom")}>
                    底部
                </Button>
            </div>
        </div>
    );
}

export function WorkbenchSection({ title, count, children }: { title: string; count?: number; children: ReactNode }) {
    return (
        <section className="overflow-hidden rounded-lg border border-zinc-200 bg-background dark:border-zinc-800">
            <div className="flex items-center gap-2 px-3 py-2">
                <span className="text-sm font-medium">{title}</span>
                {typeof count === "number" ? <Tag className="m-0 text-xs">{count}</Tag> : null}
            </div>
            <div className="space-y-2 border-t border-zinc-200 p-3 dark:border-zinc-800">{children}</div>
        </section>
    );
}

export function FrameReferenceStrip({
    firstFrame,
    lastFrame,
    compact = false,
    onPasteFrame,
    onUploadFrame,
    onOpenAssetPicker,
    onRemoveFrame,
}: {
    firstFrame: ReferenceImage | null;
    lastFrame: ReferenceImage | null;
    compact?: boolean;
    onPasteFrame?: (slot: "first" | "last") => void;
    onUploadFrame: (slot: "first" | "last") => void;
    onOpenAssetPicker?: (target?: AssetPickerTarget) => void;
    onRemoveFrame: (slot: "first" | "last") => void;
}) {
    if (!compact) {
        return (
            <div className="space-y-2">
                <FrameReferenceRow label="首帧" slot="first" reference={firstFrame} onPasteFrame={onPasteFrame} onUploadFrame={onUploadFrame} onOpenAssetPicker={onOpenAssetPicker} onRemoveFrame={onRemoveFrame} />
                <FrameReferenceRow label="尾帧" slot="last" reference={lastFrame} onPasteFrame={onPasteFrame} onUploadFrame={onUploadFrame} onOpenAssetPicker={onOpenAssetPicker} onRemoveFrame={onRemoveFrame} />
            </div>
        );
    }
    return (
        <div className={`grid grid-cols-2 gap-2 rounded-lg border border-dashed border-zinc-300 p-2 dark:border-zinc-700 ${compact ? "min-h-14" : "min-h-24"}`}>
            <FrameReferenceSlot label="首帧" reference={firstFrame} compact={compact} onUpload={() => onUploadFrame("first")} onRemove={() => onRemoveFrame("first")} />
            <FrameReferenceSlot label="尾帧" reference={lastFrame} compact={compact} onUpload={() => onUploadFrame("last")} onRemove={() => onRemoveFrame("last")} />
        </div>
    );
}

export function FrameReferenceRow({
    label,
    slot,
    reference,
    onPasteFrame,
    onUploadFrame,
    onOpenAssetPicker,
    onRemoveFrame,
}: {
    label: string;
    slot: "first" | "last";
    reference: ReferenceImage | null;
    onPasteFrame?: (slot: "first" | "last") => void;
    onUploadFrame: (slot: "first" | "last") => void;
    onOpenAssetPicker?: (target?: AssetPickerTarget) => void;
    onRemoveFrame: (slot: "first" | "last") => void;
}) {
    return (
        <div className="space-y-2 rounded-lg border border-dashed border-zinc-300 p-2 dark:border-zinc-700">
            <div className="flex flex-wrap items-center justify-between gap-2">
                <span className="text-xs font-medium text-zinc-600 dark:text-zinc-300">{label}</span>
                <div className="flex flex-wrap gap-1">
                    <Button size="small" icon={<ClipboardPaste className="size-3.5" />} onClick={() => onPasteFrame?.(slot)}>
                        读取剪贴板
                    </Button>
                    <Button size="small" icon={<Upload className="size-3.5" />} onClick={() => onUploadFrame(slot)}>
                        上传
                    </Button>
                    <Button size="small" icon={<FolderPlus className="size-3.5" />} onClick={() => onOpenAssetPicker?.(slot === "first" ? "firstFrame" : "lastFrame")}>
                        从素材库选择
                    </Button>
                </div>
            </div>
            <FrameReferenceSlot label={label} reference={reference} compact={false} onUpload={() => onUploadFrame(slot)} onRemove={() => onRemoveFrame(slot)} />
        </div>
    );
}

export function FrameReferenceSlot({ label, reference, compact, onUpload, onRemove }: { label: string; reference: ReferenceImage | null; compact: boolean; onUpload: () => void; onRemove: () => void }) {
    return (
        <div className={`group relative flex min-w-0 items-center justify-center overflow-hidden rounded-md border border-zinc-200 bg-zinc-50 text-xs text-zinc-500 dark:border-zinc-800 dark:bg-zinc-900 ${compact ? "h-12" : "h-20"}`}>
            {reference ? (
                <>
                    <ResourceImage storageKey={reference.storageKey} src={reference.dataUrl} alt={reference.name} className="size-full object-cover" />
                    <span className="absolute left-1 top-1 rounded bg-black/60 px-1.5 py-0.5 text-[10px] font-medium text-white">{label}</span>
                    <span className="absolute inset-x-1 bottom-1 truncate rounded bg-black/60 px-1 py-0.5 text-[10px] text-white">{reference.name}</span>
                    <button type="button" className="absolute right-1 top-1 hidden size-6 items-center justify-center rounded bg-black/60 text-white group-hover:flex" onClick={onRemove} aria-label={`移除${label}`}>
                        <Trash2 className="size-3.5" />
                    </button>
                </>
            ) : (
                <button type="button" className="flex size-full items-center justify-center gap-1" onClick={onUpload}>
                    <Upload className="size-3.5" />
                    上传{label}
                </button>
            )}
        </div>
    );
}

export function ReferenceImageStrip({
    references,
    compact = false,
    maxCount = GENERIC_REFERENCE_LIMITS.images,
    onRemoveReference,
    onMoveReference,
}: {
    references: ReferenceImage[];
    compact?: boolean;
    maxCount?: number;
    onRemoveReference: (id: string) => void;
    onMoveReference: (index: number, offset: number) => void;
}) {
    return (
        <div
            className={`hover-scrollbar hover-scrollbar-hint flex w-full min-w-0 max-w-full gap-2 overflow-x-scroll overflow-y-hidden rounded-lg border border-dashed border-zinc-300 p-2 overscroll-x-contain dark:border-zinc-700 ${compact ? "min-h-14" : "min-h-24 pb-3"}`}
        >
            {references.map((item, index) => (
                <div key={item.id} className={`${compact ? "size-12" : "size-20"} group relative shrink-0 overflow-hidden rounded-md border border-zinc-200 dark:border-zinc-800`}>
                    <ResourceImage storageKey={item.storageKey} src={item.dataUrl} alt={item.name} className="size-full object-cover" />
                    <span className="absolute left-1 top-1 rounded bg-black/60 px-1.5 py-0.5 text-[10px] font-medium text-white">{index + 1}</span>
                    <ReferenceOrderButtons index={index} total={references.length} onMove={(offset) => onMoveReference(index, offset)} />
                    <button type="button" className="absolute right-1 top-1 hidden size-6 items-center justify-center rounded bg-black/60 text-white group-hover:flex" onClick={() => onRemoveReference(item.id)} aria-label="移除参考图">
                        <Trash2 className="size-3.5" />
                    </button>
                </div>
            ))}
            {!references.length ? <div className="flex min-w-full items-center justify-center text-sm text-zinc-500">暂无参考图，最多 {maxCount} 张</div> : null}
        </div>
    );
}

export function ReferenceVideoStrip({
    references,
    compact = false,
    maxCount = GENERIC_REFERENCE_LIMITS.videos,
    onRemoveReference,
    onMoveReference,
}: {
    references: ReferenceVideo[];
    compact?: boolean;
    maxCount?: number;
    onRemoveReference: (id: string) => void;
    onMoveReference: (index: number, offset: number) => void;
}) {
    return (
        <div
            className={`hover-scrollbar hover-scrollbar-hint flex w-full min-w-0 max-w-full gap-2 overflow-x-scroll overflow-y-hidden rounded-lg border border-dashed border-zinc-300 p-2 overscroll-x-contain dark:border-zinc-700 ${compact ? "min-h-14" : "min-h-24 pb-3"}`}
        >
            {references.map((item, index) => (
                <div key={item.id} className={`${compact ? "h-12 w-20" : "h-20 w-32"} group relative shrink-0 overflow-hidden rounded-md border border-zinc-200 bg-black dark:border-zinc-800`}>
                    <ResourceVideo storageKey={item.storageKey} src={item.url} className="size-full object-cover" muted preload="metadata" />
                    <span className="absolute left-1 top-1 rounded bg-black/60 px-1.5 py-0.5 text-[10px] font-medium text-white">{index + 1}</span>
                    <ReferenceOrderButtons index={index} total={references.length} onMove={(offset) => onMoveReference(index, offset)} />
                    <button type="button" className="absolute right-1 top-1 hidden size-6 items-center justify-center rounded bg-black/60 text-white group-hover:flex" onClick={() => onRemoveReference(item.id)} aria-label="移除参考视频">
                        <Trash2 className="size-3.5" />
                    </button>
                </div>
            ))}
            {!references.length ? <div className="flex min-w-full items-center justify-center text-sm text-zinc-500">暂无参考视频，最多 {maxCount} 个</div> : null}
        </div>
    );
}

export function ReferenceAudioStrip({
    references,
    compact = false,
    maxCount = GENERIC_REFERENCE_LIMITS.audios,
    onRemoveReference,
    onMoveReference,
}: {
    references: ReferenceAudio[];
    compact?: boolean;
    maxCount?: number;
    onRemoveReference: (id: string) => void;
    onMoveReference: (index: number, offset: number) => void;
}) {
    return (
        <div
            className={`hover-scrollbar hover-scrollbar-hint flex w-full min-w-0 max-w-full gap-2 overflow-x-scroll overflow-y-hidden rounded-lg border border-dashed border-zinc-300 p-2 overscroll-x-contain dark:border-zinc-700 ${compact ? "min-h-14" : "min-h-24 pb-3"}`}
        >
            {references.map((item, index) => (
                <div key={item.id} className={`${compact ? "h-12 w-40" : "h-20 w-48"} group relative flex shrink-0 flex-col justify-center gap-2 rounded-md border border-zinc-200 bg-zinc-50 px-2 dark:border-zinc-800 dark:bg-zinc-900`}>
                    <div className="flex min-w-0 items-center gap-2 text-xs text-zinc-500 dark:text-zinc-400">
                        <Music2 className="size-4 shrink-0" />
                        <span className="shrink-0 rounded bg-zinc-200 px-1 text-[10px] text-zinc-700 dark:bg-zinc-800 dark:text-zinc-200">{index + 1}</span>
                        <span className="truncate">{item.name}</span>
                    </div>
                    {!compact ? <ResourceAudio storageKey={item.storageKey} src={item.url} controls className="h-8 w-full" preload="metadata" /> : null}
                    <ReferenceOrderButtons index={index} total={references.length} onMove={(offset) => onMoveReference(index, offset)} />
                    <button type="button" className="absolute right-1 top-1 hidden size-6 items-center justify-center rounded bg-black/60 text-white group-hover:flex" onClick={() => onRemoveReference(item.id)} aria-label="移除参考音频">
                        <Trash2 className="size-3.5" />
                    </button>
                </div>
            ))}
            {!references.length ? <div className="flex min-w-full items-center justify-center text-center text-sm text-zinc-500">暂无参考音频，最多 {maxCount} 个，mp3/wav，单个 15MB 内</div> : null}
        </div>
    );
}

export function ReferenceQuickActions({ imageCount, videoCount, audioCount, onPasteReferences, onUploadReferences }: { imageCount: number; videoCount: number; audioCount: number; onPasteReferences: () => void; onUploadReferences: () => void }) {
    return (
        <div className="flex h-11 items-center gap-1 rounded-xl border border-zinc-200 bg-background px-2 dark:border-zinc-800">
            {imageCount || videoCount || audioCount ? <span className="min-w-7 text-xs text-zinc-500">{imageCount + videoCount + audioCount} 个</span> : null}
            <Button title="读取剪切板" size="small" type="text" icon={<ClipboardPaste className="size-3.5" />} onClick={onPasteReferences} />
            <Button title="上传参考素材" size="small" type="text" icon={<Upload className="size-3.5" />} onClick={onUploadReferences} />
        </div>
    );
}

export function TaskCountControl({ value, onChange }: { value: number; onChange: (value: number) => void }) {
    return (
        <label className="flex h-11 items-center gap-2 rounded-xl border border-zinc-200 bg-background px-3 text-xs text-zinc-500 dark:border-zinc-800 dark:text-zinc-400">
            <span className="shrink-0">任务</span>
            <input
                className="h-7 w-16 rounded-lg border border-zinc-200 bg-background px-2 text-sm text-zinc-900 outline-none dark:border-zinc-800 dark:text-zinc-100"
                type="number"
                min={1}
                max={6}
                value={value}
                onChange={(event) => onChange(normalizeVideoCount(event.target.value))}
            />
        </label>
    );
}

export function QuickSelect({ label, value, options, onChange }: { label: string; value: string; options: { value: string; label: string }[]; onChange: (value: string) => void }) {
    return (
        <label className="grid gap-1 text-xs text-zinc-500 dark:text-zinc-400">
            {label}
            <select className="h-11 min-w-0 rounded-xl border border-zinc-200 bg-background px-3 text-sm text-zinc-900 outline-none dark:border-zinc-800 dark:text-zinc-100" value={value} onChange={(event) => onChange(event.target.value)}>
                {options.map((item) => (
                    <option key={item.value} value={item.value}>
                        {item.label}
                    </option>
                ))}
            </select>
        </label>
    );
}

export function QuickNumber({
    label,
    value,
    min,
    max,
    onChange,
    clampOnChange = true,
    normalizeOnBlur,
}: {
    label: string;
    value: string;
    min: number;
    max: number;
    onChange: (value: string) => void;
    clampOnChange?: boolean;
    normalizeOnBlur?: (value: string) => string;
}) {
    return (
        <label className="grid gap-1 text-xs text-zinc-500 dark:text-zinc-400">
            {label}
            <input
                className="h-11 min-w-0 rounded-xl border border-zinc-200 bg-background px-3 text-sm text-zinc-900 outline-none dark:border-zinc-800 dark:text-zinc-100"
                type="number"
                min={min}
                max={max}
                value={value}
                onChange={(event) => onChange(clampOnChange ? clampQuickNumberValue(event.target.value, min, max) : event.target.value)}
                onBlur={(event) => onChange(normalizeOnBlur ? normalizeOnBlur(event.target.value) : clampQuickNumberValue(event.target.value, min, max))}
                onKeyDown={(event) => {
                    if (event.key === "Enter") event.currentTarget.blur();
                }}
            />
        </label>
    );
}

export function clampQuickNumberValue(value: string, min: number, max: number) {
    const number = Math.floor(Number(value) || min);
    return String(Math.max(min, Math.min(max, number)));
}

export function QuickSwitch({ label, checked, onChange }: { label: string; checked: boolean; onChange: (checked: boolean) => void }) {
    return (
        <label className="grid gap-1 text-xs text-zinc-500 dark:text-zinc-400">
            {label}
            <span className="flex h-11 items-center justify-center rounded-xl border border-zinc-200 bg-background px-3 dark:border-zinc-800">
                <Switch size="small" checked={checked} onChange={onChange} />
            </span>
        </label>
    );
}

export function GenerationSettings({ config, model, updateConfig, openConfigDialog }: { config: AiConfig; model: string; updateConfig: UpdateAiConfig; openConfigDialog: (shouldPromptContinue?: boolean) => void }) {
    const theme = canvasThemes[useThemeStore((state) => state.theme)];

    return (
        <div className="space-y-3">
            <WorkbenchSection title="模型">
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
                    fullWidth
                    showSelectedPrice={false}
                    onMissingConfig={() => openConfigDialog(false)}
                />
            </WorkbenchSection>
            <VideoSettingsPanel config={config} modelName={model} onConfigChange={(key, value) => updateConfig(key, value)} theme={theme} showTitle={false} className="space-y-3" />
        </div>
    );
}

export function ReferenceOrderButtons({ index, total, onMove }: { index: number; total: number; onMove: (offset: number) => void }) {
    if (total <= 1) return null;
    return (
        <div className="absolute inset-x-1 bottom-1 flex justify-between">
            <Button size="small" className="!h-6 !w-6 !min-w-6 !rounded-full !bg-white/85 !p-0 !shadow-sm" icon={<ArrowLeft className="size-3" />} disabled={index <= 0} onClick={() => onMove(-1)} />
            <Button size="small" className="!h-6 !w-6 !min-w-6 !rounded-full !bg-white/85 !p-0 !shadow-sm" icon={<ArrowRight className="size-3" />} disabled={index >= total - 1} onClick={() => onMove(1)} />
        </div>
    );
}
