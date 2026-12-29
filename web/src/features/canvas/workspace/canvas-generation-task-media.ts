

import { catalogVideoCapability, videoSupportsDraftFinalize } from "@/shared/lib/catalog-capability";
import { generationTaskErrorMessage } from "@/shared/lib/workbench-error";












import { type AiConfig } from "@/shared/lib/model-config-pure";







import { recordCommittedMediaVersion, restoreMediaFromCurrentVersion, restoreReplacedMedia, type CanvasReplacedMediaSnapshot } from "@/features/canvas/lib/canvas-media-versions";
import { type CanvasNodeData, type CanvasNodeMetadata } from "@/shared/types/canvas";



import { generationFailure, generationPrompt } from "../generation/domain/batch";
import { generationTaskCompletedStatus, generationTaskFailedStatus, generationTaskStoppedStatus } from "@/shared/lib/generation-task-status";
import { fitNodeSize } from "./utils/canvas-node-size";


const VIDEO_NODE_MAX_WIDTH = 420;
const VIDEO_NODE_MAX_HEIGHT = 420;
const NODE_STATUS_LOADING = "loading" as const;
const NODE_STATUS_SUCCESS = "success" as const;
const NODE_STATUS_ERROR = "error" as const;

import { canvasTaskHasMedia, canvasTaskMedia, parseCanvasTaskTime, type CanvasAudioApplyTask, type CanvasVideoApplyTask } from "./canvas-generation-task-types";
import { setCanvasNodeTaskProgress } from "./[id]/hooks/use-canvas-generation-store";

/** 样片原地升成片前的可恢复媒体快照（兼容 videoPreview 别名与源样片 taskId）。 */
export type VideoDraftPreviousMediaSnapshot = CanvasReplacedMediaSnapshot & {
    videoPreview?: string;
    taskId?: string;
    videoDraftSourceTaskId?: string;
};

/**
 * 样片原地升成片失败或手动停止后的回滚函数：
 * - 从 previousMedia（或当前历史版本）恢复原样片的 content / storageKey / previewContent / 尺寸 / 时长；
 * - 将 taskId 还原为原样片的 videoDraftSourceTaskId，确保可再次原位重试升成片；
 * - 恢复到可用原样片时置 status: "success"（保证节点留在 Agent 可选素材列表），无可用媒体时回落 "idle"；
 * - 同步恢复 videoDraft: true、videoDraftStage: "draft_ready" 并记录 videoDraftError。
 */
export function restoreVideoDraftAfterUpgradeFailure(
    metadata: CanvasNodeMetadata | undefined,
    errorMsg?: string,
    previousMedia?: VideoDraftPreviousMediaSnapshot,
): CanvasNodeMetadata {
    const base: CanvasNodeMetadata = { ...(metadata || {}) };
    const currentVersion = base.mediaVersions?.find((item) => item.id === base.currentMediaVersionId);
    const sourceDraftTaskId =
        previousMedia?.videoDraftSourceTaskId?.trim() ||
        previousMedia?.taskId?.trim() ||
        base.videoDraftSourceTaskId?.trim() ||
        currentVersion?.generation?.taskId?.trim() ||
        base.taskId?.trim() ||
        "";

    const afterSnapshot = previousMedia ? (restoreReplacedMedia(base, previousMedia) ?? base) : base;
    const restored = restoreMediaFromCurrentVersion(afterSnapshot) ?? afterSnapshot;

    const previewContent =
        previousMedia?.previewContent ||
        previousMedia?.videoPreview ||
        restored.previewContent ||
        currentVersion?.media.previewContent;
    const naturalWidth = previousMedia?.naturalWidth ?? restored.naturalWidth ?? currentVersion?.media.naturalWidth;
    const naturalHeight = previousMedia?.naturalHeight ?? restored.naturalHeight ?? currentVersion?.media.naturalHeight;
    const durationMs = previousMedia?.durationMs ?? currentVersion?.media.durationMs ?? restored.durationMs;
    const trimmedError = typeof errorMsg === "string" && errorMsg.trim() ? errorMsg.trim() : undefined;
    const hasRestoredMedia = Boolean(restored.content || restored.storageKey);

    return {
        ...restored,
        ...(previewContent !== undefined ? { previewContent } : {}),
        ...(naturalWidth !== undefined ? { naturalWidth } : {}),
        ...(naturalHeight !== undefined ? { naturalHeight } : {}),
        ...(durationMs !== undefined ? { durationMs } : {}),
        status: hasRestoredMedia ? NODE_STATUS_SUCCESS : "idle",
        videoDraft: true,
        videoDraftStage: "draft_ready",
        ...(sourceDraftTaskId ? { taskId: sourceDraftTaskId, videoDraftSourceTaskId: sourceDraftTaskId } : {}),
        videoDraftError: trimmedError,
        errorDetails: undefined,
        generationFailure: undefined,
        clientTaskId: undefined,
        taskBackend: undefined,
    };
}

/** 视频/音频生成任务应用到画布节点：单源统一完成状态更新、样片生命周期迁移与媒体落盘。 */
function videoTaskCompleted(task: CanvasVideoApplyTask) {
    return canvasTaskHasMedia(task, "video") || generationTaskCompletedStatus(task.status);
}

function parseCanvasVideoTaskSize(value: unknown, fallback: { width: number; height: number }) {
    const match = typeof value === "string" ? value.match(/^(\d+)x(\d+)$/) : null;
    return { width: match ? Number(match[1]) : fallback.width, height: match ? Number(match[2]) : fallback.height };
}

export function applyCanvasVideoTaskUpdate(
    nodes: CanvasNodeData[],
    nodeId: string,
    task: CanvasVideoApplyTask,
    config: AiConfig,
    startedAt: number,
    fallbackSize: { width: number; height: number },
    clientTaskId?: string,
    previousMedia?: VideoDraftPreviousMediaSnapshot,
    projectId?: string,
): CanvasNodeData[] {
    const target = nodes.find((node) => node.id === nodeId);
    if (!target || target.metadata?.status === "stopped" || (target.metadata?.status === "stopping" && !videoTaskCompleted(task)) || (clientTaskId && target.metadata?.clientTaskId !== clientTaskId)) return nodes;
    let mutated = false;
    const updated = nodes.map((node) => {
        if (node.id !== nodeId) return node;
        const media = canvasTaskMedia(task, "video");
        const rawProgress = typeof task.progress === "number" ? Math.max(0, Math.min(100, task.progress)) : undefined;
        const url = media.urls[0] || "";
        const hasMedia = Boolean(url || media.storageKey);
        const completed = generationTaskCompletedStatus(task.status) || hasMedia;
        const stopped = generationTaskStoppedStatus(task.status) && !hasMedia;
        const failed = generationTaskFailedStatus(task.status) || (completed && !hasMedia);
        const taskStartedAt = parseCanvasTaskTime(task.startedAt ?? task.createdAt) || startedAt;
        const beforeStage = node.metadata?.videoDraftStage;
        const isFinalUpgrading = beforeStage === "final_generating";
        const draft = isFinalUpgrading
            ? false
            : node.metadata?.taskBackend !== "workflow" &&
              (task.draft ??
                  (node.metadata?.videoDraft === true &&
                      videoSupportsDraftFinalize(
                          catalogVideoCapability(
                              config,
                              task.model || config.model,
                              node.metadata?.channelId || config.videoChannelId,
                          ),
                      )));
        const nextStatus: CanvasNodeMetadata["status"] = stopped ? "stopped" : failed ? NODE_STATUS_ERROR : completed ? NODE_STATUS_SUCCESS : NODE_STATUS_LOADING;
        const nextTaskId = task.id || node.metadata?.taskId;
        const nextModel = task.model || config.model;
        const nextSize = task.size || node.metadata?.size || config.size;
        const nextSeconds = task.videoSeconds || node.metadata?.seconds || config.videoSeconds;
        const nextVquality = node.metadata?.vquality || config.vquality;
        const rawNextMode = node.metadata?.mode || config.videoMode;
        const nextMode = isFinalUpgrading && rawNextMode === "draft" ? undefined : rawNextMode;
        const nextNegativePrompt = node.metadata?.negativePrompt || config.videoNegativePrompt;
        const nextGenerateAudio = node.metadata?.generateAudio || config.videoGenerateAudio;
        const nextCharacterOrientation = node.metadata?.characterOrientation || config.videoCharacterOrientation;
        const nextWatermark = node.metadata?.watermark || config.videoWatermark;
        const nextDraftSourceTaskId = isFinalUpgrading
            ? node.metadata?.videoDraftSourceTaskId
            : draft
              ? task.id || node.metadata?.videoDraftSourceTaskId
              : node.metadata?.videoDraftSourceTaskId;
        const nextRunningDraftStage: CanvasNodeMetadata["videoDraftStage"] = isFinalUpgrading
            ? "final_generating"
            : draft
              ? "draft_generating"
              : beforeStage;
        const nextAssetId = task.outputs?.find((output) => output.materializedAssetId)?.materializedAssetId
            || (completed && hasMedia && !(url === node.metadata?.content && media.storageKey === node.metadata?.storageKey) ? undefined : node.metadata?.assetId);
        // 在途视频任务轮询仅写入纯内存进度，绝不因轮询进度脏写持久文档。
        if (!completed && !failed && !stopped) {
            if (projectId && rawProgress !== undefined) {
                setCanvasNodeTaskProgress(projectId, nodeId, rawProgress);
            }
            const unchanged =
                node.metadata?.status === nextStatus &&
                node.metadata?.errorDetails === undefined &&
                node.metadata?.generationFailure === undefined &&
                node.metadata?.model === nextModel &&
                node.metadata?.size === nextSize &&
                node.metadata?.seconds === nextSeconds &&
                node.metadata?.vquality === nextVquality &&
                node.metadata?.mode === nextMode &&
                node.metadata?.negativePrompt === nextNegativePrompt &&
                node.metadata?.generateAudio === nextGenerateAudio &&
                node.metadata?.characterOrientation === nextCharacterOrientation &&
                node.metadata?.watermark === nextWatermark &&
                node.metadata?.startedAt === taskStartedAt &&
                node.metadata?.videoDraft === draft &&
                node.metadata?.videoDraftStage === nextRunningDraftStage &&
                node.metadata?.videoDraftSourceTaskId === nextDraftSourceTaskId &&
                node.metadata?.taskId === nextTaskId &&
                node.metadata?.outputIndex === 0 &&
                node.metadata?.assetId === nextAssetId;
            if (unchanged) return node;
            mutated = true;
            return {
                ...node,
                metadata: {
                    ...node.metadata,
                    status: nextStatus,
                    errorDetails: undefined,
                    generationFailure: undefined,
                    model: nextModel,
                    size: nextSize,
                    seconds: nextSeconds,
                    vquality: nextVquality,
                    mode: nextMode,
                    negativePrompt: nextNegativePrompt,
                    generateAudio: nextGenerateAudio,
                    characterOrientation: nextCharacterOrientation,
                    watermark: nextWatermark,
                    startedAt: taskStartedAt,
                    videoDraft: draft,
                    videoDraftStage: nextRunningDraftStage,
                    videoDraftSourceTaskId: nextDraftSourceTaskId,
                    taskId: nextTaskId,
                    outputIndex: 0,
                    assetId: nextAssetId,
                },
            };
        }
        if (projectId) setCanvasNodeTaskProgress(projectId, nodeId, null);
        mutated = true;

        // 原地升成片失败或手动停止：单源直接回滚到可用原样片，不留脏终态。
        if (isFinalUpgrading && (!completed || !hasMedia || failed || stopped)) {
            const errorMessage = stopped
                ? "已停止生成成片"
                : generationTaskErrorMessage(task) || (completed ? "视频生成完成但没有返回视频地址" : "生成成片失败");
            return {
                ...node,
                metadata: restoreVideoDraftAfterUpgradeFailure(
                    {
                        ...node.metadata,
                        videoDraftSourceTaskId: node.metadata?.videoDraftSourceTaskId,
                        videoDraftResolution: node.metadata?.videoDraftResolution,
                    },
                    errorMessage,
                    previousMedia,
                ),
            };
        }

        const resolvedFinalResolution = isFinalUpgrading
            ? node.metadata?.videoDraftResolution || nextVquality
            : undefined;
        const terminalDraftMetadata: Partial<CanvasNodeMetadata> = isFinalUpgrading
            ? {
                  mode: nextMode,
                  videoDraft: false,
                  videoDraftStage: "final_ready",
                  videoDraftSourceTaskId: undefined,
                  ...(resolvedFinalResolution ? { videoDraftResolution: resolvedFinalResolution } : {}),
                  videoDraftError: undefined,
                  videoDraftReferenceOnly: undefined,
              }
            : completed && hasMedia && !failed
              ? {
                    videoDraft: draft,
                    videoDraftStage: draft ? "draft_ready" : undefined,
                    videoDraftSourceTaskId: draft ? nextTaskId || node.metadata?.videoDraftSourceTaskId : undefined,
                    videoDraftError: undefined,
                }
              : {
                    videoDraft: draft,
                    videoDraftStage: undefined,
                    videoDraftSourceTaskId: draft ? nextDraftSourceTaskId : node.metadata?.videoDraftSourceTaskId,
                };

        const metadata: CanvasNodeMetadata = {
            ...node.metadata,
            status: nextStatus,
            errorDetails: failed ? generationTaskErrorMessage(task) || (completed ? "视频生成完成但没有返回视频地址" : "视频生成失败") : undefined,
            generationFailure: failed ? generationFailure(task.error, generationPrompt(node.metadata)) : undefined,
            model: nextModel,
            size: nextSize,
            seconds: nextSeconds,
            vquality: nextVquality,
            mode: nextMode,
            negativePrompt: nextNegativePrompt,
            generateAudio: nextGenerateAudio,
            characterOrientation: nextCharacterOrientation,
            watermark: nextWatermark,
            startedAt: taskStartedAt,
            durationMs: completed && hasMedia && media.durationMs ? media.durationMs : Date.now() - taskStartedAt,
            taskId: nextTaskId,
            outputIndex: 0,
            assetId: nextAssetId,
            ...terminalDraftMetadata,
        };
        if (!completed || !hasMedia) {
            if (failed || stopped) {
                const restored = restoreReplacedMedia(metadata, previousMedia) ?? restoreMediaFromCurrentVersion(metadata);
                if (restored && restored !== metadata) return { ...node, metadata: restored };
            }
            return { ...node, metadata };
        }
        const taskSize = task.mediaSize?.content === url ? task.mediaSize : parseCanvasVideoTaskSize(task.size, fallbackSize);
        const videoSize = fitNodeSize(taskSize.width, taskSize.height, VIDEO_NODE_MAX_WIDTH, VIDEO_NODE_MAX_HEIGHT);
        return recordCommittedMediaVersion({
            ...node,
            width: videoSize.width,
            height: videoSize.height,
            position: { x: node.position.x + node.width / 2 - videoSize.width / 2, y: node.position.y + node.height / 2 - videoSize.height / 2 },
            metadata: {
                ...metadata,
                content: url,
                storageKey: media.storageKey || "",
                status: NODE_STATUS_SUCCESS,
                naturalWidth: taskSize.width,
                naturalHeight: taskSize.height,
                bytes: media.bytes || 0,
                mimeType: media.mimeType || "video/mp4",
            },
        });
    });
    return mutated ? updated : nodes;
}


export function applyCanvasAudioTaskUpdate(nodes: CanvasNodeData[], nodeId: string, task: CanvasAudioApplyTask, startedAt: number, clientTaskId?: string, previousMedia?: CanvasReplacedMediaSnapshot, projectId?: string): CanvasNodeData[] {
    const target = nodes.find((node) => node.id === nodeId);
    const media = canvasTaskMedia(task, "audio");
    const hasMedia = Boolean(media.urls.length || media.storageKey);
    if (!target || target.metadata?.status === "stopped" || (target.metadata?.status === "stopping" && !generationTaskCompletedStatus(task.status) && !hasMedia) || (clientTaskId && target.metadata?.clientTaskId !== clientTaskId)) return nodes;
    let mutated = false;
    const updated = nodes.map((node) => {
        if (node.id !== nodeId) return node;
        const rawProgress = typeof task.progress === "number" ? Math.max(0, Math.min(100, task.progress)) : undefined;
        const url = media.urls[0] || "";
        const completed = generationTaskCompletedStatus(task.status) || hasMedia;
        const stopped = generationTaskStoppedStatus(task.status) && !hasMedia;
        const failed = generationTaskFailedStatus(task.status) || (completed && !hasMedia);
        const taskStartedAt = parseCanvasTaskTime(task.startedAt ?? task.createdAt) || startedAt;
        const nextStatus: CanvasNodeMetadata["status"] = stopped ? "stopped" : failed ? NODE_STATUS_ERROR : completed ? NODE_STATUS_SUCCESS : NODE_STATUS_LOADING;
        const nextTaskId = task.id || node.metadata?.taskId;
        const nextAssetId = task.outputs?.find((output) => output.materializedAssetId)?.materializedAssetId
            || (completed && hasMedia && !(url === node.metadata?.content && media.storageKey === node.metadata?.storageKey) ? undefined : node.metadata?.assetId);
        // 在途音频任务轮询仅写入纯内存进度，绝不因轮询进度脏写持久文档。
        if (!completed && !failed && !stopped) {
            if (projectId && rawProgress !== undefined) {
                setCanvasNodeTaskProgress(projectId, nodeId, rawProgress);
            }
            const unchanged =
                node.metadata?.status === nextStatus &&
                node.metadata?.errorDetails === undefined &&
                node.metadata?.generationFailure === undefined &&
                node.metadata?.startedAt === taskStartedAt &&
                node.metadata?.taskId === nextTaskId &&
                node.metadata?.outputIndex === 0 &&
                node.metadata?.assetId === nextAssetId;
            if (unchanged) return node;
            mutated = true;
            return {
                ...node,
                metadata: {
                    ...node.metadata,
                    status: nextStatus,
                    errorDetails: undefined,
                    generationFailure: undefined,
                    startedAt: taskStartedAt,
                    taskId: nextTaskId,
                    outputIndex: 0,
                    assetId: nextAssetId,
                },
            };
        }
        if (projectId) setCanvasNodeTaskProgress(projectId, nodeId, null);
        mutated = true;
        const metadata: CanvasNodeMetadata = {
            ...node.metadata,
            status: nextStatus,
            errorDetails: failed ? generationTaskErrorMessage(task) || "音频生成失败" : undefined,
            generationFailure: failed ? generationFailure(task.error, generationPrompt(node.metadata)) : undefined,
            startedAt: taskStartedAt,
            durationMs: Date.now() - taskStartedAt,
            taskId: nextTaskId,
            outputIndex: 0,
            assetId: nextAssetId,
        };
        if (!completed || !hasMedia) {
            if (failed || stopped) {
                const restored = restoreReplacedMedia(metadata, previousMedia) ?? restoreMediaFromCurrentVersion(metadata);
                if (restored && restored !== metadata) return { ...node, metadata: restored };
            }
            return { ...node, metadata };
        }
        return recordCommittedMediaVersion({
            ...node,
            metadata: {
                ...metadata,
                content: url,
                storageKey: media.storageKey || "",
                status: NODE_STATUS_SUCCESS,
                bytes: media.bytes || 0,
                mimeType: media.mimeType || "audio/mpeg",
            },
        });
    });
    return mutated ? updated : nodes;
}

