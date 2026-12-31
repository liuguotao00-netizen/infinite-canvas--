

import { nanoid } from "nanoid";
import { saveAs } from "file-saver";
import { replaceOrAppendAssetReference, type InsertAssetPayload } from "@/features/assets";


import { formatWorkbenchErrorDiagnostics } from "@/shared/lib/workbench-error";
import { generationFromLog } from "@/shared/lib/asset-generation";
import { planVideoInput } from "@/shared/lib/video-input-plan";


import { downloadRemoteMedia } from "@/shared/media/file-storage";



import { stopCanvasTask } from "@/shared/api/canvas-tasks";



import { insertOrReturnAsset } from "@/shared/runtime-bridge";
import { materializeEffectKey } from "@/shared/lib/generation-effect-keys";
import { type VideoElementReference } from "@/shared/lib/model-config-pure";




import type { GeneratedVideo, GenerationLog, GenerationResult, VideoTaskRun } from "@/features/workbench/services/generation-history/video-workbench-types";
import { filterAudioReferencesByDuration, isClientVideoTaskId, logStore, normalizeCharacterOrientation, normalizeKlingElementList, normalizeKlingMultiPrompts, resolveVideoChannelId, sortVideoLogs, updateResultByLogId, videoTaskChannelId } from "@/features/workbench/services/generation-history/video-history";



import { errorMessage } from "@/features/workbench/lib/workbench-shared";


import { workbenchLogPollableStatus, workbenchLogRuntimeStatus, workbenchLogStoppedStatus, workbenchLogStoppingStatus } from "@/shared/lib/generation-task-status";
import type { VideoPageState } from "./use-video-page-state";
import type { VideoLogActions } from "./use-video-log-actions";
import type { VideoReferenceActions } from "./use-video-reference-actions";

type VideoResultInput = { state: VideoPageState; logActions: VideoLogActions; refActions: VideoReferenceActions };

/**
 * useVideoResultActions：视频工作台拆分出的动作 Hook，依赖参数注入的状态与其他动作，避免页面单文件承载全部闭包。
 */
export function useVideoResultActions({ state, logActions, refActions }: VideoResultInput) {
    const { message, effectiveConfig, model, updateConfig, prompt, setPrompt, setNegativePrompt, results, setResults, logs, setLogs, setAssetPickerOpen, assetPickerTarget, elementPickerIndex, setPreviewLog, videoTaskRunsRef, historySyncRef, logsRef, setReferences, firstFrame, setFirstFrame, lastFrame, setLastFrame, references, videoReferences, setVideoReferences, audioReferences, setAudioReferences } = state;
    const { deleteAccountVideoLogs, persistVideoLog, saveGenerationLog } = logActions;
    const { updateElementReferences } = refActions;
    const stopVideoTask = async (logId: string) => {
        const log = logsRef.current.find((item) => item.id === logId);
        if (!log?.task || (!workbenchLogPollableStatus(log.status) && !workbenchLogStoppingStatus(log.status))) return;
        const run: VideoTaskRun = videoTaskRunsRef.current.get(logId) || { id: log.task.id, controller: new AbortController(), backend: log.taskBackend };
        if (run.stopping) return;
        run.stopping = true;
        videoTaskRunsRef.current.set(logId, run);
        const stoppingLog: GenerationLog = { ...log, status: "停止中", durationMs: Math.max(0, Date.now() - log.createdAt), error: undefined, errorDiagnostics: undefined };
        logsRef.current = sortVideoLogs([stoppingLog, ...logsRef.current.filter((item) => item.id !== logId)]);
        setLogs((value) => sortVideoLogs([stoppingLog, ...value.filter((item) => item.id !== logId)]));
        setResults((value) => updateResultByLogId(value, logId, { status: "stopping", durationMs: stoppingLog.durationMs, error: undefined, errorDiagnostics: undefined }));
        const active = () => videoTaskRunsRef.current.get(logId) === run;
        const savingStop = saveGenerationLog(stoppingLog, active).catch(() => undefined);
        try {
            const submittedLog = run.backend === "workflow" ? await run.submission?.catch(() => undefined) : undefined;
            let nextLog: GenerationLog;
            try {
                if (run.backend) {
                    const result = await stopCanvasTask("video", run.id, run.backend === "workflow" && isClientVideoTaskId(run.id), "video-workbench");
                    if (!result.stopped) {
                        await Promise.allSettled([savingStop, run.poll]);
                        if (!active()) return;
                        if (run.settledLog) {
                            const settled = run.settledLog;
                            run.settledLog = undefined;
                            await saveGenerationLog(settled, active);
                            setResults((value) => (active() ? value.filter((item) => item.taskLogId !== logId && item.id !== logId) : value));
                            return;
                        }
                        if (submittedLog && workbenchLogRuntimeStatus(submittedLog.status) === "error") {
                            setResults((value) =>
                                value.map((item) =>
                                    (item.taskLogId === logId || item.id === logId) && item.status === "stopping"
                                        ? { ...item, status: "failed" as const, durationMs: submittedLog.durationMs, error: submittedLog.error, errorDiagnostics: submittedLog.errorDiagnostics }
                                        : item,
                                ),
                            );
                            await saveGenerationLog(submittedLog, active);
                            return;
                        }
                        const resumedLog: GenerationLog = { ...(submittedLog ?? log), status: "生成中", error: undefined, errorDiagnostics: undefined };
                        setResults((value) => value.map((item) => ((item.taskLogId === logId || item.id === logId) && item.status === "stopping" ? { ...item, status: "pending" as const, error: undefined, errorDiagnostics: undefined } : item)));
                        await saveGenerationLog(resumedLog, active);
                        return;
                    }
                }
                run.controller.abort();
                nextLog = { ...(submittedLog ?? stoppingLog), status: "已停止", durationMs: stoppingLog.durationMs, error: undefined, errorDiagnostics: undefined };
            } catch (error) {
                nextLog = { ...(submittedLog ?? stoppingLog), status: "停止中", durationMs: stoppingLog.durationMs, error: errorMessage(error), errorDiagnostics: formatWorkbenchErrorDiagnostics(error) };
            }
            await Promise.allSettled([run.submission, run.poll, historySyncRef.current, savingStop]);
            if (!active()) return;
            logsRef.current = sortVideoLogs([nextLog, ...logsRef.current.filter((item) => item.id !== logId)]);
            setLogs((value) => sortVideoLogs([nextLog, ...value.filter((item) => item.id !== logId)]));
            setResults((value) => updateResultByLogId(value, logId, { status: workbenchLogStoppedStatus(nextLog.status) ? "stopped" : "stopping", durationMs: nextLog.durationMs, error: nextLog.error, errorDiagnostics: nextLog.errorDiagnostics }));
            if (nextLog.error) message.error(nextLog.error);
            await saveGenerationLog(nextLog, active).catch((error) => {
                message.error(`${workbenchLogStoppedStatus(nextLog.status) ? "任务已停止，但记录保存失败" : "停止记录保存失败"}：${errorMessage(error)}`);
            });
            if (active()) await persistVideoLog(nextLog);
        } finally {
            run.stopping = false;
            if (!active()) await Promise.allSettled([logStore.removeItem(logId), deleteAccountVideoLogs([stoppingLog])]);
        }
    };

    const previewGenerationResult = (result: GenerationResult) => {
        setPreviewLog(null);
        setResults((value) => value.filter((item) => item.id !== result.id));
        setPrompt(result.prompt);
        setNegativePrompt(result.config.videoNegativePrompt || "");
        setReferences(result.references || []);
        setFirstFrame(result.firstFrame || null);
        setLastFrame(result.lastFrame || null);
        setVideoReferences(result.videoReferences || []);
        setAudioReferences(result.audioReferences || []);
        const nextModel = result.config.videoModel || result.model;
        const nextChannelId = resolveVideoChannelId(effectiveConfig, nextModel, videoTaskChannelId(result.task), result.config.videoChannelId, result.config.activeChannelId);
        if (nextModel) updateConfig("videoModel", nextModel);
        if (nextChannelId) {
            updateConfig("videoChannelId", nextChannelId);
            updateConfig("activeChannelId", nextChannelId);
        }
        if (result.config.size) updateConfig("videoSize", result.config.size);
        if (result.config.vquality) updateConfig("vquality", result.config.vquality);
        if (result.config.videoSeconds) updateConfig("videoSeconds", result.config.videoSeconds);
        // 显式回写 videoMode，确保载入普通结果时正确退出当前开启的样片模式。
        updateConfig("videoMode", result.config.videoMode || "");
        updateConfig("videoMultiShot", result.config.videoMultiShot || "false");
        updateConfig("videoShotType", result.config.videoShotType || "intelligence");
        updateConfig("videoMultiPrompt", normalizeKlingMultiPrompts(result.config.videoMultiPrompt));
        updateConfig("videoElementList", normalizeKlingElementList(result.config.videoElementList));
        updateConfig("videoNegativePrompt", result.config.videoNegativePrompt || "");
        if (result.config.videoGenerateAudio) updateConfig("videoGenerateAudio", result.config.videoGenerateAudio);
        if (result.config.videoWatermark) updateConfig("videoWatermark", result.config.videoWatermark);
        updateConfig("videoPromptExtend", result.config.videoPromptExtend || "");
        updateConfig("videoOutputFormat", result.config.videoOutputFormat || "");
        updateConfig("videoCameraFixed", result.config.videoCameraFixed || "");
        updateConfig("videoReturnLastFrame", result.config.videoReturnLastFrame || "");
        updateConfig("videoCharacterOrientation", normalizeCharacterOrientation(result.config.videoCharacterOrientation));
    };

    const downloadVideo = async (video: GeneratedVideo) => {
        const hideLoading = message.loading("正在下载视频...", 0);
        try {
            saveAs(await downloadRemoteMedia(video.url), "video.mp4");
        } catch (error) {
            message.error(error instanceof Error ? error.message : "视频下载失败");
        } finally {
            hideLoading();
        }
    };

    const saveResultToAssets = (video: GeneratedVideo) => {
        const result = results.find((item) => item.video?.id === video.id);
        const log = logs.find((item) => item.video?.id === video.id);
        const taskId = result?.task?.id || log?.task?.id || video.id;
        const taskPrompt = log?.prompt || result?.prompt || prompt;
        const effectKey = materializeEffectKey(taskId, 0);
        const output = result?.task?.outputs?.[0] || log?.task?.outputs?.[0];
        void insertOrReturnAsset({
            task: { id: taskId, status: "succeeded", prompt: taskPrompt, outputs: output ? [output] : undefined, ...(result || log ? { generation: generationFromLog((result || log) as GenerationLog) } : {}) },
            output: {
                outputIndex: 0,
                mediaType: "video",
                providerArtifactRef: output?.providerArtifactRef || video.storageKey,
                storageKey: video.storageKey,
                materializedAssetId: output?.materializedAssetId,
            },
            effectKey,
        }).then(() => message.success("已加入我的素材"), (error) => message.error(error instanceof Error ? error.message : "生成结果没有写入素材库"));
    };

    const insertPickedAsset = async (payload: InsertAssetPayload) => {
        const plan = planVideoInput(effectiveConfig, model, { references, firstFrame, lastFrame, videoReferences, audioReferences });
        const insertImage = async () => {
            if (!plan.support.images) {
                message.warning("当前模式不支持参考图片，请切换模式");
                return;
            }
            if (plan.imageLimit <= 0) {
                message.warning("当前模型不支持参考图");
                return;
            }
            if (payload.kind !== "image") {
                message.warning("请选择图片素材");
                return;
            }
            const exists = Boolean(payload.storageKey && references.some((item) => item.storageKey === payload.storageKey));
            if (!exists && plan.effectiveCounts.image >= plan.imageLimit) {
                message.warning(`当前模式最多 ${plan.imageLimit} 张图片（含首尾帧）`);
                return;
            }
            setReferences((value) => replaceOrAppendAssetReference(value, { id: nanoid(), name: payload.title, type: payload.mimeType || "image/*", dataUrl: payload.dataUrl, storageKey: payload.storageKey }));
        };
        const insertFrame = (slot: "first" | "last") => {
            if (!plan.support.frames) {
                message.warning("当前模式不支持首尾帧，请切换模式");
                return;
            }
            if (payload.kind !== "image") {
                message.warning("请选择图片素材");
                return;
            }
            const current = slot === "first" ? firstFrame : lastFrame;
            const exists = Boolean(current && payload.storageKey && current.storageKey === payload.storageKey);
            if (!exists && (plan.imageLimit <= 0 || plan.effectiveCounts.image >= plan.imageLimit)) {
                message.warning(plan.imageLimit > 0 ? `当前模式最多 ${plan.imageLimit} 张图片（含首尾帧）` : "当前模式不支持图片引用");
                return;
            }
            const next = { id: nanoid(), name: payload.title, type: payload.mimeType || "image/*", dataUrl: payload.dataUrl, storageKey: payload.storageKey };
            slot === "first" ? setFirstFrame(next) : setLastFrame(next);
        };
        const insertVideo = () => {
            if (!plan.support.videos) {
                message.warning("当前模式不支持参考视频，请切换模式");
                return;
            }
            if (plan.modelLimits.videos <= 0) {
                message.warning("当前模型不支持参考视频");
                return;
            }
            if (payload.kind !== "video") {
                message.warning("请选择视频素材");
                return;
            }
            const exists = Boolean(payload.storageKey && videoReferences.some((item) => item.storageKey === payload.storageKey));
            if (!exists && plan.effective.videoReferences.length >= plan.modelLimits.videos) {
                message.warning(`参考视频最多 ${plan.modelLimits.videos} 个`);
                return;
            }
            setVideoReferences((value) =>
                replaceOrAppendAssetReference(value, { id: nanoid(), name: payload.title, type: payload.mimeType || "video/mp4", url: payload.url, storageKey: payload.storageKey, width: payload.width, height: payload.height, bytes: payload.bytes }),
            );
        };
        const insertAudio = () => {
            if (!plan.support.audios) {
                message.warning("当前模式不支持参考音频，请切换模式");
                return;
            }
            if (plan.modelLimits.audios <= 0) {
                message.warning("当前模型不支持参考音频");
                return;
            }
            if (payload.kind !== "audio") {
                message.warning("请选择音频素材");
                return;
            }
            const picked = { id: nanoid(), name: payload.title, type: payload.mimeType || "audio/mpeg", url: payload.url, storageKey: payload.storageKey, durationMs: payload.durationMs };
            if (payload.storageKey && audioReferences.some((item) => item.storageKey === payload.storageKey)) {
                setAudioReferences((value) => replaceOrAppendAssetReference(value, picked));
                return;
            }
            if (plan.effective.audioReferences.length >= plan.modelLimits.audios) {
                message.warning(`参考音频最多 ${plan.modelLimits.audios} 个`);
                return;
            }
            const next = filterAudioReferencesByDuration(audioReferences, [picked], plan.modelLimits, message.warning);
            if (next.length) setAudioReferences((value) => [...value, ...next]);
        };

        if (assetPickerTarget === "element") {
            const next = elementReferenceFromAsset(payload);
            if (!next) {
                message.warning("请选择图片、视频或音频素材");
            } else {
                updateElementReferences(elementPickerIndex, (value) => replaceOrAppendAssetReference(value, next));
            }
        } else if (assetPickerTarget === "firstFrame") {
            insertFrame("first");
        } else if (assetPickerTarget === "lastFrame") {
            insertFrame("last");
        } else if (assetPickerTarget === "image") {
            await insertImage();
        } else if (assetPickerTarget === "video") {
            insertVideo();
        } else if (assetPickerTarget === "audio") {
            insertAudio();
        } else if (payload.kind === "text") {
            setPrompt(payload.content);
        } else if (payload.kind === "image") {
            await insertImage();
        } else if (payload.kind === "video") {
            insertVideo();
        } else if (payload.kind === "audio") {
            insertAudio();
        }
        setAssetPickerOpen(false);
    };

    const elementReferenceFromAsset = (payload: InsertAssetPayload): VideoElementReference | null => {
        if (payload.kind === "image")
            return { id: nanoid(), kind: "image", name: payload.title, type: payload.mimeType || "image/*", dataUrl: payload.dataUrl, storageKey: payload.storageKey, bytes: payload.bytes, width: payload.width, height: payload.height };
        if (payload.kind === "video") return { id: nanoid(), kind: "video", name: payload.title, type: payload.mimeType || "video/mp4", url: payload.url, storageKey: payload.storageKey, bytes: payload.bytes, width: payload.width, height: payload.height };
        if (payload.kind === "audio") return { id: nanoid(), kind: "audio", name: payload.title, type: payload.mimeType || "audio/mpeg", url: payload.url, storageKey: payload.storageKey, durationMs: payload.durationMs };
        return null;
    };


    return {
        stopVideoTask,
        previewGenerationResult,
        downloadVideo,
        saveResultToAssets,
        insertPickedAsset,
        elementReferenceFromAsset,
    };
}

export type VideoResultActions = ReturnType<typeof useVideoResultActions>;
