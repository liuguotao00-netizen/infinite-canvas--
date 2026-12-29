import type { AiConfig } from "@/shared/lib/model-config-pure";

/** 区域框使用原图像素坐标；index 单调递增且删除后不重排，确保提示词内 @区域N 稳定。 */
export type ImageEditRegion = {
    index: number;
    x: number;
    y: number;
    width: number;
    height: number;
};

export type ImageEditRegionSize = {
    width: number;
    height: number;
};

type ImageEditRegionPoint = {
    x: number;
    y: number;
};

export type ImageRegionResizeHandle = "nw" | "ne" | "sw" | "se";

type RegionEditSubmissionCapabilities = {
    available?: boolean;
    maxReferenceImages: number;
    supportsMask: boolean;
    maxOutputs: number;
};

type RegionEditSubmissionStrategy = {
    canSubmit: boolean;
    useAnnotatedReference: boolean;
    useMask: boolean;
    maxOutputs: number;
    reason: string;
};

export type CanvasImageRegionEditPayload = {
    /** 用户原文，保留 @区域N，由调用方结合目标模型能力编译为模型提示词。 */
    prompt: string;
    regions: ImageEditRegion[];
    size: ImageEditRegionSize;
    /** 原图叠加蓝色编号框参考图，供支持多参考图的模型定位。 */
    annotatedDataUrl: string;
    /** 透明像素表示可编辑区域；仅在模型支持蒙版时提交。 */
    maskDataUrl: string;
    generationConfig?: Partial<
        Pick<
            AiConfig,
            "model" | "imageModel" | "imageChannelId" | "size" | "quality" | "imageResolution" | "count" | "transparentBackground" | "imageParameters"
        >
    >;
};

/** 标注参考图与编辑器共用的框色：模型看到的框色必须与界面一致，因此固定不随主题变化。 */
export const IMAGE_REGION_COLOR = "#2f7cf6";

const REGION_MENTION_PATTERN = /@区域(\d+)/g;

function normalizeSize(size: ImageEditRegionSize): ImageEditRegionSize {
    return {
        width: Math.max(0, Number.isFinite(size.width) ? size.width : 0),
        height: Math.max(0, Number.isFinite(size.height) ? size.height : 0),
    };
}

function clampPoint(point: ImageEditRegionPoint, size: ImageEditRegionSize): ImageEditRegionPoint {
    const bounds = normalizeSize(size);
    return {
        x: Math.min(Math.max(Number.isFinite(point.x) ? point.x : 0, 0), bounds.width),
        y: Math.min(Math.max(Number.isFinite(point.y) ? point.y : 0, 0), bounds.height),
    };
}

/** 区域框最小边长：按原图短边 1% 设下限，至少 8px，用于过滤单击误触。 */
export function minImageEditRegionSide(size: ImageEditRegionSize): number {
    const bounds = normalizeSize(size);
    return Math.max(8, Math.round(Math.min(bounds.width, bounds.height) * 0.01));
}

/** 将区域框约束在原图范围内并满足最小边长要求。 */
export function clampRegion(region: ImageEditRegion, size: ImageEditRegionSize): ImageEditRegion {
    const bounds = normalizeSize(size);
    const maxW = Math.max(1, Math.round(bounds.width));
    const maxH = Math.max(1, Math.round(bounds.height));
    const minSide = minImageEditRegionSide(bounds);
    const minW = Math.min(minSide, maxW);
    const minH = Math.min(minSide, maxH);
    const rawW = Number.isFinite(region.width) ? region.width : minW;
    const rawH = Number.isFinite(region.height) ? region.height : minH;
    const width = Math.round(Math.min(Math.max(rawW, minW), maxW));
    const height = Math.round(Math.min(Math.max(rawH, minH), maxH));
    const rawX = Number.isFinite(region.x) ? region.x : 0;
    const rawY = Number.isFinite(region.y) ? region.y : 0;
    const x = Math.round(Math.min(Math.max(rawX, 0), maxW - width));
    const y = Math.round(Math.min(Math.max(rawY, 0), maxH - height));
    return { ...region, x, y, width, height };
}

/** 由起止点归一化生成画布内矩形（不强行扩到最小边，便于松手时区分误点与有效框选）。 */
export function regionFromPoints(
    start: ImageEditRegionPoint,
    end: ImageEditRegionPoint,
    size: ImageEditRegionSize,
): Omit<ImageEditRegion, "index"> {
    const a = clampPoint(start, size);
    const b = clampPoint(end, size);
    const x = Math.round(Math.min(a.x, b.x));
    const y = Math.round(Math.min(a.y, b.y));
    return {
        x,
        y,
        width: Math.round(Math.max(a.x, b.x)) - x,
        height: Math.round(Math.max(a.y, b.y)) - y,
    };
}

/** 平移区域框并保持尺寸不变且完全留在图内。 */
export function moveRegion(
    region: ImageEditRegion,
    dx: number,
    dy: number,
    size: ImageEditRegionSize,
): ImageEditRegion {
    const bounds = normalizeSize(size);
    const maxX = Math.max(0, bounds.width - region.width);
    const maxY = Math.max(0, bounds.height - region.height);
    const x = Math.round(Math.min(Math.max(region.x + dx, 0), maxX));
    const y = Math.round(Math.min(Math.max(region.y + dy, 0), maxY));
    return { ...region, x, y };
}

/** 按四角手柄缩放区域框：固定对角锚点，约束在图内并保证不小于最小边长、不发生翻转。 */
export function resizeRegion(
    region: ImageEditRegion,
    handle: ImageRegionResizeHandle,
    point: ImageEditRegionPoint,
    size: ImageEditRegionSize,
): ImageEditRegion {
    const bounds = normalizeSize(size);
    const maxW = Math.max(1, Math.round(bounds.width));
    const maxH = Math.max(1, Math.round(bounds.height));
    const clamped = clampPoint(point, { width: maxW, height: maxH });
    const minSide = minImageEditRegionSide(bounds);
    const minW = Math.min(minSide, maxW);
    const minH = Math.min(minSide, maxH);

    const rightEdge = Math.min(Math.max(Math.round(region.x + region.width), minW), maxW);
    const leftEdge = Math.min(Math.max(Math.round(region.x), 0), maxW - minW);
    const bottomEdge = Math.min(Math.max(Math.round(region.y + region.height), minH), maxH);
    const topEdge = Math.min(Math.max(Math.round(region.y), 0), maxH - minH);

    const movesWest = handle === "nw" || handle === "sw";
    const movesNorth = handle === "nw" || handle === "ne";

    const left = movesWest ? Math.round(Math.min(Math.max(clamped.x, 0), rightEdge - minW)) : leftEdge;
    const right = movesWest ? rightEdge : Math.round(Math.max(Math.min(clamped.x, maxW), leftEdge + minW));
    const top = movesNorth ? Math.round(Math.min(Math.max(clamped.y, 0), bottomEdge - minH)) : topEdge;
    const bottom = movesNorth ? bottomEdge : Math.round(Math.max(Math.min(clamped.y, maxH), topEdge + minH));

    return {
        ...region,
        x: left,
        y: top,
        width: right - left,
        height: bottom - top,
    };
}

/** 分配下一个区域编号（单调递增，删除历史框后不复用旧号）。 */
export function nextRegionIndex(regions: readonly ImageEditRegion[]): number {
    return regions.reduce((max, region) => Math.max(max, region.index), 0) + 1;
}

export function regionMentionLabel(index: number): string {
    return `区域${index}`;
}

export function regionMentionToken(index: number): string {
    return `@${regionMentionLabel(index)}`;
}

function referencedRegionIndexes(prompt: string): number[] {
    const indexes = new Set<number>();
    for (const match of prompt.matchAll(REGION_MENTION_PATTERN)) indexes.add(Number(match[1]));
    return [...indexes].sort((a, b) => a - b);
}

/**
 * 区域增删（含撤销/重做）后双向同步提示词：
 * - 被删除区域：移除以 `@区域N` 开头的整行，同时清理其余位置残留的 `@区域N` token；
 * - 新增区域：若尚未被提示词引用，按编号升序换行追加 `@区域N `。
 */
export function syncRegionPrompt(
    prompt: string,
    before: readonly ImageEditRegion[],
    after: readonly ImageEditRegion[],
): string {
    const kept = new Set(after.map((region) => region.index));
    const previous = new Set(before.map((region) => region.index));
    let next = prompt;
    for (const index of previous) {
        if (kept.has(index)) continue;
        const leading = new RegExp(`^\\s*@区域${index}(?!\\d)`);
        next = next
            .split("\n")
            .filter((line) => !leading.test(line))
            .join("\n")
            .replace(new RegExp(`@区域${index}(?!\\d) ?`, "g"), "");
    }
    const referenced = new Set(referencedRegionIndexes(next));
    for (const region of [...after].sort((a, b) => a.index - b.index)) {
        if (previous.has(region.index) || referenced.has(region.index)) continue;
        next = `${next}${next && !next.endsWith("\n") ? "\n" : ""}${regionMentionToken(region.index)} `;
    }
    return next;
}

/** 返回提示词中引用了但当前已不存在的区域编号（升序去重）。 */
export function missingRegionReferences(prompt: string, regions: readonly ImageEditRegion[]): number[] {
    const known = new Set(regions.map((region) => region.index));
    return referencedRegionIndexes(prompt).filter((index) => !known.has(index));
}

function formatPercent(value: number, total: number): string {
    return `${Math.round((value / Math.max(1, total)) * 1000) / 10}%`;
}

function describeRegionPosition(region: ImageEditRegion, size: ImageEditRegionSize): string {
    return `左 ${formatPercent(region.x, size.width)}，上 ${formatPercent(region.y, size.height)}，宽 ${formatPercent(region.width, size.width)}，高 ${formatPercent(region.height, size.height)}`;
}

/**
 * 编译区域编辑提示词：
 * - 首行按 `annotatedReference` 分流（双图蓝色编号标注参考 vs 单原图）；
 * - 若带透明蒙版附加蒙版一致性说明；
 * - 逐行给出百分比坐标（保留 1 位小数），将 `@区域N` 替换为 `【区域N】`，末尾追加不变与去框线强约束。
 */
export function buildRegionEditPrompt(input: {
    prompt: string;
    regions: readonly ImageEditRegion[];
    size: ImageEditRegionSize;
    annotatedReference: boolean;
    mask: boolean;
}): string {
    const regions = [...input.regions].sort((a, b) => a.index - b.index);
    const intro = input.annotatedReference
        ? "图片区域编辑。第一张参考图是原图；第二张参考图是在原图上画了蓝色编号矩形框的标注图，框线和编号只用于标示位置。"
        : "图片区域编辑。参考图是原图。";
    const lines = [
        intro,
        ...(input.mask ? ["蒙版透明部分与全部框选区域一致。"] : []),
        "区域位置（相对原图宽高的百分比，原点在左上角）：",
        ...regions.map((region) => `${regionMentionLabel(region.index)}：${describeRegionPosition(region, input.size)}`),
        "修改要求：",
        input.prompt.trim().replace(REGION_MENTION_PATTERN, (_match, index: string) => `【${regionMentionLabel(Number(index))}】`),
        "只修改上述区域内的内容，区域外的构图、主体、光影、色彩和细节保持原图不变；最终图片中不要出现任何框线、编号或标注痕迹。",
    ];
    return lines.join("\n");
}

/** 按图片模型能力纯裁决区域编辑提交策略（是否可提交、是否附带蓝色编号参考图、是否附带透明蒙版）。 */
export function resolveRegionEditSubmissionStrategy(
    caps: RegionEditSubmissionCapabilities,
): RegionEditSubmissionStrategy {
    if (caps.available === false) {
        return {
            canSubmit: false,
            useAnnotatedReference: false,
            useMask: false,
            maxOutputs: 0,
            reason: "未找到所选图片模型的能力描述",
        };
    }
    const maxReferenceImages = Math.max(0, Math.floor(Number(caps.maxReferenceImages || 0)));
    const maxOutputs = Math.max(1, Math.floor(Number(caps.maxOutputs || 1)));
    if (maxReferenceImages < 1) {
        return {
            canSubmit: false,
            useAnnotatedReference: false,
            useMask: false,
            maxOutputs,
            reason: "所选模型不支持参考图编辑，请切换支持参考图输入的图片模型",
        };
    }
    return {
        canSubmit: true,
        useAnnotatedReference: maxReferenceImages >= 2,
        useMask: caps.supportsMask === true,
        maxOutputs,
        reason: "",
    };
}
