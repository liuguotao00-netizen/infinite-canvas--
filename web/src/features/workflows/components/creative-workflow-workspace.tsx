
import { App, Button, Empty, Input, Select, Tag } from "antd";
import { Bot, Copy, Download, Layers3, LoaderCircle, Plus, Sparkles } from "lucide-react";

import { useEffect, useMemo, useRef, useState } from "react";


import { saveSeriesPromptDrafts } from "@/features/workflows/lib/workflow-history";
import { type WorkflowExternalTaskFailure, type WorkflowExternalTaskStart, type WorkflowExternalTaskSuccess, type WorkflowRunResult, type WorkflowTask } from "@/features/workflows/lib/workflow-workspace";



import { AssetPickerModal } from "@/features/assets";
import { LOGIN_REQUIRED_MESSAGE } from "@/shared/auth/auth-gate";
import { canvasThemes } from "@/shared/lib/canvas-theme";
import { formatBytes, formatDuration } from "@/shared/lib/image-utils";


import { type WorkflowCatalog, type WorkflowCatalogScope, workflowCatalogLabels } from "@/shared/lib/workflow-catalog";
import { cn } from "@/shared/lib/utils";


import { downloadGeneratedImage } from "@/shared/media/image-storage";

import { useConfigStore, useEffectiveConfig } from "@/shared/stores/use-config-store";
import { useThemeStore } from "@/shared/stores/use-theme-store";
import { useUserStore } from "@/shared/stores/use-user-store";
import type { ReferenceImage } from "@/shared/types/image";
import { createBlankWorkflow, describeModelSelection, renderWorkflowPrompt, type CreativeWorkflow, type SeriesPromptDraft, type WorkflowMode, type WorkflowVariableType } from "@/features/workflows/lib/workflow-model";
export { createBlankWorkflow, type CreativeWorkflow } from "@/features/workflows/lib/workflow-model";

export type { WorkflowExternalTaskFailure, WorkflowExternalTaskStart, WorkflowExternalTaskSuccess } from "@/features/workflows/lib/workflow-workspace";
import { WorkflowCard, WorkflowEditorModal, WorkflowResultImage, WorkflowTaskCard } from "./creative-workflow-cards";
import { CreativeWorkflowModals } from "./creative-workflow-modals";
import { useCreativeWorkflowLibraryActions } from "./use-creative-workflow-library-actions";
import { useCreativeWorkflowRunActions } from "./use-creative-workflow-run-actions";



const variableTypeOptions: Array<{ value: WorkflowVariableType; label: string }> = [
    { value: "text", label: "短文本" },
    { value: "textarea", label: "长文本" },
    { value: "number", label: "数字" },
    { value: "select", label: "选项" },
    { value: "boolean", label: "开关" },
];

const workflowModeOptions: Array<{ value: WorkflowMode; label: string }> = [
    { value: "single_image", label: "单图生成" },
    { value: "multi_image_series", label: "多图生成" },
];

export function CreativeWorkflowWorkspace({
    embedded = false,
    hideTaskList = false,
    inspirationLayout = false,
    searchQuery,
    catalogScope,
    defaultCatalog = "official",
    onGenerationLogSaved,
    onWorkflowTaskStarted,
    onWorkflowTaskSuccess,
    onWorkflowTaskFailure,
}: {
    embedded?: boolean;
    hideTaskList?: boolean;
    inspirationLayout?: boolean;
    searchQuery?: string;
    catalogScope: WorkflowCatalogScope;
    defaultCatalog?: WorkflowCatalog;
    onGenerationLogSaved?: () => void;
    onWorkflowTaskStarted?: (task: WorkflowExternalTaskStart) => void;
    onWorkflowTaskSuccess?: (task: WorkflowExternalTaskSuccess) => void;
    onWorkflowTaskFailure?: (task: WorkflowExternalTaskFailure) => void;
}) {
    const { message, modal } = App.useApp();
    const theme = canvasThemes[useThemeStore((state) => state.theme)];
    const effectiveConfig = useEffectiveConfig();
    const isAiConfigReady = useConfigStore((state) => state.isAiConfigReady);
    const openConfigDialog = useConfigStore((state) => state.openConfigDialog);
    const token = useUserStore((state) => state.user?.id ?? "");
    const isUserReady = useUserStore((state) => state.isReady);
    const [workflows, setWorkflows] = useState<CreativeWorkflow[]>([]);
    const [editingWorkflow, setEditingWorkflow] = useState<CreativeWorkflow | null>(null);
    const [runningWorkflow, setRunningWorkflow] = useState<CreativeWorkflow | null>(null);
    const [inputValues, setInputValues] = useState<Record<string, string>>({});
    const [workflowReferences, setWorkflowReferences] = useState<ReferenceImage[]>([]);
    const workflowReferenceInputRef = useRef<HTMLInputElement>(null);
    const [workflowAssetPickerOpen, setWorkflowAssetPickerOpen] = useState(false);
    const [runResults, setRunResults] = useState<WorkflowRunResult[]>([]);
    const [workflowTasks, setWorkflowTasks] = useState<WorkflowTask[]>([]);
    const [seriesDrafts, setSeriesDrafts] = useState<SeriesPromptDraft[]>([]);
    const [seriesDraftLoading, setSeriesDraftLoading] = useState(false);
    const [seriesBatchAppend, setSeriesBatchAppend] = useState("");
    const [now, setNow] = useState(Date.now());
    const [query, setQuery] = useState("");
    const [workflowCategory, setWorkflowCategory] = useState("all");
    const [catalogTab, setCatalogTab] = useState<WorkflowCatalog>(catalogScope === "personal" ? "personal" : defaultCatalog);
    const [catalogLoading, setCatalogLoading] = useState(false);
    const [agentOpen, setAgentOpen] = useState(false);
    const [agentPrompt, setAgentPrompt] = useState("");
    const [agentTextModel, setAgentTextModel] = useState("");
    const [agentTextChannelId, setAgentTextChannelId] = useState("");
    const [agentLoading, setAgentLoading] = useState(false);
    const [agentDraft, setAgentDraft] = useState<CreativeWorkflow | null>(null);
    const [agentWarnings, setAgentWarnings] = useState<string[]>([]);
    const [agentReferences, setAgentReferences] = useState<ReferenceImage[]>([]);
    const agentReferenceInputRef = useRef<HTMLInputElement>(null);
    const [agentAssetPickerOpen, setAgentAssetPickerOpen] = useState(false);
    const workflowSyncEnabledRef = useRef(false);
    const seriesDraftsLoadedRef = useRef(false);

    const filteredWorkflows = useMemo(() => {
        const text = (searchQuery !== undefined ? searchQuery : query).trim().toLowerCase();
        return workflows.filter((workflow) => {
            if (workflowCategory !== "all" && (workflow.category || "未分类") !== workflowCategory) return false;
            if (!text) return true;
            return [workflow.name, workflow.category, workflow.description].some((value) => value.toLowerCase().includes(text));
        });
    }, [query, searchQuery, workflowCategory, workflows]);

    const workflowCategories = useMemo(() => Array.from(new Set(workflows.map((workflow) => workflow.category || "未分类"))).sort((a, b) => a.localeCompare(b, "zh-CN")), [workflows]);

    const renderedPrompt = useMemo(() => (runningWorkflow ? renderWorkflowPrompt(runningWorkflow, inputValues) : ""), [inputValues, runningWorkflow]);
    const runningTaskCount = workflowTasks.filter((task) => task.status === "running").length;
    const activeSeriesDrafts = seriesDrafts.filter((item) => item.status !== "success");
    const agentModel = agentTextModel || effectiveConfig.textModel || "";
    const agentChannelId = agentTextChannelId || effectiveConfig.textChannelId;
    const agentModelInfo = useMemo(() => describeModelSelection(effectiveConfig, agentModel, agentChannelId), [agentChannelId, agentModel, effectiveConfig]);

    useEffect(() => {
        if (catalogScope === "personal") {
            if (!isUserReady) return;
            void refreshWorkflows("personal");
            return;
        }
        if (!isUserReady && catalogTab === "personal") return;
        void refreshWorkflows(catalogTab);
    }, [catalogScope, isUserReady, token, catalogTab]);

    useEffect(() => {
        if (!agentTextModel && effectiveConfig.textModel) setAgentTextModel(effectiveConfig.textModel);
        if (!agentTextChannelId && effectiveConfig.textChannelId) setAgentTextChannelId(effectiveConfig.textChannelId);
    }, [agentTextChannelId, agentTextModel, effectiveConfig.model, effectiveConfig.textChannelId, effectiveConfig.textModel]);

    useEffect(() => {
        if (!runningTaskCount) return;
        const timer = window.setInterval(() => setNow(Date.now()), 1000);
        return () => window.clearInterval(timer);
    }, [runningTaskCount]);

    useEffect(() => {
        if (!runningWorkflow || runningWorkflow.mode !== "multi_image_series" || !seriesDraftsLoadedRef.current) return;
        void saveSeriesPromptDrafts(runningWorkflow.id, seriesDrafts);
    }, [runningWorkflow?.id, runningWorkflow?.mode, seriesDrafts]);

    // 汇总页面状态上下文，供操作 Hook 与弹窗共享，避免重复传递大量参数。
    const workflowCtx = {
        message,
        modal,
        token,
        effectiveConfig,
        isAiConfigReady,
        openConfigDialog,
        workflows,
        setWorkflows,
        editingWorkflow,
        setEditingWorkflow,
        runningWorkflow,
        setRunningWorkflow,
        inputValues,
        setInputValues,
        workflowReferences,
        setWorkflowReferences,
        workflowReferenceInputRef,
        workflowAssetPickerOpen,
        setWorkflowAssetPickerOpen,
        runResults,
        setRunResults,
        workflowTasks,
        setWorkflowTasks,
        seriesDrafts,
        setSeriesDrafts,
        seriesDraftLoading,
        setSeriesDraftLoading,
        seriesBatchAppend,
        setSeriesBatchAppend,
        now,
        setNow,
        query,
        setQuery,
        workflowCategory,
        setWorkflowCategory,
        catalogTab,
        setCatalogTab,
        catalogLoading,
        setCatalogLoading,
        agentOpen,
        setAgentOpen,
        agentPrompt,
        setAgentPrompt,
        agentTextModel,
        setAgentTextModel,
        agentTextChannelId,
        setAgentTextChannelId,
        agentLoading,
        setAgentLoading,
        agentDraft,
        setAgentDraft,
        agentWarnings,
        setAgentWarnings,
        agentReferences,
        setAgentReferences,
        agentReferenceInputRef,
        agentAssetPickerOpen,
        setAgentAssetPickerOpen,
        workflowSyncEnabledRef,
        seriesDraftsLoadedRef,
        filteredWorkflows,
        workflowCategories,
        renderedPrompt,
        runningTaskCount,
        activeSeriesDrafts,
        agentModel,
        agentChannelId,
        agentModelInfo,
        catalogScope,
        embedded,
        inspirationLayout,
        hideTaskList,
        searchQuery,
        defaultCatalog,
        onGenerationLogSaved,
        onWorkflowTaskStarted,
        onWorkflowTaskSuccess,
        onWorkflowTaskFailure,
        variableTypeOptions,
        workflowModeOptions,
    };
    const libraryActions = useCreativeWorkflowLibraryActions(workflowCtx);
    const runActions = useCreativeWorkflowRunActions({ ...workflowCtx, ...libraryActions });
    const { refreshWorkflows, openRunner, insertWorkflowAsset, insertAgentAsset, saveWorkflow, duplicateWorkflow, submitWorkflowForReview, deleteWorkflow } = libraryActions;
    
    // workspace 同步暴露全部状态与操作，供弹窗子组件使用。
    const workspace = { ...workflowCtx, ...libraryActions, ...runActions };


    const isBrowseCatalog = catalogScope === "inspiration-browse";

    return (
        <main className={`${inspirationLayout ? "" : embedded ? "h-full" : "h-full overflow-y-auto bg-zinc-50 p-4 dark:bg-zinc-950"} text-zinc-950 dark:text-zinc-50`}>
            <div className={`${inspirationLayout ? "flex flex-col gap-4" : embedded ? "h-full overflow-y-auto p-4" : "mx-auto max-w-7xl"} flex flex-col gap-4`}>
                {isBrowseCatalog ? (
                    <section className="grid gap-3 text-left">
                        <div className="grid gap-2 sm:grid-cols-[56px_minmax(0,1fr)] sm:items-start">
                            <div className="pt-2 text-xs font-medium text-zinc-500 dark:text-zinc-400">分类</div>
                            <div className="flex flex-wrap gap-2">
                                <Tag.CheckableTag
                                    checked={workflowCategory === "all"}
                                    className={cn("prompt-filter-tag", workflowCategory === "all" && "is-active")}
                                    onChange={() => setWorkflowCategory("all")}
                                >
                                    全部分类
                                </Tag.CheckableTag>
                                {workflowCategories.map((category) => (
                                    <Tag.CheckableTag
                                        key={category}
                                        checked={workflowCategory === category}
                                        className={cn("prompt-filter-tag", workflowCategory === category && "is-active")}
                                        onChange={() => setWorkflowCategory(category)}
                                    >
                                        {category}
                                    </Tag.CheckableTag>
                                ))}
                            </div>
                        </div>
                        <div className="grid gap-2 sm:grid-cols-[56px_minmax(0,1fr)] sm:items-start">
                            <div className="pt-2 text-xs font-medium text-zinc-500 dark:text-zinc-400">来源</div>
                            <div className="flex flex-wrap gap-2">
                                {(
                                    [
                                        { value: "official" as const, label: workflowCatalogLabels.official },
                                        { value: "community" as const, label: workflowCatalogLabels.community },
                                    ] as const
                                ).map((item) => (
                                    <Tag.CheckableTag
                                        key={item.value}
                                        checked={catalogTab === item.value}
                                        className={cn("prompt-filter-tag", catalogTab === item.value && "is-active")}
                                        onChange={() => setCatalogTab(item.value)}
                                    >
                                        {item.label}
                                    </Tag.CheckableTag>
                                ))}
                            </div>
                        </div>
                    </section>
                ) : (
                    <section className="flex flex-wrap items-center gap-2 border-b border-zinc-200 pb-3 dark:border-zinc-800">
                        <Select
                            className="w-36"
                            value={workflowCategory}
                            options={[{ value: "all", label: "全部分类" }, ...workflowCategories.map((category) => ({ value: category, label: category }))]}
                            onChange={setWorkflowCategory}
                        />
                        <Input.Search
                            allowClear
                            placeholder="搜索我的工作流"
                            className="min-w-[12rem] flex-1 sm:max-w-xs"
                            value={query}
                            onChange={(event) => setQuery(event.target.value)}
                        />
                        <div className="flex flex-wrap gap-2 sm:ml-auto">
                            <Button icon={<Bot className="size-4" />} onClick={() => (token ? setAgentOpen(true) : message.warning(LOGIN_REQUIRED_MESSAGE))}>
                                AI 创建
                            </Button>
                            <Button icon={<Layers3 className="size-4" />} onClick={() => (token ? setEditingWorkflow(createBlankWorkflow(effectiveConfig, "multi_image_series")) : message.warning(LOGIN_REQUIRED_MESSAGE))}>
                                新建多图
                            </Button>
                            <Button type="primary" icon={<Plus className="size-4" />} onClick={() => (token ? setEditingWorkflow(createBlankWorkflow(effectiveConfig)) : message.warning(LOGIN_REQUIRED_MESSAGE))}>
                                新建工作流
                            </Button>
                        </div>
                    </section>
                )}

                <section className={`${inspirationLayout || embedded ? "grid-cols-1 md:grid-cols-2 xl:grid-cols-3" : "grid-cols-1 sm:grid-cols-2 xl:grid-cols-3"} grid gap-3`}>
                    {catalogLoading ? (
                        <div className="col-span-full flex justify-center py-16">
                            <LoaderCircle className="size-8 animate-spin text-zinc-400" />
                        </div>
                    ) : (
                        filteredWorkflows.map((workflow) => (
                            <WorkflowCard
                                key={workflow.id}
                                workflow={workflow}
                                catalogTab={catalogTab}
                                browseCatalog={isBrowseCatalog}
                                onRun={() => openRunner(workflow)}
                                onEdit={() => setEditingWorkflow(workflow)}
                                onCopy={() => void duplicateWorkflow(workflow)}
                                onDelete={() => deleteWorkflow(workflow)}
                                onSubmit={() => void submitWorkflowForReview(workflow)}
                            />
                        ))
                    )}
                    {!catalogLoading && !filteredWorkflows.length ? (
                        <div className="col-span-full rounded-lg border border-dashed border-zinc-300 bg-white/70 py-14 dark:border-zinc-800 dark:bg-zinc-900/60">
                            <Empty description="暂无工作流" />
                        </div>
                    ) : null}
                </section>

                {!hideTaskList && workflowTasks.length ? (
                    <section className="space-y-3">
                        <div className="flex flex-wrap items-center justify-between gap-2">
                            <div className="flex items-center gap-2 text-base font-semibold">
                                <LoaderCircle className={`size-4 ${runningTaskCount ? "animate-spin" : ""}`} />
                                工作流任务
                                <Tag className="m-0">{workflowTasks.length} 个</Tag>
                                {runningTaskCount ? (
                                    <Tag className="m-0" color="processing">
                                        {runningTaskCount} 运行中
                                    </Tag>
                                ) : null}
                            </div>
                            <Button size="small" onClick={() => setWorkflowTasks((value) => value.filter((task) => task.status === "running"))}>
                                清理已完成
                            </Button>
                        </div>
                        <div className="grid grid-cols-1 gap-3 lg:grid-cols-2 2xl:grid-cols-3">
                            {workflowTasks.map((task) => (
                                <WorkflowTaskCard key={task.id} task={task} now={now} onCopyPrompt={() => void navigator.clipboard.writeText(task.prompt)} onDownload={(image, index) => downloadGeneratedImage(image.imageUrl, `workflow-task-${index + 1}`, image.mimeType)} />
                            ))}
                        </div>
                    </section>
                ) : null}

                {!hideTaskList && runResults.length ? (
                    <section className="space-y-3">
                        <div className="flex items-center gap-2 text-base font-semibold">
                            <Sparkles className="size-4" />
                            最近运行结果
                            <Tag className="m-0">{runResults.length} 张</Tag>
                        </div>
                        <div className="grid grid-cols-2 gap-3 md:grid-cols-3 xl:grid-cols-5">
                            {runResults.map((result, index) => (
                                <div key={result.id} className="overflow-hidden rounded-lg border border-zinc-200 bg-white dark:border-zinc-800 dark:bg-zinc-900">
                                    <WorkflowResultImage result={result} alt={result.workflowName} className="aspect-[4/3] object-cover" />
                                    <div className="space-y-1 p-2 text-xs">
                                        <div className="line-clamp-1 font-medium">{result.workflowName}</div>
                                        <div className="flex flex-wrap gap-1 text-zinc-500">
                                            <Tag className="m-0 text-[10px]">
                                                {result.width}x{result.height}
                                            </Tag>
                                            <Tag className="m-0 text-[10px]">{formatBytes(result.bytes)}</Tag>
                                            <Tag className="m-0 text-[10px]">{formatDuration(result.durationMs)}</Tag>
                                        </div>
                                        <div className="flex justify-end gap-1">
                                            <Button size="small" icon={<Copy className="size-3.5" />} onClick={() => void navigator.clipboard.writeText(result.prompt)} />
                                            <Button size="small" icon={<Download className="size-3.5" />} onClick={() => downloadGeneratedImage(result.imageUrl, `workflow-${index + 1}`, result.mimeType)} />
                                        </div>
                                    </div>
                                </div>
                            ))}
                        </div>
                    </section>
                ) : null}
            </div>

            <WorkflowEditorModal
                open={Boolean(editingWorkflow)}
                workflow={editingWorkflow}
                modelConfig={effectiveConfig}
                theme={theme}
                onChange={setEditingWorkflow}
                onCancel={() => setEditingWorkflow(null)}
                onSave={(workflow) => void saveWorkflow(workflow)}
            />
            <CreativeWorkflowModals workspace={workspace} />
            <AssetPickerModal open={agentAssetPickerOpen} defaultTab="my-assets" onInsert={insertAgentAsset} onClose={() => setAgentAssetPickerOpen(false)} />
            <AssetPickerModal open={workflowAssetPickerOpen} defaultTab="my-assets" onInsert={insertWorkflowAsset} onClose={() => setWorkflowAssetPickerOpen(false)} />
        </main>
    );
}
