import type { ImageCapabilityConfig, ImageParameter, ImageResponseFormat } from "@/shared/types/image-capability";
import { emptyAdminImageCapability } from "@/shared/lib/image-capability-defaults";

const defaultReferences: ImageCapabilityConfig["references"] = {
    promptMaxChars: 32000,
    maxImages: 16,
    maxImageBytes: 30 * 1024 * 1024,
    maskSupported: true,
};

export function imageCapabilityFromRecord(root: Record<string, unknown>): ImageCapabilityConfig | null {
    const image = root.image;
    if (!image || typeof image !== "object" || Array.isArray(image)) return null;
    const row = image as Partial<ImageCapabilityConfig>;
    return {
        parameters: Array.isArray(row.parameters) ? (row.parameters as ImageParameter[]) : undefined,
        references: { ...defaultReferences, ...(row.references || {}) },
        size: {
            parameter: row.size?.parameter ?? "size",
            values: row.size?.values ?? [],
            default: row.size?.default ?? "auto",
            allowCustom: Boolean(row.size?.allowCustom),
            presets: row.size?.presets,
            defaultTier: row.size?.defaultTier,
            defaultRatio: row.size?.defaultRatio,
        },
        resolution: {
            supported: Boolean(row.resolution?.supported),
            values: row.resolution?.values ?? [],
            default: row.resolution?.default ?? "auto",
        },
        quality: {
            supported: row.quality?.supported !== false,
            values: row.quality?.values ?? [],
            default: row.quality?.default ?? "auto",
        },
        resolutionUsesQuality: row.resolutionUsesQuality,
        transparentBackground: {
            supported: Boolean(row.transparentBackground?.supported),
            default: Boolean(row.transparentBackground?.default),
        },
        responseFormat: {
            supported: Boolean(row.responseFormat?.supported),
            default: row.responseFormat?.default,
        },
        outputFormat: { supported: Boolean(row.outputFormat?.supported) },
        maxOutputs: Number(row.maxOutputs) > 0 ? Number(row.maxOutputs) : 1,
    };
}

export function mergeImageCapabilityIntoRecord(root: Record<string, unknown>, image: ImageCapabilityConfig): Record<string, unknown> {
    return { ...root, image };
}

/** 读取图片能力合同中的 responseFormat 默认值；合同为 { supported, default } 对象而非字符串。 */
export function imageResponseFormatDefault(root: Record<string, unknown>): ImageResponseFormat {
    return imageCapabilityFromRecord(root)?.responseFormat.default || "auto";
}

/** 写入 responseFormat 对象合同：选择具体格式时启用支持，选择 auto 时保留原 supported 状态。 */
export function patchImageResponseFormat(root: Record<string, unknown>, next: ImageResponseFormat): Record<string, unknown> {
    const stored = imageCapabilityFromRecord(root) ?? emptyAdminImageCapability();
    return mergeImageCapabilityIntoRecord(root, {
        ...stored,
        responseFormat: {
            supported: next === "auto" ? stored.responseFormat.supported : true,
            default: next,
        },
    });
}
