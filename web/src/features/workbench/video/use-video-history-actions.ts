import { generationTaskCompletedStatus, generationTaskFailedStatus, workbenchLogPollableStatus, workbenchLogStoppingStatus } from "@/shared/lib/generation-task-status";






import { formatWorkbenchErrorDiagnostics } from "@/shared/lib/workbench-error";
import { generationFromLog } from "@/shared/lib/asset-generation";


import { downloadRemoteMedia, uploadMediaFile } from "@/shared/media/file-storage";


import { pollVideoGenerationTaskStatus, VideoRequestError, videoTaskErrorMessage, videoTaskMediaURL } from "@/shared/api/video";

import { comfyOutputStorageKey, getWorkflowTask, isWorkflowTaskId } from "@/shared/api/workflow-generation";

import { generationMediaItem, stringifyGenerationResultJson } from "@/shared/api/generation-task/generation-task";
import { materializeGenerationTask } from "@/shared/runtime-bridge";

import { formatVideoResolutionLabel, videoDraftCapabilityFor } from "@/shared/lib/catalog-capability";
import { type AiConfig } from "@/shared/lib/model-config-pure";

import { useUserStore } from "@/shared/stores/use-user-store";


import type { GenerationLog, GenerationResult, VideoTaskRun, WorkflowPollContext } from "@/features/workbench/services/generation-history/video-workbench-types";
import { buildResumeVideoConfig, isCompletedVideoTask, isFailedVideoTask, isLocalClientVideoLog, isTransientVideoPollError, mergePendingLogResults, normalizeCharacterOrientation, normalizeKlingMultiPrompts, normalizeLogConfig, parseBackendVideoRequest, resolveVideoChannelId, updateResultByLogId, videoFromTaskResponse, videoLogDeleteKeys, videoLogTaskId, videoTaskChannelId } from "@/features/workbench/services/generation-history/video-history";
import { isGenerationHistoryTombstoned } from "@/shared/lib/generation-history-tombstones";



import { errorMessage } from "@/features/workbench/lib/workbench-shared";


import type { VideoPageState } from "./use-video-page-state";
import type { VideoLogActions } from "./use-video-log-actions";
import type { VideoGenerationActions } from "./use-video-generation-actions";
import type { VideoResultActions } from "./use-video-result-actions";

type VideoHistoryInput = { state: VideoPageState; logActions: VideoLogActions; generationActions: VideoGenerationActions; resultActions: VideoResultActions };

/**
 * useVideoHistoryActions：视频工作台拆分出的动作 Hook，依赖参数注入的状态与其他动作，避免页面单文件承载全部闭包。
 */
export function useVideoHistoryActions({ state, logActions, generationActions, resultActions }: VideoHistoryInput) {
    const { effectiveConfig, updateConfig, videoConfig, isAiConfigReady, setPrompt, setNegativePrompt, setResults, setPreviewLog, generationRuntime, videoTaskRunsRef, logsRef, effectiveConfigRef, usesBackendVideoTasks, setReferences, setFirstFrame, setLastFrame, setVideoReferences, setAudioReferences } = state;
    const { saveGenerationLog, finalizeGenerationLog } = logActions;
    const { buildRequestSnapshot, isSubmittingGeneration, submitGenerationSnapshot } = generationActions;
    const { stopVideoTask } = resultActions;
    // 工作台视频轮询与画布共享 shared/generation-runtime（版本登记/成功 ACK/失败结算/轮询占位）。
    const restorePendingLogResults = (sourceLogs: GenerationLog[]) => {
        const pendingLogs = sourceLogs.filter((log) => (workbenchLogPollableStatus(log.status) || workbenchLogStoppingStatus(log.status)) && log.task && !log.video && !isGenerationHistoryTombstoned(videoLogDeleteKeys(log)));
        if (!pendingLogs.length) return;
        setResults((value) => mergePendingLogResults(value, pendingLogs));
    };

    const pollPendingLogsOnce = (sourceLogs: GenerationLog[], context: WorkflowPollContext) => {
        sourceLogs
            .filter((log) => workbenchLogStoppingStatus(log.status) && !log.error)
            .forEach((log) => {
                void stopVideoTask(log.id);
            });
        const pendingLogs = sourceLogs.filter((log) => workbenchLogPollableStatus(log.status) && log.task && !log.video && !isGenerationHistoryTombstoned(videoLogDeleteKeys(log)));
        if (!pendingLogs.length) return;
        pendingLogs.forEach((log) => {
            const runtimeKey = `workbench:video:${context.token}:${log.id}`;
            if (generationRuntime.isPolling(runtimeKey)) return;
            const taskId = videoLogTaskId(log);
            const workflowPoll = log.taskBackend === "workflow" || isWorkflowTaskId(taskId);
            if (!workflowPoll && isLocalClientVideoLog(log) && videoTaskRunsRef.current.get(log.id)?.submission) return;
            const resumeConfig = buildResumeVideoConfig(effectiveConfigRef.current, log);
            if (!taskId || (!workflowPoll && !isAiConfigReady(resumeConfig, log.model))) return;
            if (workflowPoll && !context.token) return;
            if (isLocalClientVideoLog(log) && !usesBackendVideoTasks(resumeConfig)) return;
            const run: VideoTaskRun = videoTaskRunsRef.current.get(log.id) || { id: log.task!.id, controller: new AbortController(), backend: log.taskBackend };
            videoTaskRunsRef.current.set(log.id, run);
            if (!run.controller.signal.aborted) run.poll = pollPendingLogOnce(log, resumeConfig, { ...context, signal: AbortSignal.any([context.signal, run.controller.signal]) });
        });
    };

    const retryResult = (result: GenerationResult) => {
        if (isSubmittingGeneration()) return;
        const log = logsRef.current.find((item) => item.id === result.taskLogId);
        if (log && parseBackendVideoRequest(log.requestBody, log.task).sourceDraftId) {
            setResults((value) => value.filter((item) => item.id !== result.id));
            return retryGenerationLog(log);
        }
        const retryChannelId = videoTaskChannelId(result.task);
        const snapshot = buildRequestSnapshot({
            promptText: result.prompt,
            negativePromptText: result.config.videoNegativePrompt || "",
            referenceItems: result.references,
            firstFrameItem: result.firstFrame,
            lastFrameItem: result.lastFrame,
            videoReferenceItems: result.videoReferences,
            audioReferenceItems: result.audioReferences,
            taskCountValue: 1,
            configValue: { ...videoConfig, ...result.config, ...(retryChannelId ? { videoChannelId: retryChannelId, activeChannelId: retryChannelId } : {}), model: result.model, videoModel: result.model },
            modelValue: result.model,
        });
        if (!snapshot) return;
        setResults((value) => value.filter((item) => item.id !== result.id));
        void submitGenerationSnapshot(snapshot);
    };

    const pollPendingLogOnce = async (log: GenerationLog, resumeConfig: AiConfig, context: WorkflowPollContext) => {
        const workflowPoll = log.taskBackend === "workflow" || isWorkflowTaskId(videoLogTaskId(log));
        const runtimeKey = `workbench:video:${context.token}:${log.id}`;
        const runtimeTaskId = videoLogTaskId(log);
        if (context.signal.aborted || (workflowPoll && (useUserStore.getState().user?.id ?? "") !== context.token)) return;
        const pollController = generationRuntime.claimPoll(runtimeKey, context.signal);
        if (!pollController) return;
        const pollSignal = AbortSignal.any([context.signal, pollController.signal]);
        const active = () => !pollSignal.aborted && (!workflowPoll || (useUserStore.getState().user?.id ?? "") === context.token);
        const startedAt = log.createdAt || Date.now();
        const runtimeEntry = generationRuntime.track(runtimeKey, runtimeTaskId);
        try {
            const workflowTask = workflowPoll ? await getWorkflowTask(runtimeTaskId, pollSignal) : null;
            if (!active()) return;
            const workflowSucceeded = workflowTask?.status === "succeeded";
            const workflowURL = workflowSucceeded ? workflowTask?.urls?.[0] || "" : "";
            const workflowStorageKey = workflowURL ? comfyOutputStorageKey(workflowURL) || undefined : undefined;
            const task = workflowTask
                ? {
                    ...log.task!,
                    status: workflowTask.status,
                    progress: workflowTask.progress,
                    url: workflowURL,
                    storageKey: workflowStorageKey,
                    outputs: workflowSucceeded
                        ? workflowStorageKey
                            ? [{ outputIndex: 0, mediaType: "video" as const, providerArtifactRef: workflowStorageKey }]
                            : []
                        : log.task?.outputs,
                    resultJson: workflowSucceeded
                        ? stringifyGenerationResultJson({
                            mode: "video",
                            media: [{
                                ...generationMediaItem("video", { storageKey: workflowStorageKey, url: workflowURL }),
                                ...(workflowURL ? { dataUrl: workflowURL } : {}),
                            }],
                        })
                        : log.task?.resultJson,
                    error: workflowTask.error ? { message: workflowTask.error } : undefined,
                }
                : await pollVideoGenerationTaskStatus(resumeConfig, log.task!, pollSignal);
            if (!active()) return;
            const durationMs = Date.now() - startedAt;
            task.draft ??= log.task?.draft;
            const baseLog = { ...log, task, requestBody: log.requestBody, durationMs, lastPolledAt: Date.now() };
            if (isFailedVideoTask(task)) {
                const failMessage = videoTaskErrorMessage(task) || "视频生成失败";
                const nextLog = { ...baseLog, status: "失败" as const, error: failMessage, errorDiagnostics: formatWorkbenchErrorDiagnostics(new VideoRequestError(failMessage, task)) };
                await finalizeGenerationLog(nextLog, active);
                if (!active()) return;
                generationRuntime.settle(runtimeKey, runtimeEntry.version, { status: "failed", taskId: runtimeTaskId, error: failMessage });
                setResults((value) => updateResultByLogId(value, log.id, { status: "failed", task, error: nextLog.error, errorDiagnostics: nextLog.errorDiagnostics, durationMs: nextLog.durationMs, lastPolledAt: nextLog.lastPolledAt }));
                return;
            }
            if (isCompletedVideoTask(task)) {
                const mediaUrl = videoTaskMediaURL(task);
                if (!mediaUrl) {
                    const nextLog = { ...baseLog, status: "失败" as const, error: "视频生成完成但没有返回视频地址", errorDiagnostics: formatWorkbenchErrorDiagnostics(new VideoRequestError("视频生成完成但没有返回视频地址", task)) };
                    await finalizeGenerationLog(nextLog, active);
                    if (!active()) return;
                    generationRuntime.settle(runtimeKey, runtimeEntry.version, { status: "failed", taskId: runtimeTaskId, error: "视频生成完成但没有返回视频地址" });
                    setResults((value) => updateResultByLogId(value, log.id, { status: "failed", task, error: nextLog.error, errorDiagnostics: nextLog.errorDiagnostics, durationMs: nextLog.durationMs, lastPolledAt: nextLog.lastPolledAt }));
                    return;
                }
                const workflowVideo = workflowTask && !comfyOutputStorageKey(mediaUrl) ? await downloadRemoteMedia(mediaUrl) : null;
                if (!active()) return;
                const uploaded = workflowVideo ? await uploadMediaFile(workflowVideo, "workflow-video") : null;
                if (!active()) return;
                const storedTask = uploaded
                    ? {
                        ...task,
                        url: uploaded.url,
                        storageKey: uploaded.storageKey,
                        outputs: [{ outputIndex: 0, mediaType: "video" as const, providerArtifactRef: uploaded.storageKey }],
                        resultJson: stringifyGenerationResultJson({
                            mode: "video",
                            media: [generationMediaItem("video", uploaded)],
                        }),
                    }
                    : task;
                const video = uploaded
                    ? { ...videoFromTaskResponse(storedTask, durationMs), url: uploaded.url, storageKey: uploaded.storageKey, bytes: uploaded.bytes, mimeType: uploaded.mimeType, width: uploaded.width || 1280, height: uploaded.height || 720 }
                    : videoFromTaskResponse(storedTask, durationMs);
                const nextLog = { ...baseLog, task: storedTask, status: "成功" as const, video, error: undefined, errorDiagnostics: undefined };
                try {
                    await materializeGenerationTask({
                        id: storedTask.id,
                        status: "succeeded",
                        prompt: log.prompt,
                        resultJson: storedTask.resultJson,
                        generation: generationFromLog(nextLog),
                        outputs: storedTask.outputs?.length
                            ? storedTask.outputs
                            : video.storageKey
                              ? [{ outputIndex: 0, mediaType: "video", providerArtifactRef: video.storageKey }]
                              : [],
                    });
                } catch (error) {
                    console.warn("视频结果写入素材库失败", error);
                }
                await finalizeGenerationLog(nextLog, active);
                if (!active()) return;
                if (generationTaskCompletedStatus(task.status)) generationRuntime.commit(runtimeKey, runtimeEntry.version, storedTask.id);
                else if (generationTaskFailedStatus(task.status)) generationRuntime.settle(runtimeKey, runtimeEntry.version, { status: task.status, taskId: runtimeTaskId, error: nextLog.error });
                setResults((value) => (active() ? value.filter((item) => item.taskLogId !== log.id && item.id !== log.id) : value));
                return;
            }
            await saveGenerationLog(baseLog, active);
            if (!active()) return;
            setResults((value) => updateResultByLogId(value, log.id, { task, progress: task.progress, durationMs, lastPolledAt: baseLog.lastPolledAt }));
        } catch (error) {
            if (!active() || (error instanceof Error && error.name === "AbortError")) return;
            const nextLog = { ...log, durationMs: Date.now() - startedAt, lastPolledAt: Date.now(), error: errorMessage(error), errorDiagnostics: formatWorkbenchErrorDiagnostics(error) };
            if (isTransientVideoPollError(error)) {
                await saveGenerationLog({ ...nextLog, status: "生成中" }, active);
                if (!active()) return;
                setResults((value) => updateResultByLogId(value, log.id, { error: nextLog.error, errorDiagnostics: nextLog.errorDiagnostics, durationMs: nextLog.durationMs, lastPolledAt: nextLog.lastPolledAt }));
                return;
            }
            await finalizeGenerationLog({ ...nextLog, status: "失败" }, active);
            if (!active()) return;
            generationRuntime.settle(runtimeKey, runtimeEntry.version, { status: "failed", taskId: runtimeTaskId, error: nextLog.error });
            setResults((value) => updateResultByLogId(value, log.id, { status: "failed", error: nextLog.error, errorDiagnostics: nextLog.errorDiagnostics, durationMs: nextLog.durationMs, lastPolledAt: nextLog.lastPolledAt }));
        } finally {
            generationRuntime.releasePoll(runtimeKey, pollController);
        }
    };


    const previewGenerationLog = (log: GenerationLog) => {
        setPreviewLog(log);
        setPrompt(log.prompt);
        setNegativePrompt(log.config.videoNegativePrompt || "");
        setReferences(log.references || []);
        setFirstFrame(log.firstFrame || null);
        setLastFrame(log.lastFrame || null);
        setVideoReferences(log.videoReferences || []);
        setAudioReferences(log.audioReferences || []);
        const nextModel = log.config.videoModel || log.model;
        const nextChannelId = resolveVideoChannelId(effectiveConfig, nextModel, videoTaskChannelId(log.task), log.config.videoChannelId, log.config.activeChannelId);
        if (nextModel) updateConfig("videoModel", nextModel);
        if (nextChannelId) {
            updateConfig("videoChannelId", nextChannelId);
            updateConfig("activeChannelId", nextChannelId);
        }
        if (log.config.size) updateConfig("videoSize", log.config.size);
        if (log.config.vquality) updateConfig("vquality", log.config.vquality);
        if (log.config.videoSeconds) updateConfig("videoSeconds", log.config.videoSeconds);
        // 显式回写 videoMode，确保从样片模式载入普通视频历史时正确退出 draft 模式。
        updateConfig("videoMode", log.config.videoMode || "");
        updateConfig("videoMultiShot", log.config.videoMultiShot || "false");
        updateConfig("videoShotType", log.config.videoShotType || "intelligence");
        updateConfig("videoMultiPrompt", normalizeKlingMultiPrompts(log.config.videoMultiPrompt));
        updateConfig("videoNegativePrompt", log.config.videoNegativePrompt || "");
        if (log.config.videoGenerateAudio) updateConfig("videoGenerateAudio", log.config.videoGenerateAudio);
        if (log.config.videoWatermark) updateConfig("videoWatermark", log.config.videoWatermark);
        updateConfig("videoPromptExtend", log.config.videoPromptExtend || "");
        updateConfig("videoOutputFormat", log.config.videoOutputFormat || "");
        updateConfig("videoCameraFixed", log.config.videoCameraFixed || "");
        updateConfig("videoReturnLastFrame", log.config.videoReturnLastFrame || "");
        updateConfig("videoCharacterOrientation", normalizeCharacterOrientation(log.config.videoCharacterOrientation));
    };

    const retryGenerationLog = (
        log: GenerationLog,
        draftTaskId = parseBackendVideoRequest(log.requestBody, log.task).sourceDraftId,
        finalizeResolution?: string,
    ) => {
        if (isSubmittingGeneration()) return;
        const retryChannelId = videoTaskChannelId(log.task);
        if (draftTaskId) {
            const parsedRequest = parseBackendVideoRequest(log.requestBody, log.task);
            const normalizedConfig = normalizeLogConfig(log);
            const channelId = retryChannelId || normalizedConfig.videoChannelId || normalizedConfig.activeChannelId;
            const baseConfig: AiConfig = {
                ...videoConfig,
                ...normalizedConfig,
                ...(channelId ? { videoChannelId: channelId, activeChannelId: channelId } : {}),
                model: log.model,
                videoModel: log.model,
            };
            const draftCapability = videoDraftCapabilityFor(
                baseConfig,
                log.model,
                channelId || baseConfig.videoChannelId || baseConfig.activeChannelId,
            );
            const savedFinalizeResolution = parsedRequest.sourceDraftId
                ? parsedRequest.vquality || normalizedConfig.vquality
                : "";
            const validSavedResolution =
                savedFinalizeResolution &&
                (!draftCapability.finalResolutions.length ||
                    draftCapability.finalResolutions.includes(savedFinalizeResolution))
                    ? savedFinalizeResolution
                    : "";
            const targetResolution =
                finalizeResolution?.trim() ||
                validSavedResolution ||
                draftCapability.finalResolutions[0] ||
                "";
            // 升成片强制清空旧样片 videoMode: "draft" 并写入目标成片分辨率，绝不被原样片 480p 覆写。
            const config: AiConfig = {
                ...baseConfig,
                videoMode: "",
                ...(targetResolution ? { vquality: targetResolution } : {}),
            };
            const resolutionLabel = targetResolution ? formatVideoResolutionLabel(targetResolution) : "";
            const finalizePrompt = log.prompt.trim() || (resolutionLabel ? `生成 ${resolutionLabel} 成片` : "生成成片");
            const snapshot = buildRequestSnapshot({
                promptText: finalizePrompt,
                negativePromptText: log.config.videoNegativePrompt || "",
                referenceItems: [],
                firstFrameItem: null,
                lastFrameItem: null,
                videoReferenceItems: [],
                audioReferenceItems: [],
                taskCountValue: 1,
                configValue: config,
                modelValue: log.model,
                allowEmptyPrompt: true,
            });
            if (!snapshot) return;
            void submitGenerationSnapshot(
                snapshot,
                draftTaskId,
                log.task?.sourceId || log.id,
                targetResolution || undefined,
            );
            return;
        }
        const snapshot = buildRequestSnapshot({
            promptText: log.prompt,
            negativePromptText: log.config.videoNegativePrompt || "",
            referenceItems: log.references || [],
            firstFrameItem: log.firstFrame || null,
            lastFrameItem: log.lastFrame || null,
            videoReferenceItems: log.videoReferences || [],
            audioReferenceItems: log.audioReferences || [],
            taskCountValue: 1,
            configValue: { ...videoConfig, ...log.config, ...(retryChannelId ? { videoChannelId: retryChannelId, activeChannelId: retryChannelId } : {}), model: log.model, videoModel: log.model },
            modelValue: log.model,
        });
        if (!snapshot) return;
        void submitGenerationSnapshot(snapshot);
    };


    return {
        restorePendingLogResults,
        pollPendingLogsOnce,
        retryResult,
        pollPendingLogOnce,
        previewGenerationLog,
        retryGenerationLog,
    };
}

export type VideoHistoryActions = ReturnType<typeof useVideoHistoryActions>;
