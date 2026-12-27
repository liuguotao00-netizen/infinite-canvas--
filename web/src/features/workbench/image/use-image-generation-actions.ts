import type { CanvasImageTask } from "@/shared/api/image";
import { useRef, type Dispatch, type SetStateAction } from "react";
import { useNavigate } from "react-router";
import { saveAs } from "file-saver";
import { nanoid } from "nanoid";

import { LOGIN_REQUIRED_MESSAGE } from "@/shared/auth/auth-gate";
import { useCopyText } from "@/shared/hooks/use-copy-text";
import { usesAccountProxy } from "@/shared/auth/auth-gate";
import { IMAGE_MASK_EDIT_PROMPT_PREFIX } from "@/shared/lib/image-reference-prompt";
import { catalogModelProtocol, channelIdForActiveModel, type AiConfig } from "@/shared/lib/model-config-pure";
import { useUserStore } from "@/shared/stores/use-user-store";
import { workflowProviderFromProtocol } from "@/shared/lib/model-channel";

import { formatWorkbenchErrorDiagnostics } from "@/shared/lib/workbench-error";
import { generationFromLog } from "@/shared/lib/asset-generation";
import { errorMessage } from "@/features/workbench/lib/workbench-shared";

import { createCanvasImageTask, insertOrReturnAsset } from "@/shared/runtime-bridge";
import { materializeEffectKey } from "@/shared/lib/generation-effect-keys";
import { submitWorkflowTask, workflowMediaSource } from "@/shared/api/workflow-generation";
import { imageToDataUrl, readRemoteImageFile, uploadImage } from "@/shared/media/image-storage";
import { requestResponse } from "@/shared/api/client";
import type { ReferenceImage } from "@/shared/types/image";
import type { GeneratedImage, GenerationLog, GenerationLogConfig, GenerationResult, RequestSnapshot } from "@/features/workbench/services/generation-history/image-workbench-types";
import { buildGenerationLogConfig, buildLog, imageLogTaskId, imageTaskChannelId, imageUsesWorkflowProvider, mergePendingLogResults, resolveImageChannelId, updateResultByLogId } from "@/features/workbench/services/generation-history/image-history";
import type { CanvasImageMaskEditPayload } from "@/shared/components/workbench/canvas-node-mask-edit-dialog";


type MessageApi = { success: (content: string) => void; error: (content: string) => void; warning: (content: string) => void };
type MaskEditTarget = { image: GeneratedImage; model: string; channelId: string; quality: string; size: string; open: boolean };

type ImageGenerationActionsInput = {
    message: MessageApi;
    effectiveConfig: AiConfig;
    effectiveConfigRef: { current: AiConfig };
    config: { count?: string | number };
    model: string;
    prompt: string;
    references: ReferenceImage[];
    token: string;
    generationCount: number;
    isAiConfigReady: (config: AiConfig, model: string) => boolean;
    openConfigDialog: (open: boolean) => void;
    updateConfig: (key: any, value: any) => void;
    activeResultCategoryId: string | null;
    maskEditTarget: MaskEditTarget | null;
    setPrompt: Dispatch<SetStateAction<string>>;
    setReferences: Dispatch<SetStateAction<ReferenceImage[]>>;
    logs: GenerationLog[];
    results: GenerationResult[];
    setResults: Dispatch<SetStateAction<GenerationResult[]>>;
    setNow: Dispatch<SetStateAction<number>>;
    setSelectedLogIds: Dispatch<SetStateAction<string[]>>;
    setPreviewLog: Dispatch<SetStateAction<GenerationLog | null>>;
    setMaskEditTarget: Dispatch<SetStateAction<MaskEditTarget | null>>;
    saveLog: (log: GenerationLog, active?: () => boolean) => Promise<void>;
};

/** 图片工作台生成动作：快照构造、持久任务提交、前端直连生成、局部重绘与素材保存。 */
export function useImageGenerationActions(input: ImageGenerationActionsInput) {
    const { message, effectiveConfig, model, prompt, references, token, generationCount, isAiConfigReady, openConfigDialog, updateConfig, activeResultCategoryId, maskEditTarget, setPrompt, setReferences, logs, results, setResults, setNow, setSelectedLogIds, setPreviewLog, setMaskEditTarget, saveLog } = input;
    const navigate = useNavigate();
    const copyText = useCopyText();
    // 同步防重入锁：拦截生图、重试、局部重绘的双击 Double Submit，防止重复扣费建单。
    const submittingRef = useRef(false);

    const runWithSubmitLock = async (action: () => Promise<void>) => {
        if (submittingRef.current) return;
        submittingRef.current = true;
        try {
            await action();
        } finally {
            submittingRef.current = false;
        }
    };

    const generate = async () => {
        await runWithSubmitLock(async () => {
            const snapshot = buildRequestSnapshot();
            if (!snapshot) return;
            setPrompt("");
            await submitGenerationBatch(snapshot);
        });
    };

    const retryLog = async (log: GenerationLog) => {
        await runWithSubmitLock(async () => {
            const retryChannelId = imageTaskChannelId(log.task);
            const snapshot = buildRequestSnapshot({
                promptText: log.prompt,
                referenceItems: log.references,
                taskCount: Number(log.config.count) || 1,
                configOverride: { ...log.config, ...(retryChannelId ? { imageChannelId: retryChannelId, activeChannelId: retryChannelId } : {}) },
            });
            if (!snapshot) return;
            await submitGenerationBatch(snapshot);
        });
    };

    const openMaskEdit = (log: GenerationLog, image: GeneratedImage) => {
        const nextModel = log.config.imageModel || log.model || model;
        setMaskEditTarget({
            image,
            model: nextModel,
            channelId: resolveImageChannelId(effectiveConfig, nextModel, imageTaskChannelId(log.task), log.config.imageChannelId, log.config.activeChannelId),
            quality: log.config.quality || "auto",
            size: log.config.size || "auto",
            open: true,
        });
    };

    const submitMaskEdit = async (payload: CanvasImageMaskEditPayload) => {
        await runWithSubmitLock(async () => {
            const target = maskEditTarget;
            if (!target) return;
            try {
                const snapshot = buildRequestSnapshot({
                    promptText: `${IMAGE_MASK_EDIT_PROMPT_PREFIX}${payload.prompt.trim()}`,
                    taskCount: 1,
                    configOverride: {
                        imageModel: payload.model || target.model,
                        imageChannelId: payload.channelId || target.channelId,
                        quality: target.quality,
                        size: target.size,
                    },
                });
                if (!snapshot) return;
                setMaskEditTarget((value) => (value ? { ...value, open: false } : value));
                const stored = await uploadImage(payload.markedDataUrl);
                const markedReference = { id: nanoid(), name: "mask-edit.png", type: stored.mimeType, dataUrl: stored.url, storageKey: stored.storageKey, temporary: true };
                await submitGenerationBatch({ ...snapshot, references: [markedReference] });
            } catch (error) {
                message.error(error instanceof Error ? error.message : "局部重绘失败");
            }
        });
    };

    const submitPersistentGenerationBatch = async (snapshot: RequestSnapshot) => {
        const workflowToken = snapshot.workflow ? (useUserStore.getState().user?.id ?? "") : "";
        const active = () => !snapshot.workflow || (useUserStore.getState().user?.id ?? "") === workflowToken;
        setPreviewLog(null);
        const taskCount = Math.max(1, Number(snapshot.displayConfig.count) || 1);
        const pendingLogs = Array.from({ length: taskCount }, (_, index) => {
            const id = nanoid();
            const clientTaskId = `client_image_task_${id}`;
            const task: CanvasImageTask = { id: clientTaskId, status: "queued", progress: 0, createdAt: Date.now().toString() };
            return buildLog({
                id,
                prompt: snapshot.text,
                model: snapshot.displayConfig.imageModel || snapshot.displayConfig.model,
                config: { ...snapshot.displayConfig, count: "1" },
                references: snapshot.references,
                durationMs: 0,
                successCount: 0,
                failCount: 0,
                status: "生成中",
                images: [],
                errors: [],
                errorDetails: [],
                categoryIds: activeResultCategoryId ? [activeResultCategoryId] : [],
                taskBackend: snapshot.workflow ? "workflow" : undefined,
                task,
                lastPolledAt: Date.now(),
            });
        });
        setResults((value) => mergePendingLogResults(value, pendingLogs));
        setNow(Date.now());

        const settled = await Promise.allSettled(pendingLogs.map((log, index) => createPersistentImageTask(log, snapshot, index, taskCount, workflowToken)));
        if (!active()) return;
        const createdCount = settled.filter((item) => item.status === "fulfilled").length;
        if (createdCount) message.success(`已创建 ${createdCount} 个图片任务`);
        if (createdCount < pendingLogs.length) message.warning(`${pendingLogs.length - createdCount} 个图片任务创建失败`);
    };

    const createPersistentImageTask = async (pendingLog: GenerationLog, snapshot: RequestSnapshot, index: number, taskCount: number, workflowToken: string) => {
        const active = () => !snapshot.workflow || (useUserStore.getState().user?.id ?? "") === workflowToken;
        try {
            let task: CanvasImageTask;
            if (snapshot.workflow) {
                if (!workflowToken) throw new Error(LOGIN_REQUIRED_MESSAGE);
                const channelId = snapshot.requestConfig.imageChannelId || channelIdForActiveModel(snapshot.requestConfig);
                const provider = workflowProviderFromProtocol(catalogModelProtocol(snapshot.requestConfig, snapshot.requestConfig.model, channelId));
                const mediaProvider = provider === "comfyui" || provider === "runninghub" ? provider : undefined;
                const referenceImages = await Promise.all(snapshot.references.map(async (image) => workflowMediaSource(await imageToDataUrl(image), mediaProvider)));
                if (!active()) throw new Error("登录状态已变化");
                const created = await submitWorkflowTask({
                    channelId,
                    modelKey: snapshot.requestConfig.model,
                    config: snapshot.requestConfig,
                    surface: "canvas",
                    expectedCapability: "image",
                    prompt: snapshot.text,
                    systemPrompt: snapshot.requestConfig.systemPrompt,
                    referenceImages,
                    size: snapshot.requestConfig.size,
                    quality: snapshot.requestConfig.quality,
                    count: 1,
                    source: "image-workbench",
                    sourceId: pendingLog.id,
                    clientTaskId: imageLogTaskId(pendingLog),
                });
                if (!active()) throw new Error("登录状态已变化");
                task = { id: created.id, status: created.status, progress: created.progress, source: "workflow", sourceId: pendingLog.id };
            } else {
                task = await createCanvasImageTask({ ...snapshot.requestConfig, seedIndex: index, seedCount: taskCount, count: "1" } as AiConfig & { seedIndex?: number; seedCount?: number }, snapshot.text, snapshot.references, {
                    source: "image-workbench",
                    sourceId: pendingLog.id,
                    clientTaskId: imageLogTaskId(pendingLog),
                    generation: generationFromLog(pendingLog),
                });
            }
            const nextLog = { ...pendingLog, task, lastPolledAt: Date.now() };
            await saveLog(nextLog, active);
            if (!active()) throw new Error("登录状态已变化");
            setResults((value) => updateResultByLogId(value, pendingLog.id, { taskLogId: nextLog.id, task, progress: task.progress, lastPolledAt: nextLog.lastPolledAt }));
            return nextLog;
        } catch (error) {
            if (!active()) throw error;
            const nextLog = { ...pendingLog, status: "失败" as const, durationMs: Date.now() - pendingLog.createdAt, failCount: 1, errors: [errorMessage(error)], errorDetails: [formatWorkbenchErrorDiagnostics(error)], lastPolledAt: Date.now() };
            await saveLog(nextLog, active);
            if (!active()) throw error;
            setResults((value) => updateResultByLogId(value, pendingLog.id, { status: "failed", error: nextLog.errors[0], durationMs: nextLog.durationMs, lastPolledAt: nextLog.lastPolledAt }));
            throw error;
        }
    };
    const submitGenerationBatch = async (snapshot: RequestSnapshot) => {
        if (!usesAccountProxy(snapshot.requestConfig)) {
            message.warning(LOGIN_REQUIRED_MESSAGE);
            navigate("/login?redirect=/image", { replace: true });
            return;
        }
        await submitPersistentGenerationBatch(snapshot);
    };

    const downloadImage = async (image: GeneratedImage, index: number) => {
        try {
            const dataUrl = await imageToDataUrl(image);
            const response = await requestResponse(dataUrl || image.dataUrl);
            const file = await readRemoteImageFile(response, "image-" + (index + 1), image.mimeType);
            saveAs(file, file.name);
        } catch (error) {
            message.error(error instanceof Error ? error.message : "图片下载失败");
        }
    };

    const saveResultToAssets = async (image: GeneratedImage, index: number) => {
        const log = logs.find((item) => item.images.some((candidate) => candidate.id === image.id));
        const result = results.find((item) => item.image?.id === image.id);
        const taskId = result?.task?.id || log?.task?.id || image.id;
        const outputIndex = log ? Math.max(0, log.images.findIndex((candidate) => candidate.id === image.id)) : index;
        const effectKey = materializeEffectKey(taskId, outputIndex);
        const output = result?.task?.outputs?.[outputIndex] || log?.task?.outputs?.[outputIndex];
        try {
            await insertOrReturnAsset({
                task: { id: taskId, status: "succeeded", prompt, outputs: output ? [output] : undefined, ...(log ? { generation: generationFromLog(log) } : {}) },
                output: {
                    outputIndex,
                    mediaType: "image",
                    providerArtifactRef: output?.providerArtifactRef || image.storageKey,
                    storageKey: image.storageKey,
                    materializedAssetId: output?.materializedAssetId,
                },
                effectKey,
            });
            message.success("已加入我的素材");
        } catch (error) {
            message.error(error instanceof Error ? error.message : "生成结果没有写入素材库");
        }
    };

    const createSession = () => {
        setPrompt("");
        setReferences([]);
        setResults((value) => value.filter((item) => item.status === "pending"));
        setSelectedLogIds([]);
        setPreviewLog(null);
    };

    const previewGenerationLog = async (log: GenerationLog) => {
        setPreviewLog(log);
        setPrompt(log.prompt);
        setReferences(log.references || []);
        const nextModel = log.config.imageModel || log.model;
        const nextChannelId = resolveImageChannelId(effectiveConfig, nextModel, imageTaskChannelId(log.task), log.config.imageChannelId, log.config.activeChannelId);
        if (nextModel) updateConfig("imageModel", nextModel);
        if (nextChannelId) {
            updateConfig("imageChannelId", nextChannelId);
            updateConfig("activeChannelId", nextChannelId);
        }
        if (log.config.quality) updateConfig("quality", log.config.quality);
        if (log.config.size) updateConfig("size", log.config.size);
        if (log.config.count) updateConfig("count", log.config.count);
    };

    const copyPrompt = (text: string) => {
        copyText(text, "提示词已复制");
    };

    const buildRequestSnapshot = ({
        promptText = prompt,
        referenceItems = references,
        taskCount = generationCount,
        configOverride,
    }: { promptText?: string; referenceItems?: ReferenceImage[]; taskCount?: number; configOverride?: Partial<GenerationLogConfig> } = {}) => {
        const text = promptText.trim();
        const baseConfig = { ...effectiveConfig, ...configOverride };
        const requestModel = configOverride?.imageModel || configOverride?.model || model;
        const requestChannelId = resolveImageChannelId(baseConfig, requestModel, configOverride?.imageChannelId, configOverride?.activeChannelId, baseConfig.imageChannelId, baseConfig.activeChannelId);
        const requestConfig = { ...baseConfig, model: requestModel, imageModel: requestModel, activeChannelId: requestChannelId, imageChannelId: requestChannelId, count: "1" };
        const workflow = imageUsesWorkflowProvider(requestConfig, requestModel);
        if (!text && !workflow) {
            message.error("请输入生图提示词");
            return null;
        }
        if (workflow && !token) {
            message.warning(LOGIN_REQUIRED_MESSAGE);
            return null;
        }
        if (!isAiConfigReady(requestConfig, requestModel)) {
            message.warning("请先完成配置");
            openConfigDialog(true);
            return null;
        }
        return {
            text,
            requestConfig,
            displayConfig: buildGenerationLogConfig({ ...requestConfig, count: String(taskCount) }),
            references: [...referenceItems],
            workflow,
        };
    };

    const retryResult = (result: GenerationResult) => {
        if (submittingRef.current) return;
        const retryChannelId = imageTaskChannelId(result.task);
        const snapshot = buildRequestSnapshot({
            promptText: result.prompt,
            referenceItems: result.references,
            taskCount: 1,
            configOverride: { ...result.config, ...(retryChannelId ? { imageChannelId: retryChannelId, activeChannelId: retryChannelId } : {}) },
        });
        if (!snapshot) return;
        void runWithSubmitLock(async () => {
            setResults((value) => value.filter((item) => item.id !== result.id));
            await submitGenerationBatch(snapshot);
        });
    };
    return { generate, retryLog, openMaskEdit, submitMaskEdit, downloadImage, saveResultToAssets, createSession, previewGenerationLog, copyPrompt, retryResult };
}
