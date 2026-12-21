import type { ImageResolutionOption } from "@/shared/lib/image-resolution-tiers";
import type { ImageParameter } from "@/shared/lib/image-parameters";

export type ImageSizeParameter = "none" | "size" | "aspect_ratio";
export type ImageResponseFormat = "auto" | "b64_json" | "url";

/** 管理端图片能力合同（与 capabilityConfig.image / 影策 ImageCapabilityConfig 同形）。 */
export type AdminImageCapabilityConfig = {
    parameters?: ImageParameter[];
    references: {
        promptMaxChars: number;
        maxImages: number;
        maxImageBytes: number;
        maskSupported: boolean;
    };
    size: {
        parameter: ImageSizeParameter;
        values: string[];
        default: string;
        allowCustom: boolean;
        presets?: ImageResolutionOption[];
        defaultTier?: string;
        defaultRatio?: string;
    };
    resolution: { supported: boolean; values: string[]; default: string };
    quality: {
        supported: boolean;
        values: string[];
        default: string;
    };
    resolutionUsesQuality?: boolean;
    transparentBackground: { supported: boolean; default: boolean };
    responseFormat: { supported: boolean; default?: ImageResponseFormat };
    outputFormat: { supported: boolean };
    maxOutputs: number;
};