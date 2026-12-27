import { canvasImageTaskErrorMessage, imageTaskMediaURLs, type CanvasImageTask } from "@/shared/api/image";
import { runCanvasTextTask } from "@/shared/api/generation-task/generation-task";
import { parseBackendGenerationResult } from "@/shared/api/generation-task/generation-task-media";
import type { AssetGenerationInfo } from "@/shared/lib/asset-generation";
import { readImageMeta } from "@/shared/lib/image-utils";
import type { AiConfig } from "@/shared/lib/model-config-pure";
import { resolveImageUrl, uploadImage } from "@/shared/media/image-storage";
import { generationTaskCompletedStatus, generationTaskFailedStatus, generationTaskStoppedStatus } from "@/shared/lib/generation-task-status";
import { pollTaskUntilTerminal } from "@/shared/lib/task-polling";
import { createCanvasImageTask, materializeImageOutputs, pollCanvasImageTaskStatus } from "@/shared/runtime-bridge";
import type { CanvasNodeData } from "@/shared/types/canvas";
import type { ReferenceImage } from "@/shared/types/image";
import type {
    ImageLayerLocalMaterializeInput,
    ImageLayerMaterializeInput,
    ImageLayerMaterializedImage,
    ImageLayerPlanInput,
    ImageLayerSubmitInput,
    ImageLayerTaskRawResult,
} from "../application/image-layer-decomposition";
import { imageLayerPlanningPrompt } from "../domain/image-layer-plan";
import type { ImageLayerResultRaster } from "../domain/image-layer-result";
import { decodeLayer } from "@/features/canvas/services/canvas-image-layer-compositor";
import { extractRegionDataUrl } from "./image-data";

/** 识图规划适配器：提交普通 canvas_text 文本模型 + 参考图任务，返回规划文本由纯领域层解析。 */
export async function planCanvasImageLayers(
    input: ImageLayerPlanInput & { projectId: string },
): Promise<{ text: string; taskId?: string; model?: string }> {
    input.signal.throwIfAborted();
    const model = input.plannerModel.trim();
    const resolved: AiConfig = {
        ...input.config,
        model,
        textModel: model,
        ...(input.plannerChannelId
            ? { textChannelId: input.plannerChannelId, activeChannelId: input.plannerChannelId }
            : {}),
    };
    const url = await imageToLayerDataUrl(input.source);
    input.signal.throwIfAborted();
    const prompt = imageLayerPlanningPrompt(input.prompt, input.canvas, "recompose");
    const task = await runCanvasTextTask({
        config: resolved,
        model,
        prompt,
        messages: [
            {
                role: "user",
                content: [
                    { type: "text", text: prompt },
                    { type: "image_url", image_url: { url } },
                ],
            },
        ],
        signal: input.signal,
        onTaskCreated: input.onTaskCreated,
        operation: "image-layer-plan",
        source: "canvas",
        sourceId: input.projectId,
        nodeId: `${input.source.id}-layer-plan`,
        ...(input.clientTaskId ? { clientTaskId: input.clientTaskId } : {}),
    });
    const direct = typeof task.text === "string" ? task.text : "";
    const parsed = direct.trim() ? direct : parseBackendGenerationResult(task).text || "";
    const taskModel = typeof task.model === "string" && task.model.trim() ? task.model.trim() : model;
    return { text: parsed, taskId: task.id, model: taskModel };
}

async function imageToLayerDataUrl(node: CanvasNodeData) {
    const url = node.metadata?.storageKey ? await resolveImageUrl(node.metadata.storageKey, node.metadata.content || "") : node.metadata?.content || "";
    if (!url) throw new Error("找不到图片原件");
    return url;
}

/** 读取源图真实像素尺寸；优先使用节点已缓存的自然尺寸，避免重复解码。 */
export async function inspectCanvasImageLayerSource(node: CanvasNodeData, signal: AbortSignal): Promise<{ width: number; height: number }> {
    signal.throwIfAborted();
    const cachedWidth = node.metadata?.naturalWidth;
    const cachedHeight = node.metadata?.naturalHeight;
    if (cachedWidth && cachedHeight && Number.isSafeInteger(cachedWidth) && Number.isSafeInteger(cachedHeight)) {
        return { width: cachedWidth, height: cachedHeight };
    }
    const url = await imageToLayerDataUrl(node);
    signal.throwIfAborted();
    const meta = await readImageMeta(url);
    return { width: meta.width, height: meta.height };
}

function rawLayerTaskResult(final: CanvasImageTask, fallbackGeneration?: AssetGenerationInfo): ImageLayerTaskRawResult {
    if (generationTaskStoppedStatus(final.status)) return { status: "stopped", taskId: final.id, detail: "图层拆分已停止" };
    const hasMedia = imageTaskMediaURLs(final).length > 0;
    if (generationTaskFailedStatus(final.status) || (!generationTaskCompletedStatus(final.status) && !hasMedia)) {
        return { status: "failed", taskId: final.id, detail: canvasImageTaskErrorMessage(final) || "图层拆分失败" };
    }
    if (!hasMedia) return { status: "failed", taskId: final.id, detail: "图层拆分任务没有返回图片" };
    return {
        status: "succeeded",
        taskId: final.id,
        resultJson: final.resultJson,
        outputs: final.outputs,
        generation: final.generation || fallbackGeneration,
    };
}

/**
 * 图层拆分任务适配器：携带稳定幂等 clientTaskId 提交普通 canvas_image 任务并复用共享轮询/取消语义。
 * 这里不写画布；成功结果交给应用服务验收与原子提交，失败/取消返回明确状态。
 */
export async function runCanvasImageLayerDecompositionTask(
    input: ImageLayerSubmitInput & { source: CanvasNodeData; projectId: string; generation?: AssetGenerationInfo },
): Promise<ImageLayerTaskRawResult> {
    input.signal.throwIfAborted();
    const pollProgress = (current: CanvasImageTask) => {
        if (typeof current.progress === "number") {
            const percent = Math.max(40, Math.min(88, Math.round(40 + Math.max(0, Math.min(100, current.progress)) * 0.48)));
            input.onProgress?.({ stage: "extract", percent, detail: "正在拆分图层..." });
        }
    };
    const url = input.reference
        ? (input.reference.storageKey ? await resolveImageUrl(input.reference.storageKey, input.reference.url) : input.reference.url)
        : await imageToLayerDataUrl(input.source);
    input.signal.throwIfAborted();
    const reference: ReferenceImage = {
        id: input.reference ? `${input.source.id}-layer-${input.clientTaskId}` : input.source.id,
        name: input.reference?.title ? `${input.reference.title}.png` : `image-${input.source.id}.png`,
        type: input.reference?.mimeType || input.source.metadata?.mimeType || "image/png",
        dataUrl: url,
        url,
        ...(input.reference?.storageKey ? { storageKey: input.reference.storageKey } : !input.reference && input.source.metadata?.storageKey ? { storageKey: input.source.metadata.storageKey } : {}),
    };
    const created = await createCanvasImageTask(
        { ...input.config, count: "1" },
        input.taskPrompt,
        [reference],
        {
            signal: input.signal,
            nodeId: `${input.source.id}-layers-${input.clientTaskId}`,
            sourceId: input.projectId,
            clientTaskId: input.clientTaskId,
            generation: input.generation,
        },
    );
    if (created.id) input.onTaskCreated?.(created.id);
    let final = created;
    if (!isTerminalTaskStatus(created.status) && !imageTaskMediaURLs(created).length) {
        const taskId = created.id || input.clientTaskId;
        final = await pollTaskUntilTerminal<CanvasImageTask>({
            taskId,
            fetchTask: async (id, pollSignal) => {
                const current = await pollCanvasImageTaskStatus(id, pollSignal, input.generation);
                pollProgress(current);
                return current;
            },
            status: (task) => task.status,
            signal: input.signal,
            attempts: 600,
            intervalMs: 1500,
        });
    }
    input.signal.throwIfAborted();
    return rawLayerTaskResult(final, input.generation);
}

function isTerminalTaskStatus(status?: string) {
    return generationTaskCompletedStatus(status) || generationTaskFailedStatus(status) || generationTaskStoppedStatus(status);
}

async function inspectMaterializedLayer(image: ImageLayerMaterializedImage): Promise<ImageLayerResultRaster> {
    try {
        const decoded = await decodeLayer({ dataUrl: image.url, storageKey: image.storageKey });
        try {
            return { nonempty: decoded.info.nonempty, transparent: decoded.info.transparent, width: decoded.info.width, height: decoded.info.height };
        } finally {
            decoded.bitmap.close();
        }
    } catch {
        return { nonempty: false };
    }
}

/** 资产物化适配器：复用统一素材物化流程，并读取每层真实 alpha 供领域层验收。 */
export async function materializeCanvasImageLayerOutputs(input: ImageLayerMaterializeInput): Promise<ImageLayerMaterializedImage[]> {
    input.signal.throwIfAborted();
    const images = await materializeImageOutputs({
        taskId: input.taskId || `layer-decomposition-${Date.now()}`,
        prompt: input.prompt,
        resultJson: input.resultJson,
        generation: input.generation,
        outputs: (input.outputs || []).map((output, index) => ({
            outputIndex: output.outputIndex ?? index,
            mediaType: output.mediaType || "image",
            providerArtifactRef: output.providerArtifactRef,
            storageKey: output.storageKey,
            url: output.url,
            mimeType: output.mimeType,
            bytes: output.bytes,
            width: output.width,
            height: output.height,
        })),
    });
    input.signal.throwIfAborted();
    const result: ImageLayerMaterializedImage[] = [];
    for (const image of images) {
        input.signal.throwIfAborted();
        const raster = await inspectMaterializedLayer({ ...image });
        result.push({
            url: image.url,
            storageKey: image.storageKey,
            width: image.width,
            height: image.height,
            bytes: image.bytes,
            mimeType: image.mimeType,
            assetId: image.assetId,
            raster,
        });
    }
    return result;
}

/**
 * 本地图层物化（零成本）：
 * - source 直接复用原件（不调用模型、不重新编码）；
 * - source-region 从原件按像素裁取并输出原画布尺寸的透明 PNG，位置保持不变。
 */
export async function materializeCanvasImageLayerLocal(input: ImageLayerLocalMaterializeInput): Promise<ImageLayerMaterializedImage> {
    input.signal.throwIfAborted();
    if (input.extraction.method === "source") {
        const url = await imageToLayerDataUrl(input.source);
        input.signal.throwIfAborted();
        const decoded = await decodeLayer({ dataUrl: url, storageKey: input.source.metadata?.storageKey });
        try {
            const width = input.source.metadata?.naturalWidth || decoded.info.width;
            const height = input.source.metadata?.naturalHeight || decoded.info.height;
            return {
                url: input.source.metadata?.content || url,
                ...(input.source.metadata?.storageKey ? { storageKey: input.source.metadata.storageKey } : {}),
                width,
                height,
                ...(input.source.metadata?.bytes !== undefined ? { bytes: input.source.metadata.bytes } : {}),
                mimeType: input.source.metadata?.mimeType || "image/png",
                ...(input.source.metadata?.assetId ? { assetId: input.source.metadata.assetId } : {}),
                raster: { nonempty: decoded.info.nonempty, transparent: decoded.info.transparent, width: decoded.info.width, height: decoded.info.height },
            };
        } finally {
            decoded.bitmap.close();
        }
    }
    if (input.extraction.method !== "source-region" || !input.extraction.region) throw new Error("本地图层提取缺少原图区域");
    const url = await imageToLayerDataUrl(input.source);
    input.signal.throwIfAborted();
    const dataUrl = await extractRegionDataUrl(url, input.extraction.region, input.canvas);
    input.signal.throwIfAborted();
    const uploaded = await uploadImage(dataUrl);
    input.signal.throwIfAborted();
    const raster = await inspectMaterializedLayer({ url: uploaded.url, storageKey: uploaded.storageKey });
    return { ...uploaded, raster };
}
