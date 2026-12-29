import { useCallback, useMemo, useRef, useState } from "react";
import { App } from "antd";



















import { type AiConfig } from "@/shared/lib/model-config-pure";
import { videoDraftCapabilityFor } from "@/shared/lib/catalog-capability";
import { workbenchLogPollableStatus, workbenchLogStoppingStatus } from "@/shared/lib/generation-task-status";
import { useGenerationRuntime } from "@/shared/hooks/use-generation-runtime";
import { planVideoInput, validateVideoInput } from "@/shared/lib/video-input-plan";
import { useConfigStore, useEffectiveConfig } from "@/shared/stores/use-config-store";
import { useUserStore } from "@/shared/stores/use-user-store";


import type { AssetPickerTarget, GenerationLog, GenerationResult, UpdateAiConfig, VideoTaskRun } from "@/features/workbench/services/generation-history/video-workbench-types";
import { referenceLimitsFor, videoUsesWorkflowProvider } from "@/features/workbench/services/generation-history/video-history";
import { useVideoReferenceInputs } from "./use-video-reference-inputs";

/**
 * 视频工作台页面状态 Hook：集中管理配置、生成结果、历史日志、任务轮询引用与参考素材输入。
 * 各动作 Hook 通过 ReturnType 获得完整类型，避免页面组件继续膨胀。
 */
export function useVideoPageState() {
    const { message, modal } = App.useApp();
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
    const token = useUserStore((state) => state.user?.id ?? "");
    const userId = useUserStore((state) => state.user?.id || "");
    const isUserReady = useUserStore((state) => state.isReady);
    const [prompt, setPrompt] = useState("");
    const [negativePrompt, setNegativePrompt] = useState("");
    const [results, setResults] = useState<GenerationResult[]>([]);
    const [logs, setLogs] = useState<GenerationLog[]>([]);
    const [running, setRunning] = useState(false);
    const [promptDialogOpen, setPromptDialogOpen] = useState(false);
    const [assetPickerOpen, setAssetPickerOpen] = useState(false);
    const [assetPickerTarget, setAssetPickerTarget] = useState<AssetPickerTarget>("general");
    const [elementPickerIndex, setElementPickerIndex] = useState(0);
    const [elementUploadIndex, setElementUploadIndex] = useState(0);
    const [now, setNow] = useState(Date.now());
    const [selectedLogIds, setSelectedLogIds] = useState<string[]>([]);
    const [previewLog, setPreviewLog] = useState<GenerationLog | null>(null);
    const [taskCount, setTaskCount] = useState(1);
    const generationRuntime = useGenerationRuntime();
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
    const pendingCount = results.filter((item) => item.status === "pending").length;
    const hasPendingLogs = logs.some((log) => (workbenchLogPollableStatus(log.status) || (workbenchLogStoppingStatus(log.status) && !log.error)) && log.task && !log.video);
    const hasPendingTasks = hasPendingLogs || pendingCount > 0 || results.some((item) => item.status === "stopping" && !item.error);
    const usesBackendVideoTasks = (_value: AiConfig) => Boolean(token);
    const {
        references,
        setReferences,
        firstFrame,
        setFirstFrame,
        lastFrame,
        setLastFrame,
        videoReferences,
        setVideoReferences,
        audioReferences,
        setAudioReferences,
        addReferences,
        uploadFrameReference,
        removeReference,
        removeFrameReference,
        removeVideoReference,
        removeAudioReference,
    } = useVideoReferenceInputs({ message, config: videoConfig, model, logs, results });
    const videoInputPlan = useMemo(
        () => planVideoInput(videoConfig, model, { references, firstFrame, lastFrame, videoReferences, audioReferences }),
        [audioReferences, firstFrame, lastFrame, model, references, videoConfig, videoReferences],
    );
    const validationErrors = useMemo(() => validateVideoInput(videoInputPlan), [videoInputPlan]);
    const draftCapability = useMemo(
        () => videoDraftCapabilityFor(videoConfig, model, videoConfig.videoChannelId || videoConfig.activeChannelId),
        [model, videoConfig],
    );
    const hasEffectiveVideoReference =
        videoInputPlan.effectiveCounts.image +
            videoInputPlan.effectiveCounts.video +
            videoInputPlan.effectiveCounts.audio >
        0;
    const canDraftReferenceOnly = Boolean(
        !workflowSelected &&
            videoConfig.videoMode === "draft" &&
            draftCapability.referenceOnly &&
            hasEffectiveVideoReference,
    );
    const canGenerate = Boolean(prompt.trim() || workflowSelected || canDraftReferenceOnly) && validationErrors.length === 0;


    return {
        message,
        modal,
        fileInputRef,
        elementFileInputRef,
        firstFrameInputRef,
        lastFrameInputRef,
        effectiveConfig,
        updateConfig,
        videoConfig,
        updateVideoConfig,
        isAiConfigReady,
        openConfigDialog,
        token,
        userId,
        isUserReady,
        prompt,
        setPrompt,
        negativePrompt,
        setNegativePrompt,
        results,
        setResults,
        logs,
        setLogs,
        running,
        setRunning,
        promptDialogOpen,
        setPromptDialogOpen,
        assetPickerOpen,
        setAssetPickerOpen,
        assetPickerTarget,
        setAssetPickerTarget,
        elementPickerIndex,
        setElementPickerIndex,
        elementUploadIndex,
        setElementUploadIndex,
        now,
        setNow,
        selectedLogIds,
        setSelectedLogIds,
        previewLog,
        setPreviewLog,
        taskCount,
        setTaskCount,
        generationRuntime,
        videoTaskRunsRef,
        historySyncRef,
        logsRef,
        effectiveConfigRef,
        workflowSubmissionRef,
        model,
        workflowSelected,
        referenceLimits,
        referenceImageLimit,
        videoReferenceLimit,
        videoInputPlan,
        validationErrors,
        canGenerate,
        pendingCount,
        hasPendingLogs,
        hasPendingTasks,
        usesBackendVideoTasks,
        references,
        setReferences,
        firstFrame,
        setFirstFrame,
        lastFrame,
        setLastFrame,
        videoReferences,
        setVideoReferences,
        audioReferences,
        setAudioReferences,
        addReferences,
        uploadFrameReference,
        removeReference,
        removeFrameReference,
        removeVideoReference,
        removeAudioReference,
    };
}

export type VideoPageState = ReturnType<typeof useVideoPageState>;
