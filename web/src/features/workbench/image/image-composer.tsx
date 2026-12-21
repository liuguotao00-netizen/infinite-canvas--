"use client";

import { BookOpen, FolderPlus, LoaderCircle, Sparkles, Trash2 } from "lucide-react";
import { type CSSProperties } from "react";
import { Button, Image, Input } from "antd";
import { CompactOptionBar } from "@/shared/components/workbench/compact-option-select";
import { ImageCompactOptions } from "@/shared/components/workbench/image-compact-options";
import { MediaUploadZone, type MediaUploadCount } from "@/shared/components/workbench/media-upload-zone";
import { ModelPicker } from "@/shared/components/workbench/model-picker";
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
        <div className="rounded-xl border border-zinc-200 bg-background p-1 dark:border-zinc-800">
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
                className="canvas-compact-control !h-10 !rounded-lg"
                showSelectedPrice={false}
                onMissingConfig={() => openConfigDialog(false)}
                fullWidth
            />
        </div>
    );

    const optionsBar = (
        <CompactOptionBar columns={4}>
            <ImageCompactOptions config={config} model={model} updateConfig={updateConfig} maxCount={10} />
        </CompactOptionBar>
    );

    const uploadZone = (
        <MediaUploadZone onUpload={onUploadReferences} onOpenAssets={onOpenAssetPicker} counts={uploadCounts} />
    );

    return (
        <div className="flex min-h-[420px] flex-col overflow-hidden rounded-lg border border-zinc-200 bg-card shadow-sm dark:border-zinc-800 lg:min-h-0">
            <div className="shrink-0 p-4 pb-3">
                <WorkbenchHeader />
            </div>
            <div className="thin-scrollbar min-h-0 flex-1 space-y-3 overflow-y-auto px-4 pb-3">
                {modelBar}
                <section className="overflow-hidden rounded-lg border border-zinc-200 bg-background dark:border-zinc-800">
                    <div className="flex items-center gap-2 px-3 py-2">
                        <span className="font-medium text-sm">参考图</span>
                        <span className="text-xs text-zinc-500">{references.length}</span>
                    </div>
                    <div className="border-t border-zinc-200 p-3 dark:border-zinc-800 space-y-2">
                        {uploadZone}
                        <ReferenceStrip references={references} onRemoveReference={onRemoveReference} uploadingCount={uploadingCount} />
                    </div>
                </section>
                <section className="overflow-hidden rounded-lg border border-zinc-200 bg-background dark:border-zinc-800">
                    <div className="px-3 py-2">
                        <span className="font-medium text-sm">提示词</span>
                    </div>
                    <div className="border-t border-zinc-200 p-3 dark:border-zinc-800 space-y-2">
                        <div className="flex flex-wrap gap-1">
                            <Button size="small" icon={<BookOpen className="size-3.5" />} onClick={onOpenPromptLibrary}>
                                提示词库
                            </Button>
                            <Button size="small" icon={<FolderPlus className="size-3.5" />} onClick={onOpenAssetPicker}>
                                我的素材
                            </Button>
                        </div>
                        <Input.TextArea value={prompt} onChange={(event) => onPromptChange(event.target.value)} rows={6} placeholder="描述画面主体、风格、构图、光线和用途" />
                    </div>
                </section>
            </div>
            <div className="shrink-0 space-y-3 border-t border-zinc-200 p-4 dark:border-zinc-800">
                <div className="rounded-2xl border border-zinc-200 bg-background p-2 dark:border-zinc-800">{optionsBar}</div>
                <Button type="primary" size="large" block icon={<Sparkles className="size-4" />} disabled={!canGenerate} onClick={onGenerate}>
                    {pendingCount ? `继续提交（${pendingCount} 个生成中）` : generateLabel}
                </Button>
            </div>
        </div>
    );
}

function WorkbenchHeader() {
    return (
        <div className="flex items-center justify-between gap-3">
            <h1 className="text-2xl font-semibold text-zinc-950 dark:text-zinc-100">生图工作台</h1>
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
            className={`hover-scrollbar hover-scrollbar-hint flex w-full min-w-0 max-w-full gap-2 overflow-x-scroll overflow-y-hidden rounded-lg border border-dashed border-zinc-300 p-2 overscroll-x-contain dark:border-zinc-700 ${compact ? "min-h-14" : "min-h-24 pb-3"} ${className}`}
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
