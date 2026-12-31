/**
 * 单图去背景（透明主体 cutout）任务执行管线（归属 features/assets，通过 index.ts 供画布合法单向复用）：
 * - 复用 shared 单源选模器 selectTransparentBackgroundRemovalModel 与规范提示词；
 * - 走标准生图任务提交、轮询与物化管线，彻底斩断 shared -> runtime-bridge 逆向依赖。
 */
import { nanoid } from "nanoid";

import { canvasImageTaskErrorMessage, imageTaskMediaURLs, type CanvasImageTask } from "@/shared/api/image";
import { resolveResourceUrl } from "@/shared/api/resources";
import { buildAssetGenerationInfo, type AssetGenerationInfo } from "@/shared/lib/asset-generation";
import { generationTaskCompletedStatus, generationTaskFailedStatus, generationTaskStoppedStatus } from "@/shared/lib/generation-task-status";
import { buildSharedRemoveBackgroundPrompt } from "@/shared/lib/image-reference-prompt";
import type { AiConfig } from "@/shared/lib/model-config-pure";
import { selectTransparentBackgroundRemovalModel } from "@/shared/lib/model-image-capability";
import { pollTaskUntilTerminal } from "@/shared/lib/task-polling";
import { resolveImageUrl, uploadImage } from "@/shared/media/image-storage";
import { createCanvasImageTask, materializeImageOutputs, pollCanvasImageTaskStatus } from "@/shared/runtime-bridge";
import type { ReferenceImage } from "@/shared/types/image";

const CUTOUT_POLL_ATTEMPTS = 180;
const CUTOUT_POLL_INTERVAL_MS = 1500;

function isTerminalTaskStatus(status?: string): boolean {
    return generationTaskCompletedStatus(status) || generationTaskFailedStatus(status) || generationTaskStoppedStatus(status);
}

async function resolveCutoutTaskAsset(
    finalTask: CanvasImageTask,
    clientTaskId: string,
    prompt: string,
    generation?: AssetGenerationInfo,
): Promise<{ storageKey: string; previewUrl: string }> {
    const mediaUrls = imageTaskMediaURLs(finalTask);
    if (generationTaskFailedStatus(finalTask.status) || (!generationTaskCompletedStatus(finalTask.status) && !mediaUrls.length)) {
        throw new Error(canvasImageTaskErrorMessage(finalTask) || "商品图一键去背失败");
    }
    let storageKey = (finalTask.storageKey || "").trim();
    let previewUrl = (finalTask.url || mediaUrls[0] || "").trim();
    if (!storageKey && (finalTask.outputs?.length || finalTask.resultJson)) {
        const materialized = await materializeImageOutputs({
            taskId: finalTask.id || clientTaskId,
            prompt,
            resultJson: finalTask.resultJson,
            generation: finalTask.generation || generation,
            outputs: (finalTask.outputs || []).map((o, i) => ({
                outputIndex: o.outputIndex ?? i,
                mediaType: o.mediaType || "image",
                providerArtifactRef: o.providerArtifactRef,
                materializedAssetId: o.materializedAssetId,
            })),
        });
        if (materialized[0]) {
            storageKey = materialized[0].storageKey;
            previewUrl = materialized[0].url || previewUrl;
        }
    }
    if (!storageKey && previewUrl) {
        const uploaded = await uploadImage(previewUrl);
        storageKey = uploaded.storageKey;
        previewUrl = uploaded.url || previewUrl;
    }
    if (!storageKey && !previewUrl) throw new Error("去背景任务未返回有效图片");
    return { storageKey, previewUrl: previewUrl || resolveResourceUrl(storageKey, "") };
}

export async function runImageBackgroundRemovalTask(params: {
    config: AiConfig;
    modelOverride?: string;
    imageId?: string;
    imageName?: string;
    storageKey?: string;
    previewUrl?: string;
    source?: "canvas" | "image-workbench" | "workflow";
    sourceId?: string;
    signal?: AbortSignal;
}): Promise<{ storageKey: string; previewUrl: string; stopped?: boolean }> {
    const { config, modelOverride, imageId, imageName = "product.png", storageKey, previewUrl, source = "canvas", sourceId = "", signal } = params;
    const model = modelOverride?.trim() || selectTransparentBackgroundRemovalModel(config) || config.imageModel || config.model || "";
    if (!model) throw new Error("当前暂无可用的去背景或图片编辑模型，请先配置模型");

    const sourceUrl = storageKey ? await resolveImageUrl(storageKey, previewUrl || "") : previewUrl || "";
    if (!sourceUrl && !storageKey) throw new Error("找不到该商品原图，无法执行一键去背");

    const prompt = buildSharedRemoveBackgroundPrompt();
    const taskConfig: AiConfig = {
        ...config,
        model,
        imageModel: model,
        count: "1",
        transparentBackground: "true",
        imageOutputFormat: "png",
        imageParameters: { ...config.imageParameters, transparentBackground: true },
    };
    const generation = buildAssetGenerationInfo({ ...taskConfig, model });
    const clientTaskId = `product-cutout-${nanoid(12)}`;
    const reference: ReferenceImage = {
        id: imageId || nanoid(8),
        name: imageName,
        type: "image/png",
        dataUrl: sourceUrl,
        url: sourceUrl,
        ...(storageKey ? { storageKey } : {}),
    };

    const created = await createCanvasImageTask(taskConfig, prompt, [reference], {
        signal,
        source,
        sourceId,
        nodeId: `product-cutout-${imageId || "img"}`,
        clientTaskId,
        generation,
    });
    const finalTask =
        isTerminalTaskStatus(created.status) || imageTaskMediaURLs(created).length
            ? created
            : await pollTaskUntilTerminal<CanvasImageTask>({
                  taskId: created.id || clientTaskId,
                  fetchTask: (id, pollSignal) => pollCanvasImageTaskStatus(id, pollSignal, generation),
                  status: (task) => task.status,
                  signal,
                  attempts: CUTOUT_POLL_ATTEMPTS,
                  intervalMs: CUTOUT_POLL_INTERVAL_MS,
              });
    signal?.throwIfAborted();
    if (generationTaskStoppedStatus(finalTask.status)) {
        return { storageKey: "", previewUrl: "", stopped: true };
    }
    return resolveCutoutTaskAsset(finalTask, clientTaskId, prompt, generation);
}
