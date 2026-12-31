/**
 * 画布 13 节点视觉源与搜索文本单源纯域提取器（L1 底层纯域，零 React/DOM/Editor/Store 依赖）：
 * - 被 `editor/node-registry.ts` 绑定为全部 13 节点的权威能力实现，同时供 `generation/domain/`、
 *   `media/domain/` 与 `lib/` 纯域模块合法单向复用，彻底杜绝反向导入 `editor/` 造成循环或越层依赖。
 */
import {
    hasAnchorImagePayload,
    normalizeCharacterCardData,
    normalizeProductCardData,
    productImageAngleLabel,
} from "@/shared/lib/anchor-cards";
import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";

/** 节点统一视觉源描述（供 3D 导演台、调色、预处理、全屏预览、对比原图、折叠组封面单源消费）。 */
export type CanvasNodeVisualSource = {
    /** 节点内子槽位标识（商品卡图片 ID 或角色卡造型 ID；普通单图节点省略）。 */
    slotId?: string;
    label?: string;
    storageKey?: string;
    content?: string;
    previewUrl?: string;
    mimeType?: string;
    isCutout?: boolean;
};

function cleanSearchText(value: unknown): string {
    if (typeof value !== "string") return "";
    const trimmed = value.trim();
    if (!trimmed || trimmed.startsWith("data:") || trimmed.startsWith("blob:")) return "";
    return trimmed;
}

function joinSearchParts(parts: readonly (string | undefined)[]): string {
    return parts.map((item) => (item ? item.trim() : "")).filter(Boolean).join(" ");
}

export function extractStandardVisualList(node: CanvasNodeData): CanvasNodeVisualSource[] {
    const content = node.metadata?.content?.trim() || "";
    const previewContent = node.metadata?.previewContent?.trim() || "";
    const storageKey = node.metadata?.storageKey?.trim() || "";
    if (!content && !storageKey) return [];
    return [
        {
            label: node.title,
            ...(storageKey ? { storageKey } : {}),
            ...(content ? { content } : {}),
            previewUrl: previewContent || content || undefined,
            mimeType: node.metadata?.mimeType || "image/png",
        },
    ];
}

export function extractCharacterVisualList(node: CanvasNodeData): CanvasNodeVisualSource[] {
    const card = normalizeCharacterCardData(node.metadata?.characterCard);
    const activeOutfit =
        (card.selectedOutfitId ? card.outfits.find((item) => item.id === card.selectedOutfitId) : undefined)
        ?? card.outfits.find(hasAnchorImagePayload)
        ?? card.outfits[0];
    if (!activeOutfit || !hasAnchorImagePayload(activeOutfit)) return [];
    return [
        {
            slotId: activeOutfit.id,
            label: activeOutfit.label || card.name || node.title,
            ...(activeOutfit.storageKey ? { storageKey: activeOutfit.storageKey } : {}),
            ...(activeOutfit.previewUrl ? { content: activeOutfit.previewUrl, previewUrl: activeOutfit.previewUrl } : {}),
            mimeType: "image/png",
        },
    ];
}

export function extractProductVisualList(node: CanvasNodeData): CanvasNodeVisualSource[] {
    const card = normalizeProductCardData(node.metadata?.productCard);
    const byId = new Map(card.images.map((item) => [item.id, item]));
    const active = card.activeImageIds
        .map((id) => byId.get(id))
        .filter((item): item is NonNullable<typeof item> => Boolean(item && hasAnchorImagePayload(item)));
    const resolved = active.length > 0 ? active : card.images.filter(hasAnchorImagePayload).slice(0, 1);
    return resolved.map((img) => ({
        slotId: img.id,
        label: img.label || productImageAngleLabel(img.angle),
        ...(img.storageKey ? { storageKey: img.storageKey } : {}),
        ...(img.previewUrl ? { content: img.previewUrl, previewUrl: img.previewUrl } : {}),
        mimeType: "image/png",
        isCutout: img.angle === "cutout",
    }));
}

export function extractDefaultSearchableText(node: CanvasNodeData): string {
    return joinSearchParts([
        cleanSearchText(node.metadata?.composerContent),
        cleanSearchText(node.metadata?.prompt),
        cleanSearchText(node.metadata?.panoramaSourcePrompt),
        cleanSearchText(node.metadata?.model),
    ]);
}

export function extractTextSearchableText(node: CanvasNodeData): string {
    return joinSearchParts([
        cleanSearchText(node.metadata?.content),
        cleanSearchText(node.metadata?.composerContent),
        cleanSearchText(node.metadata?.prompt),
    ]);
}

export function extractCharacterSearchableText(node: CanvasNodeData): string {
    const card = normalizeCharacterCardData(node.metadata?.characterCard);
    return joinSearchParts([
        card.name,
        card.role,
        ...(card.aliases ?? []),
        card.gender,
        card.age,
        card.personality,
        card.appearance,
        card.bodyStyle,
        card.clothing,
        card.props,
        card.consistencyLock,
        card.voiceName,
        ...card.outfits.flatMap((outfit) => [outfit.label, outfit.prompt]),
        cleanSearchText(node.metadata?.content),
    ]);
}

export function extractProductSearchableText(node: CanvasNodeData): string {
    const card = normalizeProductCardData(node.metadata?.productCard);
    return joinSearchParts([
        card.name,
        card.visualAnchor,
        card.verifiedSpecs,
        ...card.sellingPoints,
        card.avoidClaims,
        ...card.images.map((img) => img.label || productImageAngleLabel(img.angle)),
        cleanSearchText(node.metadata?.content),
    ]);
}

/** 供 L1 纯域按节点类型提取全部激活视觉源列表（与 CANVAS_NODE_REGISTRY 100% 同源）。 */
function extractCanvasNodeVisualList(node: CanvasNodeData | undefined | null): CanvasNodeVisualSource[] {
    if (!node) return [];
    switch (node.type) {
        case CanvasNodeType.Image:
        case CanvasNodeType.Panorama:
        case CanvasNodeType.MediaConversion:
            return extractStandardVisualList(node);
        case CanvasNodeType.Character:
            return extractCharacterVisualList(node);
        case CanvasNodeType.Product:
            return extractProductVisualList(node);
        default:
            return [];
    }
}

/** 供 L1 纯域按节点类型提取主视觉图（无视觉输出时返回 null）。 */
export function extractCanvasNodePrimaryVisual(node: CanvasNodeData | undefined | null): CanvasNodeVisualSource | null {
    return extractCanvasNodeVisualList(node)[0] ?? null;
}
