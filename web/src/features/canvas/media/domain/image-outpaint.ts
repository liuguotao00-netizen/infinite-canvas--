/**
 * 图片智能扩图（Outpainting）与一键去背景 L1 纯域模块（零 React / 零 DOM）：
 * - 统一收口目标画幅预设、四向扩展几何计算、扩展后像素尺寸与原图落点矩形；
 * - 生成规范化的扩图与去背景提示词，供前端 L2 适配器与生成用例单源复用。
 */

export type OutpaintAspectPreset = "free" | "16:9" | "9:16" | "4:3" | "3:4" | "1:1" | "21:9";

export type CanvasImageOutpaintParams = {
    preset: OutpaintAspectPreset;
    /** 上/下/左/右四向扩展比例（相对原图对应边长的百分比，0–100）。 */
    topPct: number;
    bottomPct: number;
    leftPct: number;
    rightPct: number;
    /** 可选用户补充扩图描述。 */
    prompt?: string;
};

type OutpaintCanvasLayout = {
    sourceWidth: number;
    sourceHeight: number;
    canvasWidth: number;
    canvasHeight: number;
    offsetX: number;
    offsetY: number;
    targetAspectRatio: string;
    hasExpansion: boolean;
};

export const OUTPAINT_ASPECT_PRESETS: readonly {
    id: OutpaintAspectPreset;
    label: string;
    ratio?: number;
}[] = [
    { id: "free", label: "自定义" },
    { id: "16:9", label: "16:9", ratio: 16 / 9 },
    { id: "9:16", label: "9:16", ratio: 9 / 16 },
    { id: "4:3", label: "4:3", ratio: 4 / 3 },
    { id: "3:4", label: "3:4", ratio: 3 / 4 },
    { id: "1:1", label: "1:1", ratio: 1 },
    { id: "21:9", label: "21:9", ratio: 21 / 9 },
] as const;

const MAX_OUTPAINT_EDGE_PX = 2048;

function clampPct(value: number): number {
    if (!Number.isFinite(value)) return 0;
    return Math.max(0, Math.min(100, Math.round(value)));
}

/** 根据目标画幅预设自动反推均匀对称的四向扩展百分比（只扩不裁）。 */
export function computePresetExpansionPcts(
    sourceWidth: number,
    sourceHeight: number,
    preset: OutpaintAspectPreset,
): Pick<CanvasImageOutpaintParams, "topPct" | "bottomPct" | "leftPct" | "rightPct"> {
    if (preset === "free" || sourceWidth <= 0 || sourceHeight <= 0) {
        return { topPct: 0, bottomPct: 0, leftPct: 20, rightPct: 20 };
    }
    const targetRatio = OUTPAINT_ASPECT_PRESETS.find((item) => item.id === preset)?.ratio;
    if (!targetRatio) return { topPct: 0, bottomPct: 0, leftPct: 0, rightPct: 0 };
    const currentRatio = sourceWidth / sourceHeight;
    if (Math.abs(currentRatio - targetRatio) < 0.01) {
        return { topPct: 10, bottomPct: 10, leftPct: 10, rightPct: 10 };
    }
    if (targetRatio > currentRatio) {
        // 目标更宽：左右对称扩展
        const targetW = sourceHeight * targetRatio;
        const eachSidePct = clampPct(((targetW - sourceWidth) / 2 / sourceWidth) * 100);
        return { topPct: 0, bottomPct: 0, leftPct: eachSidePct, rightPct: eachSidePct };
    }
    // 目标更高：上下对称扩展
    const targetH = sourceWidth / targetRatio;
    const eachSidePct = clampPct(((targetH - sourceHeight) / 2 / sourceHeight) * 100);
    return { topPct: eachSidePct, bottomPct: eachSidePct, leftPct: 0, rightPct: 0 };
}

function closestStandardAspectLabel(width: number, height: number): string {
    const ratio = width / Math.max(1, height);
    const candidates: Array<{ label: string; value: number }> = [
        { label: "21:9", value: 21 / 9 },
        { label: "16:9", value: 16 / 9 },
        { label: "4:3", value: 4 / 3 },
        { label: "1:1", value: 1 },
        { label: "3:4", value: 3 / 4 },
        { label: "9:16", value: 9 / 16 },
    ];
    let best = candidates[0]!;
    for (const item of candidates) {
        if (Math.abs(item.value - ratio) < Math.abs(best.value - ratio)) best = item;
    }
    return best.label;
}

/** 计算扩图后的规范像素画布尺寸与原图落点矩形（受最大边长 2048px 保护）。 */
export function computeOutpaintLayout(
    rawSourceWidth: number,
    rawSourceHeight: number,
    params: CanvasImageOutpaintParams,
): OutpaintCanvasLayout {
    const srcW = Math.max(1, Math.round(Number.isFinite(rawSourceWidth) && rawSourceWidth > 0 ? rawSourceWidth : 1024));
    const srcH = Math.max(1, Math.round(Number.isFinite(rawSourceHeight) && rawSourceHeight > 0 ? rawSourceHeight : 1024));
    const topPx = Math.round((srcH * clampPct(params.topPct)) / 100);
    const bottomPx = Math.round((srcH * clampPct(params.bottomPct)) / 100);
    const leftPx = Math.round((srcW * clampPct(params.leftPct)) / 100);
    const rightPx = Math.round((srcW * clampPct(params.rightPct)) / 100);

    const rawCanvasW = srcW + leftPx + rightPx;
    const rawCanvasH = srcH + topPx + bottomPx;
    const scale = Math.min(1, MAX_OUTPAINT_EDGE_PX / Math.max(rawCanvasW, rawCanvasH));

    const canvasWidth = Math.max(1, Math.round(rawCanvasW * scale));
    const canvasHeight = Math.max(1, Math.round(rawCanvasH * scale));
    const sourceWidth = Math.max(1, Math.round(srcW * scale));
    const sourceHeight = Math.max(1, Math.round(srcH * scale));
    const offsetX = Math.max(0, Math.round(leftPx * scale));
    const offsetY = Math.max(0, Math.round(topPx * scale));

    return {
        sourceWidth,
        sourceHeight,
        canvasWidth,
        canvasHeight,
        offsetX,
        offsetY,
        targetAspectRatio: params.preset !== "free" ? params.preset : closestStandardAspectLabel(canvasWidth, canvasHeight),
        hasExpansion: topPx > 0 || bottomPx > 0 || leftPx > 0 || rightPx > 0,
    };
}

/** 生成规范化智能扩图提示词。 */
export function buildOutpaintPrompt(params: CanvasImageOutpaintParams): string {
    const directions: string[] = [];
    if (params.topPct > 0) directions.push("上方");
    if (params.bottomPct > 0) directions.push("下方");
    if (params.leftPct > 0) directions.push("左侧");
    if (params.rightPct > 0) directions.push("右侧");
    const directionText = directions.length ? directions.join("、") : "四周";
    const extra = (params.prompt || "").trim();
    return [
        `请基于参考图进行无痕智能扩图，严格保持原图中心区域的主体、构图、透视、光照与色彩完全不变，仅自然延展${directionText}的透明留白区域，补全连续的背景环境与合理细节，禁止裁切原图或产生拼接边界。`,
        extra ? `补充延展要求：${extra}` : "",
    ]
        .filter(Boolean)
        .join("\n");
}

/** 一键独立去背景规范提示词（与图层分解透明前景契约保持同源口径）。 */
export function buildRemoveBackgroundPrompt(): string {
    return "移除图片背景，完整保留画面主体轮廓、细节与自然边缘，输出真实透明背景（alpha=0）的 PNG，保持原图构图、位置与比例不变，不要裁切、不要居中重排、不要用棋盘格或纯色背景冒充透明。";
}
