import type { AdminImageCapabilityConfig } from "@/shared/lib/admin-image-capability";
import type { ImageParameter } from "@/shared/lib/image-parameters";

const defaultReferences: AdminImageCapabilityConfig["references"] = {
    promptMaxChars: 32000,
    maxImages: 16,
    maxImageBytes: 30 * 1024 * 1024,
    maskSupported: true,
};

export function imageCapabilityFromRecord(root: Record<string, unknown>): AdminImageCapabilityConfig | null {
    const image = root.image;
    if (!image || typeof image !== "object" || Array.isArray(image)) return null;
    const row = image as Partial<AdminImageCapabilityConfig>;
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

export function mergeImageCapabilityIntoRecord(root: Record<string, unknown>, image: AdminImageCapabilityConfig): Record<string, unknown> {
    return { ...root, image };
}