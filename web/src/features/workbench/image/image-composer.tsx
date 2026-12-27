import { LoaderCircle, Sparkles, Trash2 } from "lucide-react";
import { type CSSProperties } from "react";
import { Button, Image } from "antd";
import { CompactOptionBar } from "@/features/workbench/components/compact-option-select";
import { ImageCompactOptions } from "@/features/workbench/components/image-compact-options";
import { MediaUploadZone, type MediaUploadCount } from "@/features/workbench/components/media-upload-zone";
import { ModelPicker } from "@/shared/components/workbench/model-picker";
import { ImagePromptSettings } from "@/features/workbench/components/image-prompt-settings";
import { WorkbenchPromptInput } from "@/features/workbench/components/workbench-prompt-input";
import { useResourceAccessUrl } from "@/shared/hooks/use-resource-access-url";
import { CreditSymbol } from "@/shared/constant/credits";
import { billingQuoteLabel, useBillingQuote } from "@/shared/hooks/use-billing-quote";
import { mergedImageCapabilityConfig } from "@/shared/lib/model-image-selection";
import { applyModelSelection, modelRequestOptions } from "@/shared/lib/model-selection";
import { channelIdForActiveModel, type AiConfig } from "@/shared/lib/model-config-pure";
import type { ReferenceImage } from "@/shared/types/image";
import type { UpdateAiConfig } from "@/features/workbench/services/generation-history/image-workbench-types";
import { imageUsesWorkflowProvider } from "@/features/workbench/services/generation-history/image-history";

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
    const generationCount = Math.max(1, Math.min(10, Number(config.count) || 1));
    const maxReferenceImages = Math.max(0, Number(mergedImageCapabilityConfig(config, model)?.references?.maxImages) || 0);
    const uploadCounts: MediaUploadCount[] = maxReferenceImages > 0 ? [{ label: "图片", current: references.length, max: maxReferenceImages }] : [];
    const billingQuote = useBillingQuote({
        config,
        capability: "image",
        model,
        channelId: channelIdForActiveModel({ ...config, model, imageModel: model }),
        count: generationCount,
        imageCount: references.length,
    });
    const quoteLabel = billingQuoteLabel(billingQuote);
    const generateLabel = pendingCount ? (
        `${pendingCount} 生成中`
    ) : workflowModel ? (
        "开始创作"
    ) : (
        <span className="inline-flex items-center gap-1">
            开始创作
            <CreditSymbol />
            {quoteLabel}
        </span>
    );

    const modelBar = (
        <ModelPicker
            config={config}
            value={model}
            capability="image"
            channelId={config.imageChannelId}
            requirements={{ capability: "image", imageSize: config.size, options: modelRequestOptions({ ...config, model }, "image") }}
            onChange={(value, channelId) => {
                const defaults = applyModelSelection(config, value, channelId, "image");
                updateConfig("imageModel", value);
                if (channelId) updateConfig("imageChannelId", channelId);
                (Object.entries(defaults) as [keyof AiConfig, AiConfig[keyof AiConfig]][]).forEach(([key, val]) => updateConfig(key, val));
            }}
            className="canvas-compact-control !h-11 !rounded-md"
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
        <div className="flex min-h-[420px] flex-col overflow-hidden rounded-md border border-zinc-200/80 bg-card dark:border-zinc-800/80 lg:min-h-0">
            <div className="flex h-14 shrink-0 items-center border-b border-zinc-200/70 px-5 dark:border-zinc-800/70">
                <h1 className="text-base font-semibold tracking-tight text-zinc-950 dark:text-zinc-100">生图工作台</h1>
            </div>
            <div className="flex min-h-0 flex-1 flex-col gap-4 overflow-y-auto px-5 py-4 [&>*]:shrink-0">
                {modelBar}
                <div className="space-y-2">
                    {uploadZone}
                    {references.length || uploadingCount ? <ReferenceStrip references={references} onRemoveReference={onRemoveReference} uploadingCount={uploadingCount} /> : null}
                </div>
                <div className="space-y-2.5">
                    <WorkbenchPromptInput
                        value={prompt}
                        onChange={onPromptChange}
                        placeholder="描述画面主体、风格、构图、光线和用途"
                        onOpenPromptLibrary={onOpenPromptLibrary}
                        onOpenAssetPicker={onOpenAssetPicker}
                    />
                    <ImagePromptSettings config={config} model={model} updateConfig={updateConfig} />
                </div>
            </div>
            <div className="shrink-0 space-y-3 border-t border-zinc-200/70 bg-zinc-50/60 p-4 dark:border-zinc-800/70 dark:bg-zinc-900/20">
                {optionsBar}
                <Button type="primary" size="large" block icon={<Sparkles className="size-4" />} disabled={!canGenerate} onClick={onGenerate} className="!h-11 !rounded-md !shadow-none">
                    {pendingCount ? `继续提交（${pendingCount} 个生成中）` : generateLabel}
                </Button>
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
            className={`hover-scrollbar hover-scrollbar-hint flex w-full min-w-0 max-w-full gap-2 overflow-x-scroll overflow-y-hidden rounded-md border border-dashed border-zinc-300 p-2 overscroll-x-contain dark:border-zinc-700 ${compact ? "min-h-14" : "min-h-24 pb-3"} ${className}`}
            onWheel={(event) => {
                if (event.currentTarget.scrollWidth <= event.currentTarget.clientWidth) return;
                event.preventDefault();
                event.currentTarget.scrollLeft += event.deltaY;
            }}
        >
            {references.map((item) => (
                <div key={item.id} className={`${compact ? "size-12" : "size-20"} group relative shrink-0 overflow-hidden rounded-md border border-zinc-200 dark:border-zinc-800`}>
                    <ResolvedReferenceImage
                        reference={item}
                        className="size-full object-cover cursor-pointer"
                        style={{ width: "100%", height: "100%", objectFit: "cover" }}
                        preview={{ mask: "点击预览" }}
                    />
                    <button type="button" className="absolute right-1 top-1 hidden z-10 size-6 items-center justify-center rounded bg-black/60 text-white group-hover:flex" onClick={() => onRemoveReference(item.id)} aria-label="移除参考图">
                        <Trash2 className="size-3.5" />
                    </button>
                </div>
            ))}
            {Array.from({ length: uploadingCount }).map((_, i) => (
                <div key={`loading-${i}`} className={`${compact ? "size-12" : "size-20"} shrink-0 flex items-center justify-center rounded-md border border-zinc-200 dark:border-zinc-800 bg-zinc-100/50 dark:bg-zinc-900/50`}>
                    <LoaderCircle className="size-5 animate-spin text-zinc-400" />
                </div>
            ))}
            {!references.length && !uploadingCount ? <div className="flex min-w-full items-center justify-center text-sm text-zinc-500">暂无参考图</div> : null}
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
