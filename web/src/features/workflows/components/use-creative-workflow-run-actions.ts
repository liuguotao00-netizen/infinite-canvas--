"use client";

import { nanoid } from "nanoid";

import { LOGIN_REQUIRED_MESSAGE } from "@/shared/auth/auth-gate";
import type { AiConfig } from "@/shared/lib/model-config-pure";
import { requestImageQuestion } from "@/shared/api/image";
import { createCanvasImageTask } from "@/shared/runtime-bridge";
import { ensureWorkflowCategory, saveWorkflowHistoryLog } from "@/shared/lib/workflow-history";
import { buildImageHistoryLog, type ImageHistoryLog } from "@/shared/lib/workflow-workspace";
import { buildRunConfig, buildSeriesPromptDraftRequest, parseSeriesPromptDrafts, resolveWorkflowRuntime, type CreativeWorkflow, type SeriesPromptDraft, type WorkflowGenerationConfig } from "@/shared/lib/workflow-model";
import type { ReferenceImage } from "@/shared/types/image";
import type { CreativeWorkflowActionContext } from "./creative-workflow-context";

/**
 * 工作流运行与多图提示词队列操作：负责提交图片任务、任务记录落库、系列草稿编辑与批量调度。
 */
export function useCreativeWorkflowRunActions(ctx: CreativeWorkflowActionContext) {
    const { message, token, effectiveConfig, isAiConfigReady, openConfigDialog, runningWorkflow, inputValues, workflowReferences, setWorkflowTasks, seriesDrafts, setSeriesDrafts, setSeriesDraftLoading, seriesBatchAppend, setSeriesBatchAppend, renderedPrompt, activeSeriesDrafts, onGenerationLogSaved, onWorkflowTaskStarted, onWorkflowTaskFailure } = ctx;
    const runWorkflow = async () => {
        if (!runningWorkflow) return;
        const missing = runningWorkflow.variables.find((item) => item.required && !String(inputValues[item.key] || "").trim());
        if (missing) {
            message.error(`请填写 ${missing.label}`);
            return;
        }
        if (runningWorkflow.mode === "multi_image_series") {
            await generateSeriesPromptDrafts();
            return;
        }
        void startWorkflowImageTask(runningWorkflow, renderedPrompt, { ...inputValues }, [...workflowReferences]);
    };

    const generateSeriesPromptDrafts = async () => {
        if (!runningWorkflow) return;
        const promptModel = runningWorkflow.seriesConfig.promptModel || effectiveConfig.textModel || effectiveConfig.model;
        const promptChannelId = runningWorkflow.seriesConfig.promptChannelId || effectiveConfig.textChannelId;
        const systemPrompt = effectiveConfig.systemPrompts.workflow || effectiveConfig.systemPrompt;
        const textConfig = { ...effectiveConfig, model: promptModel, textModel: promptModel, textChannelId: promptChannelId, activeChannelId: promptChannelId, systemPrompt, systemPrompts: { ...effectiveConfig.systemPrompts, text: systemPrompt } };
        if (!isAiConfigReady(textConfig, promptModel)) {
            message.warning("请先完成文本模型配置");
            openConfigDialog(true);
            return;
        }
        setSeriesDraftLoading(true);
        try {
            const count = Math.max(1, Math.min(20, Number(runningWorkflow.seriesConfig.targetCount) || Number(runningWorkflow.config.count) || 4));
            const answer = await requestImageQuestion(textConfig, [{ role: "user", content: buildSeriesPromptDraftRequest(runningWorkflow, renderedPrompt, count, inputValues) }], () => {});
            const drafts = parseSeriesPromptDrafts(answer, count, renderedPrompt);
            setSeriesDrafts(drafts);
            message.success("多图提示词已生成，请审核后生成图片");
            if (runningWorkflow.seriesConfig.reviewRequired === false) {
                window.setTimeout(() => {
                    drafts.forEach((draft, index) => void runSeriesDraft(draft, index));
                }, 0);
            }
        } catch (error) {
            message.error(error instanceof Error ? error.message : "多图提示词生成失败");
        } finally {
            setSeriesDraftLoading(false);
        }
    };

    const updateSeriesDraft = (id: string, patch: Partial<SeriesPromptDraft>) => {
        setSeriesDrafts((value) => value.map((item) => (item.id === id ? { ...item, ...patch } : item)));
    };

    const moveSeriesDraft = (id: string, direction: -1 | 1) => {
        setSeriesDrafts((value) => {
            const index = value.findIndex((item) => item.id === id);
            const target = index + direction;
            if (index < 0 || target < 0 || target >= value.length) return value;
            const next = [...value];
            [next[index], next[target]] = [next[target], next[index]];
            return next;
        });
    };

    const deleteSeriesDraft = (id: string) => {
        setSeriesDrafts((value) => value.filter((item) => item.id !== id));
    };

    const applySeriesBatchAppend = () => {
        const text = seriesBatchAppend.trim();
        if (!text) {
            message.warning("请输入要追加的批量要求");
            return;
        }
        setSeriesDrafts((value) => value.map((item) => ({ ...item, prompt: `${item.prompt.trim()}\n${text}`.trim(), status: item.status === "success" ? "draft" : item.status })));
        setSeriesBatchAppend("");
    };

    const runSeriesDraft = (draft: SeriesPromptDraft, index: number) => {
        if (!runningWorkflow || draft.status === "running" || !draft.prompt.trim()) return Promise.resolve();
        updateSeriesDraft(draft.id, { status: "running", error: undefined });
        return startWorkflowImageTask(runningWorkflow, draft.prompt.trim(), { ...inputValues }, [...workflowReferences], 1, draft.id, draft.title || `第 ${index + 1} 张`, index + 1);
    };

    const runAllSeriesDrafts = async () => {
        if (!runningWorkflow) return;
        const drafts = activeSeriesDrafts.filter((item) => item.prompt.trim() && item.status !== "running");
        if (!drafts.length) {
            message.warning("没有可生成的提示词");
            return;
        }
        const concurrency = Math.max(1, Math.min(6, Number(runningWorkflow.seriesConfig.concurrency) || 3));
        for (let index = 0; index < drafts.length; index += concurrency) {
            const batch = drafts.slice(index, index + concurrency);
            await Promise.all(batch.map((draft) => runSeriesDraft(draft, Math.max(0, seriesDrafts.findIndex((item) => item.id === draft.id)))));
        }
    };

    const startWorkflowImageTask = (workflow: CreativeWorkflow, promptSnapshot: string, inputSnapshot: Record<string, string>, referencesSnapshot: ReferenceImage[], countOverride?: number, seriesDraftId?: string, seriesTitle?: string, seriesIndex?: number) => {
        const runtime = resolveWorkflowRuntime(workflow, effectiveConfig);
        const model = runtime.model;
        const runConfig = buildRunConfig(effectiveConfig, workflow.config, runtime);
        if (!isAiConfigReady(runConfig, model)) {
            message.warning("请先完成 API 配置");
            openConfigDialog(true);
            return;
        }

        const startedAt = Date.now();
        const count = Math.max(1, Math.min(10, countOverride || Number(runConfig.count) || 1));
        const taskId = nanoid();
        const taskConfig = { ...workflow.config, model, imageModel: model, imageChannelId: runtime.channelId, count: String(count) };
        onWorkflowTaskStarted?.({
            taskId,
            workflowId: workflow.id,
            workflowName: workflow.name,
            prompt: promptSnapshot,
            inputs: inputSnapshot,
            references: referencesSnapshot,
            model,
            config: taskConfig,
            count,
            startedAt,
        });
        setWorkflowTasks((value) => [
            {
                id: taskId,
                status: "running",
                workflowId: workflow.id,
                workflowName: workflow.name,
                prompt: promptSnapshot,
                inputs: inputSnapshot,
                references: referencesSnapshot,
                model,
                config: taskConfig,
                count,
                startedAt,
                images: [],
                seriesTitle,
                seriesIndex,
            },
            ...value,
        ]);
        message.success(seriesTitle ? `${seriesTitle} 已开始生成` : "工作流任务已开始");
        if (!token) {
            message.error(LOGIN_REQUIRED_MESSAGE);
            return;
        }
        return createWorkflowImageTasks({ taskId, workflow, prompt: promptSnapshot, inputSnapshot, references: referencesSnapshot, runConfig, taskConfig, model, count, startedAt, seriesDraftId, seriesTitle, seriesIndex });
    };

    const saveWorkflowTaskLog = async (log: ImageHistoryLog) => {
        await saveWorkflowHistoryLog(log);
    };

    const createWorkflowImageTasks = async ({
        taskId,
        workflow,
        prompt,
        inputSnapshot,
        references,
        runConfig,
        taskConfig,
        model,
        count,
        startedAt,
        seriesDraftId,
        seriesTitle,
        seriesIndex,
    }: {
        taskId: string;
        workflow: CreativeWorkflow;
        prompt: string;
        inputSnapshot: Record<string, string>;
        references: ReferenceImage[];
        runConfig: AiConfig;
        taskConfig: WorkflowGenerationConfig;
        model: string;
        count: number;
        startedAt: number;
        seriesDraftId?: string;
        seriesTitle?: string;
        seriesIndex?: number;
    }) => {
        const category = await ensureWorkflowCategory(workflow.name);
        const taskLogs = Array.from({ length: count }, (_, index) => {
            const id = nanoid();
            const clientTaskId = `client_workflow_image_task_${taskId}_${index}`;
            return buildImageHistoryLog({
                id,
                workflow,
                prompt,
                config: { ...taskConfig, activeChannelId: runConfig.activeChannelId },
                model,
                images: [],
                durationMs: 0,
                inputs: inputSnapshot,
                references,
                categoryIds: category ? [category.id] : [],
                seriesTitle,
                seriesIndex,
                status: "生成中",
                task: { id: clientTaskId, status: "queued", progress: 0, source: "workflow", sourceId: id, createdAt: startedAt.toString() },
            });
        });
        const settled = await Promise.allSettled(
            taskLogs.map(async (log, index) => {
                try {
                    const task = await createCanvasImageTask({ ...runConfig, seedIndex: index, seedCount: count, count: "1" }, prompt, references, { source: "workflow", sourceId: log.id, clientTaskId: log.task?.id || `${taskId}:${index}` });
                    await saveWorkflowTaskLog({ ...log, task, lastPolledAt: Date.now() });
                } catch (error) {
                    const messageText = error instanceof Error ? error.message : "工作流图片任务创建失败";
                    await saveWorkflowTaskLog({ ...log, status: "失败", durationMs: Date.now() - startedAt, failCount: 1, errors: [messageText], lastPolledAt: Date.now() });
                    throw error;
                }
            }),
        );
        onGenerationLogSaved?.();
        const createdCount = settled.filter((item) => item.status === "fulfilled").length;
        if (!createdCount) {
            const messageText = "工作流图片任务创建失败";
            if (seriesDraftId) updateSeriesDraft(seriesDraftId, { status: "failed", error: messageText });
            setWorkflowTasks((value) => value.map((task) => (task.id === taskId ? { ...task, status: "failed", endedAt: Date.now(), durationMs: Date.now() - startedAt, error: messageText } : task)));
            onWorkflowTaskFailure?.({ taskId, error: messageText, durationMs: Date.now() - startedAt, endedAt: Date.now() });
            message.error(messageText);
            return;
        }
        message.success(`已创建 ${createdCount} 个工作流图片任务`);
    };

    return {
        runWorkflow, generateSeriesPromptDrafts, updateSeriesDraft, moveSeriesDraft,
        deleteSeriesDraft, applySeriesBatchAppend, runSeriesDraft, runAllSeriesDrafts,
        startWorkflowImageTask, saveWorkflowTaskLog, createWorkflowImageTasks,
    };
}
