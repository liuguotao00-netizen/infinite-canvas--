import { useMemo } from "react";
import { Sparkles, Trash2 } from "lucide-react";

import { Switch } from "antd";
import { ModelPicker } from "@/shared/components/workbench/model-picker";
import { WorkflowCustomFieldsPopover } from "@/shared/components/workbench/workflow-custom-fields-popover";
import { CompactOptionBar, CompactOptionSelect, type CompactOption } from "@/features/workbench/components/compact-option-select";
import { AspectParamIcon, CountParamIcon, DurationParamIcon, ResolutionParamIcon } from "@/features/workbench/components/workbench-compact-param-icons";
import { MediaUploadZone, type MediaUploadCount } from "@/features/workbench/components/media-upload-zone";
import { videoResolutionOptions, videoSizeLabel } from "@/shared/components/workbench/contract-video-settings-panel";
import { WorkbenchPromptInput } from "@/features/workbench/components/workbench-prompt-input";
import { WorkbenchPromptSettingRow, WorkbenchPromptSettingsPanel } from "@/features/workbench/components/workbench-prompt-settings";

import {
    catalogHasPricedSelector,
    catalogPriceTiersForModel,
    catalogVideoCapability,
    formatVideoResolutionLabel,
    resolveVideoOperation,
    videoDraftCapabilityFor,
    videoDraftSupportsReferenceOnly,
    videoDurationOptions,
    videoGenerateAudioSupported,
    videoInputRoleDisplayLabel,
    videoOperationDisplayLabel,
    videoProfileForOperation,
} from "@/shared/lib/catalog-capability";
import { preserveVideoSettings } from "@/shared/lib/media-settings";
import { boolConfig } from "@/shared/lib/seedance-video";
import { CreditSymbol } from "@/shared/constant/credits";
import { billingQuoteCompactAmount, billingQuoteLabel, useBillingQuote } from "@/shared/hooks/use-billing-quote";
import { applyModelSelection } from "@/shared/lib/model-selection";
import { catalogModelCostFor, catalogModelProtocol, channelIdForActiveModel, type AiConfig } from "@/shared/lib/model-config-pure";
import { getCustomExposedWorkflowFields } from "@/shared/lib/workflow-fields";
import { planVideoInput, validateVideoInput } from "@/shared/lib/video-input-plan";
import { cn } from "@/shared/lib/utils";

import type { ReferenceImage } from "@/shared/types/image";
import type { ReferenceAudio, ReferenceVideo } from "@/shared/types/media";
import type { AssetPickerTarget, UpdateAiConfig } from "@/features/workbench/services/generation-history/video-workbench-types";
import { normalizeVideoCount } from "@/features/workbench/services/generation-history/video-history";
import { FrameReferenceStrip, ReferenceImageStrip, ReferenceVideoStrip, ReferenceAudioStrip } from "./video-composer-parts";

/** 视频创作台左侧面板：模式切换栏置顶、去除冗余大标题与工程术语「合同输入」。 */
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
    running: _running,
    pendingCount,
    taskCount,
    onTaskCountChange,
    updateConfig,
    openConfigDialog,
    onPromptChange,
    onOpenPromptLibrary,
    onOpenAssetPicker,
    onOperationChange,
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
    onOperationChange: (operation: string) => void;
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
    const plan = useMemo(
        () => planVideoInput(config, model, { references, firstFrame, lastFrame, videoReferences, audioReferences }),
        [audioReferences, config, firstFrame, lastFrame, model, references, videoReferences],
    );
    const workflowSelected = plan.workflowSelected;
    const customWorkflowFields = useMemo(() => {
        if (!workflowSelected) return [];
        const channelId = config.videoChannelId || channelIdForActiveModel({ ...config, model, videoModel: model });
        const cost = catalogModelCostFor(config, model, channelId);
        return getCustomExposedWorkflowFields(cost?.capabilityConfig);
    }, [config, model, workflowSelected]);
    const videoCapability = plan.capability;
    const contractOperations = plan.contractOperations;
    const selectedOperation = plan.selectedOperation;
    const selectedOperationLimit = plan.modeLimit;
    const inputSupport = plan.support;
    const frameReferencesEnabled = inputSupport.frames;
    const referenceLimits = plan.modelLimits;
    const validationErrors = validateVideoInput(plan);
    const effectiveCanGenerate = canGenerate && validationErrors.length === 0;
    const moveVisibleReference = <T extends { id: string }>(
        sourceList: readonly T[],
        visibleList: readonly T[],
        visibleIndex: number,
        offset: number,
        onMove: (index: number, offset: number) => void,
    ) => {
        const current = visibleList[visibleIndex];
        const target = visibleList[visibleIndex + offset];
        if (!current || !target) return;
        const sourceIndex = sourceList.findIndex((item) => item.id === current.id);
        const targetIndex = sourceList.findIndex((item) => item.id === target.id);
        if (sourceIndex < 0 || targetIndex < 0 || sourceIndex === targetIndex) return;
        onMove(sourceIndex, targetIndex - sourceIndex);
    };
    const supportCounts: MediaUploadCount[] = [
        ...(inputSupport.images && plan.imageLimit > 0 ? [{ label: "图片", current: plan.effectiveCounts.image, max: plan.imageLimit }] : []),
        ...(inputSupport.videos && referenceLimits.videos > 0 ? [{ label: "视频", current: plan.effective.videoReferences.length, max: referenceLimits.videos }] : []),
        ...(inputSupport.audios && referenceLimits.audios > 0 ? [{ label: "音频", current: plan.effective.audioReferences.length, max: referenceLimits.audios }] : []),
    ];
    const quoteImageCount = plan.effectiveCounts.image;
    const quoteVideoCount = plan.effectiveCounts.video;
    const quoteAudioCount = plan.effectiveCounts.audio;
    const canDraftReferenceOnly = Boolean(
        !workflowSelected &&
            config.videoMode === "draft" &&
            videoDraftSupportsReferenceOnly(videoCapability) &&
            quoteImageCount + quoteVideoCount + quoteAudioCount > 0,
    );
    const audioGenerationEnabled = videoGenerateAudioSupported(videoCapability);
    const generateAudio = boolConfig(config.videoGenerateAudio, false);
    const quoteOperation =
        plan.quoteOperation ||
        resolveVideoOperation(
            {
                imageCount: quoteImageCount,
                videoCount: quoteVideoCount,
                audioCount: quoteAudioCount,
                characterCount: 0,
            },
            config.videoMode || selectedOperation,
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
        imageCount: quoteImageCount,
        videoCount: quoteVideoCount,
        audioCount: quoteAudioCount,
        referenceVideoCount: quoteVideoCount || undefined,
        ...(plan.referenceVideoDurationsMs ? { referenceVideoDurationsMs: plan.referenceVideoDurationsMs } : {}),
        ...(plan.referenceVideoSeconds !== undefined ? { referenceVideoSeconds: plan.referenceVideoSeconds } : {}),
    });
    const quoteLabel = billingQuoteLabel(billingQuote);
    const compactQuoteNumber = billingQuoteCompactAmount(billingQuote);
    const videoContract = videoProfileForOperation(videoCapability, quoteOperation) || videoCapability;
    const watermarkSupported = videoContract?.watermark?.supported === true;
    const generateSideLabel = pendingCount ? (
        `生成中（${pendingCount}）`
    ) : workflowSelected || !compactQuoteNumber ? (
        "开始生成"
    ) : (
        <span className="inline-flex items-center justify-center gap-1">
            <span>开始生成</span>
            <CreditSymbol />
            <span className="tabular-nums">{compactQuoteNumber}</span>
        </span>
    );

    const modelBar = (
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
                (Object.entries(defaults) as Array<[keyof AiConfig, AiConfig[keyof AiConfig]]>).forEach(([key, next]) =>
                    updateConfig(key, next),
                );
            }}
            capability="video"
            className="!h-10 !rounded-lg !border-zinc-200/90 !bg-zinc-50/70 dark:!border-white/[0.09] dark:!bg-white/[0.04]"
            showSelectedPrice={false}
            onMissingConfig={() => openConfigDialog(false)}
            fullWidth
        />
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

    const modeSupportHint =
        selectedOperationLimit && ((selectedOperationLimit.inputRoles?.length || 0) > 0 || plan.imageLimit > 0)
            ? [
                  selectedOperationLimit.inputRoles?.length
                      ? `支持${selectedOperationLimit.inputRoles.map(videoInputRoleDisplayLabel).join(" / ")}`
                      : "",
                  plan.imageLimit > 0 ? `最多 ${plan.imageLimit} 张图` : "",
              ]
                  .filter(Boolean)
                  .join(" · ")
            : "";

    const topOperationHeader = contractOperations.length ? (
        <div className="shrink-0 border-b border-zinc-100 px-5 py-3 dark:border-white/[0.07]">
            <div className="flex w-full items-center gap-1 overflow-x-auto rounded-lg bg-zinc-100/90 p-1 dark:bg-white/[0.05]">
                {contractOperations.map((operation) => {
                    const active = operation === selectedOperation;
                    const limit = videoCapability?.modeLimits?.[operation];
                    const roleText = limit?.inputRoles?.length
                        ? ` · 支持 ${limit.inputRoles.map(videoInputRoleDisplayLabel).join("/")}`
                        : "";
                    return (
                        <button
                            key={operation}
                            type="button"
                            aria-pressed={active}
                            title={`${videoOperationDisplayLabel(operation)}${roleText}`}
                            onClick={() => onOperationChange(operation)}
                            className={cn(
                                "h-8 min-w-[72px] flex-1 shrink-0 cursor-pointer whitespace-nowrap rounded-md border-0 px-3 text-xs font-medium transition-all",
                                active
                                    ? "!bg-white !text-zinc-950 shadow-2xs dark:!bg-white/[0.14] dark:!text-white"
                                    : "!bg-transparent !text-zinc-500 hover:!text-zinc-900 dark:!text-zinc-400 dark:hover:!text-zinc-100",
                            )}
                        >
                            {videoOperationDisplayLabel(operation)}
                        </button>
                    );
                })}
            </div>
            {modeSupportHint ? (
                <div className="mt-1.5 px-1 text-[11px] text-zinc-400 dark:text-zinc-500">{modeSupportHint}</div>
            ) : null}
        </div>
    ) : null;

    const promptExtendSupported = videoContract?.promptExtend?.supported === true;
    const outputFormatValues =
        videoContract?.outputFormat?.supported && videoContract.outputFormat.values?.length
            ? videoContract.outputFormat.values
            : [];
    const cameraFixedSupported = videoContract?.cameraFixed?.supported === true;
    const returnLastFrameSupported = videoContract?.returnLastFrame?.supported === true;
    const hasPromptSettings =
        audioGenerationEnabled ||
        promptExtendSupported ||
        outputFormatValues.length > 0 ||
        cameraFixedSupported ||
        returnLastFrameSupported;
    const effectiveBoolValue = (raw: string | undefined, defaultValue?: boolean) =>
        raw === "true" || raw === "false" ? raw : String(Boolean(defaultValue));
    const currentOutputFormat = (
        config.videoOutputFormat ||
        videoContract?.outputFormat?.default ||
        outputFormatValues[0] ||
        ""
    ).toLowerCase();

    const promptSettings = hasPromptSettings ? (
        <WorkbenchPromptSettingsPanel>
            {audioGenerationEnabled ? (
                <WorkbenchPromptSettingRow
                    label="声音配置"
                    value={generateAudio ? "true" : "false"}
                    options={[
                        { value: "false", label: "声音关闭" },
                        { value: "true", label: "自动配音" },
                    ]}
                    onChange={(value) => updateConfig("videoGenerateAudio", value)}
                />
            ) : null}
            {promptExtendSupported ? (
                <WorkbenchPromptSettingRow
                    label="智能改写"
                    value={effectiveBoolValue(config.videoPromptExtend, videoContract?.promptExtend?.default)}
                    options={[
                        { value: "false", label: "原样输入" },
                        { value: "true", label: "智能优化" },
                    ]}
                    onChange={(value) => updateConfig("videoPromptExtend", value)}
                />
            ) : null}
            {outputFormatValues.length > 0 ? (
                <WorkbenchPromptSettingRow
                    label="输出格式"
                    value={currentOutputFormat}
                    options={outputFormatValues.map((fmt) => ({
                        value: fmt.toLowerCase(),
                        label: fmt.toUpperCase(),
                    }))}
                    onChange={(value) => updateConfig("videoOutputFormat", value)}
                />
            ) : null}
            {cameraFixedSupported ? (
                <WorkbenchPromptSettingRow
                    label="固定镜头"
                    value={effectiveBoolValue(config.videoCameraFixed, videoContract?.cameraFixed?.default)}
                    options={[
                        { value: "false", label: "自由运镜" },
                        { value: "true", label: "固定镜头" },
                    ]}
                    onChange={(value) => updateConfig("videoCameraFixed", value)}
                />
            ) : null}
            {returnLastFrameSupported ? (
                <WorkbenchPromptSettingRow
                    label="返回尾帧"
                    value={effectiveBoolValue(config.videoReturnLastFrame, videoContract?.returnLastFrame?.default)}
                    options={[
                        { value: "false", label: "不返回" },
                        { value: "true", label: "返回尾帧" },
                    ]}
                    onChange={(value) => updateConfig("videoReturnLastFrame", value)}
                />
            ) : null}
        </WorkbenchPromptSettingsPanel>
    ) : null;

    const referenceStrips =
        (inputSupport.images && plan.effective.references.length) ||
        (inputSupport.videos && plan.effective.videoReferences.length) ||
        (inputSupport.audios && plan.effective.audioReferences.length) ? (
            <div className="grid gap-2">
                {inputSupport.images && plan.effective.references.length ? (
                    <ReferenceImageStrip
                        references={plan.effective.references}
                        compact
                        maxCount={plan.imageLimit}
                        onRemoveReference={onRemoveReference}
                        onMoveReference={(index, offset) =>
                            moveVisibleReference(references, plan.effective.references, index, offset, onMoveReference)
                        }
                    />
                ) : null}
                {inputSupport.videos && plan.effective.videoReferences.length ? (
                    <ReferenceVideoStrip
                        references={plan.effective.videoReferences}
                        compact
                        maxCount={referenceLimits.videos}
                        onRemoveReference={onRemoveVideoReference}
                        onMoveReference={(index, offset) =>
                            moveVisibleReference(
                                videoReferences,
                                plan.effective.videoReferences,
                                index,
                                offset,
                                onMoveVideoReference,
                            )
                        }
                    />
                ) : null}
                {inputSupport.audios && plan.effective.audioReferences.length ? (
                    <ReferenceAudioStrip
                        references={plan.effective.audioReferences}
                        compact
                        maxCount={referenceLimits.audios}
                        onRemoveReference={onRemoveAudioReference}
                        onMoveReference={(index, offset) =>
                            moveVisibleReference(
                                audioReferences,
                                plan.effective.audioReferences,
                                index,
                                offset,
                                onMoveAudioReference,
                            )
                        }
                    />
                ) : null}
            </div>
        ) : null;

    const unusedFrameEntries = !inputSupport.frames
        ? [
              firstFrame ? { slot: "first" as const, label: "首帧", reference: firstFrame } : null,
              lastFrame ? { slot: "last" as const, label: "尾帧", reference: lastFrame } : null,
          ].filter((item): item is { slot: "first" | "last"; label: string; reference: ReferenceImage } => Boolean(item))
        : [];
    const unusedRefsPresent = Boolean(
        plan.unused.references.length ||
            unusedFrameEntries.length ||
            plan.unused.videoReferences.length ||
            plan.unused.audioReferences.length,
    );
    const unusedStrips = unusedRefsPresent ? (
        <div className="grid gap-2 rounded-lg border border-dashed border-zinc-200 bg-zinc-50/60 p-2.5 dark:border-zinc-800 dark:bg-zinc-900/40">
            <div className="text-[11px] text-zinc-500 dark:text-zinc-400">
                {plan.unusedMessage || "部分引用未参与当前模式，已保留草稿"}
            </div>
            {plan.unused.references.length ? (
                <ReferenceImageStrip
                    references={plan.unused.references}
                    compact
                    maxCount={plan.unused.references.length}
                    onRemoveReference={onRemoveReference}
                    onMoveReference={(index, offset) =>
                        moveVisibleReference(references, plan.unused.references, index, offset, onMoveReference)
                    }
                />
            ) : null}
            {plan.unused.videoReferences.length ? (
                <ReferenceVideoStrip
                    references={plan.unused.videoReferences}
                    compact
                    maxCount={plan.unused.videoReferences.length}
                    onRemoveReference={onRemoveVideoReference}
                    onMoveReference={(index, offset) =>
                        moveVisibleReference(
                            videoReferences,
                            plan.unused.videoReferences,
                            index,
                            offset,
                            onMoveVideoReference,
                        )
                    }
                />
            ) : null}
            {plan.unused.audioReferences.length ? (
                <ReferenceAudioStrip
                    references={plan.unused.audioReferences}
                    compact
                    maxCount={plan.unused.audioReferences.length}
                    onRemoveReference={onRemoveAudioReference}
                    onMoveReference={(index, offset) =>
                        moveVisibleReference(
                            audioReferences,
                            plan.unused.audioReferences,
                            index,
                            offset,
                            onMoveAudioReference,
                        )
                    }
                />
            ) : null}
            {unusedFrameEntries.length ? (
                <div className="flex flex-wrap items-center gap-1.5">
                    {unusedFrameEntries.map(({ slot, label, reference }) => (
                        <div
                            key={slot}
                            className="inline-flex max-w-full items-center gap-1.5 rounded-lg border border-zinc-200 bg-white px-2 py-1 text-[11px] text-zinc-700 dark:border-zinc-800 dark:bg-zinc-900 dark:text-zinc-200"
                        >
                            <span className="shrink-0 rounded bg-zinc-100 px-1 py-0.5 text-[10px] font-medium text-zinc-500 dark:bg-zinc-800 dark:text-zinc-400">
                                {label}
                            </span>
                            <span className="max-w-[140px] truncate">{reference.name}</span>
                            <button
                                type="button"
                                className="inline-flex size-5 shrink-0 cursor-pointer items-center justify-center rounded border-0 !bg-transparent !text-zinc-400 transition-colors hover:!bg-red-50 hover:!text-red-600 dark:hover:!bg-red-950/40 dark:hover:!text-red-400"
                                onClick={() => onRemoveFrame(slot)}
                                aria-label={`移除未使用${label}`}
                                title={`移除未使用${label}`}
                            >
                                <Trash2 className="size-3" aria-hidden="true" />
                            </button>
                        </div>
                    ))}
                </div>
            ) : null}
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
        <div className="flex min-h-[420px] flex-col overflow-hidden rounded-xl border border-zinc-200/80 bg-white dark:border-white/[0.08] dark:bg-[#0d0d10] lg:min-h-0">
            {topOperationHeader}
            <div className="hover-scrollbar flex min-h-0 flex-1 flex-col gap-4 overflow-y-auto p-5 [&>*]:shrink-0">
                {modelBar}
                {validationErrors.length ? (
                    <div className="rounded-lg border border-red-200/80 bg-red-50/70 px-3 py-2 text-[11px] text-red-600 dark:border-red-950 dark:bg-red-950/30 dark:text-red-300">
                        {validationErrors.join("；")}
                    </div>
                ) : null}
                {frameReferencesEnabled ? (
                    <FrameReferenceStrip
                        firstFrame={firstFrame}
                        lastFrame={lastFrame}
                        onUploadFrame={onUploadFrame}
                        onOpenAssetPicker={onOpenAssetPicker}
                        onRemoveFrame={onRemoveFrame}
                    />
                ) : null}
                {uploadZone}
                {referenceStrips}
                {unusedStrips}
                <div className="space-y-2.5">
                    <WorkbenchPromptInput
                        value={prompt}
                        onChange={onPromptChange}
                        placeholder={
                            workflowSelected
                                ? "可选补充视频提示词（若工作流已内置默认正向词可直接留空生成）"
                                : canDraftReferenceOnly
                                  ? "描述镜头运动、主体动作、场景氛围和画面风格（可留空，直接按参考素材生成样片）"
                                  : "描述镜头运动、主体动作、场景氛围和画面风格"
                        }
                        onOpenPromptLibrary={onOpenPromptLibrary}
                        onOpenAssetPicker={() => onOpenAssetPicker()}
                    />
                    {workflowSelected && customWorkflowFields.length > 0 ? (
                        <div className="flex items-center">
                            <WorkflowCustomFieldsPopover
                                fields={customWorkflowFields}
                                values={config.workflowFieldValues}
                                placement="topLeft"
                                onChange={(workflowFieldValues) => updateConfig("workflowFieldValues", workflowFieldValues)}
                            />
                        </div>
                    ) : null}
                    {promptSettings}
                </div>
            </div>
            <div className="shrink-0 space-y-3 border-t border-zinc-100 bg-zinc-50/60 p-4 dark:border-white/[0.07] dark:bg-[#111115]">
                {optionsBar}
                <button
                    type="button"
                    disabled={!effectiveCanGenerate}
                    title={!workflowSelected && compactQuoteNumber ? quoteLabel : undefined}
                    onClick={onGenerate}
                    className="flex h-10 w-full cursor-pointer items-center justify-center gap-2 rounded-lg border-0 !bg-zinc-950 px-4 text-sm font-medium !text-white transition-all hover:!bg-zinc-800 active:scale-[0.99] disabled:cursor-not-allowed disabled:opacity-40 dark:!bg-white dark:!text-zinc-950 dark:hover:!bg-zinc-200"
                >
                    <Sparkles className="size-4 shrink-0" />
                    <span className="inline-flex items-center gap-1 whitespace-nowrap">{generateSideLabel}</span>
                </button>
                <VideoGenerateFooter
                    watermarkSupported={watermarkSupported}
                    videoWatermark={config.videoWatermark}
                    onWatermarkChange={(checked) => updateConfig("videoWatermark", checked ? "true" : "false")}
                />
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
    const channelId = config.videoChannelId || config.activeChannelId;
    const videoCapability = catalogVideoCapability(config, model, channelId);
    const contract = videoProfileForOperation(videoCapability, operation) || videoCapability;
    const draftCapability = videoDraftCapabilityFor(config, model, channelId);
    const isDraftMode = config.videoMode === "draft" && draftCapability.supported;
    const draftResolution = draftCapability.previewResolution || "480p";
    const draftResolutionLabel = `${formatVideoResolutionLabel(draftResolution) || draftResolution} 样片`;
    const protocol = catalogModelProtocol(config, model, config.videoChannelId) || undefined;
    const preserved = contract
        ? preserveVideoSettings(
              contract,
              { seconds: config.videoSeconds, ratio: config.size, resolution: config.vquality },
              protocol,
          )
        : null;
    const tiers = catalogPriceTiersForModel(config, model, config.videoChannelId);
    const priced = (override: Record<string, string>) =>
        !tiers.length ||
        catalogHasPricedSelector(tiers, {
            operation,
            vquality: isDraftMode ? draftResolution : preserved?.resolution || config.vquality,
            size: preserved?.ratio || config.size,
            videoSeconds: preserved?.seconds || config.videoSeconds,
            videoGenerateAudio: config.videoGenerateAudio,
            ...override,
        });

    const resolutionValues = contract?.resolutions?.length
        ? contract.resolutions.map(String)
        : videoResolutionOptions.map((item) => item.value);
    const resolutionValue = isDraftMode ? draftResolution : preserved?.resolution || resolutionValues[0] || config.vquality;
    const resolutionOptions: CompactOption[] = isDraftMode
        ? [{ value: draftResolution, label: draftResolutionLabel }]
        : resolutionValues.map((value) => ({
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

    const countOptions: CompactOption[] = Array.from({ length: 6 }, (_, index) => ({
        value: String(index + 1),
        label: `${index + 1}个`,
    }));

    return (
        <CompactOptionBar columns={4} equalWidth>
            {resolutionOptions.length ? (
                <CompactOptionSelect
                    labelIcon={<ResolutionParamIcon />}
                    title={isDraftMode ? "样片分辨率（已锁定）" : "分辨率"}
                    value={resolutionValue}
                    options={resolutionOptions}
                    disabled={isDraftMode}
                    onChange={(value) => updateConfig("vquality", value)}
                />
            ) : null}
            {ratioOptions.length ? (
                <CompactOptionSelect
                    labelIcon={<AspectParamIcon />}
                    title="画幅"
                    value={ratioValue}
                    options={ratioOptions}
                    onChange={(value) => updateConfig("size", value)}
                />
            ) : null}
            {durationOptions.length ? (
                <CompactOptionSelect
                    labelIcon={<DurationParamIcon />}
                    title="时长"
                    value={durationValue}
                    options={durationOptions}
                    onChange={(value) => updateConfig("videoSeconds", value)}
                />
            ) : null}
            <CompactOptionSelect
                labelIcon={<CountParamIcon />}
                title="任务数量"
                value={String(normalizeVideoCount(taskCount))}
                options={countOptions}
                onChange={(value) => onTaskCountChange(normalizeVideoCount(value))}
            />
        </CompactOptionBar>
    );
}

function VideoGenerateFooter({
    watermarkSupported,
    videoWatermark,
    onWatermarkChange,
}: {
    watermarkSupported: boolean;
    videoWatermark: string | undefined;
    onWatermarkChange: (checked: boolean) => void;
}) {
    const disclaimer = "内容由AI生成，禁止利用功能从事违法行为";
    if (!watermarkSupported) {
        return (
            <p
                className="m-0 overflow-hidden text-ellipsis whitespace-nowrap text-center text-[10px] leading-4 text-zinc-400 dark:text-zinc-500"
                title={disclaimer}
            >
                {disclaimer}
            </p>
        );
    }
    return (
        <div className="grid h-6 w-full grid-cols-[minmax(0,1fr)_auto] items-center gap-x-2">
            <p
                className="m-0 overflow-hidden text-ellipsis whitespace-nowrap text-[10px] leading-4 text-zinc-400 dark:text-zinc-500"
                title={disclaimer}
            >
                {disclaimer}
            </p>
            <label className="flex cursor-pointer items-center gap-1.5 whitespace-nowrap text-xs leading-none text-zinc-500 dark:text-zinc-400">
                <span>水印</span>
                <Switch size="small" checked={videoWatermark === "true"} onChange={onWatermarkChange} aria-label="水印" />
            </label>
        </div>
    );
}
