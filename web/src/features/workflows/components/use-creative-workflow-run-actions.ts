import { useEffect, useRef } from "react";
import { nanoid } from "nanoid";

import { LOGIN_REQUIRED_MESSAGE } from "@/shared/auth/auth-gate";
import { isWorkflowProviderProtocol, workflowProviderFromProtocol } from "@/shared/lib/model-channel";
import { catalogModelCostFor, catalogModelProtocol, channelIdForActiveModel, type AiConfig } from "@/shared/lib/model-config-pure";
import { isAbortError } from "@/shared/lib/abort-error";
import { buildWorkflowFieldValuesPayload, getCustomExposedWorkflowFields } from "@/shared/lib/workflow-fields";
import { requestImageQuestion, type CanvasImageTask } from "@/shared/api/image";
import { submitWorkflowTask, workflowMediaSource } from "@/shared/api/workflow-generation";
import { imageToDataUrl } from "@/shared/media/image-storage";
import { createCanvasImageTask } from "@/shared/runtime-bridge";
import { ensureWorkflowCategory, saveWorkflowHistoryLog } from "@/features/workflows/lib/workflow-history";
import { buildImageHistoryLog, type ImageHistoryLog } from "@/features/workflows/lib/workflow-workspace";
import { buildRunConfig, buildSeriesPromptDraftRequest, parseSeriesPromptDrafts, resolveWorkflowRuntime, type CreativeWorkflow, type SeriesPromptDraft, type WorkflowGenerationConfig } from "@/features/workflows/lib/workflow-model";
import type { ReferenceImage } from "@/shared/types/image";
import type { CreativeWorkflowActionContext } from "./creative-workflow-context";

/**
 * 工作流运行与多图提示词队列操作：负责提交图片任务、任务记录落库、系列草稿编辑与批量调度。
 * 通过同步 runningRef 重入锁与卸载 AbortController，彻底杜绝快速双击重复建单扣费与卸载后继续建单。
 */
export function useCreativeWorkflowRunActions(ctx: CreativeWorkflowActionContext) {
    const { message, token, effectiveConfig, isAiConfigReady, openConfigDialog, runningWorkflow, inputValues, workflowReferences, setWorkflowTasks, seriesDrafts, setSeriesDrafts, setSeriesDraftLoading, seriesBatchAppend, setSeriesBatchAppend, renderedPrompt, activeSeriesDrafts, onGenerationLogSaved, onWorkflowTaskStarted, onWorkflowTaskFailure } = ctx;

    // 同步防连点重入锁（普通提交 / 多图提示词生成）、批量提交锁、逐条草稿提交锁。
    const runningRef = useRef(false);
    const runningBatchRef = useRef(false);
    const runningDraftIdsRef = useRef(new Set<string>());
    const mountedRef = useRef(true);
    const abortControllerRef = useRef<AbortController | null>(null);
    const autoRunTimersRef = useRef(new Set<number>());

    if (!abortControllerRef.current) {
        abortControllerRef.current = new AbortController();
    }

    useEffect(() => {
        mountedRef.current = true;
        if (!abortControllerRef.current || abortControllerRef.current.signal.aborted) {
            abortControllerRef.current = new AbortController();
        }
        const timers = autoRunTimersRef.current;
        return () => {
            mountedRef.current = false;
            abortControllerRef.current?.abort();
            timers.forEach((timerId) => window.clearTimeout(timerId));
            timers.clear();
        };
    }, []);

    const currentAbortSignal = () => {
        if (!abortControllerRef.current) {
            abortControllerRef.current = new AbortController();
        }
        return abortControllerRef.current.signal;
    };

    const isAborted = (signal?: AbortSignal) => Boolean(signal?.aborted || !mountedRef.current);

    const runWorkflow = async () => {
        if (!runningWorkflow || runningRef.current) return;
        const missing = runningWorkflow.variables.find((item) => item.required && !String(inputValues[item.key] || "").trim());
        if (missing) {
            message.error(`请填写 ${missing.label}`);
            return;
        }
        runningRef.current = true;
        try {
            if (runningWorkflow.mode === "multi_image_series") {
                await executeGenerateSeriesPromptDrafts();
                return;
            }
            await startWorkflowImageTask(runningWorkflow, renderedPrompt, { ...inputValues }, [...workflowReferences]);
        } finally {
            runningRef.current = false;
        }
    };

    const executeGenerateSeriesPromptDrafts = async () => {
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
        const signal = currentAbortSignal();
        setSeriesDraftLoading(true);
        try {
            const count = Math.max(1, Math.min(20, Number(runningWorkflow.seriesConfig.targetCount) || Number(runningWorkflow.config.count) || 4));
            const answer = await requestImageQuestion(
                textConfig,
                [{ role: "user", content: buildSeriesPromptDraftRequest(runningWorkflow, renderedPrompt, count, inputValues) }],
                () => {},
                signal,
            );
            if (isAborted(signal)) return;
            const drafts = parseSeriesPromptDrafts(answer, count, renderedPrompt);
            setSeriesDrafts(drafts);
            message.success("多图提示词已生成，请审核后生成图片");
            if (runningWorkflow.seriesConfig.reviewRequired === false) {
                const timerId = window.setTimeout(() => {
                    autoRunTimersRef.current.delete(timerId);
                    if (isAborted(signal)) return;
                    drafts.forEach((draft, index) => void runSeriesDraft(draft, index));
                }, 0);
                autoRunTimersRef.current.add(timerId);
            }
        } catch (error) {
            if (isAborted(signal) || isAbortError(error)) return;
            message.error(error instanceof Error ? error.message : "多图提示词生成失败");
        } finally {
            if (!isAborted(signal)) setSeriesDraftLoading(false);
        }
    };

    const generateSeriesPromptDrafts = async () => {
        if (!runningWorkflow || runningRef.current) return;
        runningRef.current = true;
        try {
            await executeGenerateSeriesPromptDrafts();
        } finally {
            runningRef.current = false;
        }
    };

    const updateSeriesDraft = (id: string, patch: Partial<SeriesPromptDraft>) => {
        if (!mountedRef.current) return;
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

    const runSeriesDraft = async (draft: SeriesPromptDraft, index: number) => {
        if (!runningWorkflow || draft.status === "running" || !draft.prompt.trim()) return;
        if (runningDraftIdsRef.current.has(draft.id)) return;
        const signal = currentAbortSignal();
        if (isAborted(signal)) return;
        runningDraftIdsRef.current.add(draft.id);
        try {
            updateSeriesDraft(draft.id, { status: "running", error: undefined });
            await startWorkflowImageTask(
                runningWorkflow,
                draft.prompt.trim(),
                { ...inputValues },
                [...workflowReferences],
                1,
                draft.id,
                draft.title || `第 ${index + 1} 张`,
                index + 1,
            );
        } finally {
            runningDraftIdsRef.current.delete(draft.id);
        }
    };

    const runAllSeriesDrafts = async () => {
        if (!runningWorkflow || runningBatchRef.current) return;
        const signal = currentAbortSignal();
        if (isAborted(signal)) return;
        const drafts = activeSeriesDrafts.filter((item) => item.prompt.trim() && item.status !== "running" && !runningDraftIdsRef.current.has(item.id));
        if (!drafts.length) {
            message.warning("没有可生成的提示词");
            return;
        }
        runningBatchRef.current = true;
        try {
            const concurrency = Math.max(1, Math.min(6, Number(runningWorkflow.seriesConfig.concurrency) || 3));
            for (let index = 0; index < drafts.length; index += concurrency) {
                if (isAborted(signal)) return;
                const batch = drafts.slice(index, index + concurrency);
                await Promise.all(batch.map((draft) => runSeriesDraft(draft, Math.max(0, seriesDrafts.findIndex((item) => item.id === draft.id)))));
            }
        } finally {
            runningBatchRef.current = false;
        }
    };

    const startWorkflowImageTask = (workflow: CreativeWorkflow, promptSnapshot: string, inputSnapshot: Record<string, string>, referencesSnapshot: ReferenceImage[], countOverride?: number, seriesDraftId?: string, seriesTitle?: string, seriesIndex?: number) => {
        const signal = currentAbortSignal();
        if (isAborted(signal)) return Promise.resolve();
        const runtime = resolveWorkflowRuntime(workflow, effectiveConfig);
        const model = runtime.model;
        const runConfig = buildRunConfig(effectiveConfig, workflow.config, runtime);
        if (!isAiConfigReady(runConfig, model)) {
            message.warning("请先完成 API 配置");
            openConfigDialog(true);
            return Promise.resolve();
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
            return Promise.resolve();
        }
        return createWorkflowImageTasks({ taskId, workflow, prompt: promptSnapshot, inputSnapshot, references: referencesSnapshot, runConfig, taskConfig, model, count, startedAt, seriesDraftId, seriesTitle, seriesIndex, signal });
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
        signal,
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
        signal?: AbortSignal;
    }) => {
        const activeSignal = signal ?? currentAbortSignal();
        const category = await ensureWorkflowCategory(workflow.name);
        if (isAborted(activeSignal)) return;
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
        const channelId = runConfig.imageChannelId || channelIdForActiveModel(runConfig);
        const protocol = catalogModelProtocol(runConfig, model, channelId);
        const usesWorkflowProtocol = isWorkflowProviderProtocol(protocol);
        const settled = await Promise.allSettled(
            taskLogs.map(async (log, index) => {
                if (isAborted(activeSignal)) return;
                try {
                    let task: CanvasImageTask;
                    if (usesWorkflowProtocol) {
                        const provider = workflowProviderFromProtocol(protocol);
                        const mediaProvider = provider === "comfyui" || provider === "runninghub" ? provider : undefined;
                        const customFields = getCustomExposedWorkflowFields(
                            catalogModelCostFor(runConfig, model, channelId)?.capabilityConfig,
                        );
                        const fieldValues = buildWorkflowFieldValuesPayload(customFields, runConfig.workflowFieldValues);
                        const referenceImages = await Promise.all(
                            references.map(async (image) => workflowMediaSource(await imageToDataUrl(image), mediaProvider)),
                        );
                        if (isAborted(activeSignal)) return;
                        const created = await submitWorkflowTask(
                            {
                                channelId,
                                modelKey: model,
                                config: runConfig,
                                surface: "workbench",
                                expectedCapability: "image",
                                prompt,
                                systemPrompt: runConfig.systemPrompt,
                                fieldValues,
                                referenceImages,
                                size: runConfig.size,
                                quality: runConfig.quality,
                                count: 1,
                                source: "workflow",
                                sourceId: log.id,
                                clientTaskId: log.task?.id || `${taskId}:${index}`,
                            },
                            activeSignal,
                        );
                        task = {
                            id: created.id,
                            status: created.status,
                            progress: created.progress,
                            source: "workflow",
                            sourceId: log.id,
                        };
                    } else {
                        task = await createCanvasImageTask(
                            { ...runConfig, seedIndex: index, seedCount: count, count: "1" },
                            prompt,
                            references,
                            { source: "workflow", sourceId: log.id, clientTaskId: log.task?.id || `${taskId}:${index}`, signal: activeSignal },
                        );
                    }
                    await saveWorkflowTaskLog({
                        ...log,
                        ...(usesWorkflowProtocol ? { taskBackend: "workflow" as const } : {}),
                        task,
                        lastPolledAt: Date.now(),
                    });
                } catch (error) {
                    if (isAborted(activeSignal) || isAbortError(error)) throw error;
                    const messageText = error instanceof Error ? error.message : "工作流图片任务创建失败";
                    await saveWorkflowTaskLog({ ...log, status: "失败", durationMs: Date.now() - startedAt, failCount: 1, errors: [messageText], lastPolledAt: Date.now() });
                    throw error;
                }
            }),
        );
        if (isAborted(activeSignal)) return;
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
