/** 图片能力纯类型底座（0 逻辑、0 shared/lib 依赖），用于彻底消除图片能力与参数模块的静态类型环。 */

export type ImageResolutionTier = string;

export type ImageResolutionOption = {
    size: string;
    tier: ImageResolutionTier;
    ratio: string;
    width: number;
    height: number;
};

export type ImageParameterValue = string | number | boolean;

export type ImageParameter = {
    name: string;
    label: string;
    type: "string" | "number" | "integer" | "boolean";
    description?: string;
    values?: ImageParameterValue[];
    min?: number;
    max?: number;
    step?: number;
    maxLength?: number;
    default?: ImageParameterValue;
    required?: boolean;
    pricing?: boolean;
    binding?: string;
    encoding?: "pixels" | "ratio";
    models?: string[];
    enabled?: boolean;
};

export type ImageSizeParameter = "none" | "size" | "aspect_ratio";
export type ImageResponseFormat = "auto" | "b64_json" | "url";

/** 图片能力合同（与 capabilityConfig.image / 服务端 ImageCapabilityConfig 同形）。 */
export type ImageCapabilityConfig = {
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
