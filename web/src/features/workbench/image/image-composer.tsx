import { LoaderCircle, Sparkles, Trash2 } from "lucide-react";
import { useMemo, type CSSProperties } from "react";
import { Image } from "antd";
import { CompactOptionBar } from "@/features/workbench/components/compact-option-select";
import { ImageCompactOptions } from "@/features/workbench/components/image-compact-options";
import { MediaUploadZone, type MediaUploadCount } from "@/features/workbench/components/media-upload-zone";
import { ModelPicker } from "@/shared/components/workbench/model-picker";
import { WorkflowCustomFieldsPopover } from "@/shared/components/workbench/workflow-custom-fields-popover";
import { ImagePromptSettings } from "@/features/workbench/components/image-prompt-settings";
import { WorkbenchPromptInput } from "@/features/workbench/components/workbench-prompt-input";
import { useResourceAccessUrl } from "@/shared/hooks/use-resource-access-url";
import { CreditSymbol } from "@/shared/constant/credits";
import { billingQuoteCompactAmount, billingQuoteLabel, useBillingQuote } from "@/shared/hooks/use-billing-quote";
import { mergedImageCapabilityConfig } from "@/shared/lib/model-image-selection";
import { applyModelSelection, modelRequestOptions } from "@/shared/lib/model-selection";
import { catalogModelCostFor, channelIdForActiveModel, type AiConfig } from "@/shared/lib/model-config-pure";
import { getCustomExposedWorkflowFields } from "@/shared/lib/workflow-fields";
import type { ReferenceImage } from "@/shared/types/image";
import type { UpdateAiConfig } from "@/features/workbench/services/generation-history/image-workbench-types";
import { imageUsesWorkflowProvider } from "@/features/workbench/services/generation-history/image-history";

/** 生图工作台左侧创作面板：去掉冗余大标题，首屏直达模型、参考图与提示词。 */
export function WorkbenchPanel({
    prompt,
    references,
    config,
    model,
    canGenerate,
    pendingCount,
    updateConfig,
    openConfigDialog,
    onPromptChange,
    onOpenPromptLibrary,
    onOpenAssetPicker,
    onUploadReferences,
    onRemoveReference,
    onGenerate,
    uploadingCount,
}: {
    prompt: string;
    references: ReferenceImage[];
    config: AiConfig;
    model: string;
    canGenerate: boolean;
    pendingCount: number;
    updateConfig: UpdateAiConfig;
    openConfigDialog: (shouldPromptContinue?: boolean) => void;
    onPromptChange: (value: string) => void;
    onOpenPromptLibrary: () => void;
    onOpenAssetPicker: () => void;
    onUploadReferences: () => void;
    onRemoveReference: (id: string) => void;
    onGenerate: () => void;
    uploadingCount: number;
}) {
    const workflowModel = imageUsesWorkflowProvider(config, model);
    const customWorkflowFields = useMemo(() => {
        if (!workflowModel) return [];
        const channelId = config.imageChannelId || channelIdForActiveModel({ ...config, model, imageModel: model });
        const cost = catalogModelCostFor(config, model, channelId);
        return getCustomExposedWorkflowFields(cost?.capabilityConfig);
    }, [config, model, workflowModel]);
    const generationCount = Math.max(1, Math.min(10, Number(config.count) || 1));
    const maxReferenceImages = Math.max(0, Number(mergedImageCapabilityConfig(config, model)?.references?.maxImages) || 0);
    const uploadCounts: MediaUploadCount[] =
        maxReferenceImages > 0 ? [{ label: "参考图", current: references.length, max: maxReferenceImages }] : [];
    const billingQuote = useBillingQuote({
        config,
        capability: "image",
        model,
        channelId: channelIdForActiveModel({ ...config, model, imageModel: model }),
        count: generationCount,
        imageCount: references.length,
    });
    const quoteLabel = billingQuoteLabel(billingQuote);
    const compactQuoteNumber = billingQuoteCompactAmount(billingQuote);
    const generateLabel = pendingCount ? (
        `继续提交（${pendingCount} 生成中）`
    ) : workflowModel || !compactQuoteNumber ? (
        "开始创作"
    ) : (
        <span className="inline-flex items-center gap-1">
            <span>开始创作</span>
            <CreditSymbol />
            <span className="tabular-nums">{compactQuoteNumber}</span>
        </span>
    );

    const modelBar = (
        <ModelPicker
            config={config}
            value={model}
            capability="image"
            channelId={config.imageChannelId}
            requirements={{
                capability: "image",
                imageSize: config.size,
                options: modelRequestOptions({ ...config, model }, "image"),
            }}
            onChange={(value, channelId) => {
                const defaults = applyModelSelection(config, value, channelId, "image");
                updateConfig("imageModel", value);
                if (channelId) updateConfig("imageChannelId", channelId);
                (Object.entries(defaults) as [keyof AiConfig, AiConfig[keyof AiConfig]][]).forEach(([key, val]) =>
                    updateConfig(key, val),
                );
            }}
            className="!h-10 !rounded-lg !border-zinc-200/90 !bg-zinc-50/70 dark:!border-white/[0.09] dark:!bg-white/[0.04]"
            showSelectedPrice={false}
            onMissingConfig={() => openConfigDialog(false)}
            fullWidth
        />
    );

    const optionsBar = (
        <CompactOptionBar columns={4} equalWidth>
            <ImageCompactOptions config={config} model={model} updateConfig={updateConfig} maxCount={10} />
        </CompactOptionBar>
    );

    const uploadZone = (
        <MediaUploadZone onUpload={onUploadReferences} onOpenAssets={onOpenAssetPicker} counts={uploadCounts} />
    );

    return (
        <div className="flex min-h-[420px] flex-col overflow-hidden rounded-xl border border-zinc-200/80 bg-white dark:border-white/[0.08] dark:bg-[#0d0d10] lg:min-h-0">
            <div className="hover-scrollbar flex min-h-0 flex-1 flex-col gap-4 overflow-y-auto p-5 [&>*]:shrink-0">
                {modelBar}
                <div className="space-y-2.5">
                    {uploadZone}
                    {references.length || uploadingCount ? (
                        <ReferenceStrip
                            references={references}
                            onRemoveReference={onRemoveReference}
                            uploadingCount={uploadingCount}
                        />
                    ) : null}
                </div>
                <div className="space-y-2.5">
                    <WorkbenchPromptInput
                        value={prompt}
                        onChange={onPromptChange}
                        placeholder={
                            workflowModel
                                ? "可选补充提示词（若工作流已内置默认正向词可直接留空生成）"
                                : "描述画面主体、风格、构图、光线和用途"
                        }
                        onOpenPromptLibrary={onOpenPromptLibrary}
                        onOpenAssetPicker={onOpenAssetPicker}
                    />
                    {workflowModel && customWorkflowFields.length > 0 ? (
                        <div className="flex items-center">
                            <WorkflowCustomFieldsPopover
                                fields={customWorkflowFields}
                                values={config.workflowFieldValues}
                                placement="topLeft"
                                onChange={(workflowFieldValues) => updateConfig("workflowFieldValues", workflowFieldValues)}
                            />
                        </div>
                    ) : null}
                    <ImagePromptSettings config={config} model={model} updateConfig={updateConfig} />
                </div>
            </div>
            <div className="shrink-0 space-y-3 border-t border-zinc-100 bg-zinc-50/60 p-4 dark:border-white/[0.07] dark:bg-[#111115]">
                {optionsBar}
                <button
                    type="button"
                    disabled={!canGenerate}
                    title={!workflowModel && compactQuoteNumber ? quoteLabel : undefined}
                    onClick={onGenerate}
                    className="flex h-10 w-full cursor-pointer items-center justify-center gap-2 rounded-lg border-0 !bg-zinc-950 px-4 text-sm font-medium !text-white transition-all hover:!bg-zinc-800 active:scale-[0.99] disabled:cursor-not-allowed disabled:opacity-40 dark:!bg-white dark:!text-zinc-950 dark:hover:!bg-zinc-200"
                >
                    <Sparkles className="size-4 shrink-0" />
                    <span className="inline-flex items-center gap-1 whitespace-nowrap">{generateLabel}</span>
                </button>
            </div>
        </div>
    );
}

function ReferenceStrip({
    references,
    compact = false,
    className = "",
    onRemoveReference,
    uploadingCount = 0,
}: {
    references: ReferenceImage[];
    compact?: boolean;
    className?: string;
    onRemoveReference: (id: string) => void;
    uploadingCount?: number;
}) {
    return (
        <div
            className={`hover-scrollbar hover-scrollbar-hint flex w-full min-w-0 max-w-full gap-2 overflow-x-scroll overflow-y-hidden rounded-lg border border-zinc-200/80 bg-zinc-50/50 p-2 overscroll-x-contain dark:border-zinc-800 dark:bg-zinc-900/40 ${compact ? "min-h-14" : "min-h-24 pb-3"} ${className}`}
            onWheel={(event) => {
                if (event.currentTarget.scrollWidth <= event.currentTarget.clientWidth) return;
                event.preventDefault();
                event.currentTarget.scrollLeft += event.deltaY;
            }}
        >
            {references.map((item) => (
                <div
                    key={item.id}
                    className={`${compact ? "size-12" : "size-20"} group relative shrink-0 overflow-hidden rounded-lg border border-zinc-200 dark:border-zinc-800`}
                >
                    <ResolvedReferenceImage
                        reference={item}
                        className="size-full cursor-pointer object-cover"
                        style={{ width: "100%", height: "100%", objectFit: "cover" }}
                        preview={{ mask: "点击预览" }}
                    />
                    <button
                        type="button"
                        className="absolute right-1 top-1 z-10 hidden size-6 cursor-pointer items-center justify-center rounded-md border-0 !bg-black/60 !text-white group-hover:flex"
                        onClick={() => onRemoveReference(item.id)}
                        aria-label="移除参考图"
                    >
                        <Trash2 className="size-3.5" />
                    </button>
                </div>
            ))}
            {Array.from({ length: uploadingCount }).map((_, i) => (
                <div
                    key={`loading-${i}`}
                    className={`${compact ? "size-12" : "size-20"} flex shrink-0 items-center justify-center rounded-lg border border-zinc-200 bg-zinc-100/50 dark:border-zinc-800 dark:bg-zinc-900/50`}
                >
                    <LoaderCircle className="size-5 animate-spin text-zinc-400" />
                </div>
            ))}
        </div>
    );
}

function ResolvedReferenceImage({
    reference,
    className,
    style,
    preview,
}: {
    reference: ReferenceImage;
    className?: string;
    style?: CSSProperties;
    preview?: { mask?: string };
}) {
    const src = useResourceAccessUrl(reference.storageKey, reference.dataUrl || "");
    return <Image src={src || undefined} alt={reference.name} className={className} style={style} preview={preview} />;
}
