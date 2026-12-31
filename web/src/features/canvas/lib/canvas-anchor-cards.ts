/**
 * 画布锚点卡（角色卡 / 商品卡）L1 节点适配层：
 * - 纯卡片数据结构化、校验、提示词编译与摘要单源已下沉至 `@/shared/lib/anchor-cards`；
 * - 本文件仅保留强依赖 `CanvasNodeData` 的画布节点激活图提取、卡库记录转节点元数据、
 *   图片节点一键转换与电商企划浮层选中卡摘要提取。
 */
import type { CharacterCardRecord, ProductCardRecord } from "@/shared/api/anchor-cards";
import {
    MAX_PRODUCT_IMAGES,
    PRODUCT_IMAGE_ANGLE_OPTIONS,
    buildCharacterCardSummary,
    buildProductCardSummary,
    compileCharacterCardPrompt,
    compileCharacterVoicePrompt,
    compileProductCardPrompt,
    createDefaultCharacterCardData,
    createDefaultProductCardData,
    hasAnchorImagePayload,
    normalizeCharacterCardData,
    normalizeProductCardData,
    productImageAngleLabel,
    selectCharacterOutfit,
    toggleProductActiveImage,
    upsertProductCutoutImage,
} from "@/shared/lib/anchor-cards";
import {
    CanvasNodeType,
    type CanvasCardSyncPolicy,
    type CanvasCharacterCardData,
    type CanvasNodeData,
    type CanvasNodeMetadata,
    type CanvasProductCardData,
    type CanvasProductImage,
    type CanvasProductImageAngle,
} from "@/shared/types/canvas-node";

export {
    PRODUCT_IMAGE_ANGLE_OPTIONS,
    compileCharacterCardPrompt,
    compileCharacterVoicePrompt,
    compileProductCardPrompt,
    createDefaultCharacterCardData,
    createDefaultProductCardData,
    normalizeCharacterCardData,
    normalizeProductCardData,
    productImageAngleLabel,
    selectCharacterOutfit,
    toggleProductActiveImage,
    upsertProductCutoutImage,
};

type AnchorCardActiveImage = {
    id: string;
    storageKey?: string;
    previewUrl?: string;
    label?: string;
    angle?: CanvasProductImageAngle;
    isPrimary: boolean;
};

function cleanOptionalText(value: unknown): string | undefined {
    if (typeof value !== "string") return undefined;
    const trimmed = value.trim();
    return trimmed ? trimmed : undefined;
}

/**
 * 提取锚点卡当前生效的参考图片列表：
 * - 角色卡：优先取当前 `selectedOutfitId` 对应的有图服装，无图时回退首套有图服装；
 * - 商品卡：严格按 `activeImageIds` 顺序取有图条目（最多 5 张），未勾选时回退第 1 张有图条目，并标记首位 `isPrimary: true`。
 */
export function getAnchorCardActiveImages(node: CanvasNodeData): AnchorCardActiveImage[] {
    if (node.type === CanvasNodeType.Character) {
        const card = normalizeCharacterCardData(node.metadata?.characterCard);
        const selected = card.selectedOutfitId
            ? card.outfits.find((item) => item.id === card.selectedOutfitId && hasAnchorImagePayload(item))
            : undefined;
        const active = selected ?? card.outfits.find(hasAnchorImagePayload);
        if (!active) return [];
        return [
            {
                id: active.id,
                ...(active.storageKey ? { storageKey: active.storageKey } : {}),
                ...(active.previewUrl ? { previewUrl: active.previewUrl } : {}),
                label: active.label,
                isPrimary: true,
            },
        ];
    }

    if (node.type === CanvasNodeType.Product) {
        const card = normalizeProductCardData(node.metadata?.productCard);
        const byId = new Map(card.images.map((item) => [item.id, item]));
        const selected = card.activeImageIds
            .map((id) => byId.get(id))
            .filter((item): item is CanvasProductImage => Boolean(item && hasAnchorImagePayload(item)))
            .slice(0, MAX_PRODUCT_IMAGES);
        const effective = selected.length > 0 ? selected : card.images.filter(hasAnchorImagePayload).slice(0, 1);
        return effective.map((item, index) => ({
            id: item.id,
            ...(item.storageKey ? { storageKey: item.storageKey } : {}),
            ...(item.previewUrl ? { previewUrl: item.previewUrl } : {}),
            label: item.label || productImageAngleLabel(item.angle),
            angle: item.angle,
            isPrimary: index === 0,
        }));
    }

    return [];
}

function isCanvasNodeData(value: unknown): value is CanvasNodeData {
    return Boolean(value && typeof value === "object" && "type" in value && "id" in value && "position" in value);
}

function isCharacterCardData(value: unknown): value is CanvasCharacterCardData {
    return Boolean(value && typeof value === "object" && "outfits" in value);
}

/** 生成存入节点 `metadata.content` 的简洁摘要文本（供全局搜索、卡片摘要展示与只读预览使用）。 */
export function buildAnchorCardSummary(
    nodeOrCard: CanvasNodeData | CanvasCharacterCardData | CanvasProductCardData,
): string {
    if (isCanvasNodeData(nodeOrCard)) {
        if (nodeOrCard.type === CanvasNodeType.Character) {
            return buildCharacterCardSummary(normalizeCharacterCardData(nodeOrCard.metadata?.characterCard));
        }
        if (nodeOrCard.type === CanvasNodeType.Product) {
            return buildProductCardSummary(normalizeProductCardData(nodeOrCard.metadata?.productCard));
        }
        return String(nodeOrCard.metadata?.content || "").trim();
    }

    if (isCharacterCardData(nodeOrCard)) {
        return buildCharacterCardSummary(nodeOrCard);
    }

    return buildProductCardSummary(nodeOrCard);
}

/** 将独立角色卡库记录转换为画布节点 metadata 快照（默认 pinned 锁定当前画布版本）。 */
export function characterCardRecordToNodeMetadata(record: CharacterCardRecord): CanvasNodeMetadata {
    const characterCard = normalizeCharacterCardData({
        ...record.definition,
        name: record.definition?.name || record.name,
        role: record.definition?.role ?? record.role,
        selectedOutfitId: record.definition?.selectedOutfitId || record.selectedOutfitId,
        voiceId: record.definition?.voiceId ?? record.voiceId,
    });
    const cardSyncPolicy: CanvasCardSyncPolicy = "pinned";
    return {
        characterCard,
        sourceCardId: record.id,
        sourceCardRevision: record.revision,
        cardSyncPolicy,
        content: buildCharacterCardSummary(characterCard),
        status: "idle",
    };
}

/** 将独立商品卡库记录转换为画布节点 metadata 快照（默认 pinned 锁定当前画布版本）。 */
export function productCardRecordToNodeMetadata(record: ProductCardRecord): CanvasNodeMetadata {
    const productCard = normalizeProductCardData({
        ...record.definition,
        name: record.definition?.name || record.name,
    });
    const cardSyncPolicy: CanvasCardSyncPolicy = "pinned";
    return {
        productCard,
        sourceCardId: record.id,
        sourceCardRevision: record.revision,
        cardSyncPolicy,
        content: buildProductCardSummary(productCard),
        status: "idle",
    };
}

function resolveConvertedCardName(sourceNode: CanvasNodeData, fallback: string): string {
    const title = sourceNode.title?.trim() || "";
    if (!title || title === "图片" || title === "画布图片") return fallback;
    return title;
}

/**
 * 普通图片节点（可选同时附带音频节点）「一键打包转为角色卡」纯域数据构造器：
 * 零重复上传，直接复用原节点的 `storageKey`、预览地址与音色样本。
 */
export function createCharacterCardFromImageNode(
    sourceNode: CanvasNodeData,
    options: { audioNode?: CanvasNodeData; name?: string } = {},
): {
    title: string;
    metadata: CanvasNodeMetadata;
} {
    const name = cleanOptionalText(options.name) ?? resolveConvertedCardName(sourceNode, "新角色");
    const storageKey = cleanOptionalText(sourceNode.metadata?.storageKey);
    const previewUrl =
        cleanOptionalText(sourceNode.metadata?.content) ?? cleanOptionalText(sourceNode.metadata?.previewContent);
    const audioStorageKey = cleanOptionalText(options.audioNode?.metadata?.storageKey);
    const audioUrl = cleanOptionalText(options.audioNode?.metadata?.content);
    const audioName = cleanOptionalText(options.audioNode?.title);
    const characterCard = createDefaultCharacterCardData({
        name,
        ...(audioStorageKey ? { voiceSampleResourceKey: audioStorageKey } : {}),
        ...(audioUrl ? { voiceSampleUrl: audioUrl } : {}),
        ...(audioStorageKey || audioUrl ? { voiceName: audioName || "绑定音色" } : {}),
        selectedOutfitId: "outfit-1",
        outfits: [
            {
                id: "outfit-1",
                label: "默认造型",
                ...(storageKey ? { storageKey } : {}),
                ...(previewUrl ? { previewUrl } : {}),
            },
        ],
    });
    return {
        title: name,
        metadata: {
            characterCard,
            content: buildCharacterCardSummary(characterCard),
            status: "idle",
        },
    };
}

/**
 * 普通图片节点「一键转为商品卡」纯域数据构造器：
 * 零重复上传，直接复用原节点的 `storageKey` 与预览地址。
 */
export function createProductCardFromImageNode(sourceNode: CanvasNodeData): {
    title: string;
    metadata: CanvasNodeMetadata;
} {
    const name = resolveConvertedCardName(sourceNode, "新商品");
    const storageKey = cleanOptionalText(sourceNode.metadata?.storageKey);
    const previewUrl =
        cleanOptionalText(sourceNode.metadata?.content) ?? cleanOptionalText(sourceNode.metadata?.previewContent);
    const productCard = createDefaultProductCardData({
        name,
        activeImageIds: ["img-1"],
        images: [
            {
                id: "img-1",
                angle: "front",
                label: "正面",
                ...(storageKey ? { storageKey } : {}),
                ...(previewUrl ? { previewUrl } : {}),
            },
        ],
    });
    return {
        title: name,
        metadata: {
            productCard,
            content: buildProductCardSummary(productCard),
            status: "idle",
        },
    };
}

/** 供电商企划浮层消费的商品卡结构化档案摘要（1 个商品卡节点计为 1 个锚点主体）。 */
export type EcommerceBriefProductCard = {
    nodeId: string;
    name: string;
    activeImageCount: number;
    storageKey?: string;
    previewUrl?: string;
    visualAnchor?: string;
    verifiedSpecs?: string;
    sellingPoints: string[];
    avoidClaims?: string;
};

/** 供电商企划浮层消费的角色卡（模特/主播）结构化档案摘要。 */
export type EcommerceBriefCharacterCard = {
    nodeId: string;
    name: string;
    activeImageCount: number;
    storageKey?: string;
    previewUrl?: string;
    role?: string;
    outfitLabel?: string;
    appearance?: string;
    clothing?: string;
    consistencyLock?: string;
};

/**
 * 从当前画布选中的节点集中原生提取商品卡（`product`）与角色卡（`character`）结构化档案摘要：
 * - 无论商品卡处于纯文本草稿态还是激活了 1~5 张角度图，每个 `product` 节点始终聚合为 1 个商品锚点主体；
 * - 若同时选中了 `character` 角色卡（模特/主播），一并提取造型与一致性锁词摘要，并保留首张激活图 `storageKey`。
 */
export function extractSelectedAnchorCardsForBrief(
    nodes: readonly CanvasNodeData[],
    selectedNodeIds: ReadonlySet<string>,
): {
    productCards: EcommerceBriefProductCard[];
    characterCards: EcommerceBriefCharacterCard[];
} {
    const productCards: EcommerceBriefProductCard[] = [];
    const characterCards: EcommerceBriefCharacterCard[] = [];
    if (!selectedNodeIds.size) {
        return { productCards, characterCards };
    }
    for (const node of nodes) {
        if (!selectedNodeIds.has(node.id)) continue;
        if (node.type === CanvasNodeType.Product) {
            const card = normalizeProductCardData(node.metadata?.productCard);
            const activeImages = getAnchorCardActiveImages(node);
            const name = card.name || cleanOptionalText(node.title) || "未命名商品";
            const storageKey = activeImages[0]?.storageKey;
            const previewUrl = activeImages[0]?.previewUrl;
            productCards.push({
                nodeId: node.id,
                name,
                activeImageCount: activeImages.length,
                ...(storageKey ? { storageKey } : {}),
                ...(previewUrl ? { previewUrl } : {}),
                ...(card.visualAnchor ? { visualAnchor: card.visualAnchor } : {}),
                ...(card.verifiedSpecs ? { verifiedSpecs: card.verifiedSpecs } : {}),
                sellingPoints: card.sellingPoints,
                ...(card.avoidClaims ? { avoidClaims: card.avoidClaims } : {}),
            });
        } else if (node.type === CanvasNodeType.Character) {
            const card = normalizeCharacterCardData(node.metadata?.characterCard);
            const activeImages = getAnchorCardActiveImages(node);
            const activeOutfit =
                (card.selectedOutfitId ? card.outfits.find((item) => item.id === card.selectedOutfitId) : undefined) ??
                card.outfits[0];
            const name = card.name || cleanOptionalText(node.title) || "未命名角色";
            const storageKey = activeImages[0]?.storageKey;
            const previewUrl = activeImages[0]?.previewUrl;
            const clothing = activeOutfit?.prompt || card.clothing;
            characterCards.push({
                nodeId: node.id,
                name,
                activeImageCount: activeImages.length,
                ...(storageKey ? { storageKey } : {}),
                ...(previewUrl ? { previewUrl } : {}),
                ...(card.role ? { role: card.role } : {}),
                ...(activeOutfit?.label ? { outfitLabel: activeOutfit.label } : {}),
                ...(card.appearance ? { appearance: card.appearance } : {}),
                ...(clothing ? { clothing } : {}),
                ...(card.consistencyLock ? { consistencyLock: card.consistencyLock } : {}),
            });
        }
    }
    return { productCards, characterCards };
}
