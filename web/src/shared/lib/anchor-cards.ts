/**
 * 锚点卡（角色卡 / 商品卡）跨 Feature 单源纯域模块（L0 共享层）：
 * - 零 React、零 DOM、零运行时 Store/API 请求副作用，供 `features/assets` 与 `features/canvas` 共用；
 * - 单源提供常量、角度表、透明主体棋盘格衬底样式、数据标准化、不可变造型/图片切换、透明抠图槽位更新、
 *   封面推导与结构化提示词编译。
 */
import type { CSSProperties } from "react";

import type { CharacterCardRecord, ProductCardRecord } from "@/shared/api/anchor-cards";
import type {
    CanvasCharacterCardData,
    CanvasCharacterOutfit,
    CanvasProductCardData,
    CanvasProductImage,
    CanvasProductImageAngle,
} from "@/shared/types/canvas-node";

export const MAX_CHARACTER_OUTFITS = 12;
export const MAX_PRODUCT_IMAGES = 5;

/** 商品实拍图与透明抠图槽位角度选项单源表。 */
export const PRODUCT_IMAGE_ANGLE_OPTIONS: ReadonlyArray<{
    value: CanvasProductImageAngle;
    label: string;
}> = [
    { value: "cutout", label: "透明主体" },
    { value: "front", label: "正面" },
    { value: "side", label: "侧面" },
    { value: "back", label: "背面" },
    { value: "detail", label: "细节" },
    { value: "packaging", label: "包装" },
    { value: "scene", label: "场景" },
] as const;

const PRODUCT_ANGLE_LABEL_MAP = new Map<string, string>(
    PRODUCT_IMAGE_ANGLE_OPTIONS.map((item) => [item.value, item.label]),
);

const VALID_PRODUCT_ANGLES = new Set<CanvasProductImageAngle>(
    PRODUCT_IMAGE_ANGLE_OPTIONS.map((item) => item.value),
);

/** 返回商品图角度对应的中文展示标签。 */
export function productImageAngleLabel(angle?: CanvasProductImageAngle | string): string {
    const key = String(angle || "").trim();
    if (!key) return "正面";
    return PRODUCT_ANGLE_LABEL_MAP.get(key) ?? key;
}

/**
 * 透明主体商品图（`cutout`）棋盘格衬底样式单源工厂：
 * - `light`：浅色展台/画布衬底；
 * - `dark`：深色展台/画布衬底；
 * - `neutral`：无固定底色的中性半透明格纹（适配浅/深色容器背景）。
 */
export function getTransparentCheckerboardStyle(
    variant: "light" | "dark" | "neutral" = "neutral",
    cellSize = 14,
): CSSProperties {
    const half = cellSize / 2;
    const cellColor =
        variant === "dark"
            ? "rgba(255, 255, 255, 0.08)"
            : variant === "light"
              ? "rgba(24, 24, 27, 0.075)"
              : "rgba(128, 128, 128, 0.13)";
    const backgroundColor =
        variant === "dark" ? "#1b1c20" : variant === "light" ? "#f4f4f6" : undefined;
    return {
        ...(backgroundColor ? { backgroundColor } : {}),
        backgroundImage: `linear-gradient(45deg, ${cellColor} 25%, transparent 25%), linear-gradient(-45deg, ${cellColor} 25%, transparent 25%), linear-gradient(45deg, transparent 75%, ${cellColor} 75%), linear-gradient(-45deg, transparent 75%, ${cellColor} 75%)`,
        backgroundSize: `${cellSize}px ${cellSize}px`,
        backgroundPosition: `0 0, 0 ${half}px, ${half}px -${half}px, -${half}px 0`,
    };
}

/** 剥离仅限本地预览的 blob:/data: URL，避免触发后端卡库链接格式校验拦截。 */
function sanitizeAnchorCardPersistUrl(url?: string): string | undefined {
    const trimmed = url?.trim();
    return trimmed && !trimmed.startsWith("blob:") && !trimmed.startsWith("data:") ? trimmed : undefined;
}

/** 持久化至后端角色卡库前的统一清洗：规范化结构并剥离全部本地 blob:/data: 预览链接。 */
export function sanitizeCharacterCardForPersist(raw: CanvasCharacterCardData): CanvasCharacterCardData {
    const normalized = normalizeCharacterCardData(raw);
    const voiceSampleUrl = sanitizeAnchorCardPersistUrl(normalized.voiceSampleUrl);
    return {
        ...normalized,
        ...(voiceSampleUrl ? { voiceSampleUrl } : { voiceSampleUrl: undefined }),
        outfits: normalized.outfits.map((outfit) => {
            const previewUrl = sanitizeAnchorCardPersistUrl(outfit.previewUrl);
            return {
                id: outfit.id,
                label: outfit.label,
                ...(outfit.storageKey ? { storageKey: outfit.storageKey } : {}),
                ...(previewUrl ? { previewUrl } : {}),
                ...(outfit.prompt ? { prompt: outfit.prompt } : {}),
            };
        }),
    };
}

/** 持久化至后端商品卡库前的统一清洗：规范化结构并剥离全部本地 blob:/data: 预览链接。 */
export function sanitizeProductCardForPersist(raw: CanvasProductCardData): CanvasProductCardData {
    const normalized = normalizeProductCardData(raw);
    return {
        ...normalized,
        images: normalized.images.map((image) => {
            const previewUrl = sanitizeAnchorCardPersistUrl(image.previewUrl);
            return {
                id: image.id,
                angle: image.angle,
                ...(image.label ? { label: image.label } : {}),
                ...(image.storageKey ? { storageKey: image.storageKey } : {}),
                ...(previewUrl ? { previewUrl } : {}),
            };
        }),
    };
}

function cleanOptionalText(value: unknown): string | undefined {
    if (typeof value !== "string") return undefined;
    const trimmed = value.trim();
    return trimmed ? trimmed : undefined;
}

function cleanStringList(raw: unknown, maxCount?: number): string[] {
    if (!Array.isArray(raw)) return [];
    const seen = new Set<string>();
    const out: string[] = [];
    for (const item of raw) {
        if (typeof item !== "string") continue;
        const trimmed = item.trim();
        if (!trimmed || seen.has(trimmed)) continue;
        seen.add(trimmed);
        out.push(trimmed);
        if (maxCount !== undefined && out.length >= maxCount) break;
    }
    return out;
}

export function hasAnchorImagePayload(entry: { storageKey?: string; previewUrl?: string }): boolean {
    return Boolean(entry.storageKey?.trim() || entry.previewUrl?.trim());
}

function normalizeCharacterOutfit(raw: unknown, index: number, usedIds: Set<string>): CanvasCharacterOutfit | null {
    if (!raw || typeof raw !== "object") return null;
    const record = raw as Record<string, unknown>;
    let id = cleanOptionalText(record.id) ?? `outfit-${index + 1}`;
    if (usedIds.has(id)) id = `${id}-${index + 1}`;
    usedIds.add(id);
    const label = cleanOptionalText(record.label) ?? `造型 ${index + 1}`;
    const storageKey = cleanOptionalText(record.storageKey);
    const previewUrl = cleanOptionalText(record.previewUrl);
    const prompt = cleanOptionalText(record.prompt);
    return {
        id,
        label,
        ...(storageKey ? { storageKey } : {}),
        ...(previewUrl ? { previewUrl } : {}),
        ...(prompt ? { prompt } : {}),
    };
}

function normalizeProductImage(raw: unknown, index: number, usedIds: Set<string>): CanvasProductImage | null {
    if (!raw || typeof raw !== "object") return null;
    const record = raw as Record<string, unknown>;
    let id = cleanOptionalText(record.id) ?? `img-${index + 1}`;
    if (usedIds.has(id)) id = `${id}-${index + 1}`;
    usedIds.add(id);
    const rawAngle = cleanOptionalText(record.angle) as CanvasProductImageAngle | undefined;
    const angle: CanvasProductImageAngle = rawAngle && VALID_PRODUCT_ANGLES.has(rawAngle) ? rawAngle : "front";
    const label = cleanOptionalText(record.label);
    const storageKey = cleanOptionalText(record.storageKey);
    const previewUrl = cleanOptionalText(record.previewUrl);
    return {
        id,
        angle,
        ...(label ? { label } : {}),
        ...(storageKey ? { storageKey } : {}),
        ...(previewUrl ? { previewUrl } : {}),
    };
}

/** 构造带默认造型的角色卡结构化数据。 */
export function createDefaultCharacterCardData(
    partial: Partial<CanvasCharacterCardData> = {},
): CanvasCharacterCardData {
    const outfits = Array.isArray(partial.outfits)
        ? partial.outfits
        : [{ id: "outfit-default", label: "默认造型" }];
    return normalizeCharacterCardData({
        ...partial,
        name: partial.name ?? "",
        outfits,
    });
}

/** 构造默认空态的商品卡结构化数据。 */
export function createDefaultProductCardData(
    partial: Partial<CanvasProductCardData> = {},
): CanvasProductCardData {
    return normalizeProductCardData({
        name: "",
        sellingPoints: [],
        images: [],
        activeImageIds: [],
        ...partial,
    });
}

/** 清洗并标准化角色卡结构化数据（服装上限 12 套，自动校正失效的 selectedOutfitId）。 */
export function normalizeCharacterCardData(raw: unknown): CanvasCharacterCardData {
    const record = raw && typeof raw === "object" ? (raw as Record<string, unknown>) : {};
    const usedIds = new Set<string>();
    const rawOutfits = Array.isArray(record.outfits) ? record.outfits : [];
    const outfits: CanvasCharacterOutfit[] = [];
    for (let i = 0; i < rawOutfits.length && outfits.length < MAX_CHARACTER_OUTFITS; i++) {
        const normalized = normalizeCharacterOutfit(rawOutfits[i], i, usedIds);
        if (normalized) outfits.push(normalized);
    }

    const requestedOutfitId = cleanOptionalText(record.selectedOutfitId);
    const hasRequested = requestedOutfitId ? outfits.some((item) => item.id === requestedOutfitId) : false;
    const selectedOutfitId = hasRequested
        ? requestedOutfitId
        : (outfits.find(hasAnchorImagePayload)?.id ?? outfits[0]?.id);

    const role = cleanOptionalText(record.role);
    const aliases = cleanStringList(record.aliases, 10);
    const gender = cleanOptionalText(record.gender);
    const age = cleanOptionalText(record.age);
    const personality = cleanOptionalText(record.personality);
    const appearance = cleanOptionalText(record.appearance);
    const bodyStyle = cleanOptionalText(record.bodyStyle);
    const clothing = cleanOptionalText(record.clothing);
    const props = cleanOptionalText(record.props);
    const consistencyLock = cleanOptionalText(record.consistencyLock);
    const multiViewPrompt = cleanOptionalText(record.multiViewPrompt);
    const voiceLanguage = cleanOptionalText(record.voiceLanguage);
    const voiceAge = cleanOptionalText(record.voiceAge);
    const voiceTimbre = cleanOptionalText(record.voiceTimbre);
    const voiceId = cleanOptionalText(record.voiceId);
    const voiceName = cleanOptionalText(record.voiceName);
    const voiceSampleResourceKey = cleanOptionalText(record.voiceSampleResourceKey);
    const voiceSampleUrl = cleanOptionalText(record.voiceSampleUrl);

    return {
        name: cleanOptionalText(record.name) ?? "",
        ...(role ? { role } : {}),
        ...(aliases.length ? { aliases } : {}),
        ...(gender ? { gender } : {}),
        ...(age ? { age } : {}),
        ...(personality ? { personality } : {}),
        ...(appearance ? { appearance } : {}),
        ...(bodyStyle ? { bodyStyle } : {}),
        ...(clothing ? { clothing } : {}),
        ...(props ? { props } : {}),
        ...(consistencyLock ? { consistencyLock } : {}),
        ...(multiViewPrompt ? { multiViewPrompt } : {}),
        ...(voiceLanguage ? { voiceLanguage } : {}),
        ...(voiceAge ? { voiceAge } : {}),
        ...(voiceTimbre ? { voiceTimbre } : {}),
        ...(voiceId ? { voiceId } : {}),
        ...(voiceName ? { voiceName } : {}),
        ...(voiceSampleResourceKey ? { voiceSampleResourceKey } : {}),
        ...(voiceSampleUrl ? { voiceSampleUrl } : {}),
        ...(selectedOutfitId ? { selectedOutfitId } : {}),
        outfits,
    };
}

/** 清洗并标准化商品卡结构化数据（图片上限 5 张，过滤失效 activeImageIds）。 */
export function normalizeProductCardData(raw: unknown): CanvasProductCardData {
    const record = raw && typeof raw === "object" ? (raw as Record<string, unknown>) : {};
    const usedIds = new Set<string>();
    const rawImages = Array.isArray(record.images) ? record.images : [];
    const images: CanvasProductImage[] = [];
    for (let i = 0; i < rawImages.length && images.length < MAX_PRODUCT_IMAGES; i++) {
        const normalized = normalizeProductImage(rawImages[i], i, usedIds);
        if (normalized) images.push(normalized);
    }

    const validImageIds = new Set(images.map((item) => item.id));
    let activeImageIds: string[];
    if (Array.isArray(record.activeImageIds)) {
        activeImageIds = cleanStringList(record.activeImageIds, MAX_PRODUCT_IMAGES).filter((id) =>
            validImageIds.has(id),
        );
    } else {
        activeImageIds = images.filter(hasAnchorImagePayload).map((item) => item.id).slice(0, MAX_PRODUCT_IMAGES);
    }

    const visualAnchor = cleanOptionalText(record.visualAnchor);
    const verifiedSpecs = cleanOptionalText(record.verifiedSpecs);
    const avoidClaims = cleanOptionalText(record.avoidClaims);
    const sellingPoints = cleanStringList(record.sellingPoints);

    return {
        name: cleanOptionalText(record.name) ?? "",
        ...(visualAnchor ? { visualAnchor } : {}),
        ...(verifiedSpecs ? { verifiedSpecs } : {}),
        sellingPoints,
        ...(avoidClaims ? { avoidClaims } : {}),
        activeImageIds,
        images,
    };
}

/** 不可变切换角色卡当前选中服装造型（目标服装不存在时保持原有效选中态）。 */
export function selectCharacterOutfit(
    card: CanvasCharacterCardData,
    outfitId: string,
): CanvasCharacterCardData {
    const normalized = normalizeCharacterCardData(card);
    const targetId = outfitId.trim();
    if (!targetId || !normalized.outfits.some((item) => item.id === targetId)) {
        return normalized;
    }
    return {
        ...normalized,
        selectedOutfitId: targetId,
    };
}

/** 不可变切换商品卡指定图片是否参与下游视觉生成（保持用户勾选顺序）。 */
export function toggleProductActiveImage(
    card: CanvasProductCardData,
    imageId: string,
): CanvasProductCardData {
    const normalized = normalizeProductCardData(card);
    const targetId = imageId.trim();
    if (!targetId || !normalized.images.some((item) => item.id === targetId)) {
        return normalized;
    }
    const exists = normalized.activeImageIds.includes(targetId);
    const activeImageIds = exists
        ? normalized.activeImageIds.filter((id) => id !== targetId)
        : [...normalized.activeImageIds, targetId].slice(0, MAX_PRODUCT_IMAGES);
    return {
        ...normalized,
        activeImageIds,
    };
}

/**
 * 写入或替换商品卡的透明抠图主体槽位（`angle: "cutout"`）：
 * - 若已有 `cutout` 槽位则原地替换为最新抠图，否则插入至图片列表首位并截断至最多 5 张；
 * - 自动将透明主体置入 `activeImageIds` 首位作为主参考图。
 */
export function upsertProductCutoutImage(
    card: CanvasProductCardData,
    image: Omit<CanvasProductImage, "angle"> & { angle?: CanvasProductImageAngle },
): CanvasProductCardData {
    const normalized = normalizeProductCardData(card);
    const id = cleanOptionalText(image.id) ?? "cutout";
    const cutout: CanvasProductImage = {
        id,
        angle: "cutout",
        label: cleanOptionalText(image.label) ?? "透明主体",
        ...(cleanOptionalText(image.storageKey) ? { storageKey: cleanOptionalText(image.storageKey) } : {}),
        ...(cleanOptionalText(image.previewUrl) ? { previewUrl: cleanOptionalText(image.previewUrl) } : {}),
    };
    const rest = normalized.images.filter((item) => item.angle !== "cutout" && item.id !== id);
    const images = [cutout, ...rest].slice(0, MAX_PRODUCT_IMAGES);
    const validIds = new Set(images.map((item) => item.id));
    const activeImageIds = [
        cutout.id,
        ...normalized.activeImageIds.filter((existingId) => existingId !== cutout.id && validIds.has(existingId)),
    ].slice(0, MAX_PRODUCT_IMAGES);
    return {
        ...normalized,
        images,
        activeImageIds,
    };
}

/** 将角色卡编译为结构化锁定提示词（身份、外貌、体型、当前服装/默认服装、道具、一致性锁词与多视图要求）。 */
export function compileCharacterCardPrompt(card: CanvasCharacterCardData): string {
    const normalized = normalizeCharacterCardData(card);
    const activeOutfit =
        (normalized.selectedOutfitId
            ? normalized.outfits.find((item) => item.id === normalized.selectedOutfitId)
            : undefined) ?? normalized.outfits[0];

    const lines: string[] = [];
    if (normalized.name) lines.push(`【角色锚点】${normalized.name}`);
    if (normalized.role) lines.push(`剧情身份：${normalized.role}`);
    if (normalized.aliases?.length) lines.push(`别名：${normalized.aliases.join("、")}`);
    if (normalized.gender) lines.push(`性别：${normalized.gender}`);
    if (normalized.age) lines.push(`年龄：${normalized.age}`);
    if (normalized.personality) lines.push(`性格气质：${normalized.personality}`);
    if (normalized.appearance) lines.push(`外貌特征：${normalized.appearance}`);
    if (normalized.bodyStyle) lines.push(`体型姿态：${normalized.bodyStyle}`);
    const effectiveClothing = activeOutfit?.prompt || normalized.clothing;
    if (effectiveClothing) {
        lines.push(
            activeOutfit?.label
                ? `当前服装（${activeOutfit.label}）：${effectiveClothing}`
                : `服装造型：${effectiveClothing}`,
        );
    } else if (activeOutfit?.label && (lines.length > 0 || hasAnchorImagePayload(activeOutfit))) {
        lines.push(`当前服装：${activeOutfit.label}`);
    }
    if (normalized.props) lines.push(`标志道具：${normalized.props}`);
    if (normalized.consistencyLock) lines.push(`一致性锁词：${normalized.consistencyLock}`);
    if (normalized.multiViewPrompt) lines.push(`多视图要求：${normalized.multiViewPrompt}`);
    if (lines.length === 0) return "";
    lines.push("【一致性约束】严格保持该角色面部五官、发型气质与当前所选服装造型高度一致。");
    return lines.join("\n");
}

/** 将角色卡声音画像编译为独立声音参考提示词块（供视频/音频下游节点注入）。 */
export function compileCharacterVoicePrompt(card: CanvasCharacterCardData): string {
    const normalized = normalizeCharacterCardData(card);
    const parts = [
        normalized.voiceLanguage ? `语言与口音：${normalized.voiceLanguage}` : "",
        normalized.voiceAge ? `声音年龄感：${normalized.voiceAge}` : "",
        normalized.voiceTimbre ? `音色气质：${normalized.voiceTimbre}` : "",
    ].filter(Boolean);
    if (!parts.length && !normalized.voiceName) return "";
    const heading = normalized.name ? `【角色声音：${normalized.name}】` : "【角色声音】";
    return [heading, normalized.voiceName ? `绑定音色：${normalized.voiceName}` : "", ...parts]
        .filter(Boolean)
        .join("\n");
}

/** 将商品卡编译为结构化锁定提示词（商品名、外观视觉锚点、已核对规格、核心卖点与禁编造约束）。 */
export function compileProductCardPrompt(card: CanvasProductCardData): string {
    const normalized = normalizeProductCardData(card);
    const lines: string[] = [];

    if (normalized.name) {
        lines.push(`【商品锚点】${normalized.name}`);
    }
    if (normalized.visualAnchor) {
        lines.push(`【外观视觉锚点】${normalized.visualAnchor}`);
    }
    if (normalized.verifiedSpecs) {
        lines.push(`【已核对规格】${normalized.verifiedSpecs}`);
    }
    if (normalized.sellingPoints.length > 0) {
        lines.push(`【核心卖点】${normalized.sellingPoints.join("；")}`);
    }
    if (normalized.avoidClaims) {
        lines.push(`【禁编造约束】${normalized.avoidClaims}`);
    } else if (lines.length > 0) {
        lines.push("【禁编造约束】严格忠实于商品真实外观、材质、比例与已核对事实，严禁编造未核对参数、认证或医疗功效。");
    }
    return lines.join("\n");
}

/** 生成角色卡简洁摘要文本。 */
export function buildCharacterCardSummary(rawCard: CanvasCharacterCardData): string {
    const card = normalizeCharacterCardData(rawCard);
    const activeOutfit =
        (card.selectedOutfitId ? card.outfits.find((item) => item.id === card.selectedOutfitId) : undefined) ??
        card.outfits[0];
    return [
        card.name,
        card.role,
        activeOutfit?.label ? `造型：${activeOutfit.label}` : "",
        card.appearance || card.consistencyLock || "",
    ]
        .map((part) => (part || "").trim())
        .filter(Boolean)
        .join(" · ");
}

/** 生成商品卡简洁摘要文本。 */
export function buildProductCardSummary(rawCard: CanvasProductCardData): string {
    const card = normalizeProductCardData(rawCard);
    return [card.name, card.visualAnchor || card.sellingPoints[0] || ""]
        .map((part) => (part || "").trim())
        .filter(Boolean)
        .join(" · ");
}

/** 解析角色卡库记录的封面图来源：优先卡库封面键，回退到选中造型或首套有图造型。 */
export function resolveCharacterCardCover(
    card: CharacterCardRecord,
): { storageKey?: string; previewUrl?: string } {
    const outfits = card.definition?.outfits || [];
    const selectedId = card.selectedOutfitId || card.definition?.selectedOutfitId;
    const selected = selectedId ? outfits.find((item) => item.id === selectedId) : undefined;
    const primary =
        (selected && hasAnchorImagePayload(selected) ? selected : undefined) ??
        outfits.find(hasAnchorImagePayload);
    return {
        storageKey: card.coverResourceKey || primary?.storageKey,
        previewUrl: primary?.previewUrl,
    };
}

/** 解析商品卡库记录的封面图来源与激活图计数（含是否透明主体判断）。 */
export function resolveProductCardCover(card: ProductCardRecord): {
    storageKey?: string;
    previewUrl?: string;
    isCutout: boolean;
    activeCount: number;
    totalCount: number;
} {
    const images: CanvasProductImage[] = card.definition?.images || [];
    const byId = new Map(images.map((item) => [item.id, item]));
    const activeImages = (card.definition?.activeImageIds || [])
        .map((id) => byId.get(id))
        .filter((item): item is CanvasProductImage => Boolean(item));
    const coverByKey = card.coverResourceKey
        ? images.find((item) => item.storageKey === card.coverResourceKey)
        : undefined;
    const primary =
        coverByKey ??
        activeImages.find(hasAnchorImagePayload) ??
        images.find(hasAnchorImagePayload);
    return {
        storageKey: card.coverResourceKey || primary?.storageKey,
        previewUrl: primary?.previewUrl,
        isCutout: primary?.angle === "cutout",
        activeCount: activeImages.length > 0 ? activeImages.length : images.length > 0 ? 1 : 0,
        totalCount: images.length,
    };
}
