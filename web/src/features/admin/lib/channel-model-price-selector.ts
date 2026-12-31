import type { TierForm } from "@/features/admin/types/admin-model-editor";
import { fpsBandForFps, isVideoFpsBand } from "@/shared/lib/video-fps";
import type { ImageParameter } from "@/shared/types/image-capability";

type PriceSelectorProblem = { row: number; message: string };

const VIDEO_ALLOWED_SELECTOR_KEYS = new Set(["vquality", "size", "operation", "videoGenerateAudio", "videoSeconds", "imageCount", "fpsBand"]);

function tierSelectorRecord(tier: TierForm): Record<string, string> {
    const out: Record<string, string> = {};
    for (const [key, value] of Object.entries(tier.selector || {})) {
        const text = String(value ?? "").trim();
        if (!text || text === "*") continue;
        out[key] = text;
    }
    return out;
}

function specificSelectors(tiers: TierForm[]) {
    return tiers.map((tier) => tierSelectorRecord(tier));
}

function reachableFpsBands(processing: Record<string, unknown> | null): Set<string> | null {
    if (!processing || processing.fpsPolicy !== "user_select") return null;
    const rawOptions = Array.isArray(processing.fpsOptions) ? processing.fpsOptions : [];
    const options = rawOptions.map(Number).filter((num) => Number.isFinite(num) && num > 0);
    if (!options.length) return null;
    return new Set(options.map(fpsBandForFps));
}

function validateSelectorKeys(
    capability: string,
    capabilityConfig: Record<string, unknown> | null,
    selector: Record<string, string>,
    row: number,
    issues: PriceSelectorProblem[],
) {
    const keys = Object.keys(selector);
    if (capability === "text") {
        if (keys.length) issues.push({ row, message: `价格档 ${row + 1}：text 模型不应配置规格条件` });
        return;
    }
    if (capability === "audio") {
        for (const [key, value] of Object.entries(selector)) {
            if (key !== "operation") {
                issues.push({ row, message: `价格档 ${row + 1}：条件键 ${key} 不受音频能力支持（仅允许 operation）` });
            } else if (!["text_to_speech", "voice_design", "voice_clone"].includes(value)) {
                issues.push({ row, message: `价格档 ${row + 1}：音频 operation 仅支持 text_to_speech、voice_design 或 voice_clone` });
            }
        }
        return;
    }
    if (capability === "video") {
        const video = (capabilityConfig?.video || {}) as Record<string, any>;
        for (const key of keys) {
            if (!VIDEO_ALLOWED_SELECTOR_KEYS.has(key)) {
                issues.push({ row, message: `价格档 ${row + 1}：条件键 ${key} 不受视频能力支持` });
            }
        }
        const fixedSpec = video.fixedScreenSpec && typeof video.fixedScreenSpec === "object" ? (video.fixedScreenSpec as Record<string, unknown>) : null;
        const fixedRatios = fixedSpec ? asStringList(fixedSpec.ratios) : [];
        const fixedResolutions = fixedSpec ? asStringList(fixedSpec.resolutions) : [];
        const declaredResolutions = asStringList(video.resolutions);
        const effectiveResolutions = fixedResolutions.length ? fixedResolutions : declaredResolutions;
        const normalizedResolutions = effectiveResolutions.map(normalizeResolution).filter(Boolean);

        const ops = asStringList(video.operations);
        if (selector.operation && ops.length && !ops.includes(selector.operation)) {
            issues.push({ row, message: `价格档 ${row + 1}：生成方式 ${selector.operation} 不在当前视频能力中` });
        }

        const modeRatios =
            selector.operation && video.modeLimits && typeof video.modeLimits === "object"
                ? asStringList((video.modeLimits as Record<string, { ratios?: unknown }>)[selector.operation]?.ratios)
                : [];
        const baseRatios = fixedRatios.length ? fixedRatios : asStringList(video.ratios);
        const effectiveRatios = modeRatios.length ? modeRatios : baseRatios;
        if (selector.size) {
            if (fixedSpec && !fixedRatios.length) {
                issues.push({ row, message: `价格档 ${row + 1}：固定画面规格模型不应配置画幅条件 ${selector.size}` });
            } else if (effectiveRatios.length && !effectiveRatios.includes(selector.size)) {
                issues.push({ row, message: `价格档 ${row + 1}：画幅 ${selector.size} 不在当前视频能力中` });
            }
        }

        const vq = selector.vquality;
        if (vq) {
            const normalizedVQ = normalizeResolution(vq);
            if (normalizedResolutions.length && !normalizedResolutions.includes(normalizedVQ)) {
                issues.push({ row, message: `价格档 ${row + 1}：分辨率 ${vq} 不在当前视频能力中` });
            }
        }

        if (selector.videoGenerateAudio && selector.videoGenerateAudio !== "true" && selector.videoGenerateAudio !== "false") {
            issues.push({ row, message: `价格档 ${row + 1}：videoGenerateAudio 仅支持 true/false` });
        }

        if (selector.fpsBand) {
            if (!isVideoFpsBand(selector.fpsBand)) {
                issues.push({ row, message: `价格档 ${row + 1}：帧率档 ${selector.fpsBand} 仅支持 le30/le60/le120` });
            } else {
                const processing = video.processing && typeof video.processing === "object" ? (video.processing as Record<string, unknown>) : null;
                const reachable = reachableFpsBands(processing);
                if (reachable && !reachable.has(selector.fpsBand)) {
                    issues.push({ row, message: `价格档 ${row + 1}：帧率档 ${selector.fpsBand} 不在当前视频可选帧率范围内` });
                }
            }
        }
        return;
    }
    if (capability === "image") {
        const image = (capabilityConfig?.image || {}) as Record<string, any>;
        const pricingFields = ((image.parameters || []) as ImageParameter[]).filter((field) => field.enabled !== false && field.pricing);
        if (pricingFields.length) {
            for (const [key, value] of Object.entries(selector)) {
                if (key === "operation") {
                    if (value !== "text_to_image" && value !== "image_to_image") {
                        issues.push({ row, message: `价格档 ${row + 1}：图片 operation 仅支持 text_to_image 或 image_to_image` });
                    }
                    continue;
                }
                const field = pricingFields.find((item) => item.name === key);
                if (!field) issues.push({ row, message: `价格档 ${row + 1}：条件 ${key} 不受当前图片参数支持` });
                else if (field.values?.length && !field.values.map(String).includes(value)) {
                    issues.push({ row, message: `价格档 ${row + 1}：条件 ${key}=${value} 不在允许取值内` });
                }
            }
            return;
        }
        const sizes = asStringList(image.size?.values);
        if (selector.size && sizes.length && !image.size?.allowCustom && !sizes.includes(selector.size)) {
            issues.push({ row, message: `价格档 ${row + 1}：尺寸 ${selector.size} 不在当前图片能力中` });
        }
        const qualities = asStringList(image.quality?.values);
        if (selector.quality && qualities.length && !qualities.includes(selector.quality)) {
            issues.push({ row, message: `价格档 ${row + 1}：质量 ${selector.quality} 不在当前图片能力中` });
        }
        const resolutions = asStringList(image.resolution?.values);
        if (selector.imageResolution && resolutions.length && !resolutions.includes(selector.imageResolution)) {
            issues.push({ row, message: `价格档 ${row + 1}：分辨率 ${selector.imageResolution} 不在当前图片能力中` });
        }
    }
}

/** 将任意未知值安全规整为非空字符串数组（供模型定价选择器、价档字段与 SKU 矩阵共用）。 */
export function asStringList(value: unknown): string[] {
    return Array.isArray(value) ? value.map((item) => String(item ?? "").trim()).filter(Boolean) : [];
}

/** 与后端 billingrules.NormalizeBillingResolution 100% 一致的分辨率归一化规则。 */
function normalizeResolution(value: string) {
    const trimmed = value.trim();
    const lower = trimmed.toLowerCase();
    if (!lower || lower === "*" || lower === "any" || lower === "auto" || lower === "default") return "";
    if (/^\d+p$/i.test(lower)) {
        const numeric = Number(lower.slice(0, -1));
        if (Number.isSafeInteger(numeric) && numeric > 0 && `${numeric}p` === lower) return lower;
        return lower;
    }
    if (/^\d+k$/i.test(lower)) {
        const numeric = Number(lower.slice(0, -1));
        if (Number.isSafeInteger(numeric) && numeric > 0 && `${numeric}k` === lower) return lower;
        return lower;
    }
    if (/^\d+$/.test(lower)) {
        const numeric = Number(lower);
        if (Number.isSafeInteger(numeric) && numeric > 0 && String(numeric) === lower) return `${numeric}p`;
    }
    return lower;
}

function normalizedSelectorForOverlap(capability: string, selector: Record<string, string>): Record<string, string> {
    if (capability !== "video" || !selector.vquality) return selector;
    return { ...selector, vquality: normalizeResolution(selector.vquality) || selector.vquality.toLowerCase() };
}

/** 保存前价档闸门（与后端 validatePriceTierSelectorOverlap / 能力校验对齐）。 */
function priceSelectorProblems(input: {
    capability: string;
    capabilityConfig: Record<string, unknown> | null;
    tiers: TierForm[];
}): PriceSelectorProblem[] {
    const issues: PriceSelectorProblem[] = [];
    const selectors = specificSelectors(input.tiers || []);
    selectors.forEach((selector, index) => validateSelectorKeys(input.capability, input.capabilityConfig, selector, index, issues));
    const comparable = selectors.map((selector) => normalizedSelectorForOverlap(input.capability, selector));
    for (let index = 0; index < comparable.length; index += 1) {
        const current = comparable[index];
        for (let previous = 0; previous < index; previous += 1) {
            const other = comparable[previous];
            if (Object.keys(other).length !== Object.keys(current).length) continue;
            const overlap = Object.entries(current).every(([key, value]) => other[key] === undefined || other[key] === value);
            if (overlap) issues.push({ row: index, message: `价格档 ${previous + 1} 与 ${index + 1} 条件重复或同优先级重叠，请调整` });
        }
    }
    return issues;
}

export function priceSelectorIssueMessages(input: Parameters<typeof priceSelectorProblems>[0]): string[] {
    return priceSelectorProblems(input).map((issue) => issue.message);
}
