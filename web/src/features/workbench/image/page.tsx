

import { WandSparkles } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { App, Drawer } from "antd";

import { PromptSelectDialog } from "@/features/prompts";
import { AssetPickerModal } from "@/features/assets";
import { ImageAnnotationDialog } from "@/shared/components/workbench/image-annotation-dialog";



import { CreativeWorkflowWorkspace } from "@/features/workflows";

import { useConfigStore, useEffectiveConfig } from "@/shared/stores/use-config-store";











import { useUserStore } from "@/shared/stores/use-user-store";

import type { GenerationCategory, GenerationLog, GenerationResult } from "@/features/workbench/services/generation-history/image-workbench-types";
import { imageUsesWorkflowProvider, readStoredCategories, readStoredLogs } from "@/features/workbench/services/generation-history/image-history";
import { WorkbenchPanel } from "./image-composer";
import { ResultsPanel } from "./image-gallery";

import { clampWorkflowButtonPosition, defaultWorkflowButtonPosition } from "./workbench-layout";
import { useImageWorkbenchLayout } from "./use-image-workbench-layout";
import { useImageCategories } from "./use-image-categories";
import { useImageReferenceInputs } from "./use-image-reference-inputs";
import { useImageHistoryActions } from "./use-image-history-actions";
import { useImageGenerationActions, type AnnotationEditTarget } from "./use-image-generation-actions";
import { useImageWorkflowEvents } from "./use-image-workflow-events";

export default function ImagePage() {
    const { message, modal } = App.useApp();
    const fileInputRef = useRef<HTMLInputElement>(null);
    const config = useConfigStore((state) => state.config);
    const effectiveConfig = useEffectiveConfig();
    const updateConfig = useConfigStore((state) => state.updateConfig);
    const isAiConfigReady = useConfigStore((state) => state.isAiConfigReady);
    const openConfigDialog = useConfigStore((state) => state.openConfigDialog);
    const token = useUserStore((state) => state.user?.id ?? "");
    const userId = useUserStore((state) => state.user?.id || "");
    const isUserReady = useUserStore((state) => state.isReady);
    const [prompt, setPrompt] = useState("");
    const [results, setResults] = useState<GenerationResult[]>([]);
    const [logs, setLogs] = useState<GenerationLog[]>([]);
    const { resultViewMode, setResultViewMode, workflowButtonRef, workflowButtonPosition, handleWorkflowButtonPointerDown, handleWorkflowButtonPointerMove, handleWorkflowButtonPointerUp, wasWorkflowButtonDragged, clearWorkflowButtonDrag } = useImageWorkbenchLayout();
    const [activeResultCategoryId, setActiveResultCategoryId] = useState<string | null>(null);
    const [promptDialogOpen, setPromptDialogOpen] = useState(false);
    const [assetPickerOpen, setAssetPickerOpen] = useState(false);
    const [annotationEditTarget, setAnnotationEditTarget] = useState<AnnotationEditTarget | null>(null);
    const [workflowDrawerOpen, setWorkflowDrawerOpen] = useState(false);
    const [selectedLogIds, setSelectedLogIds] = useState<string[]>([]);
    const [previewLog, setPreviewLog] = useState<GenerationLog | null>(null);
    const effectiveConfigRef = useRef(effectiveConfig);
    const [categories, setCategories] = useState<GenerationCategory[]>([]);
    const { references, setReferences, uploadingCount, addReferences, removeReference, addResultToReferences, insertPickedAsset } = useImageReferenceInputs({
        message,
        logs,
        results,
        setPrompt,
        setAssetPickerOpen,
    });
    const pendingCount = results.filter((item) => item.status === "pending").length;
    const { now, setNow, saveLog, refreshLogs, persistImageHistory, deleteSelectedLogs, deleteLog } = useImageHistoryActions({
        effectiveConfigRef,
        token,
        userId,
        isUserReady,
        pendingCount,
        logs,
        setLogs,
        setResults,
        setReferences,
        categories,
        setCategories,
        selectedLogIds,
        previewLog,
        setPreviewLog,
        setSelectedLogIds,
        message,
        modal,
    });
    const { refreshCategories, createCategory, renameCategory, deleteCategory, updateLogCategories, toggleLogCategory } = useImageCategories({
        logs,
        setLogs,
        categories,
        setCategories,
        message,
        modal,
        persistHistory: persistImageHistory,
    });

    const model = effectiveConfig.imageModel || effectiveConfig.model;
    const canGenerate = Boolean(prompt.trim() || imageUsesWorkflowProvider(effectiveConfig, model));
    const generationCount = Math.max(1, Math.min(10, Number(config.count) || 1));
    

    useEffect(() => {
        void refreshCategories().catch((error) => message.error(error instanceof Error ? error.message : "读取分类失败"));
    }, []);

    useEffect(() => {
        effectiveConfigRef.current = effectiveConfig;
    }, [effectiveConfig]);

    const { generate, retryLog, openAnnotationEdit, submitAnnotationEdit, loadAnnotationImageSource, downloadImage, saveResultToAssets, createSession, previewGenerationLog, copyPrompt, retryResult } = useImageGenerationActions({
        message, effectiveConfig, effectiveConfigRef, config, model, prompt, references, token, generationCount, isAiConfigReady, openConfigDialog, updateConfig, activeResultCategoryId, annotationEditTarget, setPrompt, setReferences, logs, results, setResults, setNow, setSelectedLogIds, setPreviewLog, setAnnotationEditTarget, saveLog,
    });
    const { handleWorkflowTaskStarted, handleWorkflowTaskSuccess, handleWorkflowTaskFailure } = useImageWorkflowEvents({ effectiveConfig, setResultViewMode, setActiveResultCategoryId, setResults, setNow, refreshLogs, refreshCategories });


    return (
        <div className="flex h-full flex-col overflow-hidden bg-background text-foreground">
            <main className="grid min-h-0 flex-1 grid-cols-1 gap-5 overflow-y-auto p-4 sm:p-5 lg:grid-cols-[440px_minmax(0,1fr)] lg:overflow-hidden xl:grid-cols-[480px_minmax(0,1fr)]">
                <WorkbenchPanel
                    prompt={prompt}
                    references={references}
                    config={effectiveConfig}
                    model={model}
                    canGenerate={canGenerate}
                    pendingCount={pendingCount}
                    updateConfig={updateConfig}
                    openConfigDialog={openConfigDialog}
                    onPromptChange={setPrompt}
                    onOpenPromptLibrary={() => setPromptDialogOpen(true)}
                    onOpenAssetPicker={() => setAssetPickerOpen(true)}
                    onUploadReferences={() => fileInputRef.current?.click()}
                    onRemoveReference={(id) => void removeReference(id)}
                    onGenerate={() => void generate()}
                    uploadingCount={uploadingCount}
                />
                <ResultsPanel
                    results={results}
                    logs={logs}
                    categories={categories}
                    resultViewMode={resultViewMode}
                    activeCategoryId={activeResultCategoryId}
                    pendingCount={pendingCount}
                    now={now}
                    selectedLogIds={selectedLogIds}
                    activeLogId={previewLog?.id}
                    onSelectedLogIdsChange={setSelectedLogIds}
                    onCreateSession={createSession}
                    onResultViewModeChange={setResultViewMode}
                    onActiveCategoryChange={setActiveResultCategoryId}
                    onCreateCategory={createCategory}
                    onRenameCategory={(category, name) => void renameCategory(category, name)}
                    onDeleteCategory={deleteCategory}
                    onToggleLogCategory={(log, categoryId) => void toggleLogCategory(log, categoryId)}
                    onClearLogCategories={(log) => void updateLogCategories(log, [])}
                    onDeleteSelected={() => void deleteSelectedLogs()}
                    onDeleteLog={deleteLog}
                    onPreviewLog={(log) => void previewGenerationLog(log)}
                    onRetryLog={(log) => void retryLog(log)}
                    onCopyPrompt={copyPrompt}
                    onEdit={addResultToReferences}
                    onAnnotationEdit={openAnnotationEdit}
                    onDownload={downloadImage}
                    onSaveAsset={saveResultToAssets}
                    onRetry={retryResult}
                />
            </main>
            <button
                ref={workflowButtonRef}
                type="button"
                className="fixed z-50 inline-flex touch-none select-none items-center gap-1.5 rounded-full border border-zinc-200 bg-background/95 px-3.5 py-2 text-xs font-medium text-foreground shadow-lg backdrop-blur transition hover:bg-zinc-100 dark:border-zinc-700 dark:hover:bg-zinc-900"
                style={{
                    left: (typeof window === "undefined" ? defaultWorkflowButtonPosition() : clampWorkflowButtonPosition(workflowButtonPosition.x || workflowButtonPosition.y ? workflowButtonPosition : defaultWorkflowButtonPosition())).x,
                    top: (typeof window === "undefined" ? defaultWorkflowButtonPosition() : clampWorkflowButtonPosition(workflowButtonPosition.x || workflowButtonPosition.y ? workflowButtonPosition : defaultWorkflowButtonPosition())).y,
                }}
                onPointerDown={handleWorkflowButtonPointerDown}
                onPointerMove={handleWorkflowButtonPointerMove}
                onPointerUp={handleWorkflowButtonPointerUp}
                onClick={() => {
                    if (wasWorkflowButtonDragged()) {
                        clearWorkflowButtonDrag();
                        return;
                    }
                    clearWorkflowButtonDrag();
                    setWorkflowDrawerOpen(true);
                }}
            >
                <WandSparkles className="size-3.5 text-zinc-500 dark:text-zinc-400" />
                工作流
            </button>
            <Drawer title="我的工作流" placement="right" size="min(1120px, 92vw)" open={workflowDrawerOpen} onClose={() => setWorkflowDrawerOpen(false)} styles={{ body: { padding: 0 } }} destroyOnHidden={false}>
                <CreativeWorkflowWorkspace
                    embedded
                    hideTaskList
                    catalogScope="personal"
                    onWorkflowTaskStarted={handleWorkflowTaskStarted}
                    onWorkflowTaskSuccess={handleWorkflowTaskSuccess}
                    onWorkflowTaskFailure={handleWorkflowTaskFailure}
                    onGenerationLogSaved={() => {
                        void (async () => {
                            const nextCategories = await readStoredCategories();
                            const nextLogs = await readStoredLogs();
                            setCategories(nextCategories);
                            setLogs(nextLogs);
                            await persistImageHistory(nextLogs, nextCategories);
                        })();
                    }}
                />
            </Drawer>
            <input
                ref={fileInputRef}
                type="file"
                accept="image/*"
                multiple
                className="hidden"
                onChange={(event) => {
                    void addReferences(event.target.files).catch((error) => message.error(error instanceof Error ? error.message : "上传参考图失败"));
                    event.target.value = "";
                }}
            />
            <PromptSelectDialog open={promptDialogOpen} onOpenChange={setPromptDialogOpen} onSelect={setPrompt} />
            <AssetPickerModal open={assetPickerOpen} defaultTab="my-assets" onInsert={(payload) => void insertPickedAsset(payload)} onClose={() => setAssetPickerOpen(false)} />
            {annotationEditTarget ? (
                <ImageAnnotationDialog
                    open={annotationEditTarget.open}
                    mode="annotationEdit"
                    sourceUrl={annotationEditTarget.image.dataUrl}
                    storageKey={annotationEditTarget.image.storageKey}
                    resetKey={`${annotationEditTarget.image.id}:${annotationEditTarget.image.storageKey || annotationEditTarget.image.dataUrl}`}
                    config={{
                        ...effectiveConfig,
                        quality: annotationEditTarget.quality,
                        size: annotationEditTarget.size,
                        ...(annotationEditTarget.imageResolution !== undefined
                            ? { imageResolution: annotationEditTarget.imageResolution }
                            : {}),
                        ...(annotationEditTarget.imageParameters !== undefined
                            ? { imageParameters: annotationEditTarget.imageParameters }
                            : {}),
                    }}
                    initialModel={annotationEditTarget.model}
                    initialChannelId={annotationEditTarget.channelId}
                    loadImageSource={loadAnnotationImageSource}
                    onMissingConfig={() => openConfigDialog(true)}
                    onClose={() => setAnnotationEditTarget((value) => (value ? { ...value, open: false } : value))}
                    onSubmitAnnotationEdit={(payload) => submitAnnotationEdit(payload)}
                />
            ) : null}
        </div>
    );
}