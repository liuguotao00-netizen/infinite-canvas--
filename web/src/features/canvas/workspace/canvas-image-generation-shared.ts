import type { CanvasImageTask } from "@/shared/api/image";
import { withGenerationDuration, type AssetGenerationInfo } from "@/shared/lib/asset-generation";
import type { AiConfig } from "@/shared/lib/model-config-pure";
import { deleteStoredImages, resolveImageUrl, uploadImage } from "@/shared/media/image-storage";
import { CanvasNodeType, type CanvasConnection, type CanvasImageGenerationType, type CanvasNodeData, type CanvasNodeMetadata } from "@/shared/types/canvas";
import type { ReferenceImage } from "@/shared/types/image";

import { applyCanvasImageTaskConnections, applyCanvasImageTaskUpdate, applyGenerationTaskResultToNodes } from "./canvas-generation-task-sync";
import type { CanvasGenerationHost } from "./canvas-generation-executor-types";
import type { CanvasImageAngleParams } from "./components/canvas-node-angle-dialog";

/** 图片/全景图生成执行器共享的状态常量、元数据构造与结果提交辅助。 */
export const NODE_STATUS_LOADING = "loading" as const;
export const NODE_STATUS_SUCCESS = "success" as const;
export const NODE_STATUS_ERROR = "error" as const;

const STORAGE_KEY_PATTERN = /^(image|resource):/;

function referenceUrl(image: ReferenceImage) {
    const storageKey = image.storageKey?.trim();
    if (storageKey) return storageKey;
    const url = image.url?.trim();
    if (url && !url.startsWith("data:") && !url.startsWith("blob:")) return url;
    const dataUrl = image.dataUrl?.trim();
    if (dataUrl && !dataUrl.startsWith("data:") && !dataUrl.startsWith("blob:")) return dataUrl;
    return undefined;
}

function dataUrlToUploadInput(dataUrl: string, name: string, fallbackType: string): File | string {
    const match = /^data:([^;,]+)?(;base64)?,(.*)$/i.exec(dataUrl.trim());
    if (!match) return dataUrl;
    const mimeType = match[1]?.trim() || fallbackType || "image/png";
    const isBase64 = Boolean(match[2]);
    const payload = match[3] || "";
    try {
        let bytes: Uint8Array<ArrayBuffer>;
        if (isBase64) {
            const binary = atob(payload);
            bytes = new Uint8Array(new ArrayBuffer(binary.length));
            for (let index = 0; index < binary.length; index += 1) {
                bytes[index] = binary.charCodeAt(index);
            }
        } else {
            const encoded = new TextEncoder().encode(decodeURIComponent(payload));
            bytes = new Uint8Array(new ArrayBuffer(encoded.length));
            bytes.set(encoded);
        }
        return new File([bytes], name || "reference.png", { type: mimeType });
    } catch {
        // 兼容非严格 base64（例如单元测试中的占位 dataUrl）：降级编码为有效 File 避免走网络 fetch。
        const encoded = new TextEncoder().encode(payload);
        const bytes = new Uint8Array(new ArrayBuffer(encoded.length));
        bytes.set(encoded);
        return new File([bytes], name || "reference.png", { type: mimeType });
    }
}

async function persistSingleImageReference(
    image: ReferenceImage,
    signal?: AbortSignal,
): Promise<{ reference: ReferenceImage; uploadedKey?: string }> {
    signal?.throwIfAborted();
    if (referenceUrl(image)) {
        return { reference: image };
    }
    const rawSource = (image.dataUrl || image.url || "").trim();
    if (!rawSource) {
        throw new Error("参考图片数据为空，无法上传");
    }
    const uploadInput = rawSource.startsWith("data:")
        ? dataUrlToUploadInput(rawSource, image.name || "reference.png", image.type || "image/png")
        : rawSource;
    const uploaded = await uploadImage(uploadInput);
    const persistedKey = uploaded.storageKey?.trim();
    const persistedUrl = uploaded.url?.trim();
    const durableUrl = persistedUrl && !persistedUrl.startsWith("data:") && !persistedUrl.startsWith("blob:") ? persistedUrl : undefined;
    if (!persistedKey && !durableUrl) {
        throw new Error("参考图片持久化失败，缺少可用存储标识");
    }
    return {
        reference: {
            ...image,
            ...(persistedKey ? { storageKey: persistedKey } : {}),
            ...(durableUrl ? { url: durableUrl } : {}),
            type: uploaded.mimeType || image.type,
            ...(uploaded.bytes ? { bytes: uploaded.bytes } : {}),
            ...(uploaded.width ? { width: uploaded.width } : {}),
            ...(uploaded.height ? { height: uploaded.height } : {}),
        },
        ...(persistedKey ? { uploadedKey: persistedKey } : {}),
    };
}

/**
 * 将内存生成的涂鸦标注层 / 合成图 / 区域标注参考图 / 透明通道蒙版持久化上传，
 * 返回携带稳定 `storageKey` 的引用与新上传键列表（中途失败或取消自动清理已上传本地键）。
 */
export async function persistGeneratedImageReferences(
    references: ReferenceImage[],
    mask?: ReferenceImage,
    signal?: AbortSignal,
): Promise<{ references: ReferenceImage[]; mask?: ReferenceImage; uploadedKeys: string[] }> {
    const uploadedKeys: string[] = [];
    try {
        const [persistedRefs, persistedMask] = await Promise.all([
            Promise.all(references.map((item) => persistSingleImageReference(item, signal))),
            mask ? persistSingleImageReference(mask, signal) : Promise.resolve(undefined),
        ]);
        for (const entry of persistedRefs) {
            if (entry.uploadedKey) uploadedKeys.push(entry.uploadedKey);
        }
        if (persistedMask?.uploadedKey) uploadedKeys.push(persistedMask.uploadedKey);
        if (signal?.aborted) {
            if (uploadedKeys.length) await deleteStoredImages(uploadedKeys).catch(() => undefined);
            throw new DOMException("上传已取消", "AbortError");
        }
        return {
            references: persistedRefs.map((entry) => entry.reference),
            ...(persistedMask ? { mask: persistedMask.reference } : {}),
            uploadedKeys,
        };
    } catch (error) {
        if (uploadedKeys.length) await deleteStoredImages(uploadedKeys).catch(() => undefined);
        throw error;
    }
}

export function readMetadataMaskUrl(metadata?: CanvasNodeMetadata): string | undefined {
    const raw = metadata?.mask;
    return typeof raw === "string" && raw.trim() ? raw.trim() : undefined;
}

export function buildImageGenerationMetadata(
    type: CanvasImageGenerationType,
    config: AiConfig,
    count: number,
    references: ReferenceImage[],
    mask?: ReferenceImage,
): CanvasNodeMetadata {
    const contentRefs = references.filter((item) => item.role !== "mask");
    const effectiveMask = mask || references.find((item) => item.role === "mask");
    const persistedMaskUrl = effectiveMask ? referenceUrl(effectiveMask) : undefined;
    const workflowFieldValues =
        config.workflowFieldValues &&
        typeof config.workflowFieldValues === "object" &&
        !Array.isArray(config.workflowFieldValues) &&
        Object.keys(config.workflowFieldValues).length > 0
            ? { ...config.workflowFieldValues }
            : undefined;
    const metadata: CanvasNodeMetadata = {
        generationType: type,
        model: config.model,
        channelId: config.imageChannelId || config.activeChannelId,
        size: config.size,
        quality: config.quality,
        imageOutputFormat: config.imageOutputFormat || "",
        count,
        references: contentRefs.map(referenceUrl).filter((url): url is string => Boolean(url)),
        ...(persistedMaskUrl ? { mask: persistedMaskUrl } : {}),
        ...(workflowFieldValues ? { workflowFieldValues } : {}),
    };
    return metadata;
}

async function resolvePersistedImageReference(
    url: string,
    id: string,
    name: string,
    role?: ReferenceImage["role"],
): Promise<ReferenceImage | null> {
    const isStorageKey = STORAGE_KEY_PATTERN.test(url);
    const dataUrl = isStorageKey ? await resolveImageUrl(url, "") : url;
    if (!dataUrl) return null;
    return {
        id,
        name,
        type: "image/png",
        dataUrl,
        ...(isStorageKey ? { storageKey: url } : { url }),
        ...(role ? { role } : {}),
    };
}

export async function resolveMetadataMask(metadata?: CanvasNodeMetadata): Promise<ReferenceImage | null> {
    const maskUrl = readMetadataMaskUrl(metadata);
    if (!maskUrl) return null;
    return resolvePersistedImageReference(maskUrl, "mask", "mask.png", "mask");
}

export function findRetrySourceNode(nodeId: string, nodes: CanvasNodeData[], connections: CanvasConnection[]) {
    const queue = connections.filter((connection) => connection.toNodeId === nodeId).map((connection) => connection.fromNodeId);
    const visited = new Set<string>();
    while (queue.length) {
        const id = queue.shift()!;
        if (visited.has(id)) continue;
        visited.add(id);
        const node = nodes.find((item) => item.id === id);
        if (node?.type === CanvasNodeType.Config) return node;
        connections.filter((connection) => connection.toNodeId === id).forEach((connection) => queue.push(connection.fromNodeId));
    }
    return null;
}

export async function resolveMetadataReferences(metadata: CanvasNodeMetadata) {
    if (metadata.generationType !== "edit") return [];
    if (!metadata.references?.length) return null;
    const maskUrl = readMetadataMaskUrl(metadata);
    const [references, resolvedMask] = await Promise.all([
        Promise.all(metadata.references.map((url, index) => resolvePersistedImageReference(url, `${index}`, `reference-${index}.png`))),
        maskUrl ? resolvePersistedImageReference(maskUrl, "mask", "mask.png", "mask") : Promise.resolve(undefined),
    ]);
    if (!references.every(Boolean)) return null;
    if (maskUrl && !resolvedMask) return null;
    const resolved = references as ReferenceImage[];
    return resolvedMask ? [...resolved, resolvedMask] : resolved;
}

export function buildAngleLabel(params: CanvasImageAngleParams) {
    const horizontal =
        params.horizontalAngle === 0
            ? "正面视角"
            : Math.abs(params.horizontalAngle) === 180
              ? "背面视角（180 度）"
              : params.horizontalAngle > 0
                ? `向右环绕 ${params.horizontalAngle} 度`
                : `向左环绕 ${Math.abs(params.horizontalAngle)} 度`;
    const pitch =
        params.pitchAngle === 0
            ? "水平视角"
            : params.pitchAngle > 0
              ? `俯拍 ${params.pitchAngle} 度`
              : `仰拍 ${Math.abs(params.pitchAngle)} 度`;
    const shotScale = params.cameraDistance <= 3 ? "近景" : params.cameraDistance >= 7 ? "全景" : "中景";
    return `AI 多角度：${horizontal}，${pitch}，${shotScale}（镜头距离 ${params.cameraDistance.toFixed(1)}），${params.wideAngle ? "广角" : "标准"}镜头`;
}

export async function commitImageResult(host: CanvasGenerationHost, input: {
    nodeId: string;
    task: CanvasImageTask;
    startedAt: number;
    fallbackSize: { width: number; height: number };
    clientTaskId?: string;
    generation?: AssetGenerationInfo;
    active: () => boolean;
    mirrorId?: (nodes: CanvasNodeData[]) => string | undefined;
    batchRootId?: string;
    connect: boolean;
}) {
    if (!input.active()) return;
    await applyGenerationTaskResultToNodes({
        runtime: host.generationRuntime,
        nodeId: input.nodeId,
        canvasId: host.projectId,
        task: input.task,
        kind: "image",
        generation: withGenerationDuration(input.generation, Date.now() - input.startedAt),
        nodesRef: host.nodesRef,
        setNodes: host.setNodes,
        connectionsRef: host.connectionsRef,
        setConnections: host.setConnections,
        commitNodes: (nodes, ready) => {
            if (!input.active()) return nodes;
            let next = applyCanvasImageTaskUpdate(nodes, input.nodeId, ready, input.startedAt, input.fallbackSize, input.clientTaskId, host.nodeTaskRunsRef.current.get(input.nodeId)?.previousMedia, host.projectId);
            const mirrorId = input.mirrorId?.(nodes);
            if (mirrorId) next = applyCanvasImageTaskUpdate(next, mirrorId, ready, input.startedAt, input.fallbackSize, undefined, host.nodeTaskRunsRef.current.get(input.nodeId)?.previousMedia, host.projectId);
            return next;
        },
        commitConnections: (connections, ready) => input.active() && input.connect ? applyCanvasImageTaskConnections(connections, input.nodeId, ready, input.batchRootId) : connections,
    });
}
