import { getDataUrlByteSize } from "@/shared/lib/image-utils";
import { buildAssetGenerationInfo } from "@/shared/lib/asset-generation";
import type { AssetCategory } from "@/shared/lib/asset-category";
import type { Asset, NewAsset } from "@/shared/types/asset";
import { CanvasNodeType, type CanvasNodeData, type CanvasNodeTypeId } from "@/shared/types/canvas";

export type CanvasAssetSource = "canvas-generation" | "canvas-upload" | "canvas-manual";

type CanvasNodeAssetOptions = {
    canvasId: string;
    source: CanvasAssetSource;
    taskId?: string;
};

const RESOURCE_ID_PATTERN = /^[0-9a-f]{32}$/i;
const RESOURCE_UUID_PATTERN = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;
const RESOURCE_FILE_ID_PATTERN = /\/api\/resources\/([^/?#]+)\/file(?:[?#]|$)/;
const LOCAL_MEDIA_KEY_PATTERN = /^(?:image|file|video|audio|asset-media|generation-(?:image|video|audio)):/;
const EPHEMERAL_MEDIA_URL_PATTERN = /^(?:blob:|data:)/i;
const SIGNED_QUERY_KEY_PATTERN =
    /^(?:x-(?:amz|tos|oss|goog)-.*|signature|sig|sign|expires?(?:in)?|expiry|token|access[_-]?token|auth|authorization|credential|security[_-]?token|policy|key[_-]?pair[_-]?id|ossaccesskeyid|awsaccesskeyid|googleaccessid|q-(?:sign-algorithm|ak|sign-time|key-time|header-list|url-param-list|signature)|timestamp|date|nonce)$/i;
const STABLE_KEY_PATTERN = /^[A-Za-z0-9][A-Za-z0-9._:/+=-]{0,511}$/;

function isEphemeralCanvasMediaUrl(value?: string): boolean {
    return Boolean(value && EPHEMERAL_MEDIA_URL_PATTERN.test(value.trim()));
}
function isVolatileMediaQueryKey(key: string): boolean {
    const normalized = key.trim().toLowerCase();
    return SIGNED_QUERY_KEY_PATTERN.test(normalized) || normalized.includes("signature") || normalized.endsWith("token");
}

/**
 * http(s) 媒体地址稳定身份：去掉签名/时效类易变 query，仅保留稳定参数并排序，忽略 hash。
 * 签名刷新、对象存储临时凭证轮换或缓存参数变化不会改变同一媒体身份；普通非签名 query 仍参与区分。
 */
function normalizeHttpMediaResourceKey(raw: string): string | undefined {
    try {
        const url = new URL(raw);
        if (url.protocol !== "http:" && url.protocol !== "https:") return undefined;
        const stableParams: Array<[string, string]> = [];
        for (const [key, value] of url.searchParams) {
            if (!isVolatileMediaQueryKey(key)) stableParams.push([key, value]);
        }
        stableParams.sort((left, right) => left[0].localeCompare(right[0]) || left[1].localeCompare(right[1]));
        const search = new URLSearchParams(stableParams).toString();
        return `${url.origin}${url.pathname}${search ? `?${search}` : ""}`;
    } catch {
        return undefined;
    }
}

/**
 * 归一化资源身份键：
 * - `resource:<id>` / 裸资源 ID / `/api/resources/<id>/file` 统一为 `resource:<id>`；
 * - 本地待上传 key（image/file/video/audio/asset-media/generation-*）保持稳定前缀键；
 * - http(s) 地址按稳定路径与非签名参数归一化，签名 query 刷新不改变身份；
 * - 临时 blob/data URL、空白与纯文本正文不构成资源身份。
 */
export function normalizeCanvasMediaResourceKey(value?: string): string | undefined {
    const raw = value?.trim();
    if (!raw || isEphemeralCanvasMediaUrl(raw)) return undefined;
    if (raw.startsWith("resource:")) {
        const resourceId = raw.slice("resource:".length).split(/[?#]/, 1)[0]?.trim();
        return resourceId ? `resource:${resourceId}` : undefined;
    }
    if (RESOURCE_ID_PATTERN.test(raw) || RESOURCE_UUID_PATTERN.test(raw)) return `resource:${raw.toLowerCase()}`;
    const urlMatch = RESOURCE_FILE_ID_PATTERN.exec(raw);
    if (urlMatch?.[1]) {
        try {
            return `resource:${decodeURIComponent(urlMatch[1])}`;
        } catch {
            return `resource:${urlMatch[1]}`;
        }
    }
    if (LOCAL_MEDIA_KEY_PATTERN.test(raw)) return raw.split(/[?#]/, 1)[0];
    if (/^https?:\/\//i.test(raw)) return normalizeHttpMediaResourceKey(raw);
    if (raw.startsWith("/") && !/\s/.test(raw)) {
        const path = raw.split(/[?#]/, 1)[0] || "";
        return path.length > 1 ? path : undefined;
    }
    if (STABLE_KEY_PATTERN.test(raw) && /[:/]/.test(raw)) return raw.split(/[?#]/, 1)[0];
    return undefined;
}

function isCanvasMediaNodeType(type: CanvasNodeTypeId | string): boolean {
    return (
        type === CanvasNodeType.Image ||
        type === CanvasNodeType.Video ||
        type === CanvasNodeType.Audio ||
        type === CanvasNodeType.Panorama ||
        type === CanvasNodeType.MediaConversion
    );
}

type CanvasNodeMediaIdentity = {
    media: boolean;
    resourceKey?: string;
    resourceId?: string;
    ephemeral: boolean;
};

/** 识别节点主媒体身份：优先 storageKey/resourceKey，其次主内容地址；封面不参与主媒体身份，临时 blob/data 仅为临时预览。 */
export function canvasNodeMediaIdentity(node: CanvasNodeData): CanvasNodeMediaIdentity {
    const metadata = node.metadata;
    const extra = (metadata || {}) as Record<string, unknown>;
    const media = isCanvasMediaNodeType(node.type);
    if (!media) return { media: false, ephemeral: false };
    const candidates = [metadata?.storageKey, extra.resourceKey, metadata?.content, extra.url, extra.dataUrl];
    for (const candidate of candidates) {
        const key = normalizeCanvasMediaResourceKey(typeof candidate === "string" ? candidate : undefined);
        if (key) {
            const resourceId = key.startsWith("resource:") ? key.slice("resource:".length) : "";
            return { media: true, resourceKey: key, resourceId: resourceId || undefined, ephemeral: false };
        }
    }
    const hasAny = candidates.some((candidate) => typeof candidate === "string" && candidate.trim());
    return { media: true, ephemeral: hasAny };
}

/** 识别素材主媒体身份：data.storageKey / metadata.resourceKey / 媒体地址；封面不参与主媒体身份。 */
export function canvasAssetPrimaryResourceKey(asset: Asset): string | undefined {
    if (asset.kind === "text") return undefined;
    const data = asset.data as unknown as Record<string, unknown>;
    const metadata = asset.metadata as Record<string, unknown> | undefined;
    const candidates = [data?.storageKey, metadata?.resourceKey, asset.kind === "image" ? data?.dataUrl : data?.url];
    for (const candidate of candidates) {
        if (typeof candidate !== "string") continue;
        const key = normalizeCanvasMediaResourceKey(candidate);
        if (key) return key;
    }
    return undefined;
}

function validOutputIndex(value: unknown): value is number {
    return typeof value === "number" && Number.isSafeInteger(value) && value >= 0;
}

/**
 * 生成/派生节点的输出序号：只读取显式任务交付回执、图层与节点输出元数据；
 * 缺失时按输出 0 处理，不从节点 ID 后缀推断。
 */
export function canvasNodeOutputIndex(node: CanvasNodeData): number {
    const metadata = node.metadata;
    const taskId = metadata?.taskId?.trim();
    const receipt = metadata?.deliveryReceipt;
    if (receipt && validOutputIndex(receipt.outputIndex)) {
        const receiptTaskId = receipt.taskId?.trim();
        if (!receiptTaskId || !taskId || receiptTaskId === taskId) return receipt.outputIndex;
    }
    const layerIndex = metadata?.imageLayer?.outputIndex;
    if (validOutputIndex(layerIndex)) return layerIndex;
    const extra = (metadata || {}) as Record<string, unknown>;
    if (validOutputIndex(extra.outputIndex)) return extra.outputIndex;
    return 0;
}

function isImageLikeAssetNode(node: CanvasNodeData): boolean {
    return (
        node.type === CanvasNodeType.Image ||
        node.type === CanvasNodeType.Panorama ||
        node.type === CanvasNodeType.MediaConversion ||
        node.type === CanvasNodeType.ColorGrade
    );
}

export function canvasNodeToAsset(node: CanvasNodeData, options: CanvasNodeAssetOptions): NewAsset | null {
    const content = node.metadata?.content?.trim() || "";
    const storageKey = node.metadata?.storageKey?.trim() || undefined;
    const extra = (metadataOrEmpty(node.metadata)) as Record<string, unknown>;
    const extraUrl = typeof extra.url === "string" ? extra.url : "";
    const extraDataUrl = typeof extra.dataUrl === "string" ? extra.dataUrl : typeof extra.resultDataUrl === "string" ? extra.resultDataUrl : "";
    const extraResourceKey = typeof extra.resourceKey === "string" ? extra.resourceKey : undefined;
    const isBakedColorGrade = node.type === CanvasNodeType.ColorGrade && Boolean(storageKey || content || extraDataUrl);
    const isMedia = isCanvasMediaNodeType(node.type) || isBakedColorGrade;
    const identity = isBakedColorGrade
        ? (() => {
              const key = normalizeCanvasMediaResourceKey(storageKey || extraResourceKey || content);
              return { media: true, resourceKey: key, ephemeral: !key && Boolean(content || extraDataUrl) };
          })()
        : canvasNodeMediaIdentity(node);

    // 文本素材必须直接携带正文；媒体则必须具有稳定资源身份（临时 blob/data 预览不登记为正式素材）。
    if (node.type === CanvasNodeType.Text && !content) return null;
    if (isMedia && (!identity.resourceKey || identity.ephemeral)) return null;
    if (!isMedia && node.type !== CanvasNodeType.Text) return null;
    const preferNodeTitle = node.metadata?.manualTitle || node.metadata?.originalFileName;
    const title = (preferNodeTitle ? node.title || node.metadata?.originalFileName : node.metadata?.prompt?.slice(0, 24)) || node.title || canvasAssetFallbackTitle(node.type);
    const taskId = options.taskId || node.metadata?.taskId;
    const metadata = {
        source: options.source,
        canvasId: options.canvasId,
        nodeId: node.id,
        taskId,
        ...(taskId ? { outputIndex: canvasNodeOutputIndex(node) } : {}),
        prompt: node.metadata?.prompt,
        originalFileName: node.metadata?.originalFileName,
        resourceKey: identity.resourceKey || storageKey || extraResourceKey,
    };
    const generation = buildAssetGenerationInfo({
        model: node.metadata?.model,
        size: node.metadata?.size,
        quality: node.metadata?.quality,
        imageResolution: node.metadata?.imageResolution,
        vquality: node.metadata?.vquality,
        seconds: node.metadata?.seconds,
        generateAudio: node.metadata?.generateAudio,
        watermark: node.metadata?.watermark,
        count: node.metadata?.count,
        durationMs: node.metadata?.durationMs,
    });
    const base = {
        title,
        coverUrl: isImageLikeAssetNode(node) ? content || extraDataUrl : "",
        tags: node.metadata?.assetTags || [],
        category: canvasNodeAssetCategory(node),
        status: "confirmed" as const,
        source: "Canvas",
        ...(Object.keys(generation).length ? { generation } : {}),
        metadata,
    };

    if (node.type === CanvasNodeType.Text) {
        return { ...base, kind: "text", data: { content } };
    }
    if (isImageLikeAssetNode(node)) {
        const dataUrl = storageKey ? "" : content || extraDataUrl || "";
        return {
            ...base,
            kind: "image",
            data: {
                dataUrl,
                storageKey,
                width: node.metadata?.naturalWidth || node.width,
                height: node.metadata?.naturalHeight || node.height,
                bytes: node.metadata?.bytes || getDataUrlByteSize(dataUrl),
                mimeType: node.metadata?.mimeType || "image/png",
            },
        };
    }
    if (node.type === CanvasNodeType.Video) {
        return {
            ...base,
            kind: "video",
            data: {
                url: content || extraUrl || "",
                storageKey,
                width: node.metadata?.naturalWidth || node.width,
                height: node.metadata?.naturalHeight || node.height,
                durationMs: node.metadata?.durationMs,
                bytes: node.metadata?.bytes || 0,
                mimeType: node.metadata?.mimeType || "video/mp4",
            },
        };
    }
    if (node.type === CanvasNodeType.Audio) {
        return {
            ...base,
            kind: "audio",
            data: {
                url: content || extraUrl || "",
                storageKey,
                durationMs: node.metadata?.durationMs,
                bytes: node.metadata?.bytes || 0,
                mimeType: node.metadata?.mimeType || "audio/mpeg",
            },
        };
    }
    return null;
}

export function requiresMaterializedCanvasAsset(node: CanvasNodeData, taskId?: string) {
    const metadata = node.metadata || {};
    const generationTaskId = taskId || metadata.taskId;
    if (!generationTaskId) return false;
    const identity = canvasNodeMediaIdentity(node);
    if (!identity.media || !identity.resourceKey || identity.ephemeral) return false;
    // 图层组合成保存的是浏览器加工后的文件，不是模型原始输出。
    if (metadata.imageLayerGroup) return false;
    return true;
}

function taskOutputIndexMatches(asset: Asset, node: CanvasNodeData, taskId: string) {
    const assetTaskId = typeof asset.metadata?.taskId === "string" ? asset.metadata.taskId : "";
    if (assetTaskId && assetTaskId !== taskId) return false;
    if (assetTaskId !== taskId) return true;
    const assetIndex = typeof asset.metadata?.outputIndex === "number" ? asset.metadata.outputIndex : undefined;
    const nodeIndex = canvasNodeOutputIndex(node);
    if (assetIndex === undefined) return nodeIndex === 0;
    return assetIndex === nodeIndex;
}

/** 统一资源身份匹配：显式素材优先，其次同资源身份（生成素材要求 taskId + outputIndex 对应）。 */
export function findCanvasNodeAsset(assets: Asset[], node: CanvasNodeData, canvasId: string, taskId?: string) {
    const explicitId = node.metadata?.assetId?.trim();
    if (explicitId) {
        const explicit = assets.find((asset) => asset.id === explicitId);
        if (explicit && sameAssetResource(explicit, node, taskId)) return explicit;
    }
    const identity = canvasNodeMediaIdentity(node);
    if (!identity.media) return undefined;
    const generationTaskId = taskId || node.metadata?.taskId;
    return assets.find((asset) => {
        if (asset.kind === "text") return false;
        if (generationTaskId) {
            const assetTaskId = typeof asset.metadata?.taskId === "string" ? asset.metadata.taskId : "";
            if (assetTaskId && assetTaskId !== generationTaskId) return false;
            if (assetTaskId === generationTaskId) {
                if (!taskOutputIndexMatches(asset, node, generationTaskId)) return false;
                return sameAssetResource(asset, node, taskId);
            }
            // 生成节点未携带匹配任务素材时，不回退到其他位置的数组猜测，也不跨任务借用。
            if (requiresMaterializedCanvasAsset(node, taskId)) return false;
        }
        if (identity.resourceKey) {
            return canvasAssetPrimaryResourceKey(asset) === identity.resourceKey;
        }
        const sourceCanvasId = asset.metadata?.canvasId;
        if (asset.metadata?.nodeId !== node.id) return false;
        if (sourceCanvasId !== canvasId && (sourceCanvasId || asset.metadata?.source !== "canvas-generation")) return false;
        return canvasAssetPrimaryResourceKey(asset) === undefined;
    });
}

export function sameAssetResource(asset: Asset, node: CanvasNodeData, taskId?: string) {
    if (asset.kind === "text") return false;
    const identity = canvasNodeMediaIdentity(node);
    if (!identity.media) return false;
    if (!identity.resourceKey) return true;
    const assetKey = canvasAssetPrimaryResourceKey(asset);
    if (!assetKey) return false;
    if (identity.resourceKey !== assetKey) return false;
    const generationTaskId = taskId || node.metadata?.taskId;
    const assetTaskId = typeof asset.metadata?.taskId === "string" ? asset.metadata.taskId : "";
    if (generationTaskId && assetTaskId) {
        if (assetTaskId !== generationTaskId) return false;
        if (!taskOutputIndexMatches(asset, node, generationTaskId)) return false;
    }
    return true;
}

function addNormalizedResourceKey(resourceKeys: Set<string>, value?: string) {
    const key = normalizeCanvasMediaResourceKey(value);
    if (key) resourceKeys.add(key);
}

function addResourcePrefixedPreviewKey(resourceKeys: Set<string>, value?: string) {
    const raw = value?.trim();
    if (!raw || !raw.startsWith("resource:")) return;
    addNormalizedResourceKey(resourceKeys, raw);
}

/** 收集节点引用的显式素材 ID 与稳定资源键（含角色卡/商品卡嵌套媒体），供同步/恢复预检先核实并匹配既有素材。 */
export function collectCanvasMediaReferenceSets(nodes: readonly CanvasNodeData[]) {
    const assetIds = new Set<string>();
    const resourceKeys = new Set<string>();
    for (const node of nodes) {
        const id = node.metadata?.assetId?.trim();
        if (id) assetIds.add(id);
        const identity = canvasNodeMediaIdentity(node);
        if (identity.media && identity.resourceKey && !identity.ephemeral) resourceKeys.add(identity.resourceKey);

        const characterCard = node.metadata?.characterCard;
        if (characterCard) {
            addNormalizedResourceKey(resourceKeys, characterCard.voiceSampleResourceKey);
            addResourcePrefixedPreviewKey(resourceKeys, characterCard.voiceSampleUrl);
            for (const outfit of characterCard.outfits || []) {
                addNormalizedResourceKey(resourceKeys, outfit.storageKey);
                addResourcePrefixedPreviewKey(resourceKeys, outfit.previewUrl);
            }
        }

        const productCard = node.metadata?.productCard;
        if (productCard) {
            for (const image of productCard.images || []) {
                addNormalizedResourceKey(resourceKeys, image.storageKey);
                addResourcePrefixedPreviewKey(resourceKeys, image.previewUrl);
            }
        }
    }
    return { assetIds, resourceKeys };
}

export function declaredCanvasNodeAssetCategory(node: CanvasNodeData): AssetCategory | undefined {
    if (node.metadata?.assetCategory) return node.metadata.assetCategory;
    if (node.type === CanvasNodeType.Character) return "character";
    if (node.type === CanvasNodeType.Product) return "product";
    if (node.metadata?.workflowKind === "scene") return "environment";
    if (node.metadata?.workflowKind === "styleboard") return "material";
    return undefined;
}

function canvasNodeAssetCategory(node: CanvasNodeData): AssetCategory {
    const declared = declaredCanvasNodeAssetCategory(node);
    if (declared) return declared;
    if (isCanvasMediaNodeType(node.type)) return "material";
    return "other";
}

function metadataOrEmpty(metadata: CanvasNodeData["metadata"]) {
    return metadata || {};
}

function canvasAssetFallbackTitle(type: CanvasNodeTypeId) {
    if (
        type === CanvasNodeType.Image ||
        type === CanvasNodeType.Panorama ||
        type === CanvasNodeType.MediaConversion ||
        type === CanvasNodeType.ColorGrade
    ) {
        return "画布图片";
    }
    if (type === CanvasNodeType.Video) return "画布视频";
    if (type === CanvasNodeType.Audio) return "画布音频";
    return "画布文本";
}
