

import { useRef } from "react";
import { workbenchLogPollableStatus, workbenchLogRuntimeStatus, workbenchLogStoppedStatus } from "@/shared/lib/generation-task-status";
import { nanoid } from "nanoid";



import { LOGIN_REQUIRED_MESSAGE } from "@/shared/auth/auth-gate";
import { formatWorkbenchErrorDiagnostics } from "@/shared/lib/workbench-error";

import { boolConfig } from "@/shared/lib/seedance-video";



import { createVideoGenerationTask, type VideoResponse } from "@/shared/api/video";
import { refreshCurrentUser } from "@/shared/auth/auth-session";

import { submitWorkflowTask, workflowMediaSource } from "@/shared/api/workflow-generation";
import { workflowProviderFromProtocol } from "@/shared/lib/model-channel";



import { catalogVideoCapability, videoDraftSupportsReferenceOnly, videoSupportsDraftFinalize } from "@/shared/lib/catalog-capability";
import { catalogModelCostFor, catalogModelProtocol, channelIdForActiveModel, type AiConfig } from "@/shared/lib/model-config-pure";
import { buildWorkflowFieldValuesPayload, getCustomExposedWorkflowFields } from "@/shared/lib/workflow-fields";

import { useUserStore } from "@/shared/stores/use-user-store";
import type { ReferenceImage } from "@/shared/types/image";
import type { ReferenceAudio, ReferenceVideo } from "@/shared/types/media";
import type { GenerationLog, VideoTaskRun } from "@/features/workbench/services/generation-history/video-workbench-types";
import { buildLog, createResultFromLog, dedupeVideoLogs, logStore, readStoredLogs, serializeLog, sortVideoLogs, sortVideoResults, updateResultByLogId } from "@/features/workbench/services/generation-history/video-history";
import { buildVideoRequestSnapshot } from "@/shared/lib/video-request-snapshot";



import { errorMessage } from "@/features/workbench/lib/workbench-shared";


import type { VideoRequestSnapshot } from "@/shared/lib/video-request-snapshot";
import type { VideoPageState } from "./use-video-page-state";
import type { VideoLogActions } from "./use-video-log-actions";

type VideoGenerationInput = { state: VideoPageState; logActions: VideoLogActions };
type WorkbenchVideoRequestSnapshot = VideoRequestSnapshot & { videoDraftReferenceOnly?: boolean };

/**
 * useVideoGenerationActions：视频工作台拆分出的动作 Hook，依赖参数注入的状态与其他动作，避免页面单文件承载全部闭包。
 */
export function useVideoGenerationActions({ state, logActions }: VideoGenerationInput) {
    const { message, videoConfig, isAiConfigReady, openConfigDialog, token, prompt, setPrompt, negativePrompt, setResults, setLogs, setRunning, setNow, setPreviewLog, taskCount, videoTaskRunsRef, workflowSubmissionRef, model, usesBackendVideoTasks, references, firstFrame, lastFrame, videoReferences, audioReferences } = state;
    const { persistVideoLog, saveGenerationLog } = logActions;
    // 同步防重入锁：拦截视频工作台生成与重试的双击 Double Submit，防止重复扣费建单。
    const submittingRef = useRef(false);
    const isSubmittingGeneration = () => submittingRef.current;

    const generate = async () => {
        if (submittingRef.current) return;
        const snapshot = buildRequestSnapshot();
        if (!snapshot) return;
        setPrompt("");
        await submitGenerationSnapshot(snapshot);
    };

    const buildRequestSnapshot = ({
        promptText = prompt,
        negativePromptText,
        referenceItems = references,
        firstFrameItem = firstFrame,
        lastFrameItem = lastFrame,
        videoReferenceItems = videoReferences,
        audioReferenceItems = audioReferences,
        taskCountValue = taskCount,
        configValue = videoConfig,
        modelValue = model,
        allowEmptyPrompt = false,
    }: {
        promptText?: string;
        negativePromptText?: string;
        referenceItems?: ReferenceImage[];
        firstFrameItem?: ReferenceImage | null;
        lastFrameItem?: ReferenceImage | null;
        videoReferenceItems?: ReferenceVideo[];
        audioReferenceItems?: ReferenceAudio[];
        taskCountValue?: number;
        configValue?: AiConfig;
        modelValue?: string;
        allowEmptyPrompt?: boolean;
    } = {}): WorkbenchVideoRequestSnapshot | null => {
        const currentNegativePrompt = (negativePromptText ?? configValue.videoNegativePrompt ?? negativePrompt).trim();
        const result = buildVideoRequestSnapshot({
            promptText,
            negativePromptText: currentNegativePrompt,
            configValue,
            modelValue,
            refs: {
                references: referenceItems,
                firstFrame: firstFrameItem,
                lastFrame: lastFrameItem,
                videoReferences: videoReferenceItems,
                audioReferences: audioReferenceItems,
            },
            taskCountValue,
            requirePrompt: false,
        });
        const workflow = result.plan.workflowSelected;
        const effectiveReferenceCount =
            (result.plan.effectiveCounts?.image ?? 0) +
            (result.plan.effectiveCounts?.video ?? 0) +
            (result.plan.effectiveCounts?.audio ?? 0);
        const isDraftReferenceOnly = Boolean(
            !workflow &&
                !allowEmptyPrompt &&
                configValue.videoMode === "draft" &&
                videoDraftSupportsReferenceOnly(result.plan.capability) &&
                effectiveReferenceCount > 0 &&
                !promptText.trim(),
        );
        if (workflow) {
            if (!token) {
                message.error(LOGIN_REQUIRED_MESSAGE);
                return null;
            }
            if (!isAiConfigReady(configValue, modelValue)) {
                message.warning("请先完成配置");
                openConfigDialog(true);
                return null;
            }
        } else {
            if (!promptText.trim() && !isDraftReferenceOnly && !allowEmptyPrompt) {
                message.error("请输入视频提示词");
                return null;
            }
            if (!isAiConfigReady(configValue, modelValue)) {
                message.warning("请先完成配置");
                openConfigDialog(true);
                return null;
            }
        }
        for (const issue of result.issues) {
            if (issue.level === "warning") message.warning(issue.message);
        }
        if (!result.snapshot) {
            const error = result.issues.find((issue) => issue.level === "error");
            if (error) message.error(error.message);
            return null;
        }
        return {
            ...result.snapshot,
            ...(isDraftReferenceOnly ? { videoDraftReferenceOnly: true } : {}),
        };
    };

    const submitGenerationSnapshot = async (
        snapshot: WorkbenchVideoRequestSnapshot,
        sourceDraftTaskId?: string,
        sourceDraftSourceId?: string,
        finalizeResolution?: string,
    ) => {
        if (submittingRef.current) return;
        submittingRef.current = true;
        const workflowToken = snapshot.workflow ? (useUserStore.getState().user?.id ?? "") : "";
        const submissionId = snapshot.workflow ? ++workflowSubmissionRef.current : 0;
        const active = () => !snapshot.workflow || (useUserStore.getState().user?.id ?? "") === workflowToken;
        setRunning(true);
        setPreviewLog(null);
        setNow(Date.now());
        const isDraft = Boolean(
            !snapshot.workflow &&
                !sourceDraftTaskId &&
                snapshot.config.videoMode === "draft" &&
                videoSupportsDraftFinalize(
                    catalogVideoCapability(
                        snapshot.config,
                        snapshot.model,
                        snapshot.config.videoChannelId || snapshot.config.activeChannelId,
                    ),
                ),
        );
        const pendingLogs = Array.from({ length: snapshot.taskCount }, (): GenerationLog => {
            const clientTaskId = `client_video_task_${nanoid()}`;
            const task: VideoResponse = {
                id: clientTaskId,
                model: snapshot.model,
                status: "queued",
                progress: 0,
                createdAt: Date.now(),
                size: snapshot.config.size,
                videoSeconds: snapshot.config.videoSeconds,
                draft: isDraft,
            };
            return {
                ...buildLog({
                    prompt: snapshot.text,
                    model: snapshot.model,
                    config: snapshot.config,
                    references: snapshot.references,
                    firstFrame: snapshot.firstFrame,
                    lastFrame: snapshot.lastFrame,
                    videoReferences: snapshot.videoReferences,
                    audioReferences: snapshot.audioReferences,
                    durationMs: 0,
                    status: "生成中",
                    task,
                    taskCount: snapshot.taskCount,
                    lastPolledAt: Date.now(),
                }),
                taskBackend: snapshot.workflow ? "workflow" : usesBackendVideoTasks(snapshot.config) ? "account" : undefined,
            };
        });
        try {
            await Promise.all(pendingLogs.map((log) => logStore.setItem(log.id, serializeLog(log))));
            if (!active()) return;
            setLogs((value) => sortVideoLogs([...pendingLogs, ...value]));
            setResults((value) => sortVideoResults([...pendingLogs.map((log) => createResultFromLog(log, "pending")), ...value]));
            const settled = await Promise.allSettled(
                pendingLogs.map((log) => {
                    const run: VideoTaskRun = { id: log.task!.id, controller: new AbortController() };
                    videoTaskRunsRef.current.set(log.id, run);
                    const submission = runVideoTask(
                        log,
                        snapshot,
                        workflowToken,
                        () => active() && !run.controller.signal.aborted,
                        sourceDraftTaskId,
                        sourceDraftSourceId,
                        finalizeResolution,
                    );
                    run.submission = submission;
                    return submission;
                }),
            );
            if (!active()) return;
            const nextLogs = settled.map((item) => (item.status === "fulfilled" ? item.value : null)).filter((item): item is NonNullable<typeof item> => Boolean(item));
            const storedLogs = (await readStoredLogs()).filter((item) => !pendingLogs.some((log) => log.id === item.id) || videoTaskRunsRef.current.has(item.id));
            if (!active()) return;
            setLogs((value) => dedupeVideoLogs([...storedLogs, ...value.filter((log) => workbenchLogStoppedStatus(log.status))]));
            const createdCount = nextLogs.filter((item) => workbenchLogPollableStatus(item.status)).length;
            const failedCount = nextLogs.filter((item) => workbenchLogRuntimeStatus(item.status) === "error").length;
            if (createdCount) message.success(`已创建 ${createdCount} 个视频任务`);
            else if (pendingLogs.some((log) => videoTaskRunsRef.current.get(log.id)?.controller.signal.aborted === false)) message.error("视频任务创建失败");
            if (failedCount) message.warning(`${failedCount} 个视频任务创建失败`);
        } finally {
            submittingRef.current = false;
            if (!snapshot.workflow || workflowSubmissionRef.current === submissionId) setRunning(false);
        }
    };

    const runVideoTask = async (
        pendingLog: GenerationLog,
        snapshot: WorkbenchVideoRequestSnapshot,
        workflowToken: string,
        active: () => boolean,
        sourceDraftTaskId?: string,
        sourceDraftSourceId?: string,
        finalizeResolution?: string,
    ) => {
        const run = videoTaskRunsRef.current.get(pendingLog.id)!;
        const signal = run.controller.signal;
        const onServerTask = () => {
            run.backend = snapshot.workflow ? "workflow" : "account";
        };
        try {
            signal.throwIfAborted();
            if (snapshot.workflow) {
                if (!workflowToken) throw new Error(LOGIN_REQUIRED_MESSAGE);
                const channelId = snapshot.config.videoChannelId || channelIdForActiveModel({ ...snapshot.config, model: snapshot.model, videoModel: snapshot.model });
                const provider = workflowProviderFromProtocol(catalogModelProtocol(snapshot.config, snapshot.model, channelId));
                const mediaProvider = provider === "comfyui" || provider === "runninghub" ? provider : undefined;
                const customFields = getCustomExposedWorkflowFields(
                    catalogModelCostFor(snapshot.config, snapshot.model, channelId)?.capabilityConfig,
                );
                const fieldValues = buildWorkflowFieldValuesPayload(customFields, snapshot.config.workflowFieldValues);
                const referenceImages = [snapshot.firstFrame, ...snapshot.references, snapshot.lastFrame].filter((item): item is ReferenceImage => Boolean(item));
                const [workflowImages, workflowVideos, workflowAudios] = await Promise.all([
                    Promise.all(referenceImages.map((item) => workflowMediaSource(item.dataUrl, mediaProvider))),
                    Promise.all(snapshot.videoReferences.map((item) => workflowMediaSource(item.url, mediaProvider))),
                    Promise.all(snapshot.audioReferences.map((item) => workflowMediaSource(item.url, mediaProvider))),
                ]);
                if (!active()) throw new Error("登录状态已变化");
                onServerTask();
                const submitted = await submitWorkflowTask(
                    {
                        channelId,
                        modelKey: snapshot.model,
                        config: snapshot.config,
                        surface: "workbench",
                        expectedCapability: "video",
                        prompt: snapshot.text,
                        systemPrompt: snapshot.config.systemPrompt,
                        fieldValues,
                        referenceImages: workflowImages,
                        referenceVideos: workflowVideos,
                        referenceAudios: workflowAudios,
                        size: snapshot.config.size,
                        videoSeconds: snapshot.config.videoSeconds,
                        vquality: snapshot.config.vquality,
                        videoGenerateAudio: boolConfig(snapshot.config.videoGenerateAudio, false),
                        videoWatermark: boolConfig(snapshot.config.videoWatermark, false),
                        videoPromptExtend: snapshot.config.videoPromptExtend,
                        videoOutputFormat: snapshot.config.videoOutputFormat,
                        videoCameraFixed: snapshot.config.videoCameraFixed,
                        videoReturnLastFrame: snapshot.config.videoReturnLastFrame,
                        source: "video-workbench",
                        sourceId: pendingLog.id,
                        clientTaskId: pendingLog.task?.id,
                    },
                    signal,
                );
                if (!active()) throw new Error("登录状态已变化");
                const task: VideoResponse = { id: submitted.id, status: submitted.status, progress: submitted.progress, model: snapshot.model, size: snapshot.config.size, videoSeconds: snapshot.config.videoSeconds };
                const nextLog = { ...pendingLog, taskBackend: run.backend, task, lastPolledAt: Date.now() };
                await saveGenerationLog(nextLog, active);
                if (!active()) throw new Error("登录状态已变化");
                await persistVideoLog(nextLog);
                if (!active()) throw new Error("登录状态已变化");
                setResults((value) => updateResultByLogId(value, pendingLog.id, { task, progress: task.progress, lastPolledAt: nextLog.lastPolledAt }));
                return nextLog;
            }
            const created = await createVideoGenerationTask(
                snapshot.config,
                snapshot.text,
                { references: snapshot.references, firstFrame: snapshot.firstFrame, lastFrame: snapshot.lastFrame, videoReferences: snapshot.videoReferences, audioReferences: snapshot.audioReferences },
                (progress) => {
                    if (active()) setResults((value) => (active() ? updateResultByLogId(value, pendingLog.id, { progress }) : value));
                },
                {
                    signal,
                    onServerTask,
                    clientTaskId: pendingLog.task?.id,
                    source: "video-workbench",
                    sourceId: sourceDraftSourceId || pendingLog.id,
                    draftTaskId: sourceDraftTaskId,
                    ...(finalizeResolution ? { finalizeResolution } : {}),
                    ...(snapshot.videoDraftReferenceOnly && !sourceDraftTaskId ? { videoDraftReferenceOnly: true } : {}),
                    onRequest: async (requestBody) => {
                        signal.throwIfAborted();
                        pendingLog.requestBody = requestBody;
                        await saveGenerationLog(pendingLog, active);
                    },
                },
            );
            if (!active()) throw signal.reason || new Error("登录状态已变化");
            await refreshCurrentUser().catch(() => undefined);
            const nextLog = { ...pendingLog, taskBackend: run.backend, task: created.task, requestBody: pendingLog.requestBody, lastPolledAt: Date.now() };
            await saveGenerationLog(nextLog, active);
            if (!active()) throw signal.reason || new Error("登录状态已变化");
            setResults((value) => updateResultByLogId(value, pendingLog.id, { progress: created.task.progress, task: nextLog.task, taskLogId: nextLog.id, lastPolledAt: nextLog.lastPolledAt }));
            return nextLog;
        } catch (error) {
            if (!active()) throw error;
            const durationMs = Date.now() - pendingLog.createdAt;
            const nextLog = { ...pendingLog, status: "失败" as const, durationMs, lastPolledAt: Date.now(), error: errorMessage(error), errorDiagnostics: formatWorkbenchErrorDiagnostics(error) };
            await saveGenerationLog(nextLog, active);
            if (!active()) throw error;
            await persistVideoLog(nextLog);
            if (!active()) throw error;
            setResults((value) => updateResultByLogId(value, pendingLog.id, { status: "failed", task: nextLog.task, taskLogId: nextLog.id, error: nextLog.error, errorDiagnostics: nextLog.errorDiagnostics, durationMs }));
            return nextLog;
        }
    };


    return {
        generate,
        isSubmittingGeneration,
        buildRequestSnapshot,
        submitGenerationSnapshot,
        runVideoTask,
    };
}

export type VideoGenerationActions = ReturnType<typeof useVideoGenerationActions>;
