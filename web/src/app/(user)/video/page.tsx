"use client";

import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { App, Modal } from "antd";
import { nanoid } from "nanoid";
import { saveAs } from "file-saver";
import { AssetPickerModal, type InsertAssetPayload } from "@/app/(user)/canvas/components/asset-picker-modal";
import { PromptSelectDialog } from "@/components/prompts/prompt-select-dialog";
import { LOGIN_REQUIRED_MESSAGE } from "@/lib/auth-gate";
import { formatWorkbenchErrorDiagnostics } from "@/lib/workbench-error";
import { generationFromLog } from "@/lib/asset-generation";
import { catalogVideoCapability, videoSupportsFrameReferences } from "@/lib/catalog-capability";
import { boolConfig } from "@/lib/seedance-video";
import { deleteStoredMedia, downloadRemoteMedia, uploadMediaFile } from "@/services/file-storage";
import { deleteStoredImages, uploadImage } from "@/services/image-storage";
import { deleteVideoGenerationLogs, fetchVideoGenerationLogs, saveVideoGenerationLogs } from "@/services/api/generation-logs";
import { createVideoGenerationTask, deleteVideoGenerationTask, listVideoGenerationTasks, pollVideoGenerationTaskStatus, VIDEO_POLL_INTERVAL_MS, VideoRequestError, videoTaskErrorMessage, videoTaskMediaURL, type VideoResponse } from "@/services/api/video";
import { stopCanvasTask } from "@/services/api/canvas-tasks";
import { comfyOutputStorageKey, getWorkflowTask, isWorkflowTaskId, submitWorkflowTask, workflowMediaSource } from "@/services/api/workflow-generation";
import { workflowProviderFromProtocol } from "@/lib/model-channel";
import { generationMediaItem, stringifyGenerationResultJson } from "@/services/api/generation-task";
import { insertOrReturnAsset, materializeGenerationTask } from "@/services/generation-task-assets";
import { materializeEffectKey } from "@/services/generation-task-materializer";
import { catalogModelProtocol, channelIdForActiveModel, useConfigStore, useEffectiveConfig, type AiConfig, type VideoElementItem, type VideoElementReference } from "@/stores/use-config-store";
import { useUserStore } from "@/stores/use-user-store";
import type { ReferenceImage } from "@/types/image";
import type { ReferenceAudio, ReferenceVideo } from "@/types/media";
import type { AssetPickerTarget, GeneratedVideo, GenerationLog, GenerationResult, UpdateAiConfig, VideoTaskRun, WorkbenchLayout, WorkflowPollContext } from "./video-workbench-types";
import {
    buildLog,
    buildResumeVideoConfig,
    buildVideoConfig,
    copyPrompt,
    createResultFromLog,
    dedupeVideoLogs,
    defaultKlingElementList,
    disposableLogStorageKeys,
    filterAudioReferencesByDuration,
    isClientVideoTaskId,
    isCompletedVideoTask,
    isFailedVideoTask,
    isLocalClientVideoLog,
    isLocalClientVideoTask,
    isRecoverableBackendVideoTask,
    isSupportedAudioFile,
    isTransientVideoPollError,
    logStore,
    mediaReferenceUsedByGeneration,
    mergeBackendVideoTasks,
    mergePendingLogResults,
    mergeVideoLogs,
    moveListItem,
    normalizeCharacterOrientation,
    normalizeKlingElementList,
    normalizeKlingMultiPrompts,
    normalizeLogConfig,
    normalizeVideoCount,
    parseBackendVideoRequest,
    persistStoredVideoLogs,
    readStoredLogs,
    referenceLimitsFor,
    referenceUsedByGeneration,
    replaceStoredVideoHistory,
    resolveVideoChannelId,
    serializeLog,
    shouldSyncVideoLog,
    sortVideoLogs,
    sortVideoResults,
    updateResultByLogId,
    videoFromTaskResponse,
    videoLogDeleteKeys,
    videoLogIdentityKeys,
    videoLogRejectsDurableSuccess,
    videoLogTaskId,
    videoResultIdentityKeys,
    videoTaskChannelId,
    videoTaskIdentityKeys,
    videoUsesWorkflowProvider,
    WORKBENCH_LAYOUT_KEY,
} from "./video-history";
import { WorkbenchPanel } from "./video-composer";
import { ResultsPanel } from "./video-gallery";
import { errorMessage, updateResult } from "../workbench/workbench-shared";

export default function VideoPage() {
    const { message } = App.useApp();
    const fileInputRef = useRef<HTMLInputElement>(null);
    const elementFileInputRef = useRef<HTMLInputElement>(null);
    const firstFrameInputRef = useRef<HTMLInputElement>(null);
    const lastFrameInputRef = useRef<HTMLInputElement>(null);
    const effectiveConfig = useEffectiveConfig();
    const updateConfig = useConfigStore((state) => state.updateConfig);
    const videoConfig = useMemo(() => ({ ...effectiveConfig, activeChannelId: effectiveConfig.videoChannelId || effectiveConfig.activeChannelId, size: effectiveConfig.videoSize }), [effectiveConfig]);
    const updateVideoConfig = useCallback<UpdateAiConfig>(
        (key, value) => {
            if (key === "size") {
                updateConfig("videoSize", String(value));
                return;
            }
            updateConfig(key, value);
        },
        [updateConfig],
    );
    const isAiConfigReady = useConfigStore((state) => state.isAiConfigReady);
    const openConfigDialog = useConfigStore((state) => state.openConfigDialog);
    const token = useUserStore((state) => state.token);
    const userId = useUserStore((state) => state.user?.id || "");
    const isUserReady = useUserStore((state) => state.isReady);
    const [prompt, setPrompt] = useState("");
    const [negativePrompt, setNegativePrompt] = useState("");
    const [references, setReferences] = useState<ReferenceImage[]>([]);
    const [firstFrame, setFirstFrame] = useState<ReferenceImage | null>(null);
    const [lastFrame, setLastFrame] = useState<ReferenceImage | null>(null);
    const [videoReferences, setVideoReferences] = useState<ReferenceVideo[]>([]);
    const [audioReferences, setAudioReferences] = useState<ReferenceAudio[]>([]);
    const [results, setResults] = useState<GenerationResult[]>([]);
    const [logs, setLogs] = useState<GenerationLog[]>([]);
    const [running, setRunning] = useState(false);
    const [workbenchLayout, setWorkbenchLayoutState] = useState<WorkbenchLayout>("side");
    const [bottomSettingsCollapsed, setBottomSettingsCollapsed] = useState(true);
    const [promptDialogOpen, setPromptDialogOpen] = useState(false);
    const [assetPickerOpen, setAssetPickerOpen] = useState(false);
    const [assetPickerTarget, setAssetPickerTarget] = useState<AssetPickerTarget>("general");
    const [elementPickerIndex, setElementPickerIndex] = useState(0);
    const [elementUploadIndex, setElementUploadIndex] = useState(0);
    const [now, setNow] = useState(Date.now());
    const [selectedLogIds, setSelectedLogIds] = useState<string[]>([]);
    const [previewLog, setPreviewLog] = useState<GenerationLog | null>(null);
    const [deleteConfirmOpen, setDeleteConfirmOpen] = useState(false);
    const [taskCount, setTaskCount] = useState(1);
    const pollingLogIdsRef = useRef(new Set<string>());
    const videoTaskRunsRef = useRef(new Map<string, VideoTaskRun>());
    const historySyncRef = useRef<Promise<GenerationLog[] | undefined>>(Promise.resolve(undefined));
    const logsRef = useRef<GenerationLog[]>([]);
    const effectiveConfigRef = useRef(videoConfig);
    const workflowSubmissionRef = useRef(0);

    const model = effectiveConfig.videoModel || effectiveConfig.model;
    const workflowSelected = videoUsesWorkflowProvider(videoConfig, model);
    const referenceLimits = referenceLimitsFor(videoConfig, model);
    const referenceImageLimit = referenceLimits.images;
    const videoReferenceLimit = referenceLimits.videos;
    const canGenerate = Boolean(prompt.trim() || workflowSelected);
    const pendingCount = results.filter((item) => item.status === "pending").length;
    const hasPendingLogs = logs.some((log) => (log.status === "生成中" || (log.status === "停止中" && !log.error)) && log.task && !log.video);
    const hasPendingTasks = hasPendingLogs || pendingCount > 0 || results.some((item) => item.status === "stopping" && !item.error);
    const usesBackendVideoTasks = (_value: AiConfig) => Boolean(token);

    const restorePendingLogResults = (sourceLogs: GenerationLog[]) => {
        const pendingLogs = sourceLogs.filter((log) => (log.status === "生成中" || log.status === "停止中") && log.task && !log.video);
        if (!pendingLogs.length) return;
        setResults((value) => mergePendingLogResults(value, pendingLogs));
    };

    const pollPendingLogsOnce = (sourceLogs: GenerationLog[], context: WorkflowPollContext) => {
        sourceLogs
            .filter((log) => log.status === "停止中" && !log.error)
            .forEach((log) => {
                void stopVideoTask(log.id);
            });
        const pendingLogs = sourceLogs.filter((log) => log.status === "生成中" && log.task && !log.video);
        if (!pendingLogs.length) return;
        pendingLogs.forEach((log) => {
            if (pollingLogIdsRef.current.has(log.id)) return;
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

    useEffect(() => {
        if (!pendingCount && !hasPendingLogs) return;
        const timer = window.setInterval(() => setNow(Date.now()), 1000);
        return () => window.clearInterval(timer);
    }, [pendingCount, hasPendingLogs]);

    useEffect(() => {
        logsRef.current = logs;
    }, [logs]);

    useEffect(() => {
        if (!hasPendingTasks) return;
        const controller = new AbortController();
        const context = { token: token || "", signal: controller.signal };
        const timer = window.setInterval(() => {
            pollPendingLogsOnce(logsRef.current, context);
        }, VIDEO_POLL_INTERVAL_MS);
        return () => {
            controller.abort();
            window.clearInterval(timer);
        };
    }, [hasPendingTasks, token, userId]);

    useEffect(() => {
        try {
            const storedLayout = window.localStorage?.getItem(WORKBENCH_LAYOUT_KEY);
            if (storedLayout === "side" || storedLayout === "bottom") setWorkbenchLayoutState(storedLayout);
        } catch {
            // Keep the default layout when localStorage is unavailable.
        }
    }, []);

    useEffect(() => {
        effectiveConfigRef.current = videoConfig;
    }, [videoConfig]);

    useEffect(() => {
        restorePendingLogResults(logs);
    }, [logs]);

    useEffect(() => {
        if (!isUserReady) return;
        historySyncRef.current = (token ? loadAccountVideoHistory() : refreshLogs()).then((items) => syncBackendVideoTasks(items));
    }, [isUserReady, token]);

    const setWorkbenchLayout = (layout: WorkbenchLayout) => {
        setWorkbenchLayoutState(layout);
        try {
            window.localStorage?.setItem(WORKBENCH_LAYOUT_KEY, layout);
        } catch {
            // Keep the in-memory layout when localStorage is unavailable.
        }
    };

    const pastePromptFromClipboard = async () => {
        try {
            const text = (await navigator.clipboard.readText()).trim();
            if (!text) {
                message.error("剪切板里没有可读取的文本");
                return;
            }
            setPrompt(text);
            message.success("已读取剪切板文本");
        } catch {
            message.error("剪切板里没有可读取的文本");
        }
    };

    const openAssetPicker = (target: AssetPickerTarget = "general") => {
        setAssetPickerTarget(target);
        setAssetPickerOpen(true);
    };

    const openElementAssetPicker = (index: number) => {
        setElementPickerIndex(index);
        openAssetPicker("element");
    };

    const uploadElementReferences = (index: number) => {
        setElementUploadIndex(index);
        elementFileInputRef.current?.click();
    };

    const updateElementList = (items: VideoElementItem[]) => {
        updateConfig("videoElementList", normalizeKlingElementList(items));
    };

    const updateElementReferences = (elementIndex: number, updater: (references: VideoElementReference[]) => VideoElementReference[]) => {
        const list = normalizeKlingElementList(effectiveConfig.videoElementList);
        updateElementList(list.map((item, index) => (index === elementIndex ? { ...item, references: updater(item.references).slice(0, 4) } : item)));
    };

    const addElementReferences = async (elementIndex: number, files?: FileList | null) => {
        const selectedFiles = Array.from(files || []);
        const list = normalizeKlingElementList(effectiveConfig.videoElementList);
        const current = list[elementIndex];
        if (!current) return;
        const usable = selectedFiles.filter((file) => file.type.startsWith("image/") || file.type.startsWith("video/") || isSupportedAudioFile(file)).slice(0, Math.max(0, 4 - current.references.length));
        const unsupported = selectedFiles.length - usable.length;
        if (unsupported > 0) message.warning("已忽略超出数量或不支持的元素资源");
        const hideLoading = usable.length ? message.loading("正在上传元素资源...", 0) : null;
        try {
            const next = await Promise.all(usable.map(uploadElementReferenceFile));
            const filtered = next.filter((item): item is VideoElementReference => Boolean(item));
            updateElementReferences(elementIndex, (value) => [...value, ...filtered]);
            if (filtered.length) message.success(`已上传 ${filtered.length} 个元素资源`);
        } catch (error) {
            message.error(error instanceof Error ? error.message : "元素资源上传失败");
        } finally {
            hideLoading?.();
        }
    };

    const addElementReferencesFromClipboard = async (elementIndex: number) => {
        try {
            const list = normalizeKlingElementList(effectiveConfig.videoElementList);
            const current = list[elementIndex];
            if (!current) return;
            const items = await navigator.clipboard.read();
            const blobs = await Promise.all(items.flatMap((item) => item.types.filter((type) => type.startsWith("image/")).map((type) => item.getType(type))));
            if (!blobs.length) {
                message.error("剪贴板里没有可读取的图片");
                return;
            }
            const next = await Promise.all(
                blobs.slice(0, Math.max(0, 4 - current.references.length)).map(async (blob, index) => {
                    const image = await uploadImage(blob);
                    return { id: nanoid(), kind: "image" as const, name: `clipboard-element-${index + 1}.png`, type: image.mimeType, dataUrl: image.url, storageKey: image.storageKey };
                }),
            );
            updateElementReferences(elementIndex, (value) => [...value, ...next]);
            message.success(`已读取 ${next.length} 个元素图片`);
        } catch {
            message.error("剪贴板里没有可读取的图片");
        }
    };

    const removeElementReference = (elementIndex: number, id: string) => {
        updateElementReferences(elementIndex, (value) => value.filter((item) => item.id !== id));
    };

    const moveElementReference = (elementIndex: number, index: number, offset: number) => {
        updateElementReferences(elementIndex, (value) => moveListItem(value, index, offset));
    };

    const addReferences = async (files?: FileList | null) => {
        const selectedFiles = Array.from(files || []);
        const unsupported = selectedFiles.filter((file) => !(file.type.startsWith("image/") && referenceImageLimit > 0) && !(file.type.startsWith("video/") && videoReferenceLimit > 0) && !(isSupportedAudioFile(file) && referenceLimits.audios > 0));
        if (unsupported.length) message.warning("已忽略当前模型不支持的参考素材");
        const imageFiles = selectedFiles.filter((file) => file.type.startsWith("image/") && file.size <= referenceLimits.imageMaxBytes).slice(0, Math.max(0, referenceImageLimit - references.length));
        const videoFiles = selectedFiles.filter((file) => file.type.startsWith("video/") && file.size <= referenceLimits.videoMaxBytes).slice(0, Math.max(0, videoReferenceLimit - videoReferences.length));
        const audioFiles = selectedFiles.filter((file) => isSupportedAudioFile(file) && file.size <= referenceLimits.audioMaxBytes).slice(0, Math.max(0, referenceLimits.audios - audioReferences.length));
        if (selectedFiles.some((file) => file.type.startsWith("image/") && file.size > referenceLimits.imageMaxBytes)) message.warning(`已忽略超过 ${Math.round(referenceLimits.imageMaxBytes / 1024 / 1024)}MB 的参考图`);
        if (selectedFiles.some((file) => file.type.startsWith("video/") && file.size > referenceLimits.videoMaxBytes)) message.warning(`已忽略超过 ${Math.round(referenceLimits.videoMaxBytes / 1024 / 1024)}MB 的参考视频`);
        if (selectedFiles.some((file) => isSupportedAudioFile(file) && file.size > referenceLimits.audioMaxBytes)) message.warning(`已忽略超过 ${Math.round(referenceLimits.audioMaxBytes / 1024 / 1024)}MB 的参考音频`);
        const hideLoading = imageFiles.length ? message.loading("正在上传参考图...", 0) : null;
        try {
            const nextReferences = await Promise.all(
                imageFiles.map(async (file) => {
                    const image = await uploadImage(file);
                    return { id: nanoid(), name: file.name, type: image.mimeType, dataUrl: image.url, storageKey: image.storageKey };
                }),
            );
            const nextVideoReferences = await Promise.all(
                videoFiles.map(async (file) => {
                    const video = await uploadMediaFile(file, "video-reference");
                    return { id: nanoid(), name: file.name, type: video.mimeType, url: video.url, storageKey: video.storageKey, bytes: video.bytes, width: video.width, height: video.height, durationMs: video.durationMs };
                }),
            );
            const uploadedAudioReferences = await Promise.all(
                audioFiles.map(async (file) => {
                    const audio = await uploadMediaFile(file, "audio-reference");
                    return { id: nanoid(), name: file.name, type: audio.mimeType, url: audio.url, storageKey: audio.storageKey, durationMs: audio.durationMs };
                }),
            );
            const nextAudioReferences = filterAudioReferencesByDuration(audioReferences, uploadedAudioReferences, referenceLimits, message.warning);
            setReferences((value) => [...value, ...nextReferences].slice(0, referenceImageLimit));
            setVideoReferences((value) => [...value, ...nextVideoReferences].slice(0, videoReferenceLimit));
            setAudioReferences((value) => [...value, ...nextAudioReferences].slice(0, referenceLimits.audios));
            if (nextReferences.length) message.success(`已上传 ${nextReferences.length} 张参考图`);
        } catch (error) {
            message.error(error instanceof Error ? error.message : "参考素材上传失败");
        } finally {
            hideLoading?.();
        }
    };

    const uploadFrameReference = async (slot: "first" | "last", files?: FileList | null) => {
        const file = Array.from(files || []).find((item) => item.type.startsWith("image/"));
        if (!file) {
            message.error("请选择首尾帧图片");
            return;
        }
        if (file.size > referenceLimits.imageMaxBytes) {
            message.warning(`已忽略超过 ${Math.round(referenceLimits.imageMaxBytes / 1024 / 1024)}MB 的首尾帧图片`);
            return;
        }
        const hideLoading = message.loading(slot === "first" ? "正在上传首帧..." : "正在上传尾帧...", 0);
        try {
            const image = await uploadImage(file);
            const next = { id: nanoid(), name: file.name, type: image.mimeType, dataUrl: image.url, storageKey: image.storageKey };
            slot === "first" ? setFirstFrame(next) : setLastFrame(next);
        } catch (error) {
            message.error(error instanceof Error ? error.message : "首尾帧上传失败");
        } finally {
            hideLoading();
        }
    };

    const uploadElementReferenceFile = async (file: File): Promise<VideoElementReference | null> => {
        if (file.type.startsWith("image/")) {
            if (file.size > referenceLimits.imageMaxBytes) return null;
            const image = await uploadImage(file);
            return { id: nanoid(), kind: "image", name: file.name, type: image.mimeType, dataUrl: image.url, storageKey: image.storageKey };
        }
        if (file.type.startsWith("video/")) {
            if (file.size > referenceLimits.videoMaxBytes) return null;
            const video = await uploadMediaFile(file, "video-reference");
            if (video.durationMs && (video.durationMs < 3000 || video.durationMs > 8000)) {
                message.warning("已忽略不符合时长要求的元素视频：3-8 秒");
                return null;
            }
            return { id: nanoid(), kind: "video", name: file.name, type: video.mimeType, url: video.url, storageKey: video.storageKey, bytes: video.bytes, width: video.width, height: video.height, durationMs: video.durationMs };
        }
        if (isSupportedAudioFile(file)) {
            if (file.size > referenceLimits.audioMaxBytes) return null;
            const audio = await uploadMediaFile(file, "audio-reference");
            if (audio.durationMs && (audio.durationMs < 5000 || audio.durationMs > 30000)) {
                message.warning("已忽略不符合时长要求的元素音频：5-30 秒");
                return null;
            }
            return { id: nanoid(), kind: "audio", name: file.name, type: audio.mimeType, url: audio.url, storageKey: audio.storageKey, durationMs: audio.durationMs };
        }
        return null;
    };

    const addReferencesFromClipboard = async () => {
        if (!referenceImageLimit) {
            message.warning("当前模型不支持参考图");
            return;
        }
        try {
            const items = await navigator.clipboard.read();
            const blobs = await Promise.all(items.flatMap((item) => item.types.filter((type) => type.startsWith("image/")).map((type) => item.getType(type))));
            if (!blobs.length) {
                message.error("剪切板里没有可读取的图片");
                return;
            }
            const nextReferences = await Promise.all(
                blobs.slice(0, Math.max(0, referenceImageLimit - references.length)).map(async (blob, index) => {
                    const image = await uploadImage(blob);
                    return { id: nanoid(), name: `clipboard-${index + 1}.png`, type: image.mimeType, dataUrl: image.url, storageKey: image.storageKey };
                }),
            );
            setReferences((value) => [...value, ...nextReferences].slice(0, referenceImageLimit));
            message.success(`已读取 ${nextReferences.length} 张参考图`);
        } catch {
            message.error("剪切板里没有可读取的图片");
        }
    };

    const setFrameFromClipboard = async (slot: "first" | "last") => {
        try {
            const items = await navigator.clipboard.read();
            const blobs = await Promise.all(items.flatMap((item) => item.types.filter((type) => type.startsWith("image/")).map((type) => item.getType(type))));
            const blob = blobs[0];
            if (!blob) {
                message.error("剪切板里没有可读取的图片");
                return;
            }
            if (blob.size > referenceLimits.imageMaxBytes) {
                message.warning(`已忽略超过 ${Math.round(referenceLimits.imageMaxBytes / 1024 / 1024)}MB 的首尾帧图片`);
                return;
            }
            const hideLoading = message.loading(slot === "first" ? "正在读取首帧..." : "正在读取尾帧...", 0);
            try {
                const image = await uploadImage(blob);
                const next = { id: nanoid(), name: slot === "first" ? "clipboard-first-frame.png" : "clipboard-last-frame.png", type: image.mimeType, dataUrl: image.url, storageKey: image.storageKey };
                slot === "first" ? setFirstFrame(next) : setLastFrame(next);
                message.success(slot === "first" ? "已读取首帧" : "已读取尾帧");
            } finally {
                hideLoading();
            }
        } catch {
            message.error("剪切板里没有可读取的图片");
        }
    };

    const addVideoReferencesFromClipboard = async () => {
        try {
            const items = await navigator.clipboard.read();
            const blobs = await Promise.all(items.flatMap((item) => item.types.filter((type) => type.startsWith("video/")).map((type) => item.getType(type))));
            if (!blobs.length) {
                message.error("剪切板里没有可读取的视频");
                return;
            }
            const usable = blobs.filter((blob) => blob.size <= referenceLimits.videoMaxBytes).slice(0, Math.max(0, videoReferenceLimit - videoReferences.length));
            if (blobs.some((blob) => blob.size > referenceLimits.videoMaxBytes)) message.warning(`已忽略超过 ${referenceLimits.videoMaxBytes / 1024 / 1024}MB 的参考视频`);
            const nextVideoReferences = await Promise.all(
                usable.map(async (blob, index) => {
                    const video = await uploadMediaFile(blob, "video-reference");
                    return { id: nanoid(), name: `clipboard-video-${index + 1}.mp4`, type: video.mimeType, url: video.url, storageKey: video.storageKey, bytes: video.bytes, width: video.width, height: video.height, durationMs: video.durationMs };
                }),
            );
            setVideoReferences((value) => [...value, ...nextVideoReferences].slice(0, videoReferenceLimit));
            message.success(`已读取 ${nextVideoReferences.length} 个参考视频`);
        } catch {
            message.error("剪切板里没有可读取的视频");
        }
    };

    const addAudioReferencesFromClipboard = async () => {
        try {
            const items = await navigator.clipboard.read();
            const blobs = await Promise.all(items.flatMap((item) => item.types.filter((type) => type.startsWith("audio/")).map((type) => item.getType(type))));
            if (!blobs.length) {
                message.error("剪切板里没有可读取的音频");
                return;
            }
            const usable = blobs.filter((blob) => blob.size <= referenceLimits.audioMaxBytes).slice(0, Math.max(0, referenceLimits.audios - audioReferences.length));
            if (blobs.some((blob) => blob.size > referenceLimits.audioMaxBytes)) message.warning(`已忽略超过 ${Math.round(referenceLimits.audioMaxBytes / 1024 / 1024)}MB 的参考音频`);
            const uploadedAudioReferences = await Promise.all(
                usable.map(async (blob, index) => {
                    const audio = await uploadMediaFile(blob, "audio-reference");
                    return { id: nanoid(), name: `clipboard-audio-${index + 1}.mp3`, type: audio.mimeType, url: audio.url, storageKey: audio.storageKey, durationMs: audio.durationMs };
                }),
            );
            const nextAudioReferences = filterAudioReferencesByDuration(audioReferences, uploadedAudioReferences, referenceLimits, message.warning);
            setAudioReferences((value) => [...value, ...nextAudioReferences].slice(0, referenceLimits.audios));
            message.success(`已读取 ${nextAudioReferences.length} 个参考音频`);
        } catch {
            message.error("剪切板里没有可读取的音频");
        }
    };

    const removeReference = async (id: string) => {
        const reference = references.find((item) => item.id === id);
        setReferences((value) => value.filter((ref) => ref.id !== id));
        if (!reference?.storageKey || referenceUsedByGeneration(reference, logs, results)) return;
        try {
            await deleteStoredImages([reference.storageKey]);
        } catch (error) {
            message.error(error instanceof Error ? error.message : "参考图文件删除失败");
        }
    };

    const removeFrameReference = async (slot: "first" | "last") => {
        const reference = slot === "first" ? firstFrame : lastFrame;
        slot === "first" ? setFirstFrame(null) : setLastFrame(null);
        if (!reference?.storageKey || referenceUsedByGeneration(reference, logs, results)) return;
        try {
            await deleteStoredImages([reference.storageKey]);
        } catch (error) {
            message.error(error instanceof Error ? error.message : "首尾帧文件删除失败");
        }
    };

    const removeVideoReference = async (id: string) => {
        const reference = videoReferences.find((item) => item.id === id);
        setVideoReferences((value) => value.filter((ref) => ref.id !== id));
        if (!reference?.storageKey || mediaReferenceUsedByGeneration(reference.storageKey, logs, results)) return;
        try {
            await deleteStoredMedia([reference.storageKey]);
        } catch (error) {
            message.error(error instanceof Error ? error.message : "参考视频文件删除失败");
        }
    };

    const removeAudioReference = async (id: string) => {
        const reference = audioReferences.find((item) => item.id === id);
        setAudioReferences((value) => value.filter((ref) => ref.id !== id));
        if (!reference?.storageKey || mediaReferenceUsedByGeneration(reference.storageKey, logs, results)) return;
        try {
            await deleteStoredMedia([reference.storageKey]);
        } catch (error) {
            message.error(error instanceof Error ? error.message : "参考音频文件删除失败");
        }
    };

    const generate = async () => {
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
    } = {}) => {
        const text = promptText.trim();
        const currentNegativePrompt = (negativePromptText ?? configValue.videoNegativePrompt ?? negativePrompt).trim();
        const workflow = videoUsesWorkflowProvider(configValue, modelValue);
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
            return {
                text,
                model: modelValue,
                config: { ...configValue, videoNegativePrompt: currentNegativePrompt },
                references: [...referenceItems],
                firstFrame: firstFrameItem,
                lastFrame: lastFrameItem,
                videoReferences: [...videoReferenceItems],
                audioReferences: [...audioReferenceItems],
                taskCount: normalizeVideoCount(taskCountValue),
                workflow: true as const,
            };
        }
        if (!text) {
            message.error("请输入视频提示词");
            return null;
        }
        if (!isAiConfigReady(configValue, modelValue)) {
            message.warning("请先完成配置");
            openConfigDialog(true);
            return null;
        }
        const limits = referenceLimitsFor(configValue, modelValue);
        if (referenceItems.length > limits.images) {
            message.error(limits.images ? `参考图最多 ${limits.images} 张` : "当前模型不支持参考图");
            return null;
        }
        if (videoReferenceItems.length > limits.videos) {
            message.error(limits.videos ? `参考视频最多 ${limits.videos} 个` : "当前模型不支持参考视频");
            return null;
        }
        if (audioReferenceItems.length > limits.audios) {
            message.error(limits.audios ? `参考音频最多 ${limits.audios} 个` : "当前模型不支持参考音频");
            return null;
        }
        const oversizedVideo = videoReferenceItems.find((item) => item.bytes && item.bytes > limits.videoMaxBytes);
        if (oversizedVideo) {
            message.error(`参考视频超过 ${Math.round(limits.videoMaxBytes / 1024 / 1024)}MB`);
            return null;
        }
        if (limits.maxDurationMs) {
            const totalVideoMs = videoReferenceItems.reduce((sum, item) => sum + (item.durationMs || 0), 0);
            if (videoReferenceItems.some((item) => item.durationMs && item.durationMs > limits.maxDurationMs) || totalVideoMs > limits.totalDurationMs) {
                message.error(`参考视频时长不能超过 ${limits.maxDurationMs / 1000} 秒，总时长不超过 ${limits.totalDurationMs / 1000} 秒`);
                return null;
            }
        }
        const videoCapability = catalogVideoCapability(configValue, modelValue, configValue.videoChannelId || configValue.activeChannelId);
        const frameReferencesEnabled = videoSupportsFrameReferences(videoCapability);
        const normalizedConfig = buildVideoConfig({ ...configValue, videoNegativePrompt: currentNegativePrompt }, modelValue);
        return {
            text,
            model: modelValue,
            config: normalizedConfig,
            references: referenceItems.slice(0, limits.images),
            firstFrame: frameReferencesEnabled ? firstFrameItem : null,
            lastFrame: frameReferencesEnabled ? lastFrameItem : null,
            videoReferences: videoReferenceItems.slice(0, limits.videos),
            audioReferences: audioReferenceItems.slice(0, limits.audios),
            taskCount: normalizeVideoCount(taskCountValue),
        };
    };

    const submitGenerationSnapshot = async (
        snapshot: {
            text: string;
            model: string;
            config: AiConfig;
            references: ReferenceImage[];
            firstFrame?: ReferenceImage | null;
            lastFrame?: ReferenceImage | null;
            videoReferences: ReferenceVideo[];
            audioReferences: ReferenceAudio[];
            taskCount: number;
            workflow?: boolean;
        },
        sourceDraftTaskId?: string,
        sourceDraftSourceId?: string,
    ) => {
        const workflowToken = snapshot.workflow ? useUserStore.getState().token : "";
        const submissionId = snapshot.workflow ? ++workflowSubmissionRef.current : 0;
        const active = () => !snapshot.workflow || useUserStore.getState().token === workflowToken;
        setRunning(true);
        setPreviewLog(null);
        setNow(Date.now());
        const pendingLogs = Array.from({ length: snapshot.taskCount }, (): GenerationLog => {
            const clientTaskId = `client_video_task_${nanoid()}`;
            const task: VideoResponse = { id: clientTaskId, model: snapshot.model, status: "queued", progress: 0, createdAt: Date.now(), size: snapshot.config.size, videoSeconds: snapshot.config.videoSeconds };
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
                    const submission = runVideoTask(log, snapshot, workflowToken, () => active() && !run.controller.signal.aborted, sourceDraftTaskId, sourceDraftSourceId);
                    run.submission = submission;
                    return submission;
                }),
            );
            if (!active()) return;
            const nextLogs = settled.map((item) => (item.status === "fulfilled" ? item.value : null)).filter((item): item is NonNullable<typeof item> => Boolean(item));
            const storedLogs = (await readStoredLogs()).filter((item) => !pendingLogs.some((log) => log.id === item.id) || videoTaskRunsRef.current.has(item.id));
            if (!active()) return;
            setLogs((value) => dedupeVideoLogs([...storedLogs, ...value.filter((log) => log.status === "停止中" || log.status === "已停止")]));
            const createdCount = nextLogs.filter((item) => item.status === "生成中").length;
            const failedCount = nextLogs.filter((item) => item.status === "失败").length;
            if (createdCount) message.success(`已创建 ${createdCount} 个视频任务`);
            else if (pendingLogs.some((log) => videoTaskRunsRef.current.get(log.id)?.controller.signal.aborted === false)) message.error("视频任务创建失败");
            if (failedCount) message.warning(`${failedCount} 个视频任务创建失败`);
        } finally {
            if (!snapshot.workflow || workflowSubmissionRef.current === submissionId) setRunning(false);
        }
    };

    const runVideoTask = async (
        pendingLog: GenerationLog,
        snapshot: {
            text: string;
            model: string;
            config: AiConfig;
            references: ReferenceImage[];
            firstFrame?: ReferenceImage | null;
            lastFrame?: ReferenceImage | null;
            videoReferences: ReferenceVideo[];
            audioReferences: ReferenceAudio[];
            taskCount: number;
            workflow?: boolean;
        },
        workflowToken: string,
        active: () => boolean,
        sourceDraftTaskId?: string,
        sourceDraftSourceId?: string,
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
                const referenceImages = [snapshot.firstFrame, ...snapshot.references, snapshot.lastFrame].filter((item): item is ReferenceImage => Boolean(item));
                const [workflowImages, workflowVideos, workflowAudios] = await Promise.all([
                    Promise.all(referenceImages.map((item) => workflowMediaSource(item.dataUrl, mediaProvider))),
                    Promise.all(snapshot.videoReferences.map((item) => workflowMediaSource(item.url, mediaProvider))),
                    Promise.all(snapshot.audioReferences.map((item) => workflowMediaSource(item.url, mediaProvider))),
                ]);
                if (!active()) throw new Error("登录状态已变化");
                onServerTask();
                const submitted = await submitWorkflowTask(
                    workflowToken,
                    {
                        channelId,
                        modelKey: snapshot.model,
                        config: snapshot.config,
                        surface: "workbench",
                        expectedCapability: "video",
                        prompt: snapshot.text,
                        systemPrompt: snapshot.config.systemPrompt,
                        referenceImages: workflowImages,
                        referenceVideos: workflowVideos,
                        referenceAudios: workflowAudios,
                        size: snapshot.config.size,
                        videoSeconds: snapshot.config.videoSeconds,
                        vquality: snapshot.config.vquality,
                        videoGenerateAudio: boolConfig(snapshot.config.videoGenerateAudio, false),
                        videoWatermark: boolConfig(snapshot.config.videoWatermark, false),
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
                    onRequest: async (requestBody) => {
                        signal.throwIfAborted();
                        pendingLog.requestBody = requestBody;
                        await saveGenerationLog(pendingLog, active);
                    },
                },
            );
            if (!active()) throw signal.reason || new Error("登录状态已变化");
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

    const stopVideoTask = async (logId: string) => {
        const log = logsRef.current.find((item) => item.id === logId);
        if (!log?.task || (log.status !== "生成中" && log.status !== "停止中")) return;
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
                        if (submittedLog?.status === "失败") {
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
            setResults((value) => updateResultByLogId(value, logId, { status: nextLog.status === "已停止" ? "stopped" : "stopping", durationMs: nextLog.durationMs, error: nextLog.error, errorDiagnostics: nextLog.errorDiagnostics }));
            if (nextLog.error) message.error(nextLog.error);
            await saveGenerationLog(nextLog, active).catch((error) => {
                message.error(`${nextLog.status === "已停止" ? "任务已停止，但记录保存失败" : "停止记录保存失败"}：${errorMessage(error)}`);
            });
            if (active()) await persistVideoLog(nextLog);
        } finally {
            run.stopping = false;
            if (!active()) await Promise.allSettled([logStore.removeItem(logId), deleteAccountVideoLogs([stoppingLog])]);
        }
    };

    const retryResult = (result: GenerationResult) => {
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
        if (result.config.videoMode) updateConfig("videoMode", result.config.videoMode);
        updateConfig("videoMultiShot", result.config.videoMultiShot || "false");
        updateConfig("videoShotType", result.config.videoShotType || "intelligence");
        updateConfig("videoMultiPrompt", normalizeKlingMultiPrompts(result.config.videoMultiPrompt));
        updateConfig("videoElementList", normalizeKlingElementList(result.config.videoElementList));
        updateConfig("videoNegativePrompt", result.config.videoNegativePrompt || "");
        if (result.config.videoGenerateAudio) updateConfig("videoGenerateAudio", result.config.videoGenerateAudio);
        if (result.config.videoWatermark) updateConfig("videoWatermark", result.config.videoWatermark);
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
        const effectKey = materializeEffectKey(taskId, 0);
        const output = result?.task?.outputs?.[0] || log?.task?.outputs?.[0];
        void insertOrReturnAsset({
            task: { id: taskId, status: "succeeded", prompt, outputs: output ? [output] : undefined, ...(result || log ? { generation: generationFromLog((result || log) as GenerationLog) } : {}) },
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
        const insertImage = async () => {
            if (!referenceImageLimit) {
                message.warning("当前模型不支持参考图");
                return;
            }
            if (payload.kind !== "image") {
                message.warning("请选择图片素材");
                return;
            }
            setReferences((value) => [...value, { id: nanoid(), name: payload.title, type: payload.mimeType || "image/*", dataUrl: payload.dataUrl, storageKey: payload.storageKey }].slice(0, referenceImageLimit));
        };
        const insertFrame = (slot: "first" | "last") => {
            if (payload.kind !== "image") {
                message.warning("请选择图片素材");
                return;
            }
            const next = { id: nanoid(), name: payload.title, type: payload.mimeType || "image/*", dataUrl: payload.dataUrl, storageKey: payload.storageKey };
            slot === "first" ? setFirstFrame(next) : setLastFrame(next);
        };
        const insertVideo = () => {
            if (!videoReferenceLimit) {
                message.warning("当前模型不支持参考视频");
                return;
            }
            if (payload.kind !== "video") {
                message.warning("请选择视频素材");
                return;
            }
            setVideoReferences((value) =>
                [...value, { id: nanoid(), name: payload.title, type: payload.mimeType || "video/mp4", url: payload.url, storageKey: payload.storageKey, width: payload.width, height: payload.height, bytes: payload.bytes }].slice(0, videoReferenceLimit),
            );
        };
        const insertAudio = () => {
            if (!referenceLimits.audios) {
                message.warning("当前模型不支持参考音频");
                return;
            }
            if (payload.kind !== "audio") {
                message.warning("请选择音频素材");
                return;
            }
            const picked = [{ id: nanoid(), name: payload.title, type: payload.mimeType || "audio/mpeg", url: payload.url, storageKey: payload.storageKey, durationMs: payload.durationMs }];
            const next = filterAudioReferencesByDuration(audioReferences, picked, referenceLimits, message.warning);
            setAudioReferences((value) => [...value, ...next].slice(0, referenceLimits.audios));
        };

        if (assetPickerTarget === "element") {
            const next = elementReferenceFromAsset(payload);
            if (!next) {
                message.warning("请选择图片、视频或音频素材");
            } else {
                updateElementReferences(elementPickerIndex, (value) => [...value, next]);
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

    const createSession = () => {
        setPrompt("");
        setNegativePrompt("");
        setReferences([]);
        setFirstFrame(null);
        setLastFrame(null);
        setVideoReferences([]);
        setAudioReferences([]);
        updateConfig("videoElementList", defaultKlingElementList());
        setResults((value) => value.filter((item) => item.status === "pending" || item.status === "stopping"));
        setSelectedLogIds([]);
        setPreviewLog(null);
    };

    const deleteSelectedLogs = () => {
        const selectedLogs = logs.filter((log) => selectedLogIds.includes(log.id));
        const deleteKeys = new Set(selectedLogs.flatMap(videoLogDeleteKeys));
        const deletedLogs = logs.filter((log) => selectedLogIds.includes(log.id) || videoLogDeleteKeys(log).some((key) => deleteKeys.has(key)));
        const nextLogs = logs.filter((log) => !deletedLogs.some((deleted) => deleted.id === log.id));
        const keys = disposableLogStorageKeys(
            deletedLogs,
            nextLogs,
            [firstFrame, lastFrame, ...references].filter((item): item is ReferenceImage => Boolean(item)),
            [...videoReferences, ...audioReferences],
            results,
        );
        setLogs(nextLogs);
        logsRef.current = nextLogs;
        deletedLogs.forEach((log) => videoTaskRunsRef.current.delete(log.id));
        setResults((value) => value.filter((item) => !selectedLogIds.includes(item.id) && !selectedLogIds.includes(item.taskLogId || "") && !videoResultIdentityKeys(item).some((key) => deleteKeys.has(key))));
        void Promise.all([deleteBackendVideoTasks(deletedLogs), deleteAccountVideoLogs(deletedLogs), deleteStoredMedia(keys.media), deleteStoredImages(keys.images), ...deletedLogs.map((log) => logStore.removeItem(log.id))]).catch(() => undefined);
        if (previewLog && deletedLogs.some((log) => log.id === previewLog.id)) {
            setPreviewLog(null);
            setResults([]);
        }
        setSelectedLogIds([]);
        setDeleteConfirmOpen(false);
    };

    const deleteBackendVideoTasks = async (items: GenerationLog[]) => {
        const config = effectiveConfigRef.current;
        if (!token || !usesBackendVideoTasks(config)) return;
        await Promise.all(items.filter((item) => item.task && (item.taskBackend === "account" || !isLocalClientVideoTask(item.task))).map((item) => deleteVideoGenerationTask(config, item.task).catch(() => undefined)));
    };

    const deleteAccountVideoLogs = async (items: GenerationLog[]) => {
        if (!token) return;
        const ids = Array.from(new Set(items.flatMap(videoLogDeleteKeys)));
        if (!ids.length) return;
        await deleteVideoGenerationLogs(token, ids).catch(() => undefined);
    };

    const refreshLogs = async () => {
        const nextLogs = await readStoredLogs();
        setLogs(nextLogs);
        return nextLogs;
    };

    const syncBackendVideoTasks = async (baseLogs?: GenerationLog[]) => {
        const config = effectiveConfigRef.current;
        if (!token || !usesBackendVideoTasks(config)) return baseLogs || logsRef.current;
        try {
            const tasks = await listVideoGenerationTasks(config);
            const recoverableTasks = tasks.filter(isRecoverableBackendVideoTask);
            if (!recoverableTasks.length) return baseLogs || logsRef.current;
            const currentLogs = baseLogs || (await readStoredLogs());
            const mergedLogs = mergeBackendVideoTasks(currentLogs, recoverableTasks, config);
            const taskKeys = new Set(recoverableTasks.flatMap(videoTaskIdentityKeys));
            const recoveredLogs = mergedLogs.filter((log) => videoLogIdentityKeys(log).some((key) => taskKeys.has(key)));
            await persistStoredVideoLogs(recoveredLogs);
            setLogs((value) => dedupeVideoLogs([...mergedLogs, ...value.filter((log) => log.status === "停止中" || log.status === "已停止")]));
            setResults((value) =>
                mergePendingLogResults(
                    value,
                    mergedLogs.filter((log) => log.status === "生成中" && log.task && !log.video),
                ),
            );
            return mergedLogs;
        } catch {
            return baseLogs || logsRef.current;
        }
    };

    const loadAccountVideoHistory = async () => {
        try {
            const localLogs = await readStoredLogs();
            const remoteLogs = await fetchVideoGenerationLogs<GenerationLog>(token);
            const mergedLogs = await mergeVideoLogs(remoteLogs, localLogs);
            await replaceStoredVideoHistory(mergedLogs);
            setLogs((value) => dedupeVideoLogs([...mergedLogs, ...value.filter((log) => log.status === "停止中" || log.status === "已停止")]));
            return mergedLogs;
        } catch {
            // Keep local video history available when account sync fails.
            return undefined;
        }
    };

    const persistVideoLog = async (log: GenerationLog) => {
        if (!token || !shouldSyncVideoLog(log)) return;
        await saveVideoGenerationLogs(token, [serializeLog(log)]).catch(() => undefined);
    };

    const saveGenerationLog = async (log: GenerationLog, active: () => boolean = () => true) => {
        if (!active()) return;
        if (videoLogRejectsDurableSuccess(log)) throw new Error("生成视频没有可保存的引用");
        await logStore.setItem(log.id, serializeLog(log));
        if (!active()) return;
        logsRef.current = sortVideoLogs([log, ...logsRef.current.filter((item) => item.id !== log.id)]);
        setLogs((value) => (active() ? sortVideoLogs([log, ...value.filter((item) => item.id !== log.id)]) : value));
    };

    const finalizeGenerationLog = async (log: GenerationLog, active: () => boolean = () => true) => {
        await saveGenerationLog(log, active);
        if (!active()) return;
        const run = videoTaskRunsRef.current.get(log.id);
        if (run?.stopping) run.settledLog = log;
        const nextLogs = await readStoredLogs();
        if (!active()) return;
        setLogs((value) => (active() ? dedupeVideoLogs([...nextLogs, ...value.filter((item) => item.status === "停止中" || item.status === "已停止")]) : value));
        await persistVideoLog(log);
    };

    const pollPendingLogOnce = async (log: GenerationLog, resumeConfig: AiConfig, context: WorkflowPollContext) => {
        const workflowPoll = log.taskBackend === "workflow" || isWorkflowTaskId(videoLogTaskId(log));
        const active = () => !context.signal.aborted && (!workflowPoll || useUserStore.getState().token === context.token);
        if (!active()) return;
        pollingLogIdsRef.current.add(log.id);
        const startedAt = log.createdAt || Date.now();
        try {
            const workflowTask = workflowPoll ? await getWorkflowTask(context.token, videoLogTaskId(log), context.signal) : null;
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
                : await pollVideoGenerationTaskStatus(resumeConfig, log.task!, context.signal);
            if (!active()) return;
            const durationMs = Date.now() - startedAt;
            task.draft ??= log.task?.draft;
            const baseLog = { ...log, task, requestBody: log.requestBody, durationMs, lastPolledAt: Date.now() };
            if (isFailedVideoTask(task)) {
                const failMessage = videoTaskErrorMessage(task) || "视频生成失败";
                const nextLog = { ...baseLog, status: "失败" as const, error: failMessage, errorDiagnostics: formatWorkbenchErrorDiagnostics(new VideoRequestError(failMessage, task)) };
                await finalizeGenerationLog(nextLog, active);
                if (!active()) return;
                setResults((value) => updateResultByLogId(value, log.id, { status: "failed", task, error: nextLog.error, errorDiagnostics: nextLog.errorDiagnostics, durationMs: nextLog.durationMs, lastPolledAt: nextLog.lastPolledAt }));
                return;
            }
            if (isCompletedVideoTask(task)) {
                const mediaUrl = videoTaskMediaURL(task);
                if (!mediaUrl) {
                    const nextLog = { ...baseLog, status: "失败" as const, error: "视频生成完成但没有返回视频地址", errorDiagnostics: formatWorkbenchErrorDiagnostics(new VideoRequestError("视频生成完成但没有返回视频地址", task)) };
                    await finalizeGenerationLog(nextLog, active);
                    if (!active()) return;
                    setResults((value) => updateResultByLogId(value, log.id, { status: "failed", task, error: nextLog.error, errorDiagnostics: nextLog.errorDiagnostics, durationMs: nextLog.durationMs, lastPolledAt: nextLog.lastPolledAt }));
                    return;
                }
                const workflowVideo = workflowTask && !comfyOutputStorageKey(mediaUrl) ? await downloadRemoteMedia(mediaUrl) : null;
                if (!active()) return;
                const uploaded = workflowVideo ? await uploadMediaFile(workflowVideo, "workflow-video", undefined, context.token) : null;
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
                        uploadToken: context.token,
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
            setResults((value) => updateResultByLogId(value, log.id, { status: "failed", error: nextLog.error, errorDiagnostics: nextLog.errorDiagnostics, durationMs: nextLog.durationMs, lastPolledAt: nextLog.lastPolledAt }));
        } finally {
            pollingLogIdsRef.current.delete(log.id);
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
        if (log.config.videoMode) updateConfig("videoMode", log.config.videoMode);
        updateConfig("videoMultiShot", log.config.videoMultiShot || "false");
        updateConfig("videoShotType", log.config.videoShotType || "intelligence");
        updateConfig("videoMultiPrompt", normalizeKlingMultiPrompts(log.config.videoMultiPrompt));
        updateConfig("videoNegativePrompt", log.config.videoNegativePrompt || "");
        if (log.config.videoGenerateAudio) updateConfig("videoGenerateAudio", log.config.videoGenerateAudio);
        if (log.config.videoWatermark) updateConfig("videoWatermark", log.config.videoWatermark);
        updateConfig("videoCharacterOrientation", normalizeCharacterOrientation(log.config.videoCharacterOrientation));
    };

    const retryGenerationLog = (log: GenerationLog, draftTaskId = parseBackendVideoRequest(log.requestBody, log.task).sourceDraftId) => {
        if (draftTaskId) {
            const config = { ...videoConfig, ...normalizeLogConfig(log), model: log.model, videoModel: log.model, videoMode: "normal", vquality: "1080p" };
            void submitGenerationSnapshot({ text: log.prompt, model: log.model, config, references: [], videoReferences: [], audioReferences: [], taskCount: 1 }, draftTaskId, log.id);
            return;
        }
        const retryChannelId = videoTaskChannelId(log.task);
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

    return (
        <div className="flex h-full flex-col overflow-hidden bg-zinc-50 text-zinc-900 dark:bg-zinc-950 dark:text-zinc-100">
            <main className={`${workbenchLayout === "side" ? "grid grid-cols-1 lg:grid-cols-[420px_minmax(0,1fr)]" : "relative flex flex-col"} min-h-0 flex-1 gap-3 overflow-y-auto p-3 lg:overflow-hidden`}>
                {workbenchLayout === "side" ? (
                    <>
                        <WorkbenchPanel
                            layout="side"
                            currentLayout={workbenchLayout}
                            prompt={prompt}
                            references={references}
                            firstFrame={firstFrame}
                            lastFrame={lastFrame}
                            videoReferences={videoReferences}
                            audioReferences={audioReferences}
                            config={videoConfig}
                            model={model}
                            canGenerate={canGenerate}
                            running={running}
                            pendingCount={pendingCount}
                            taskCount={taskCount}
                            onTaskCountChange={setTaskCount}
                            updateConfig={updateVideoConfig}
                            openConfigDialog={openConfigDialog}
                            onLayoutChange={setWorkbenchLayout}
                            onPromptChange={setPrompt}
                            onOpenPromptLibrary={() => setPromptDialogOpen(true)}
                            onOpenAssetPicker={openAssetPicker}
                            onPastePrompt={() => void pastePromptFromClipboard()}
                            onClearPrompt={() => setPrompt("")}
                            onPasteReferences={() => void addReferencesFromClipboard()}
                            onPasteFrame={(slot) => void setFrameFromClipboard(slot)}
                            onPasteVideoReferences={() => void addVideoReferencesFromClipboard()}
                            onPasteAudioReferences={() => void addAudioReferencesFromClipboard()}
                            onUploadReferences={() => fileInputRef.current?.click()}
                            onUploadFrame={(slot) => (slot === "first" ? firstFrameInputRef.current?.click() : lastFrameInputRef.current?.click())}
                            onRemoveFrame={(slot) => void removeFrameReference(slot)}
                            onRemoveReference={(id) => void removeReference(id)}
                            onMoveReference={(index, offset) => setReferences((value) => moveListItem(value, index, offset))}
                            onRemoveVideoReference={(id) => void removeVideoReference(id)}
                            onMoveVideoReference={(index, offset) => setVideoReferences((value) => moveListItem(value, index, offset))}
                            onRemoveAudioReference={(id) => void removeAudioReference(id)}
                            onMoveAudioReference={(index, offset) => setAudioReferences((value) => moveListItem(value, index, offset))}
                            onGenerate={() => void generate()}
                        />
                        <ResultsPanel
                            results={results}
                            logs={logs}
                            pendingCount={pendingCount}
                            now={now}
                            selectedLogIds={selectedLogIds}
                            activeLogId={previewLog?.id}
                            onSelectedLogIdsChange={setSelectedLogIds}
                            onCreateSession={createSession}
                            onDeleteSelected={() => setDeleteConfirmOpen(true)}
                            onDeleteLog={(log) => {
                                setSelectedLogIds([log.id]);
                                setDeleteConfirmOpen(true);
                            }}
                            onPreviewLog={previewGenerationLog}
                            onRetryLog={retryGenerationLog}
                            onPreviewResult={previewGenerationResult}
                            onRetryResult={retryResult}
                            onStopResult={(result) => void stopVideoTask(result.taskLogId || result.id)}
                            onCopyPrompt={(value) => void copyPrompt(value, (content) => message.success(content))}
                            onDownload={downloadVideo}
                            onSaveAsset={saveResultToAssets}
                        />
                    </>
                ) : (
                    <>
                        <ResultsPanel
                            className="min-h-[360px] flex-1 pb-40 lg:pb-44"
                            results={results}
                            logs={logs}
                            pendingCount={pendingCount}
                            now={now}
                            selectedLogIds={selectedLogIds}
                            activeLogId={previewLog?.id}
                            onSelectedLogIdsChange={setSelectedLogIds}
                            onCreateSession={createSession}
                            onDeleteSelected={() => setDeleteConfirmOpen(true)}
                            onDeleteLog={(log) => {
                                setSelectedLogIds([log.id]);
                                setDeleteConfirmOpen(true);
                            }}
                            onPreviewLog={previewGenerationLog}
                            onRetryLog={retryGenerationLog}
                            onPreviewResult={previewGenerationResult}
                            onRetryResult={retryResult}
                            onStopResult={(result) => void stopVideoTask(result.taskLogId || result.id)}
                            onCopyPrompt={(value) => void copyPrompt(value, (content) => message.success(content))}
                            onDownload={downloadVideo}
                            onSaveAsset={saveResultToAssets}
                        />
                        <WorkbenchPanel
                            layout="bottom"
                            currentLayout={workbenchLayout}
                            prompt={prompt}
                            negativePrompt={negativePrompt}
                            references={references}
                            firstFrame={firstFrame}
                            lastFrame={lastFrame}
                            videoReferences={videoReferences}
                            audioReferences={audioReferences}
                            config={videoConfig}
                            model={model}
                            canGenerate={canGenerate}
                            running={running}
                            pendingCount={pendingCount}
                            taskCount={taskCount}
                            onTaskCountChange={setTaskCount}
                            updateConfig={updateVideoConfig}
                            openConfigDialog={openConfigDialog}
                            onLayoutChange={setWorkbenchLayout}
                            onPromptChange={setPrompt}
                            onNegativePromptChange={(value) => {
                                setNegativePrompt(value);
                                updateConfig("videoNegativePrompt", value);
                            }}
                            onOpenPromptLibrary={() => setPromptDialogOpen(true)}
                            onOpenAssetPicker={openAssetPicker}
                            onPastePrompt={() => void pastePromptFromClipboard()}
                            onClearPrompt={() => setPrompt("")}
                            onPasteReferences={() => void addReferencesFromClipboard()}
                            onPasteFrame={(slot) => void setFrameFromClipboard(slot)}
                            onPasteVideoReferences={() => void addVideoReferencesFromClipboard()}
                            onPasteAudioReferences={() => void addAudioReferencesFromClipboard()}
                            onUploadReferences={() => fileInputRef.current?.click()}
                            onUploadFrame={(slot) => (slot === "first" ? firstFrameInputRef.current?.click() : lastFrameInputRef.current?.click())}
                            onRemoveFrame={(slot) => void removeFrameReference(slot)}
                            onRemoveReference={(id) => void removeReference(id)}
                            onMoveReference={(index, offset) => setReferences((value) => moveListItem(value, index, offset))}
                            onRemoveVideoReference={(id) => void removeVideoReference(id)}
                            onMoveVideoReference={(index, offset) => setVideoReferences((value) => moveListItem(value, index, offset))}
                            onRemoveAudioReference={(id) => void removeAudioReference(id)}
                            onMoveAudioReference={(index, offset) => setAudioReferences((value) => moveListItem(value, index, offset))}
                            onGenerate={() => void generate()}
                            bottomSettingsCollapsed={bottomSettingsCollapsed}
                            setBottomSettingsCollapsed={setBottomSettingsCollapsed}
                        />
                    </>
                )}
            </main>
            <input
                ref={fileInputRef}
                type="file"
                accept={[referenceLimits.images ? "image/*" : "", referenceLimits.videos ? "video/mp4,video/quicktime" : "", referenceLimits.audios ? "audio/mpeg,audio/wav,audio/x-wav,.mp3,.wav" : ""].filter(Boolean).join(",") || ".none"}
                multiple
                className="hidden"
                onChange={(event) => {
                    void addReferences(event.target.files);
                    event.target.value = "";
                }}
            />
            <input
                ref={elementFileInputRef}
                type="file"
                accept="image/*,video/mp4,video/quicktime,audio/mpeg,audio/wav,audio/x-wav,.mp3,.wav"
                multiple
                className="hidden"
                onChange={(event) => {
                    void addElementReferences(elementUploadIndex, event.target.files);
                    event.target.value = "";
                }}
            />
            <input
                ref={firstFrameInputRef}
                type="file"
                accept="image/*"
                className="hidden"
                onChange={(event) => {
                    void uploadFrameReference("first", event.target.files);
                    event.target.value = "";
                }}
            />
            <input
                ref={lastFrameInputRef}
                type="file"
                accept="image/*"
                className="hidden"
                onChange={(event) => {
                    void uploadFrameReference("last", event.target.files);
                    event.target.value = "";
                }}
            />
            <PromptSelectDialog open={promptDialogOpen} onOpenChange={setPromptDialogOpen} onSelect={setPrompt} />
            <AssetPickerModal open={assetPickerOpen} defaultTab="my-assets" onInsert={(payload) => void insertPickedAsset(payload)} onClose={() => setAssetPickerOpen(false)} />
            <Modal title="删除生成记录" open={deleteConfirmOpen} onCancel={() => setDeleteConfirmOpen(false)} onOk={deleteSelectedLogs} okText="删除" okButtonProps={{ danger: true }} cancelText="取消">
                确定删除选中的 {selectedLogIds.length} 条生成记录吗？
            </Modal>
        </div>
    );
}
