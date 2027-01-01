import { buildImageResolutionOptions } from "@/shared/lib/image-resolution-tiers";
import type { ImageCapabilityConfig, ImageResolutionOption, ImageResolutionTier } from "@/shared/types/image-capability";

export const IMAGE_RESOLUTIONS: ImageResolutionTier[] = ["1k", "2k", "4k"];
const SUPPORTED_IMAGE_TIERS: ImageResolutionTier[] = ["1k", "1.5k", "2k", "4k"];
const TIER_PIXEL_BUDGETS: Record<string, number> = {
    "1k": 1_048_576,
    "1.5k": 2_359_296,
    "2k": 4_194_304,
    "4k": 8_294_400,
};

function isSupportedImageTier(tier: string): tier is ImageResolutionTier {
    return tier === "1k" || tier === "1.5k" || tier === "2k" || tier === "4k";
}

export function imageResolutionTiers(profile: ImageCapabilityConfig): ImageResolutionTier[] {
    if (profile.parameters) return profile.resolution.supported ? profile.resolution.values.filter((value) => isSupportedImageTier(value.trim().toLowerCase())) : [];
    const declared = [...new Set((profile.size.presets || []).map((preset) => preset.tier).concat(profile.resolution.values, profile.quality.values))]
        .map((value) => value.trim().toLowerCase())
        .filter((tier): tier is ImageResolutionTier => isSupportedImageTier(tier));
    if (declared.length) return SUPPORTED_IMAGE_TIERS.filter((tier) => declared.includes(tier));
    return IMAGE_RESOLUTIONS;
}
export const STANDARD_IMAGE_SIZE_VALUES = ["1:1", "3:2", "2:3", "4:3", "3:4", "16:9", "21:9", "9:16", "1024x1024", "1536x1024", "1024x1536"] as const;
export const IMAGE_RATIOS = ["1:1", "16:9", "9:16", "4:3", "3:4", "3:2", "2:3", "4:5", "5:4", "21:9"];
// Administrator's initial selection; plugin constraints still bound these choices.
export const DEFAULT_IMAGE_RATIOS = ["1:1", "4:3", "3:4", "16:9", "9:16", "21:9"];

export function imageSingleSizeTier(profile: ImageCapabilityConfig): string | undefined {
    if (profile.size.defaultTier) return profile.size.defaultTier;
    const resolution = profile.parameters?.find((p) => p.name === "imageResolution");
    if (resolution?.default !== undefined && resolution.default !== "auto") return String(resolution.default);
    const preset = profile.size.presets?.find((p) => p.size === profile.size.default);
    if (preset) return preset.tier;
    const tiers = [...new Set(profile.size.presets?.map((p) => p.tier))];
    return tiers.length === 1 ? tiers[0] : undefined;
}
const standardSizes: Record<string, string[]> = {
    "1:1": ["1024x1024", "2048x2048", "2880x2880"],
    "16:9": ["1824x1024", "2752x1536", "3840x2160"],
    "9:16": ["1024x1824", "1536x2752", "2160x3840"],
    "4:3": ["1360x1024", "2304x1728", "3264x2448"],
    "3:4": ["1024x1360", "1728x2304", "2448x3264"],
    "3:2": ["1536x1024", "2496x1664", "3504x2336"],
    "2:3": ["1024x1536", "1664x2496", "2336x3504"],
    "4:5": ["1024x1280", "1792x2240", "2560x3200"],
    "5:4": ["1280x1024", "2240x1792", "3200x2560"],
    "21:9": ["2048x878", "3136x1344", "3808x1632"],
};

export function imagePresetForRatio(tier: ImageResolutionTier, input: string): ImageResolutionOption {
    const match = input.trim().match(/^(\d{1,5})\s*[:：]\s*(\d{1,5})$/);
    if (!match) throw new Error("请输入宽高比，例如 16:9");
    let w = Number(match[1]),
        h = Number(match[2]);
    if (!w || !h || Math.max(w, h) / Math.min(w, h) > 3) throw new Error("宽高比必须为正数，且不超过 3:1");
    let a = w,
        b = h;
    while (b) [a, b] = [b, a % b];
    w /= a;
    h /= a;
    const ratio =
        Object.keys(standardSizes).find((value) => {
            const [width, height] = value.split(":").map(Number);
            return width * h === height * w;
        }) || `${w}:${h}`;
    const normalizedTier = tier.trim().toLowerCase();
    const pixels = TIER_PIXEL_BUDGETS[normalizedTier];
    if (!pixels) throw new Error("分辨率仅支持 1K、1.5K、2K、4K");
    const standardIndex = IMAGE_RESOLUTIONS.indexOf(normalizedTier);
    const standard = standardIndex >= 0 ? standardSizes[ratio]?.[standardIndex] : undefined;
    let width = Math.round(Math.sqrt((pixels * w) / h) / 16) * 16;
    let height = Math.round((width * h) / w / 16) * 16;
    while (width * height > pixels || Math.max(width, height) > 3840) {
        if (width >= height) {
            width -= 16;
            height = Math.round((width * h) / w / 16) * 16;
        } else {
            height -= 16;
            width = Math.round((height * w) / h / 16) * 16;
        }
    }
    if (standard) [width, height] = standard.split("x").map(Number);
    return { tier: normalizedTier, ratio, width, height, size: `${width}x${height}` };
}

export function imageQualityForTier(profile: ImageCapabilityConfig, tier: ImageResolutionTier) {
    if (profile.parameters) return undefined;
    const aliases: Record<string, string[]> = { "1k": ["1k", "low"], "2k": ["2k", "medium"], "4k": ["4k", "high"] };
    return profile.quality.supported ? profile.quality.values.find((value) => aliases[tier]?.includes(value.toLowerCase())) : undefined;
}

export function imageResolutionUsesQuality(profile: ImageCapabilityConfig) {
    if (profile.parameters) return false;
    return Boolean(profile.resolutionUsesQuality) && !profile.resolution.supported && profile.size.parameter === "aspect_ratio" && profile.quality.supported;
}

export function imageTierAvailable(profile: ImageCapabilityConfig, tier: ImageResolutionTier) {
    // 声明值可能是大写的 1K/2K/4K，档位比较忽略大小写。
    const normalizedTier = tier.trim().toLowerCase();
    if (profile.parameters)
        return profile.resolution.supported
            ? profile.resolution.values.some((value) => value.trim().toLowerCase() === normalizedTier)
            : (profile.size.parameter === "size" && profile.size.allowCustom) || Boolean(profile.size.presets?.some((preset) => preset.tier.trim().toLowerCase() === normalizedTier));
    // 质量参数能映射档位时按上游质量裁剪；管理员尺寸预设存在时再取交集，避免默认 low/medium/high 把未启用的 1K 显示出来。
    if (profile.size.parameter !== "aspect_ratio") return profile.size.parameter !== "none";
    const configuredTiers = new Set(profile.size.presets?.map((preset) => preset.tier));
    if (imageResolutionUsesQuality(profile)) {
        if (!imageQualityForTier(profile, tier)) return false;
        return configuredTiers.size ? configuredTiers.has(tier) : true;
    }
    if (configuredTiers.size) return configuredTiers.has(tier);
    // 无质量映射且无预设时,后端 filterImageSizePresets 会返回全部预设或空;
    // 前端不应硬编码 1k 兜底,避免产生后端不认可的幻影选项。
    return false;
}

export function imageQualityForSelection(profile: ImageCapabilityConfig, tier: ImageResolutionTier) {
    if (profile.parameters) return undefined;
    if (imageResolutionUsesQuality(profile)) return imageQualityForTier(profile, tier);
    return !profile.resolution.supported && !profile.quality.supported && imageTierAvailable(profile, tier) ? tier : undefined;
}

export function imageSizePresets(profile: ImageCapabilityConfig): ImageResolutionOption[] {
    if (profile.size.parameter === "none") return [];
    if (profile.parameters && !profile.resolution.supported && (profile.parameters.some((field) => field.name === "imageResolution") || profile.size.parameter !== "size")) {
        const tier = imageSingleSizeTier(profile);
        return (profile.size.presets || []).filter((preset) => preset.tier === (tier ?? ""));
    }
    if (profile.size.presets) return profile.size.presets;
    if (profile.parameters) return [];
    const pixels = buildImageResolutionOptions(profile.size.values);
    const tiers = profile.size.parameter === "aspect_ratio" ? imageResolutionTiers(profile).filter((tier) => imageQualityForTier(profile, tier)) : [];
    const ratios = tiers.flatMap((tier) =>
        profile.size.values.flatMap((ratio) => {
            try {
                const preset = imagePresetForRatio(tier, ratio);
                return pixels.some((pixel) => pixel.ratio === preset.ratio) ? [] : [preset];
            } catch {
                return [];
            }
        }),
    );
    return [...pixels, ...ratios];
}

/**
 * 参数声明模型的尺寸选项：模型没有 size.presets 时，按 size 比例列表 × imageResolution 档位合成。
 * 只由图片工作台显式启用，画布和创作页仍逐字段渲染。
 */
export function imageDeclaredSizePresets(profile: ImageCapabilityConfig): ImageResolutionOption[] {
    if (!profile.parameters || profile.size.presets?.length || !profile.resolution.supported || profile.size.parameter !== "aspect_ratio") return [];
    const sizeField = profile.parameters.find((field) => field.name === "size" && field.enabled !== false);
    if (!sizeField?.values?.length) return [];
    const ratios = [...new Set(sizeField.values.map((value) => String(value).trim()).filter((value) => value && value.toLowerCase() !== "auto"))];
    const tiers = [...new Set(profile.resolution.values.map((value) => value.trim().toLowerCase()))].filter((tier): tier is ImageResolutionTier => isSupportedImageTier(tier));
    return tiers.flatMap((tier) =>
        ratios.flatMap((ratio) => {
            const preset = imageDeclaredPresetForRatio(tier, ratio);
            return preset ? [preset] : [];
        }),
    );
}

/** 保留声明的比例原值（9:21 不能约分成 3:7）；超过 3:1 的比例按档位像素估算换算参考。 */
function imageDeclaredPresetForRatio(tier: ImageResolutionTier, ratio: string): ImageResolutionOption | undefined {
    try {
        return { ...imagePresetForRatio(tier, ratio), ratio };
    } catch {
        const match = ratio.match(/^(\d{1,5})\s*[:：]\s*(\d{1,5})$/);
        const pixels = TIER_PIXEL_BUDGETS[tier.trim().toLowerCase()];
        if (!match || !pixels) return undefined;
        const w = Number(match[1]);
        const h = Number(match[2]);
        if (!w || !h) return undefined;
        let width = Math.max(16, Math.round(Math.sqrt((pixels * w) / h) / 16) * 16);
        let height = Math.max(16, Math.round((width * h) / w / 16) * 16);
        while ((width * height > pixels || Math.max(width, height) > 3840) && width > 16 && height > 16) {
            if (width >= height) {
                width -= 16;
                height = Math.max(16, Math.round((width * h) / w / 16) * 16);
            } else {
                height -= 16;
                width = Math.max(16, Math.round((height * w) / h / 16) * 16);
            }
        }
        return { tier, ratio, width, height, size: `${width}x${height}` };
    }
}

export function imagePresetValue(profile: ImageCapabilityConfig, preset: ImageResolutionOption) {
    if (!profile.size.presets && !profile.size.allowCustom && preset.tier === "1k" && profile.size.values.includes(preset.ratio) && !profile.size.values.includes(preset.size)) return preset.ratio;
    return profile.size.parameter === "aspect_ratio" ? preset.ratio : preset.size;
}

function imageDimensionGcd(left: number, right: number) {
    let a = Math.abs(left);
    let b = Math.abs(right);
    while (b) [a, b] = [b, a % b];
    return a < 1 ? 1 : a;
}

/** 只约分比例文本（16:9）。像素尺寸不参与，避免用面积或公约数猜预设。 */
function normalizeDeclaredImageRatio(value: string) {
    const ratio = value.trim().toLowerCase().replaceAll("×", "x");
    const cut = ratio.indexOf(":");
    if (cut < 0) return ratio;
    const width = Number(ratio.slice(0, cut).trim());
    const height = Number(ratio.slice(cut + 1).trim());
    if (!Number.isInteger(width) || !Number.isInteger(height) || width <= 0 || height <= 0) return ratio;
    const divisor = imageDimensionGcd(width, height);
    return `${width / divisor}:${height / divisor}`;
}

function declaredImageResolutionTier(value: string) {
    const tier = value.trim().toLowerCase();
    return tier === "1k" || tier === "1.5k" || tier === "2k" || tier === "4k" ? tier : "";
}

function imageResolutionTier(quality: string) {
    switch (quality.trim().toLowerCase()) {
        case "1k":
        case "low":
            return "1k";
        case "1.5k":
            return "1.5k";
        case "2k":
        case "medium":
            return "2k";
        case "4k":
        case "high":
            return "4k";
        default:
            return "";
    }
}

/** 普通 low/medium/high 不选像素档。只有声明了分辨率档，或质量值本身就是 1k/2k/4k，才当档位。 */
function imagePresetSelectionTier(profile: ImageCapabilityConfig, value: string) {
    if (profile.parameters) {
        if (profile.resolution.supported && profile.resolution.values.includes(value)) return value;
        if (!profile.resolution.supported) {
            const tier = imageSingleSizeTier(profile);
            if (tier) return tier;
        }
        return "";
    }
    const declared = declaredImageResolutionTier(value);
    if (declared) return declared;
    if (profile.resolution.supported || (profile.quality.supported && profile.resolutionUsesQuality)) return imageResolutionTier(value);
    if (profile.quality.values.some((quality) => declaredImageResolutionTier(quality))) return imageResolutionTier(value);
    return "";
}

function imagePresetDefaultTier(profile: ImageCapabilityConfig) {
    if (profile.resolution.supported) return imagePresetSelectionTier(profile, profile.resolution.default);
    return imagePresetSelectionTier(profile, profile.quality.default);
}

/** 与 generation declaredImageSizePreset 同一循环：显式档位 + 精确比例/像素。不跨档改写。 */
function declaredImageSizePreset(presets: ImageResolutionOption[] | undefined, value: string, quality: string, fallbackQuality: string) {
    const trimmed = value.trim();
    if (!trimmed || trimmed.toLowerCase() === "auto" || !presets?.length) return undefined;
    let tier = quality.trim();
    if (!tier) tier = fallbackQuality.trim();
    const ratio = trimmed.includes(":") ? normalizeDeclaredImageRatio(trimmed) : "";
    for (const preset of presets) {
        if (tier && preset.tier.trim().toLowerCase() !== tier.toLowerCase()) continue;
        if ((ratio && normalizeDeclaredImageRatio(preset.ratio) === ratio) || preset.size.trim().toLowerCase() === trimmed.toLowerCase()) return preset;
    }
    return undefined;
}

/** 按 generation imageSizeValueForDeclaredPreset 编码。质量 low 不会把 2496x1664 改成别的档。 */
export function imageSizeValueForDeclaredPreset(profile: ImageCapabilityConfig, size: string, resolution?: string) {
    let quality = (resolution || "").trim();
    if (/^(auto|any)$/i.test(quality)) quality = "";
    const preset = declaredImageSizePreset(profile.size.presets, size, quality, imagePresetDefaultTier(profile));
    if (!preset) return "";
    return profile.size.parameter === "size" ? preset.size.trim() : preset.ratio.trim();
}

export function imageSizeConfigWithPresets(profile: ImageCapabilityConfig, presets: ImageResolutionOption[]): ImageCapabilityConfig["size"] {
    const values = [...new Set(presets.map((preset) => (profile.size.parameter === "aspect_ratio" ? preset.ratio : preset.size || preset.ratio)))];
    if (profile.size.values.includes("auto")) values.unshift("auto");
    if (!values.length) values.push("auto");
    return { ...profile.size, presets, values, default: values.includes(profile.size.default) ? profile.size.default : values[0] || "auto" };
}

const DASHSCOPE_QWEN_IMAGE_PRESETS: ImageResolutionOption[] = [
    { tier: "1k", ratio: "1:1", width: 1024, height: 1024, size: "1024x1024" },
    { tier: "1k", ratio: "4:3", width: 1280, height: 960, size: "1280x960" },
    { tier: "1k", ratio: "3:4", width: 960, height: 1280, size: "960x1280" },
    { tier: "1k", ratio: "16:9", width: 1536, height: 864, size: "1536x864" },
    { tier: "1k", ratio: "9:16", width: 864, height: 1536, size: "864x1536" },
    { tier: "1k", ratio: "3:2", width: 1536, height: 1024, size: "1536x1024" },
    { tier: "1k", ratio: "2:3", width: 1024, height: 1536, size: "1024x1536" },
    { tier: "1k", ratio: "4:5", width: 1024, height: 1280, size: "1024x1280" },
    { tier: "1k", ratio: "5:4", width: 1280, height: 1024, size: "1280x1024" },
    { tier: "2k", ratio: "1:1", width: 2048, height: 2048, size: "2048x2048" },
    { tier: "2k", ratio: "4:3", width: 2304, height: 1728, size: "2304x1728" },
    { tier: "2k", ratio: "3:4", width: 1728, height: 2304, size: "1728x2304" },
    { tier: "2k", ratio: "16:9", width: 2560, height: 1440, size: "2560x1440" },
    { tier: "2k", ratio: "9:16", width: 1440, height: 2560, size: "1440x2560" },
    { tier: "2k", ratio: "3:2", width: 2496, height: 1664, size: "2496x1664" },
    { tier: "2k", ratio: "2:3", width: 1664, height: 2496, size: "1664x2496" },
    { tier: "4k", ratio: "1:1", width: 4096, height: 4096, size: "4096x4096" },
    { tier: "4k", ratio: "16:9", width: 3840, height: 2160, size: "3840x2160" },
    { tier: "4k", ratio: "9:16", width: 2160, height: 3840, size: "2160x3840" },
];

/** 按协议提供默认图片尺寸预设（原 protocol-image-presets.ts 并入，消除 4 文件类型环）。 */
export function protocolImageSizePresets(protocol?: string): ImageResolutionOption[] {
    if (protocol === "dashscope-qwen-image" || protocol === "qianwenai-maas-image") {
        return DASHSCOPE_QWEN_IMAGE_PRESETS.map((item) => ({ ...item }));
    }
    if (
        protocol === "openai-image" ||
        protocol === "agnes-image" ||
        protocol === "dashscope-wanx-image" ||
        protocol === "volcengine-ark-image" ||
        protocol === "volcengine-ark-agent-plan-image" ||
        protocol === "volcengine-jimeng-image" ||
        protocol === "recraft-image" ||
        protocol === "baidu-qianfan-image"
    ) {
        return IMAGE_RESOLUTIONS.flatMap((tier) => IMAGE_RATIOS.map((ratio) => imagePresetForRatio(tier, ratio)));
    }
    return [];
}
