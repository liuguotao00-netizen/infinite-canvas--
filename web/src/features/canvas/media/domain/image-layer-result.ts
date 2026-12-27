import { metadataFromConfig } from "@/features/canvas/lib/generation-contract";
import { MAX_IMAGE_LAYERS } from "@/features/canvas/lib/canvas-image-layers";
import type { AiConfig } from "@/shared/lib/model-config-pure";
import { CanvasNodeType, type CanvasNodeData, type CanvasNodeMetadata } from "@/shared/types/canvas";
import { imageLayerTargetName, resolveImageLayerPlanRequests, type ImageLayerPlan } from "./image-layer-plan";
import { createDeliveryReceipt } from "@/shared/lib/delivery-receipt";

export type ImageLayerResultRaster = { nonempty: boolean; transparent?: boolean; width?: number; height?: number };
export type ImageLayerResultImage = {
    url: string;
    storageKey?: string;
    width?: number;
    height?: number;
    bytes?: number;
    mimeType?: string;
    assetId?: string;
    raster?: ImageLayerResultRaster;
};
export type ImageLayerResultEntry =
    | { index: number; target?: string; status: "success"; image: ImageLayerResultImage; taskId?: string }
    | { index: number; target?: string; status: "error"; error: string; taskId?: string; fallbackImage?: ImageLayerResultImage };

type CanvasSize = { width: number; height: number };
type ImageLayerGroup = NonNullable<CanvasNodeMetadata["imageLayerGroup"]>;
type Incomplete = NonNullable<ImageLayerGroup["incomplete"]>;

export type ReconcileImageLayerGroupResult = {
    orderedLayers: Array<{ index: number; nodeId: string; title: string; kind: "base" | "transparent"; image: ImageLayerResultImage }>;
    failedLayers: Array<{ index: number; nodeId: string; title: string; error: string; fallbackImage?: ImageLayerResultImage }>;
    group: ImageLayerGroup;
    incomplete?: Incomplete;
    width: number;
    height: number;
};

function resultNodeId(rootId: string, index: number) {
    return `${rootId}:layer:${index}`;
}

function resultTitle(entry: { index: number; target?: string }, plan?: ImageLayerPlan) {
    const planned = plan?.layers[entry.index]?.name;
    const target = entry.target || (planned ? `${planned}：` : "");
    if (target) return imageLayerTargetName(target);
    return entry.index === 0 ? "底图" : `图层 ${entry.index + 1}`;
}

function validDimension(value: unknown): value is number {
    return typeof value === "number" && Number.isSafeInteger(value) && value > 0;
}

/**
 * 结果组归并：验收每层尺寸/空图层，保留已有排序和可见性，失败层单独保留身份。
 * 没有可用图层时抛错，不伪造成功；部分失败用 incomplete 明确记录。
 */
export function reconcileImageLayerGroup(input: {
    rootId: string;
    entries: readonly ImageLayerResultEntry[];
    canvas?: CanvasSize;
    plan?: ImageLayerPlan;
    previousGroup?: ImageLayerGroup;
}): ReconcileImageLayerGroupResult {
    const rootId = input.rootId.trim();
    if (!rootId) throw new Error("图层组标识缺失");
    if (!Array.isArray(input.entries) || !input.entries.length) throw new Error("图层结果为空");
    if (input.entries.length > MAX_IMAGE_LAYERS) throw new Error(`图层数量超过 ${MAX_IMAGE_LAYERS} 层处理上限`);
    const indexes = new Set<number>();
    for (const entry of input.entries) {
        if (!Number.isSafeInteger(entry.index) || entry.index < 0) throw new Error("图层结果索引无效");
        if (indexes.has(entry.index)) throw new Error("图层结果索引重复");
        indexes.add(entry.index);
    }
    const sorting = [...input.entries].sort((left, right) => left.index - right.index);
    const rejected: Array<{ index: number; target?: string; error: string; fallbackImage?: ImageLayerResultImage }> = [];
    const success: Array<{ index: number; target?: string; image: ImageLayerResultImage; raster?: ImageLayerResultRaster }> = [];
    for (const entry of sorting) {        if (entry.status === "error") {
            rejected.push({ index: entry.index, target: entry.target, error: entry.error || "图层生成失败", ...(entry.fallbackImage ? { fallbackImage: entry.fallbackImage } : {}) });
            continue;
        }
        const image = entry.image;
        const url = typeof image?.url === "string" ? image.url.trim() : "";
        const storageKey = typeof image?.storageKey === "string" ? image.storageKey.trim() : "";
        if (!url && !storageKey) {
            rejected.push({ index: entry.index, target: entry.target, error: "图层结果缺少图片地址" });
            continue;
        }
        if (image.raster && !image.raster.nonempty) {
            rejected.push({ index: entry.index, target: entry.target, error: "提取结果是完全透明的空图层" });
            continue;
        }
        if (entry.index > 0 && image.raster && image.raster.transparent === false) {
            rejected.push({ index: entry.index, target: entry.target, error: "前景图层缺少透明通道，未作为独立透明层写入；请启用透明输出或确认去背景处理", fallbackImage: { ...image, url, storageKey: storageKey || undefined } });
            continue;
        }
        const width = image.raster?.width ?? image.width;
        const height = image.raster?.height ?? image.height;
        if ((width !== undefined && !validDimension(width)) || (height !== undefined && !validDimension(height))) {
            rejected.push({ index: entry.index, target: entry.target, error: "图层尺寸无效" });
            continue;
        }
        success.push({ index: entry.index, target: entry.target, image: { ...image, url, storageKey: storageKey || undefined }, raster: image.raster });
    }
    if (!success.length) throw new Error("没有已验收的图层可生成合成图");
    const first: { index: number; target?: string; image: ImageLayerResultImage; raster?: ImageLayerResultRaster } = success[0];
    const firstWidth: number | undefined = first.image.width ?? first.raster?.width ?? input.canvas?.width;
    const firstHeight: number | undefined = first.image.height ?? first.raster?.height ?? input.canvas?.height;
    if (!validDimension(firstWidth) || !validDimension(firstHeight)) throw new Error("无法确定图层尺寸，未写入图层组");
    const resolvedWidth: number = firstWidth;
    const resolvedHeight: number = firstHeight;
    const accepted: Array<{ index: number; target?: string; image: ImageLayerResultImage; raster?: ImageLayerResultRaster }> = [];
    for (const item of success) {
        const width: number = item.image.width ?? item.raster?.width ?? input.canvas?.width ?? resolvedWidth;
        const height: number = item.image.height ?? item.raster?.height ?? input.canvas?.height ?? resolvedHeight;
        if (width !== resolvedWidth || height !== resolvedHeight) {
            rejected.push({ index: item.index, target: item.target, error: "图层尺寸不一致，无法确定合成坐标；请使用同尺寸透明图层输出" });
            continue;
        }
        accepted.push({ ...item, image: { ...item.image, width: resolvedWidth, height: resolvedHeight } });
    }
    if (!accepted.length) throw new Error("没有已验收的图层可生成合成图");
    const byNodeId = new Map(accepted.map((item) => [resultNodeId(rootId, item.index), item]));
    const previous = input.previousGroup;
    const orderedIds = previous?.layers.map((layer) => layer.nodeId).filter((nodeId) => byNodeId.has(nodeId)) || [];
    for (const item of accepted) {
        const nodeId = resultNodeId(rootId, item.index);
        if (!orderedIds.includes(nodeId)) orderedIds.push(nodeId);
    }
    const orderedLayers = orderedIds.map((nodeId) => {
        const item = byNodeId.get(nodeId)!;
        const kind: "base" | "transparent" = item.index === 0 ? "base" : item.image.raster?.transparent === false ? "base" : "transparent";
        return { index: item.index, nodeId, title: resultTitle(item, input.plan), kind, image: item.image };
    });
    const failedLayers = rejected
        .sort((left, right) => left.index - right.index)
        .map((item) => ({ index: item.index, nodeId: resultNodeId(rootId, item.index), title: resultTitle(item, input.plan), error: item.error, ...(item.fallbackImage ? { fallbackImage: item.fallbackImage } : {}) }));
    const total = Math.max(input.plan?.layers.length || 0, sorting.length, orderedLayers.length);
    const completed = orderedLayers.length;
    const failed = total - completed;
    const missingBackground = !orderedLayers.some((layer) => layer.index === 0);
    const incomplete: Incomplete | undefined = failed > 0 || missingBackground ? { completed, total, failed, missingBackground } : undefined;
    const layers = orderedLayers.map((layer) => {
        const previousLayer = previous?.layers.find((item) => item.nodeId === layer.nodeId);
        return { nodeId: layer.nodeId, x: previousLayer?.x ?? 0, y: previousLayer?.y ?? 0, visible: previousLayer?.visible ?? true };
    });
    const group: ImageLayerGroup = {
        width: resolvedWidth,
        height: resolvedHeight,
        layers,
        compositeStatus: "idle",
        ...(incomplete ? { incomplete } : {}),
    };
    return { orderedLayers, failedLayers, group, incomplete, width: resolvedWidth, height: resolvedHeight };
}

function fitLayerNodeSize(width: number, height: number, maxWidth = 420, maxHeight = 420) {
    const scale = Math.min(1, maxWidth / Math.max(1, width), maxHeight / Math.max(1, height));
    return { width: Math.max(1, width) * scale, height: Math.max(1, height) * scale };
}

export function buildImageLayerTaskMetadata(input: {
    sourceNodeId: string;
    prompt: string;
    config: AiConfig;
    canvas?: CanvasSize;
    startedAt: string;
    plannerModel: string;
    planningTaskId?: string;
    total?: number;
    plan?: ImageLayerPlan;
    requestNodeIds?: string[];
}) {
    const requests =
        input.plan && input.requestNodeIds && input.requestNodeIds.length === input.plan.layers.length
            ? resolveImageLayerPlanRequests(input.plan).map((request, index) => ({
                  nodeId: input.requestNodeIds![index],
                  target: request.target,
                  removeFromBackground: request.removeFromBackground,
                  extraction: JSON.parse(JSON.stringify(request.extraction)) as Record<string, unknown>,
                  generation: { ...request.generation },
              }))
            : undefined;
    return {
        ...metadataFromConfig("image", input.prompt, input.config),
        layerDecomposition: {
            sourceNodeId: input.sourceNodeId,
            ...(input.canvas ? { canvas: { ...input.canvas } } : {}),
        },
        imageLayerWorkflow: {
            sourceNodeId: input.sourceNodeId,
            startedAt: input.startedAt,
            stage: "extract" as const,
            plannerModel: input.plannerModel,
            ...(input.total !== undefined ? { total: input.total } : {}),
            ...(input.planningTaskId ? { planningTaskId: input.planningTaskId } : {}),
        },
        ...(requests
            ? {
                  experimentalLayerPlan: {
                      sourceNodeId: input.sourceNodeId,
                      requests,
                      plannerModel: input.plannerModel,
                      ...(input.planningTaskId ? { planningTaskId: input.planningTaskId } : {}),
                  },
              }
            : {}),
    };
}

/**
 * 一次提交所需的图层组结果节点：根节点收纳图层组，子节点承载各层图片，连边从原图到根、根到子层。
 * 生成的 GenerationSpec、layerDecomposition 与 imageLayerWorkflow 元数据由该纯函数统一构造。
 */
export function buildImageLayerResultGroup(input: {
    source: CanvasNodeData;
    rootId: string;
    taskId?: string;
    prompt: string;
    config: AiConfig;
    canvas?: CanvasSize;
    plan?: ImageLayerPlan;
    plannerModel: string;
    planningTaskId?: string;
    startedAt: number;
    entries: readonly ImageLayerResultEntry[];
    previousGroup?: ImageLayerGroup;
}) {
    const rootId = input.rootId.trim();
    if (!rootId) throw new Error("图层组标识缺失");
    const reconciled = reconcileImageLayerGroup({
        rootId,
        entries: input.entries,
        canvas: input.canvas,
        plan: input.plan,
        previousGroup: input.previousGroup,
    });
    const size = fitLayerNodeSize(reconciled.width, reconciled.height);
    const rootPosition = { x: input.source.position.x + input.source.width + 96, y: input.source.position.y };
    const childStartX = rootPosition.x + size.width + 96;
    const columns = 2;
    const gap = 36;
    const layerById = new Map(reconciled.orderedLayers.map((layer) => [layer.nodeId, layer]));
    const failedById = new Map(reconciled.failedLayers.map((layer) => [layer.nodeId, layer]));
    const sourceReference = input.source.metadata?.storageKey?.trim() || input.source.metadata?.content?.trim();
    const children: CanvasNodeData[] = [];
    const entries = [...input.entries].sort((left, right) => left.index - right.index);
    const layerIds: string[] = [];
    const receiptTime = new Date(input.startedAt).toISOString();
    for (const entry of entries) {
        const nodeId = resultNodeId(rootId, entry.index);
        const slot = children.length;
        const position = {
            x: childStartX + (slot % columns) * (size.width + gap),
            y: rootPosition.y + Math.floor(slot / columns) * (size.height + gap),
        };
        const accepted = layerById.get(nodeId);
        if (accepted) {
            const plannedPrompt = input.plan?.layers[entry.index]?.generation.prompt;
            const layerPrompt = plannedPrompt ? plannedPrompt.trim() : input.prompt;
            const metadata: CanvasNodeMetadata = {
                ...metadataFromConfig("image", layerPrompt, input.config),
                generationType: "edit",
                status: "success",
                content: accepted.image.url,
                storageKey: accepted.image.storageKey || "",
                ...(accepted.image.assetId ? { assetId: accepted.image.assetId } : {}),
                naturalWidth: reconciled.width,
                naturalHeight: reconciled.height,
                ...(accepted.image.bytes !== undefined ? { bytes: accepted.image.bytes } : {}),
                ...(accepted.image.mimeType ? { mimeType: accepted.image.mimeType } : {}),
                ...(entry.taskId || input.taskId ? { taskId: entry.taskId || input.taskId } : {}),
                batchRootId: rootId,
                imageLayer: { groupId: rootId, outputIndex: entry.index, kind: accepted.kind },
                ...(sourceReference ? { references: [sourceReference] } : {}),
                deliveryReceipt: createDeliveryReceipt({
                    sourceKind: entry.taskId || input.taskId ? "task" : "local-step",
                    ...(entry.taskId || input.taskId ? { taskId: entry.taskId || input.taskId } : {}),
                    stepId: `${rootId}:layer:${entry.index}`,
                    outputIndex: entry.index,
                    targetNodeId: nodeId,
                    intent: "layer-group",
                    resourceKey: accepted.image.storageKey || accepted.image.url,
                    now: receiptTime,
                }),
            };
            children.push({
                id: nodeId,
                type: CanvasNodeType.Image,
                title: accepted.title,
                position,
                width: size.width,
                height: size.height,
                metadata,
            });
            layerIds.push(nodeId);
            continue;
        }
        const failed = failedById.get(nodeId);
        const error = failed?.error || (entry.status === "error" ? entry.error : "图层生成失败");
        const title = failed?.title || entry.target || `图层 ${entry.index + 1}`;
        const retained = failed?.fallbackImage || (entry.status === "error" ? entry.fallbackImage : undefined);
        children.push({
            id: nodeId,
            type: CanvasNodeType.Image,
            title,
            position,
            width: size.width,
            height: size.height,
            metadata: {
                prompt: title,
                composerContent: title,
                generationType: "edit",
                status: "error",
                errorDetails: error,
                batchRootId: rootId,
                ...(entry.taskId || input.taskId ? { taskId: entry.taskId || input.taskId } : {}),
                // 去背景失败或透明验收失败时保留原始前景像素，供用户取回并仅重试去背景步骤。
                ...(retained?.url || retained?.storageKey
                    ? {
                          content: retained?.url || "",
                          storageKey: retained?.storageKey || "",
                          ...(retained?.assetId ? { assetId: retained.assetId } : {}),
                          ...(retained?.width !== undefined ? { naturalWidth: retained.width } : {}),
                          ...(retained?.height !== undefined ? { naturalHeight: retained.height } : {}),
                          ...(retained?.bytes !== undefined ? { bytes: retained.bytes } : {}),
                          ...(retained?.mimeType ? { mimeType: retained.mimeType } : {}),
                      }
                    : {}),
            },
        });
    }
    const batchChildIds = children.map((child) => child.id);
    const total = input.plan?.layers.length || entries.length;
    const taskMetadata = buildImageLayerTaskMetadata({
        sourceNodeId: input.source.id,
        prompt: input.prompt,
        config: input.config,
        canvas: input.canvas ?? { width: reconciled.width, height: reconciled.height },
        startedAt: new Date(input.startedAt).toISOString(),
        plannerModel: input.plannerModel,
        planningTaskId: input.planningTaskId,
        total,
        plan: input.plan,
        requestNodeIds: batchChildIds,
    });
    const rootMetadata: CanvasNodeMetadata = {
        ...metadataFromConfig("image", input.prompt, input.config),
        ...taskMetadata,
        generationType: "edit",
        status: "success",
        startedAt: input.startedAt,
        model: input.config.model,
        channelId: input.config.imageChannelId || input.config.activeChannelId,
        size: input.config.size,
        quality: input.config.quality,
        ...(input.taskId ? { taskId: input.taskId } : {}),
        ...(sourceReference ? { references: [sourceReference] } : {}),
        imageLayerGroup: reconciled.group,
        deliveryReceipt: createDeliveryReceipt({
            sourceKind: input.taskId ? "task" : "local-step",
            ...(input.taskId ? { taskId: input.taskId } : {}),
            stepId: rootId,
            outputIndex: 0,
            targetNodeId: rootId,
            intent: "layer-group",
            resourceKey: sourceReference,
            now: receiptTime,
        }),
        isBatchRoot: true,
        batchChildIds,
        primaryImageId: undefined,
        imageBatchExpanded: false,
        ...(reconciled.incomplete
            ? {
                  errorDetails: `已完成 ${reconciled.incomplete.completed}/${reconciled.incomplete.total} 个图层${reconciled.incomplete.missingBackground ? "，缺少背景底图" : ""}`,
              }
            : { errorDetails: undefined }),
    };
    const root: CanvasNodeData = {
        id: rootId,
        type: CanvasNodeType.Image,
        title: "图层拆分",
        position: rootPosition,
        width: size.width,
        height: size.height,
        metadata: rootMetadata,
    };
    const edges = [
        { fromId: input.source.id, toId: rootId },
        ...children.map((child) => ({ fromId: rootId, toId: child.id })),
    ];
    return { root, children, edges, group: reconciled.group, incomplete: reconciled.incomplete, layerIds };
}

export function imageLayerDecompositionSourceIdentity(metadata: CanvasNodeData["metadata"] | undefined) {
    return JSON.stringify([metadata?.storageKey?.trim() || "", metadata?.content?.trim() || ""]);
}
