import type { TierForm } from "@/app/(admin)/admin/models/model-editor-types";
import type { ImageParameter } from "@/lib/image-parameters";

export type PriceSelectorProblem = { row: number; message: string };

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

function validateSelectorKeys(
    capability: string,
    capabilityConfig: Record<string, unknown> | null,
    selector: Record<string, string>,
    row: number,
    issues: PriceSelectorProblem[],
) {
    const keys = Object.keys(selector);
    if (capability === "text" || capability === "audio") {
        if (keys.length) issues.push({ row, message: `价格档 ${row + 1}：${capability} 模型不应配置规格条件` });
        return;
    }
    if (capability === "video") {
        const video = (capabilityConfig?.video || {}) as Record<string, any>;
        const ratios = asStringList(video.ratios);
        const resolutions = asStringList(video.resolutions);
        if (selector.size && ratios.length && !ratios.includes(selector.size)) {
            issues.push({ row, message: `价格档 ${row + 1}：画幅 ${selector.size} 不在当前视频能力中` });
        }
        const vq = selector.vquality;
        if (vq && resolutions.length && !resolutions.includes(normalizeResolution(vq))) {
            issues.push({ row, message: `价格档 ${row + 1}：分辨率 ${vq} 不在当前视频能力中` });
        }
        const ops = asStringList(video.operations);
        if (selector.operation && ops.length && !ops.includes(selector.operation)) {
            issues.push({ row, message: `价格档 ${row + 1}：生成方式 ${selector.operation} 不在当前视频能力中` });
        }
        return;
    }
    if (capability === "image") {
        const image = (capabilityConfig?.image || {}) as Record<string, any>;
        const pricingFields = ((image.parameters || []) as ImageParameter[]).filter((field) => field.enabled !== false && field.pricing);
        if (pricingFields.length) {
            for (const [key, value] of Object.entries(selector)) {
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

function asStringList(value: unknown): string[] {
    return Array.isArray(value) ? value.map((item) => String(item).trim()).filter(Boolean) : [];
}

function normalizeResolution(value: string) {
    const text = value.trim();
    if (/^\d+p$/i.test(text)) return text.toLowerCase();
    return text;
}

/** 保存前价档闸门（与后端 validatePriceTierSelectorOverlap / 能力校验对齐）。 */
export function priceSelectorProblems(input: {
    capability: string;
    capabilityConfig: Record<string, unknown> | null;
    tiers: TierForm[];
}): PriceSelectorProblem[] {
    const issues: PriceSelectorProblem[] = [];
    const selectors = specificSelectors(input.tiers || []);
    selectors.forEach((selector, index) => validateSelectorKeys(input.capability, input.capabilityConfig, selector, index, issues));
    for (let index = 0; index < selectors.length; index += 1) {
        const current = selectors[index];
        for (let previous = 0; previous < index; previous += 1) {
            const other = selectors[previous];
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