import type { CapabilityImageSizePreset, CapabilitySpec, OptionConstraint } from "@/services/api/logical-models";

type ProjectedImageParameter = {
    name?: string;
    default?: unknown;
    enabled?: boolean;
};

type ProjectedCapabilityConfig = {
    version?: number;
    image?: {
        maxOutputs?: number;
        parameters?: ProjectedImageParameter[];
        size?: {
            parameter?: "none" | "size" | "aspect_ratio";
            values?: string[];
            default?: string;
            allowCustom?: boolean;
            presets?: CapabilityImageSizePreset[];
            defaultTier?: string;
        };
        resolution?: { supported?: boolean; values?: string[]; default?: string };
        quality?: { supported?: boolean; values?: string[]; default?: string };
    };
    video?: {
        ratios?: string[];
        resolutions?: string[];
        operations?: string[];
        defaultOperation?: string;
        defaultRatio?: string;
        defaultResolution?: string;
        duration?: {
            selection?: string;
            values?: number[];
            min?: number;
            max?: number;
            default?: number;
            step?: number;
        };
        references?: {
            maxImages?: number;
            maxVideos?: number;
            maxAudios?: number;
        };
        generateAudio?: { supported?: boolean; default?: boolean };
        watermark?: { supported?: boolean; default?: boolean };
    };
    text?: Record<string, unknown>;
};

function optionStringValues(option?: OptionConstraint) {
    return (option?.values || [])
        .map((value) => String(value ?? "").trim())
        .filter(Boolean);
}

function optionMax(option: OptionConstraint | undefined, fallback: number) {
    if (option?.max !== undefined && Number.isFinite(option.max)) return Number(option.max);
    const values = (option?.values || []).map(Number).filter(Number.isFinite);
    return values.length ? Math.max(...values) : fallback;
}

function booleanOptionSupported(option?: OptionConstraint) {
    return (option?.values || []).some((value) => value === true || value === "true" || value === 1 || value === "1");
}

/** 产品 Spec 常只有 imageSize 合并结果；imageParameters 在 capabilityProfiles（路由）里。 */
export function enrichImageCapabilitySpec(spec: CapabilitySpec, profiles?: CapabilitySpec[]): CapabilitySpec {
    if (String(spec.capability || "").toLowerCase() !== "image") return spec;
    const hasParams = Array.isArray(spec.imageParameters) && spec.imageParameters.length > 0;
    if (hasParams) return spec;
    const route = profiles?.find((item) => Array.isArray(item.imageParameters) && item.imageParameters.length);
    if (!route) return spec;
    return {
        ...spec,
        imageParameters: route.imageParameters,
        options: { ...route.options, ...spec.options },
        imageSize: spec.imageSize?.presets?.length ? spec.imageSize : route.imageSize ?? spec.imageSize,
    };
}

/** 前台逻辑模型 CapabilitySpec → IC 面板沿用的 capabilityConfig 投影（硬切读路径）。 */
export function projectCapabilityConfigFromSpec(
    spec?: CapabilitySpec | null,
    defaults?: Record<string, string | unknown> | null,
): ProjectedCapabilityConfig | null {
    if (!spec || typeof spec !== "object") return null;
    const capability = String(spec.capability || "").toLowerCase();
    const defaultsMap = defaults && typeof defaults === "object" ? defaults : {};
    const defaultOf = (key: string, fallback = "") => {
        const value = defaultsMap[key];
        if (value === undefined || value === null) return fallback;
        return String(value);
    };
    if (capability === "image") {
        const sizeValues = optionStringValues(spec.options?.size || spec.options?.aspectRatio).filter((value) => value !== "*" && value !== "auto");
        const qualityValues = optionStringValues(spec.options?.quality).filter((value) => value !== "*");
        const resolutionValues = optionStringValues(spec.options?.imageResolution).filter((value) => value !== "*");
        const allowCustom = Boolean(spec.imageSize?.allowCustom) || optionStringValues(spec.options?.size).includes("*");
        const parameters = Array.isArray(spec.imageParameters)
            ? (spec.imageParameters as ProjectedImageParameter[]).filter((item) => item && typeof item === "object")
            : undefined;
        const sizeParameter: "none" | "size" | "aspect_ratio" =
            spec.imageSize?.parameter === "aspect_ratio" ? "aspect_ratio" : spec.imageSize?.parameter === "none" ? "none" : "size";
        const presets = (spec.imageSize?.presets || [])
            .map((preset) => ({
                tier: String(preset.tier || "1k").toLowerCase() as CapabilityImageSizePreset["tier"],
                ratio: String(preset.ratio || "").trim(),
                size: String(preset.size || "").trim(),
                width: Number(preset.width) || 0,
                height: Number(preset.height) || 0,
            }))
            .filter((preset) => preset.ratio || preset.size);
        const valuesFromPresets = [
            ...new Set(presets.map((preset) => (sizeParameter === "aspect_ratio" ? preset.ratio : preset.size)).filter(Boolean)),
        ];
        const values = sizeValues.length ? sizeValues : valuesFromPresets;
        const hasSize = sizeParameter !== "none" && (values.length || allowCustom || presets.length || spec.imageSize);
        return {
            version: spec.version || 1,
            image: {
                maxOutputs: optionMax(spec.options?.count, 1),
                parameters,
                size: hasSize
                    ? {
                          parameter: sizeParameter,
                          values: values.length ? values : presets.length ? valuesFromPresets : ["auto"],
                          default: defaultOf("size", values[0] || valuesFromPresets[0] || "auto"),
                          allowCustom,
                          presets: presets.length ? presets : undefined,
                          defaultTier: spec.imageSize?.defaultTier,
                      }
                    : undefined,
                resolution: resolutionValues.length
                    ? {
                          supported: true,
                          values: resolutionValues,
                          default: defaultOf("imageResolution", resolutionValues[0] || "auto"),
                      }
                    : { supported: false, values: [], default: "auto" },
                quality: qualityValues.length
                    ? {
                          supported: true,
                          values: qualityValues,
                          default: defaultOf("quality", qualityValues[0] || "auto"),
                      }
                    : { supported: false, values: [] },
            },
        };
    }
    if (capability === "video") {
        const durationOption = spec.options?.videoSeconds || spec.options?.duration;
        const ratios = optionStringValues(spec.options?.size || spec.options?.aspectRatio);
        const resolutions = optionStringValues(spec.options?.vquality || spec.options?.resolution);
        const durationValues = (durationOption?.values || []).map(Number).filter(Number.isFinite);
        const duration =
            durationValues.length
                ? { selection: "enum", values: durationValues, default: Number(defaultOf("videoSeconds", String(durationValues[0]))) }
                : durationOption?.min !== undefined && durationOption?.max !== undefined
                  ? {
                        selection: "range",
                        min: durationOption.min,
                        max: durationOption.max,
                        step: durationOption.step || 1,
                        default: Number(defaultOf("videoSeconds", String(durationOption.min))),
                    }
                  : undefined;
        return {
            version: spec.version || 1,
            video: {
                ratios,
                resolutions,
                operations: spec.operations || [],
                defaultOperation: String(spec.operations?.[0] || ""),
                defaultRatio: defaultOf("size", ratios[0] || ""),
                defaultResolution: defaultOf("vquality", resolutions[0] || ""),
                duration,
                references: {
                    maxImages: spec.inputs?.image?.max ?? 0,
                    maxVideos: spec.inputs?.video?.max ?? 0,
                    maxAudios: spec.inputs?.audio?.max ?? 0,
                },
                generateAudio: {
                    supported: booleanOptionSupported(spec.options?.videoGenerateAudio),
                    default: defaultOf("videoGenerateAudio", "true") === "true",
                },
                watermark: {
                    supported: booleanOptionSupported(spec.options?.videoWatermark),
                    default: defaultOf("videoWatermark", "false") === "true",
                },
            },
        };
    }
    if (capability === "text") {
        return {
            version: spec.version || 1,
            text: {
                maxImages: spec.inputs?.image?.max ?? 0,
                maxVideos: spec.inputs?.video?.max ?? 0,
            },
        };
    }
    return { version: spec.version || 1 };
}
