import { validateImageLayerRegion } from "./image-layer-strategy";
import type { CanvasNodeData } from "@/shared/types/canvas";
import type {
    MediaRecipe,
    MediaRecipeAIStep as RecipeAIStep,
    MediaRecipePixelRect as PixelRect,
    MediaRecipePixelSize as PixelSize,
    MediaRecipeRegion,
    MediaRecipeSource,
    MediaRecipeStep,
} from "@/shared/types/media-recipe";

export type { MediaRecipe, MediaRecipeSource };

type RecipeIssueCode =
    | "missing-source"
    | "duplicate-step"
    | "invalid-crop"
    | "invalid-rotation"
    | "invalid-region"
    | "invalid-frame"
    | "invalid-composite"
    | "missing-ai-output";

type RecipeIssue = { code: RecipeIssueCode; stepId?: string; message: string };

function positiveDimension(value: unknown): value is number {
    return typeof value === "number" && Number.isSafeInteger(value) && value > 0;
}

function isPixelRect(value: PixelRect): boolean {
    return (
        typeof value === "object" &&
        Boolean(value) &&
        Number.isFinite(value.x) &&
        Number.isFinite(value.y) &&
        positiveDimension(value.width) &&
        positiveDimension(value.height)
    );
}

function hasStableSource(source: MediaRecipeSource | undefined): boolean {
    return Boolean(source && (source.resourceId?.trim() || source.localKey?.trim() || source.versionId?.trim()));
}

/** 区域坐标（0–1000 相对坐标或已明确单位换算后）落到原件像素：左上向下取整，右下向上取整且不含右边界。 */
export function imageRegionToPixelRect(region: MediaRecipeRegion, size: PixelSize): PixelRect {
    const validated = validateImageLayerRegion(region);
    if (!positiveDimension(size.width) || !positiveDimension(size.height)) throw new Error("原件尺寸无效，无法换算提取区域");
    const [left, top, right, bottom] = validated.bbox;
    const x = Math.max(0, Math.min(size.width, Math.floor((left * size.width) / 1000)));
    const y = Math.max(0, Math.min(size.height, Math.floor((top * size.height) / 1000)));
    const x2 = Math.max(0, Math.min(size.width, Math.ceil((right * size.width) / 1000)));
    const y2 = Math.max(0, Math.min(size.height, Math.ceil((bottom * size.height) / 1000)));
    if (x2 <= x || y2 <= y) throw new Error("提取区域换算后为空，请重新框选");
    return { x, y, width: x2 - x, height: y2 - y };
}

/** 顺时针旋转后的像素矩形与画布尺寸；坐标在旋转后的坐标系中。 */
export function rotatePixelGeometry(size: PixelSize, rect: PixelRect, quarterTurns: 1 | 2 | 3): { size: PixelSize; rect: PixelRect } {
    if (!positiveDimension(size.width) || !positiveDimension(size.height) || !isPixelRect(rect)) throw new Error("旋转或裁剪几何无效");
    if (quarterTurns === 1) {
        return { size: { width: size.height, height: size.width }, rect: { x: size.height - (rect.y + rect.height), y: rect.x, width: rect.height, height: rect.width } };
    }
    if (quarterTurns === 2) {
        return { size, rect: { x: size.width - (rect.x + rect.width), y: size.height - (rect.y + rect.height), width: rect.width, height: rect.height } };
    }
    return { size: { width: size.height, height: size.width }, rect: { x: rect.y, y: size.width - (rect.x + rect.width), width: rect.height, height: rect.width } };
}

/** 校验配方结构与已知尺寸下的边界；仅记录规则，不执行像素操作。 */
export function validateMediaRecipe(recipe: MediaRecipe): RecipeIssue[] {
    const issues: RecipeIssue[] = [];
    if (!recipe || !hasStableSource(recipe.source)) {
        issues.push({ code: "missing-source", message: "媒体配方缺少可复用的原件身份" });
    }
    if (!recipe) return issues;
    const ids = new Set<string>();
    for (const step of recipe.steps || []) {
        if (!step?.id || ids.has(step.id)) {
            issues.push({ code: "duplicate-step", ...(step?.id ? { stepId: step.id } : {}), message: "配方步骤标识缺失或重复" });
            continue;
        }
        ids.add(step.id);
        if (step.kind === "crop" && !isPixelRect(step.rect)) {
            issues.push({ code: "invalid-crop", stepId: step.id, message: "裁剪区域无效" });
        }
        if (step.kind === "rotate" && ![1, 2, 3].includes(step.quarterTurns)) {
            issues.push({ code: "invalid-rotation", stepId: step.id, message: "旋转角度仅支持 90、180、270 度" });
        }
        if (step.kind === "region") {
            try {
                validateImageLayerRegion(step.region);
            } catch (error) {
                issues.push({ code: "invalid-region", stepId: step.id, message: error instanceof Error ? error.message : "提取区域无效" });
            }
        }
        if (step.kind === "frame") {
            if (!Number.isFinite(step.timeMs) || step.timeMs < 0 || (recipe.source.durationMs !== undefined && step.timeMs > recipe.source.durationMs)) {
                issues.push({ code: "invalid-frame", stepId: step.id, message: "截帧时间超出视频时长范围" });
            }
        }
        if (step.kind === "composite") {
            const layers = Array.isArray(step.layers) ? step.layers : [];
            if (!positiveDimension(step.size.width) || !positiveDimension(step.size.height) || !layers.length || layers.some((layer) => !hasStableSource(layer.source))) {
                issues.push({ code: "invalid-composite", stepId: step.id, message: "合成参数或输入原件无效" });
            }
        }
        if (step.kind === "ai" && !hasStableSource(step.output)) {
            issues.push({ code: "missing-ai-output", stepId: step.id, message: "AI 编辑步骤缺少已保存的结果资源" });
        }
    }
    return issues;
}

/** 只能从原件或最近一个已保存的 AI 产物开始重放连续的本地步骤；绝不再次调用模型。 */
export function localReplayPlan(recipe: MediaRecipe): { source: MediaRecipeSource; steps: MediaRecipeStep[] } {
    if (validateMediaRecipe(recipe).length) throw new Error("媒体配方无效，无法重放");
    let lastAiIndex = -1;
    for (let index = 0; index < recipe.steps.length; index++) {
        if (recipe.steps[index].kind === "ai") lastAiIndex = index;
    }
    if (lastAiIndex < 0) return { source: recipe.source, steps: [...recipe.steps] };
    const ai = recipe.steps[lastAiIndex] as RecipeAIStep;
    if (!hasStableSource(ai.output)) throw new Error("AI 产物未保存，无法继续本地编辑；请先恢复产物");
    return { source: ai.output, steps: recipe.steps.slice(lastAiIndex + 1) as MediaRecipeStep[] };
}

/** 重调指定步骤的本地参数：替换该步，丢弃依赖其几何坐标的下游步骤，避免沿用失效坐标。 */
export function readjustLocalRecipeStep(recipe: MediaRecipe, stepId: string, next: MediaRecipeStep): { recipe: MediaRecipe; droppedStepIds: string[] } {
    if (next.id !== stepId) throw new Error("重调步骤必须保持原标识");
    const index = recipe.steps.findIndex((step) => step.id === stepId);
    if (index < 0) throw new Error("找不到要重调的配方步骤");
    if (recipe.steps[index].kind === "ai") throw new Error("AI 编辑步骤不能通过本地配方重放，请另行确认生成");
    if (next.kind === "ai") throw new Error("本地步骤不能用 AI 步骤替换");
    const droppedStepIds = recipe.steps.slice(index + 1).map((step) => step.id);
    const updated: MediaRecipe = { ...recipe, steps: [...recipe.steps.slice(0, index), next] };
    const issues = validateMediaRecipe(updated);
    if (issues.length) throw new Error(issues[0].message);
    return { recipe: updated, droppedStepIds };
}

/** 将当前步骤逐步应用到原件尺寸（只支持尺寸可推导的裁剪与旋转）。 */
export function resolveLocalGeometry(source: MediaRecipeSource, steps: readonly MediaRecipeStep[]): PixelSize | undefined {
    let size: PixelSize | undefined = positiveDimension(source.width) && positiveDimension(source.height) ? { width: source.width, height: source.height } : undefined;
    for (const step of steps) {
        if (step.kind === "rotate") {
            if (!size) continue;
            const geometry = rotatePixelGeometry(size, { x: 0, y: 0, width: size.width, height: size.height }, step.quarterTurns);
            size = geometry.size;
            continue;
        }
        if (step.kind === "crop") {
            if (!size || !isPixelRect(step.rect) || step.rect.x < 0 || step.rect.y < 0 || step.rect.x + step.rect.width > size.width || step.rect.y + step.rect.height > size.height) {
                size = undefined;
                continue;
            }
            size = { width: step.rect.width, height: step.rect.height };
            continue;
        }
        if (step.kind === "composite") {
            size = positiveDimension(step.size.width) && positiveDimension(step.size.height) ? { ...step.size } : undefined;
            continue;
        }
        if (step.kind === "ai") {
            size = positiveDimension(step.output.width) && positiveDimension(step.output.height) ? { width: step.output.width, height: step.output.height } : undefined;
        }
    }
    return size;
}

/** 从画布节点投影不可变原件身份：优先稳定资源键/版本 ID，本地上传使用节点级稳定本地键。 */
export function mediaRecipeSourceFromNode(node: CanvasNodeData, kind: "image" | "video" | "audio" = node.type === "video" ? "video" : node.type === "audio" ? "audio" : "image"): MediaRecipeSource {
    const metadata = node.metadata;
    const storageKey = metadata?.storageKey?.trim() || "";
    const content = metadata?.content?.trim() || "";
    const resourceId = storageKey.startsWith("resource:") ? storageKey : !storageKey && content && !content.startsWith("data:") && !content.startsWith("blob:") ? content : undefined;
    const localKey = !resourceId ? storageKey || `local:${node.id}` : undefined;
    return {
        kind,
        ...(resourceId ? { resourceId } : {}),
        ...(localKey ? { localKey } : {}),
        ...(metadata?.currentMediaVersionId ? { versionId: metadata.currentMediaVersionId } : {}),
        ...(metadata?.naturalWidth ? { width: metadata.naturalWidth } : {}),
        ...(metadata?.naturalHeight ? { height: metadata.naturalHeight } : {}),
        ...(metadata?.durationMs ? { durationMs: metadata.durationMs } : {}),
    };
}

/** 标准化编辑裁剪为原件像素矩形，与裁切实现同取整规则（左上向下、宽高向上）。 */
export function imageCropToPixelRect(crop: PixelRect, size: PixelSize): PixelRect {
    if (!positiveDimension(size.width) || !positiveDimension(size.height)) throw new Error("原件尺寸无效，无法换算裁剪区域");
    if (![crop.x, crop.y, crop.width, crop.height].every(Number.isFinite) || crop.width <= 0 || crop.height <= 0) throw new Error("裁剪区域无效");
    const x = Math.max(0, Math.floor(crop.x * size.width));
    const y = Math.max(0, Math.floor(crop.y * size.height));
    const width = Math.max(1, Math.min(size.width - x, Math.ceil(crop.width * size.width)));
    const height = Math.max(1, Math.min(size.height - y, Math.ceil(crop.height * size.height)));
    if (width <= 0 || height <= 0) throw new Error("裁剪区域换算后为空");
    return { x, y, width, height };
}

/** 基于原件与首个本地步骤创建派生配方；后续本地/AI 步骤追加在尾部。 */
export function createDerivedMediaRecipe(node: CanvasNodeData, step: Exclude<MediaRecipeStep, { kind: "ai" }>): MediaRecipe {
    return { id: `recipe-${node.id}`, source: mediaRecipeSourceFromNode(node), steps: [step] };
}

/** 在已有配方上追加本地或 AI 步骤；不合并/删除原件，不隐式重跑模型。 */
export function appendMediaRecipeStep(recipe: MediaRecipe, step: MediaRecipeStep): MediaRecipe {
    const issues = validateMediaRecipe({ ...recipe, steps: [...recipe.steps, step] });
    if (issues.length) throw new Error(issues[0].message);
    return { ...recipe, steps: [...recipe.steps, step] };
}

/** 本地步骤数量与收费步骤数量分开统计；本地裁取、旋转、截帧、合成不产生模型费用。 */
export function recipeCostBreakdown(recipe: MediaRecipe) {
    const localSteps = recipe.steps.filter((step) => step.kind !== "ai").length;
    const aiSteps = recipe.steps.filter((step) => step.kind === "ai").length;
    return { localSteps, aiSteps, replaysFromOriginal: recipe.steps.every((step) => step.kind !== "ai" && step.kind !== "frame") };
}
