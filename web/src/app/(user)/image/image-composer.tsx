"use client";

import { BookOpen, ClipboardPaste, FolderPlus, LoaderCircle, PanelBottom, PanelLeft, Sparkles, SlidersHorizontal, Trash2, Upload } from "lucide-react";
import { useMemo, useState, type CSSProperties } from "react";
import { Button, Image, Input, Segmented, Tag } from "antd";
import { ImageSettingsPanel, imageQualityLabel, imageSizeLabel } from "@/components/image-settings-panel";
import { ResourceImage } from "@/components/resource-media";
import { useResourceAccessUrl } from "@/hooks/use-resource-access-url";
import { coalesceImageSettingsChange } from "@/components/image-profile-controls";
import { preservedImageSettingsView } from "@/lib/image-config-preserve";
import { ModelPicker } from "@/components/model-picker";
import { canvasThemes } from "@/lib/canvas-theme";
import { CreditSymbol } from "@/constant/credits";
import { billingQuoteLabel, useBillingQuote } from "@/hooks/use-billing-quote";
import { applyModelSelection, modelRequestOptions } from "@/lib/model-selection";
import { channelIdForActiveModel, type AiConfig } from "@/stores/use-config-store";
import { useThemeStore } from "@/stores/use-theme-store";
import type { ReferenceImage } from "@/types/image";
import type { UpdateAiConfig, WorkbenchLayout } from "@/services/generation-history/image-workbench-types";
import { imageUsesWorkflowProvider } from "@/services/generation-history/image-history";

export function WorkbenchPanel({
    layout,
    currentLayout,
    prompt,
    references,
    config,
    model,
    canGenerate,
    pendingCount,
    updateConfig,
    openConfigDialog,
    onLayoutChange,
    onPromptChange,
    onOpenPromptLibrary,
    onOpenAssetPicker,
    onPastePrompt,
    onClearPrompt,
    onPasteReferences,
    onUploadReferences,
    onRemoveReference,
    onGenerate,
    uploadingCount,
}: {
    layout: WorkbenchLayout;
    currentLayout: WorkbenchLayout;
    prompt: string;
    references: ReferenceImage[];
    config: AiConfig;
    model: string;
    canGenerate: boolean;
    pendingCount: number;
    updateConfig: UpdateAiConfig;
    openConfigDialog: (shouldPromptContinue?: boolean) => void;
    onLayoutChange: (layout: WorkbenchLayout) => void;
    onPromptChange: (value: string) => void;
    onOpenPromptLibrary: () => void;
    onOpenAssetPicker: () => void;
    onPastePrompt: () => void;
    onClearPrompt: () => void;
    onPasteReferences: () => void;
    onUploadReferences: () => void;
    onRemoveReference: (id: string) => void;
    onGenerate: () => void;
    uploadingCount: number;
}) {
    const [bottomSettingsCollapsed, setBottomSettingsCollapsed] = useState(true);
    const handleImageSettingsChange = useMemo(() => coalesceImageSettingsChange((key, value) => updateConfig(key, value)), [updateConfig]);
    const theme = canvasThemes[useThemeStore((state) => state.theme)];
    const workflowModel = imageUsesWorkflowProvider(config, model);
    const generationCount = Math.max(1, Math.min(10, Number(config.count) || 1));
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

    if (layout === "bottom") {
        return (
            <div className="pointer-events-none fixed inset-x-0 bottom-5 z-40 flex justify-center px-5 sm:bottom-7 sm:px-10 lg:px-16">
                <div className="pointer-events-auto w-full max-w-5xl rounded-[24px] bg-white/65 p-4 shadow-[0_32px_100px_rgba(15,23,42,.22),0_10px_34px_rgba(15,23,42,.10)] ring-1 ring-white/50 backdrop-blur-2xl dark:bg-zinc-950/60 dark:ring-white/10 dark:shadow-[0_34px_110px_rgba(0,0,0,.58)]">
                    <div className="flex flex-col gap-3">
                        <div className="grid gap-2 lg:grid-cols-[minmax(0,1fr)_auto] lg:items-start">
                            <Input.TextArea
                                value={prompt}
                                onChange={(event) => onPromptChange(event.target.value)}
                                placeholder="描述你想生成的图片，可输入 @ 来指定参考图..."
                                autoSize={{ minRows: 2, maxRows: 4 }}
                                className="rounded-2xl"
                                onPressEnter={(event) => {
                                    if (!event.shiftKey && canGenerate) onGenerate();
                                }}
                            />
                            <div className="flex shrink-0 flex-wrap items-center justify-end gap-2">
                                <Button title="清空输入" icon={<Trash2 className="size-4" />} onClick={onClearPrompt} />
                                <Button title="提示词库" icon={<BookOpen className="size-4" />} onClick={onOpenPromptLibrary} />
                                <Button title="我的素材" icon={<FolderPlus className="size-4" />} onClick={onOpenAssetPicker} />
                                <Button
                                    title="参数配置"
                                    className={`lg:hidden ${!bottomSettingsCollapsed ? "!bg-sky-500/10 !text-sky-500 !border-sky-500/30" : ""}`}
                                    icon={<SlidersHorizontal className="size-4" />}
                                    onClick={() => setBottomSettingsCollapsed(!bottomSettingsCollapsed)}
                                />
                                <Button title="切换到侧边工作台" icon={<PanelLeft className="size-4" />} onClick={() => onLayoutChange("side")} />
                                <Button type="primary" className="h-9 rounded-xl lg:!hidden font-medium px-4" icon={<Sparkles className="size-4" />} disabled={!canGenerate} onClick={onGenerate}>
                                    {generateLabel}
                                </Button>
                            </div>
                        </div>
                        <div className={`grid grid-cols-2 gap-2 sm:grid-cols-3 lg:grid-cols-[1.3fr_1.1fr_0.9fr_0.9fr_0.9fr_0.85fr_0.8fr_0.8fr_auto_auto] ${bottomSettingsCollapsed ? "hidden lg:grid" : "grid"}`}>
                            <label className="grid gap-1 text-xs text-zinc-500 dark:text-zinc-400">
                                模型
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
                                    className="canvas-compact-control !h-11 !rounded-xl"
                                    showSelectedPrice={false}
                                    onMissingConfig={() => openConfigDialog(false)}
                                    fullWidth
                                />
                            </label>
                            <label className="grid gap-1 text-xs text-zinc-500 dark:text-zinc-400">
                                接口模式
                                <div className="flex h-11 items-center rounded-xl border border-zinc-200 bg-background px-2.5 dark:border-zinc-800">
                                    <Segmented
                                        size="small"
                                        className="canvas-config-mode !rounded-md !p-0.5 w-full"
                                        value={config.apiMode}
                                        onChange={(value) => updateConfig("apiMode", value as "images" | "responses" | "chat")}
                                        options={[
                                            { value: "images", label: "images" },
                                            { value: "responses", label: "responses" },
                                            { value: "chat", label: "chat" },
                                        ]}
                                    />
                                </div>
                            </label>
                            <div className="col-span-full">
                                <ImageSettingsPanel
                                    config={config}
                                    onConfigChange={handleImageSettingsChange}
                                    onImageParametersChange={(value) => updateConfig("imageParameters", value)}
                                    theme={theme}
                                    showTitle={false}
                                    className="space-y-3"
                                    maxCount={10}
                                />
                            </div>
                            <ReferenceQuickActions references={references} onUploadReferences={onUploadReferences} />
                            <Button type="primary" className="h-11 min-w-28 rounded-xl hidden lg:inline-flex" icon={<Sparkles className="size-4" />} disabled={!canGenerate} onClick={onGenerate}>
                                {generateLabel}
                            </Button>
                        </div>
                        {references.length || uploadingCount > 0 ? <ReferenceStrip className="mt-3" references={references} compact onRemoveReference={onRemoveReference} uploadingCount={uploadingCount} /> : null}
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
                <section className="overflow-hidden rounded-lg border border-zinc-200 bg-background dark:border-zinc-800">
                    <div className="px-3 py-2">
                        <span className="font-medium text-sm">提示词</span>
                    </div>
                    <div className="border-t border-zinc-200 p-3 dark:border-zinc-800 space-y-2">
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
                            <Button size="small" icon={<FolderPlus className="size-3.5" />} onClick={onOpenAssetPicker}>
                                我的素材
                            </Button>
                        </div>
                        <Input.TextArea value={prompt} onChange={(event) => onPromptChange(event.target.value)} rows={6} placeholder="描述画面主体、风格、构图、光线和用途" />
                    </div>
                </section>

                <section className="overflow-hidden rounded-lg border border-zinc-200 bg-background dark:border-zinc-800">
                    <div className="flex items-center gap-2 px-3 py-2">
                        <span className="font-medium text-sm">参考图</span>
                        <Tag className="m-0 text-xs">{references.length}</Tag>
                    </div>
                    <div className="border-t border-zinc-200 p-3 dark:border-zinc-800 space-y-2">
                        <div className="flex flex-wrap gap-1">
                            <Button size="small" icon={<ClipboardPaste className="size-3.5" />} onClick={onPasteReferences}>
                                剪切板
                            </Button>
                            <Button size="small" icon={<Upload className="size-3.5" />} onClick={onUploadReferences}>
                                上传
                            </Button>
                            <Button size="small" icon={<FolderPlus className="size-3.5" />} onClick={onOpenAssetPicker}>
                                从素材库选择
                            </Button>
                        </div>
                        <ReferenceStrip references={references} onRemoveReference={onRemoveReference} uploadingCount={uploadingCount} />
                    </div>
                </section>

                <div className="space-y-3">
                    <GenerationSettings config={config} model={model} updateConfig={updateConfig} openConfigDialog={openConfigDialog} />
                </div>
            </div>
            <div className="shrink-0 border-t border-zinc-200 p-4 dark:border-zinc-800">
                <Button type="primary" size="large" block icon={<Sparkles className="size-4" />} disabled={!canGenerate} onClick={onGenerate}>
                    {pendingCount ? `继续提交（${pendingCount} 个生成中）` : generateLabel}
                </Button>
            </div>
        </div>
    );
}

export function WorkbenchHeader({ currentLayout, onLayoutChange, compact = false }: { currentLayout: WorkbenchLayout; onLayoutChange: (layout: WorkbenchLayout) => void; compact?: boolean }) {
    return (
        <div className="flex items-center justify-between gap-3">
            <div className="min-w-0">
                <h1 className={`${compact ? "text-base" : "text-2xl"} font-semibold text-zinc-950 dark:text-zinc-100`}>生图工作台</h1>
            </div>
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

export function ReferenceStrip({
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

export function ReferenceQuickActions({ references, onUploadReferences }: { references: ReferenceImage[]; onUploadReferences: () => void }) {
    return (
        <div className="flex h-11 items-center gap-1 rounded-xl border border-zinc-200 bg-background px-2 dark:border-zinc-800">
            {references[0] ? <ResourceImage storageKey={references[0].storageKey} src={references[0].dataUrl || ""} alt={references[0].name} className="size-7 rounded object-cover" /> : null}
            {references.length ? <span className="min-w-7 text-xs text-zinc-500">{references.length} 张</span> : null}
            <Button size="small" type="text" icon={<Upload className="size-3.5" />} onClick={onUploadReferences} />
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

export function settingsSummary(config: AiConfig, model: string) {    const view = preservedImageSettingsView({ ...config, model, imageModel: model });
    const current = view?.current;
    return [
        model,
        imageSizeLabel(current?.size || config.size || "auto"),
        imageQualityLabel(current?.quality || config.quality || "auto"),
        `${current?.count || config.count || "1"} 张`,
        config.apiMode !== "chat" && config.streamImages ? `流式 ${config.streamPartialImages || "1"}` : "非流式",
    ].join(" · ");
}

export function GenerationSettings({ config, model, updateConfig, openConfigDialog }: { config: AiConfig; model: string; updateConfig: UpdateAiConfig; openConfigDialog: (shouldPromptContinue?: boolean) => void }) {
    const theme = canvasThemes[useThemeStore((state) => state.theme)];
    const handleImageSettingsChange = useMemo(() => coalesceImageSettingsChange((key, value) => updateConfig(key, value)), [updateConfig]);

    return (
        <div className="space-y-3">
            <section className="overflow-hidden rounded-lg border border-zinc-200 bg-background dark:border-zinc-800">
                <div className="px-3 py-2">
                    <span className="font-medium text-sm">模型</span>
                </div>
                <div className="border-t border-zinc-200 p-3 dark:border-zinc-800 space-y-2">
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
                        fullWidth
                        showSelectedPrice={false}
                        onMissingConfig={() => openConfigDialog(false)}
                    />
                    <div className="flex items-center justify-between gap-3 pt-1">
                        <div className="text-xs opacity-75">接口模式</div>
                        <Segmented
                            size="small"
                            className="canvas-config-mode !rounded-md !p-0.5"
                            value={config.apiMode}
                            onChange={(value) => updateConfig("apiMode", value as "images" | "responses" | "chat")}
                            options={[
                                { value: "images", label: "images" },
                                { value: "responses", label: "responses" },
                                { value: "chat", label: "chat" },
                            ]}
                        />
                    </div>
                </div>
            </section>
            <ImageSettingsPanel config={config} onConfigChange={handleImageSettingsChange} onImageParametersChange={(value) => updateConfig("imageParameters", value)} theme={theme} showTitle={false} className="space-y-3" maxCount={10} />
        </div>
    );
}
