"use client";

import { useEffect, useState } from "react";
import { Button, Empty, Input, Modal, Tag, Typography } from "antd";
import type { WorkflowAgentDraftSummary } from "@/shared/api/user-config";
import { Copy, Layers3, Play, Sparkles, Trash2 } from "lucide-react";

import { ModelPicker } from "@/shared/components/workbench/model-picker";
import { ResourceImage } from "@/shared/components/media/resource-media";
import { resolveWorkflowRuntime } from "@/shared/lib/workflow-model";
import { InfoPill, SeriesPromptDraftCard, WorkflowVariableInput } from "./creative-workflow-cards";
import type { CreativeWorkflowActionContext } from "./creative-workflow-context";
import type { useCreativeWorkflowLibraryActions } from "./use-creative-workflow-library-actions";
import type { useCreativeWorkflowRunActions } from "./use-creative-workflow-run-actions";

type WorkflowWorkspace = CreativeWorkflowActionContext & ReturnType<typeof useCreativeWorkflowLibraryActions> & ReturnType<typeof useCreativeWorkflowRunActions>;

/**
 * 工作流运行弹窗与 AI 创建工作流弹窗。
 * 所有状态与操作通过 workspace 上下文传入，保持主工作区组件聚焦于列表编排。
 */
export function CreativeWorkflowModals({ workspace }: { workspace: WorkflowWorkspace }) {
    const ctx = workspace;
    const { effectiveConfig, openConfigDialog, runningWorkflow, inputValues, setInputValues, workflowReferences, workflowReferenceInputRef, setWorkflowAssetPickerOpen, seriesDrafts, seriesDraftLoading, seriesBatchAppend, setSeriesBatchAppend, agentOpen, setAgentOpen, agentPrompt, setAgentPrompt, setAgentTextModel, setAgentTextChannelId, agentLoading, agentDraft, agentWarnings, agentReferences, agentReferenceInputRef, setAgentAssetPickerOpen, renderedPrompt, activeSeriesDrafts, agentModel, agentChannelId, agentModelInfo, closeRunner, addWorkflowReferences, removeWorkflowReference, addAgentReferences, removeAgentReference, runWorkflowAgent, applyAgentDraft, restoreAgentDraft, refreshRecentAgentDrafts, runWorkflow, generateSeriesPromptDrafts, updateSeriesDraft, moveSeriesDraft, deleteSeriesDraft, applySeriesBatchAppend, runSeriesDraft, runAllSeriesDrafts } = ctx;
    const [recentDrafts, setRecentDrafts] = useState<WorkflowAgentDraftSummary[]>([]);
    useEffect(() => {
        if (!agentOpen) return;
        void refreshRecentAgentDrafts().then(setRecentDrafts);
        // 仅在弹窗打开时拉取，避免回调身份变化造成重复请求。
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [agentOpen]);
    return (
        <>
            <Modal title="AI 创建工作流" open={agentOpen} width={980} onCancel={() => setAgentOpen(false)} footer={null} destroyOnHidden>
                <div className="grid gap-4 lg:grid-cols-[minmax(0,1fr)_360px]">
                    <div className="space-y-3">
                        <div className="flex items-center justify-between gap-3">
                            <div className="text-sm font-medium">描述你要沉淀的创作流程</div>
                            <div className="flex min-w-0 items-center gap-2">
                                <div className="hidden min-w-[220px] max-w-[360px] sm:block">
                                    <ModelPicker
                                        config={effectiveConfig}
                                        fullWidth
                                        capability="text"
                                        value={agentModel}
                                        channelId={agentChannelId}
                                        placeholder="选择 Agent 文本模型"
                                        onChange={(model, channelId) => {
                                            setAgentTextModel(model);
                                            setAgentTextChannelId(channelId || "");
                                        }}
                                        onMissingConfig={() => openConfigDialog(true)}
                                    />
                                </div>
                                <div className="hidden min-w-0 max-w-[220px] truncate rounded-md border border-zinc-300 px-2 py-1 text-xs text-zinc-600 dark:border-zinc-700 dark:text-zinc-300 lg:block" title={`${agentModelInfo.channelName} · ${agentModelInfo.modelName}`}>
                                    {agentModelInfo.channelName}
                                </div>
                            </div>
                        </div>
                        <div className="sm:hidden">
                            <ModelPicker
                                config={effectiveConfig}
                                fullWidth
                                capability="text"
                                value={agentModel}
                                channelId={agentChannelId}
                                placeholder="选择 Agent 文本模型"
                                onChange={(model, channelId) => {
                                    setAgentTextModel(model);
                                    setAgentTextChannelId(channelId || "");
                                }}
                                onMissingConfig={() => openConfigDialog(true)}
                            />
                        </div>
                        <Input.TextArea value={agentPrompt} autoSize={{ minRows: 14, maxRows: 22 }} placeholder="例如：创建一个电商海报工作流，只需要输入产品名称、核心卖点、活动信息，固定商业摄影质感和营销文案结构。" onChange={(event) => setAgentPrompt(event.target.value)} />
                        <div className="rounded-lg border border-zinc-200 p-3 dark:border-zinc-800">
                            <div className="flex items-center justify-between gap-3">
                                <div>
                                    <div className="text-sm font-medium">参考图</div>
                                    <div className="mt-1 text-xs text-zinc-500">可上传样例图，作为创建工作流的视觉参考。</div>
                                </div>
                                <div className="flex gap-2">
                                    <Button size="small" onClick={() => setAgentAssetPickerOpen(true)}>
                                        我的素材
                                    </Button>
                                    <Button size="small" onClick={() => agentReferenceInputRef.current?.click()}>
                                        上传
                                    </Button>
                                </div>
                            </div>
                            <input
                                ref={agentReferenceInputRef}
                                type="file"
                                accept="image/*"
                                multiple
                                className="hidden"
                                onChange={(event) => {
                                    const input = event.currentTarget;
                                    void addAgentReferences(input.files).finally(() => {
                                        input.value = "";
                                    });
                                }}
                            />
                            {agentReferences.length ? (
                                <div className="mt-3 grid grid-cols-5 gap-2">
                                    {agentReferences.map((image) => (
                                        <div key={image.id} className="group relative overflow-hidden rounded-md border border-zinc-200 dark:border-zinc-800">
                                                <ResourceImage storageKey={image.storageKey} src={image.dataUrl} alt={image.name} className="aspect-square w-full object-cover" />
                                            <button
                                                type="button"
                                                className="absolute right-1 top-1 grid size-6 place-items-center rounded bg-black/65 text-white opacity-0 transition group-hover:opacity-100"
                                                onClick={() => void removeAgentReference(image.id)}
                                                aria-label="删除参考图"
                                            >
                                                <Trash2 className="size-3.5" />
                                            </button>
                                        </div>
                                    ))}
                                </div>
                            ) : null}
                        </div>
                        <Button block type="primary" loading={agentLoading} icon={<Sparkles className="size-4" />} onClick={() => void runWorkflowAgent()}>
                            生成工作流草稿
                        </Button>
                    </div>
                    <aside className="space-y-3 rounded-lg border border-zinc-200 p-3 dark:border-zinc-800">
                        <div className="text-sm font-medium">最近草稿</div>
                        {recentDrafts.length ? (
                            <div className="space-y-1">
                                {recentDrafts.map((item) => (
                                    <button key={item.draftId} type="button" className="block w-full truncate rounded px-2 py-1 text-left text-xs hover:bg-zinc-100 dark:hover:bg-zinc-800" onClick={() => void restoreAgentDraft(item.draftId)}>
                                        {item.status === "processing" ? "生成中" : "可取回"} · {item.prompt || item.draftId}
                                        {item.expiresAt ? ` · 至 ${new Date(item.expiresAt).toLocaleString()}` : ""}
                                    </button>
                                ))}
                            </div>
                        ) : (
                            <div className="text-xs text-zinc-500">暂无 24 小时内可取回的草稿</div>
                        )}
                        <div className="text-sm font-medium">草稿预览</div>
                        {agentDraft ? (
                            <>
                                <div>
                                    <div className="text-base font-semibold">{agentDraft.name}</div>
                                    <div className="mt-1 flex flex-wrap gap-1">
                                        <Tag className="m-0">{agentDraft.category || "未分类"}</Tag>
                                        <Tag className="m-0">{agentDraft.variables.length} 个变量</Tag>
                                        <Tag className="m-0">个人</Tag>
                                    </div>
                                </div>
                                <p className="text-sm text-zinc-500 dark:text-zinc-400">{agentDraft.description || "暂无描述"}</p>
                                <div className="max-h-60 overflow-y-auto rounded-md bg-zinc-100 p-3 text-xs dark:bg-zinc-950">
                                    <div className="whitespace-pre-wrap">{agentDraft.config.promptTemplate}</div>
                                </div>
                                {agentWarnings.length ? (
                                    <div className="space-y-1 text-xs text-amber-600 dark:text-amber-300">
                                        {agentWarnings.map((item) => (
                                            <div key={item}>{item}</div>
                                        ))}
                                    </div>
                                ) : null}
                                <Button block type="primary" onClick={applyAgentDraft}>
                                    应用到编辑器
                                </Button>
                            </>
                        ) : (
                            <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description="生成后在这里预览草稿" />
                        )}
                    </aside>
                </div>
            </Modal>
            <Modal title={runningWorkflow?.name || "运行工作流"} open={Boolean(runningWorkflow)} width={980} onCancel={closeRunner} footer={null} destroyOnHidden>
                {runningWorkflow ? (
                    <div className="grid gap-4 lg:grid-cols-[360px_minmax(0,1fr)]">
                        <div className="space-y-3">
                            <div className="rounded-lg border border-zinc-200 p-3 dark:border-zinc-800">
                                <div className="text-sm font-medium">变量输入</div>
                                <div className="mt-3 space-y-3">
                                    {runningWorkflow.variables.map((variable) => (
                                        <WorkflowVariableInput key={variable.id} variable={variable} value={inputValues[variable.key] || ""} onChange={(value) => setInputValues((current) => ({ ...current, [variable.key]: value }))} />
                                    ))}
                                    {!runningWorkflow.variables.length ? <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description="此工作流没有变量" /> : null}
                                </div>
                            </div>
                            <div className="rounded-lg border border-zinc-200 p-3 dark:border-zinc-800">
                                <div className="flex items-center justify-between gap-3">
                                    <div className="text-sm font-medium">参考图</div>
                                    <div className="flex gap-2">
                                        <Button size="small" onClick={() => setWorkflowAssetPickerOpen(true)}>
                                            我的素材
                                        </Button>
                                        <Button size="small" onClick={() => workflowReferenceInputRef.current?.click()}>
                                            上传
                                        </Button>
                                    </div>
                                </div>
                                <input
                                    ref={workflowReferenceInputRef}
                                    type="file"
                                    accept="image/*"
                                    multiple
                                    className="hidden"
                                    onChange={(event) => {
                                        const input = event.currentTarget;
                                        void addWorkflowReferences(input.files).finally(() => {
                                            input.value = "";
                                        });
                                    }}
                                />
                                {workflowReferences.length ? (
                                    <div className="mt-3 grid grid-cols-4 gap-2">
                                        {workflowReferences.map((image) => (
                                            <div key={image.id} className="group relative overflow-hidden rounded-md border border-zinc-200 dark:border-zinc-800">
                                                <ResourceImage storageKey={image.storageKey} src={image.dataUrl} alt={image.name} className="aspect-square w-full object-cover" />
                                                <button
                                                    type="button"
                                                    className="absolute right-1 top-1 grid size-6 place-items-center rounded bg-black/65 text-white opacity-0 transition group-hover:opacity-100"
                                                    onClick={() => void removeWorkflowReference(image.id)}
                                                    aria-label="删除参考图"
                                                >
                                                    <Trash2 className="size-3.5" />
                                                </button>
                                            </div>
                                        ))}
                                    </div>
                                ) : (
                                    <div className="mt-3 rounded-md border border-dashed border-zinc-300 py-5 text-center text-xs text-zinc-500 dark:border-zinc-800">未添加参考图</div>
                                )}
                            </div>
                            <Button block type="primary" size="large" loading={seriesDraftLoading} icon={runningWorkflow.mode === "multi_image_series" ? <Layers3 className="size-4" /> : <Play className="size-4" />} onClick={() => void runWorkflow()}>
                                {runningWorkflow.mode === "multi_image_series" ? "生成提示词" : "启动任务"}
                            </Button>
                        </div>
                        <div className="space-y-3">
                            <div className="rounded-lg border border-zinc-200 p-3 dark:border-zinc-800">
                                <div className="mb-2 flex items-center justify-between">
                                    <span className="text-sm font-medium">生成提示词预览</span>
                                    <Button size="small" icon={<Copy className="size-3.5" />} onClick={() => void navigator.clipboard.writeText(renderedPrompt)}>
                                        复制
                                    </Button>
                                </div>
                                <Typography.Paragraph className="!mb-0 max-h-72 overflow-y-auto whitespace-pre-wrap rounded-md bg-zinc-100 p-3 text-sm dark:bg-zinc-950">{renderedPrompt || "填写变量后会在这里预览最终提示词"}</Typography.Paragraph>
                            </div>
                            <div className="grid grid-cols-2 gap-2 text-xs text-zinc-500 dark:text-zinc-400">
                                <InfoPill label="模型" value={resolveWorkflowRuntime(runningWorkflow, effectiveConfig).model} />
                                <InfoPill label="尺寸" value={runningWorkflow.config.size || effectiveConfig.size} />
                                <InfoPill label={runningWorkflow.mode === "multi_image_series" ? "草稿数量" : "数量"} value={`${runningWorkflow.mode === "multi_image_series" ? runningWorkflow.seriesConfig.targetCount || "4" : runningWorkflow.config.count || "1"} 张`} />
                            </div>
                            {runningWorkflow.mode === "multi_image_series" ? (
                                <div className="rounded-lg border border-zinc-200 p-3 dark:border-zinc-800">
                                    <div className="mb-3 flex flex-wrap items-center justify-between gap-2">
                                        <div className="flex items-center gap-2 text-sm font-medium">
                                            <Layers3 className="size-4" />
                                            多图提示词
                                            <Tag className="m-0">{seriesDrafts.length} 条</Tag>
                                        </div>
                                        <div className="flex gap-2">
                                            <Button size="small" loading={seriesDraftLoading} onClick={() => void generateSeriesPromptDrafts()}>
                                                重新生成
                                            </Button>
                                            <Button size="small" type="primary" disabled={!activeSeriesDrafts.length} onClick={() => void runAllSeriesDrafts()}>
                                                全部生成
                                            </Button>
                                        </div>
                                    </div>
                                    {seriesDrafts.length ? (
                                        <>
                                            <div className="mb-3 flex gap-2">
                                                <Input value={seriesBatchAppend} placeholder="批量追加要求，例如：统一使用同一套品牌色和字体风格" onChange={(event) => setSeriesBatchAppend(event.target.value)} />
                                                <Button onClick={applySeriesBatchAppend}>批量追加</Button>
                                            </div>
                                            <div className="max-h-[420px] space-y-2 overflow-y-auto pr-1">
                                                {seriesDrafts.map((draft, index) => (
                                                    <SeriesPromptDraftCard
                                                        key={draft.id}
                                                        draft={draft}
                                                        index={index}
                                                        isFirst={index === 0}
                                                        isLast={index === seriesDrafts.length - 1}
                                                        onChange={(patch) => updateSeriesDraft(draft.id, patch)}
                                                        onGenerate={() => void runSeriesDraft(draft, index)}
                                                        onCopy={() => void navigator.clipboard.writeText(draft.prompt)}
                                                        onMoveUp={() => moveSeriesDraft(draft.id, -1)}
                                                        onMoveDown={() => moveSeriesDraft(draft.id, 1)}
                                                        onDelete={() => deleteSeriesDraft(draft.id)}
                                                    />
                                                ))}
                                            </div>
                                        </>
                                    ) : (
                                        <div className="rounded-md border border-dashed border-zinc-300 py-10 text-center text-sm text-zinc-500 dark:border-zinc-800">点击“生成提示词”后在这里审核每张图的提示词</div>
                                    )}
                                </div>
                            ) : null}
                        </div>
                    </div>
                ) : null}
            </Modal>

        </>
    );
}
