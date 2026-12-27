import { imagePresetValue, imageQualityForTier, imageResolutionUsesQuality, imageSizePresets, imageTierAvailable } from "@/shared/lib/image-size-presets";
import { catalogImageProfile } from "@/shared/lib/model-image-capability";
import type { AiConfig } from "@/shared/lib/model-config-pure";
import { CanvasNodeType, type CanvasNodeData, type CanvasNodeMetadata } from "@/shared/types/canvas";
import { nineGridToolRatio } from "@/features/canvas/lib/canvas-prompt-tokens";

function positive(value?: number): value is number {
    return value !== undefined && Number.isFinite(value) && value > 0;
}

function generationPrompt(metadata: CanvasNodeMetadata | undefined) {
    return metadata?.generationSpec?.prompt ?? metadata?.composerContent ?? metadata?.prompt ?? "";
}

function ratioFromText(value: string) {
    const match = value.trim().match(/^(\d+(?:\.\d+)?)\s*[:：]\s*(\d+(?:\.\d+)?)$/);
    if (!match) return undefined;
    const width = Number(match[1]);
    const height = Number(match[2]);
    return positive(width) && positive(height) ? width / height : undefined;
}

/** 输入必须按生成引用顺序排列；有自然尺寸时，缩放节点不影响图生图比例。 */
export function referenceRatio(node: CanvasNodeData, inputs: readonly CanvasNodeData[]) {
    if (node.type !== CanvasNodeType.Image && node.type !== CanvasNodeType.Config) return;
    if (node.metadata?.imageSizeSource === "user") return;
    if (!node.metadata?.imageSizeSource && node.metadata?.size && node.metadata.size !== "auto") return;
    for (const item of inputs) {
        if (item.id === node.id || item.type !== CanvasNodeType.Image || !(item.metadata?.storageKey || item.metadata?.content)) continue;
        const { naturalWidth, naturalHeight } = item.metadata;
        const sourceRatio = positive(naturalWidth) && positive(naturalHeight)
            ? naturalWidth / naturalHeight
            : positive(item.width) && positive(item.height)
              ? item.width / item.height
              : undefined;
        if (!sourceRatio) continue;
        // nine_grid 工具令牌声明了输出比例时覆盖参考图比例；original 不覆盖。
        const toolRatio = ratioFromText(nineGridToolRatio(generationPrompt(node.metadata)) || "");
        return toolRatio || sourceRatio;
    }
}

/** 只换比例，不用参考图像素覆盖已解析的分辨率/质量档。优先同向或误差在 10% 内的比例。 */
export function referenceImageSize(config: AiConfig, ratio: number) {
    const profile = catalogImageProfile(config, config.model, config.imageChannelId);
    if (!positive(ratio) || !profile || profile.size.parameter === "none") return;
    if (profile.parameters && !profile.parameters.some((field) => field.name === "size" && field.enabled !== false)) return;
    const presets = imageSizePresets(profile).filter((item) => imageTierAvailable(profile, item.tier));
    const lower = (value?: string) => (value || "").trim().toLowerCase();
    const configuredTier = profile.resolution.supported ? lower(config.imageResolution || profile.resolution.default) : "";
    const tier = (
        profile.resolution.supported
            ? presets.find((item) => item.tier.toLowerCase() === configuredTier)?.tier || presets[0]?.tier
            : imageResolutionUsesQuality(profile)
              ? presets.find((item) => imageQualityForTier(profile, item.tier) === config.quality)?.tier
              : !profile.quality.supported && presets.some((item) => item.tier === config.quality)
                ? config.quality
                : undefined
    )?.toLowerCase()
        || presets.find((item) => imagePresetValue(profile, item) === config.size)?.tier
        || profile.size.defaultTier
        || presets.find((item) => imagePresetValue(profile, item) === profile.size.default)?.tier
        || presets[0]?.tier;
    const ratios = profile.size.values.flatMap((size) => {
        const [width, height] = size.split(":").map(Number);
        return positive(width) && positive(height) ? [{ size, width, height }] : [];
    });
    const selected = presets
        .filter((item) => lower(item.tier) === lower(tier))
        .map((item) => ({ ...item, size: imagePresetValue(profile, item) }))
        .filter((item) => positive(item.width) && positive(item.height));
    const requestedSize = config.size || profile.size.default;
    const useRatio = profile.size.parameter === "size" && ratios.length > 0 && !/^\d+\s*[x×]\s*\d+$/i.test(requestedSize);
    const choices = useRatio || !selected.length ? ratios : selected;
    const target = Math.log(ratio);
    const orientation = (value: number) => Math.abs(value) <= Math.log(1.03) ? 0 : Math.sign(value);
    let nearest: { size: string; distance: number; preferred: boolean } | undefined;
    for (const { width, height, size } of choices) {
        const value = Math.log(width / height);
        const distance = Math.abs(value - target);
        if (!Number.isFinite(distance)) continue;
        const preferred = distance <= Math.log(1.1) || orientation(target) === orientation(value);
        if (!nearest || (preferred && !nearest.preferred) || (preferred === nearest.preferred && distance < nearest.distance)) nearest = { size, preferred, distance };
    }
    return nearest?.size;
}
