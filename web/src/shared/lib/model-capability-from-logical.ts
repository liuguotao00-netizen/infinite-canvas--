import type { CapabilitySpec, OptionConstraint, PublicLogicalModel } from "@/shared/api/logical-models";
import { stringDefaultOptions } from "@/shared/api/logical-models";
import { defaultModelCapabilityConfig } from "@/shared/lib/model-capability-defaults";
import type { CatalogModelCost } from "@/shared/lib/model-config-pure";
import type { ImageCapabilityConfig, ImageResolutionOption, ImageSizeParameter } from "@/shared/types/image-capability";
import type { CatalogVideoCapability } from "@/shared/types/model-contracts";

function uniqueStrings(values: unknown[]): string[] {
    const out: string[] = [];
    const seen = new Set<string>();
    for (const raw of values) {
        const text = String(raw ?? "").trim();
        if (!text || seen.has(text)) continue;
        seen.add(text);
        out.push(text);
    }
    return out;
}

function optionRawStrings(constraint?: OptionConstraint): string[] {
    if (!Array.isArray(constraint?.values)) return [];
    return uniqueStrings(constraint.values);
}

function optionStringValues(constraint?: OptionConstraint): string[] {
    return optionRawStrings(constraint).filter((value) => value !== "*");
}

function optionNumberValues(constraint?: OptionConstraint): number[] {
    if (!Array.isArray(constraint?.values)) return [];
    const out: number[] = [];
    const seen = new Set<number>();
    for (const raw of constraint.values) {
        const num = Number(raw);
        if (!Number.isFinite(num) || num <= 0 || seen.has(num)) continue;
        seen.add(num);
        out.push(num);
    }
    return out;
}

function optionSupportsTrue(constraint?: OptionConstraint): boolean {
    if (!Array.isArray(constraint?.values)) return false;
    return constraint.values.some((value) => value === true || String(value ?? "").trim().toLowerCase() === "true");
}

function optionDefaultBool(raw: unknown, fallback: boolean): boolean {
    if (raw === true) return true;
    if (raw === false) return false;
    const text = String(raw ?? "").trim().toLowerCase();
    if (text === "true") return true;
    if (text === "false") return false;
    return fallback;
}

function matchStringOption(values: string[], candidate: string | undefined, caseInsensitive = false): string {
    const text = String(candidate || "").trim();
    if (!text) return "";
    if (!caseInsensitive) return values.includes(text) ? text : "";
    const lower = text.toLowerCase();
    return values.find((item) => item.toLowerCase() === lower) || "";
}

function pickDefaultString(values: string[], preferred: string | undefined, fallback: string | undefined, caseInsensitive = false): string {
    if (!values.length) return "";
    return matchStringOption(values, preferred, caseInsensitive) || matchStringOption(values, fallback, caseInsensitive) || values[0];
}

function projectVideoDuration(
    constraint: OptionConstraint | undefined,
    defaultSecondsRaw: string | undefined,
    fallback: CatalogVideoCapability["duration"],
): { duration?: CatalogVideoCapability["duration"]; durationSupported: boolean } {
    if (!constraint) return { duration: undefined, durationSupported: false };
    const enumValues = optionNumberValues(constraint);
    const preferred = Number(defaultSecondsRaw);
    const fallbackDefault = Number(fallback?.default);
    if (enumValues.length) {
        const defaultValue =
            (Number.isFinite(preferred) && enumValues.includes(preferred) ? preferred : undefined) ??
            (Number.isFinite(fallbackDefault) && enumValues.includes(fallbackDefault) ? fallbackDefault : undefined) ??
            enumValues[0];
        return {
            durationSupported: true,
            duration: { selection: "enum", values: enumValues, default: defaultValue },
        };
    }
    const min = Number(constraint.min);
    const max = Number(constraint.max);
    if (Number.isFinite(min) && Number.isFinite(max) && max >= min && max > 0) {
        const step = Number(constraint.step) > 0 ? Number(constraint.step) : 1;
        const valid = (value: number) => Number.isFinite(value) && value >= min && value <= max && (value - min) % step === 0;
        const defaultValue = valid(preferred) ? preferred : valid(fallbackDefault) ? fallbackDefault : min;
        return {
            durationSupported: true,
            duration: { selection: "range", min, max, step, default: defaultValue },
        };
    }
    return { duration: fallback, durationSupported: Boolean(fallback) };
}

function fpsOptionsFromBands(bands: string[]): number[] {
    const map: Record<string, number> = { le30: 30, le60: 60, le120: 120 };
    const values = bands.map((band) => map[band.toLowerCase()]).filter((num): num is number => Boolean(num));
    return Array.from(new Set(values)).sort((left, right) => left - right);
}

function projectVideoCapability(
    item: PublicLogicalModel,
    spec: CapabilitySpec | undefined,
    defaultOptions: Record<string, string>,
    fallback: CatalogVideoCapability | undefined,
): CatalogVideoCapability {
    const hasDeclaredOptions = Boolean(spec?.options && Object.keys(spec.options).length > 0);
    const hasDeclaredInputs = spec?.inputs !== undefined || hasDeclaredOptions;

    const operations = spec?.operations?.length ? uniqueStrings(spec.operations) : [...(fallback?.operations || [])];
    const defaultOperation = pickDefaultString(operations, defaultOptions.operation, fallback?.defaultOperation);

    const resolutions = spec?.options?.vquality
        ? optionStringValues(spec.options.vquality)
        : hasDeclaredOptions
          ? []
          : [...(fallback?.resolutions || [])];
    const defaultResolution = pickDefaultString(resolutions, defaultOptions.vquality, fallback?.defaultResolution, true);

    const ratios = spec?.options?.size
        ? optionStringValues(spec.options.size)
        : hasDeclaredOptions
          ? []
          : [...(fallback?.ratios || [])];
    const defaultRatio = pickDefaultString(ratios, defaultOptions.size, fallback?.defaultRatio);

    const durationProjection = spec?.options?.videoSeconds
        ? projectVideoDuration(spec.options.videoSeconds, defaultOptions.videoSeconds, fallback?.duration)
        : hasDeclaredOptions
          ? { duration: undefined, durationSupported: false }
          : { duration: fallback?.duration, durationSupported: fallback?.durationSupported ?? true };

    const generateAudio = spec?.options?.videoGenerateAudio
        ? (() => {
              const supported = optionSupportsTrue(spec.options.videoGenerateAudio);
              return { supported, default: supported ? optionDefaultBool(item.defaultOptions?.videoGenerateAudio, false) : false };
          })()
        : fallback?.generateAudio;

    const watermark = spec?.options?.videoWatermark
        ? (() => {
              const supported = optionSupportsTrue(spec.options.videoWatermark);
              return { supported, default: supported ? optionDefaultBool(item.defaultOptions?.videoWatermark, false) : false };
          })()
        : fallback?.watermark;

    const promptExtend = spec?.options?.videoPromptExtend
        ? (() => {
              const supported = optionSupportsTrue(spec.options.videoPromptExtend);
              return { supported, default: supported ? optionDefaultBool(item.defaultOptions?.videoPromptExtend, false) : false };
          })()
        : hasDeclaredOptions
          ? undefined
          : fallback?.promptExtend;

    const cameraFixed = spec?.options?.videoCameraFixed
        ? (() => {
              const supported = optionSupportsTrue(spec.options.videoCameraFixed);
              return { supported, default: supported ? optionDefaultBool(item.defaultOptions?.videoCameraFixed, false) : false };
          })()
        : hasDeclaredOptions
          ? undefined
          : fallback?.cameraFixed;

    const returnLastFrame = spec?.options?.videoReturnLastFrame
        ? (() => {
              const supported = optionSupportsTrue(spec.options.videoReturnLastFrame);
              return { supported, default: supported ? optionDefaultBool(item.defaultOptions?.videoReturnLastFrame, false) : false };
          })()
        : hasDeclaredOptions
          ? undefined
          : fallback?.returnLastFrame;

    const outputFormat = spec?.options?.videoOutputFormat
        ? (() => {
              const values = optionStringValues(spec.options.videoOutputFormat);
              const supported = values.length > 0;
              return {
                  supported,
                  values,
                  default: supported ? pickDefaultString(values, defaultOptions.videoOutputFormat, fallback?.outputFormat?.default, true) : "",
              };
          })()
        : hasDeclaredOptions
          ? undefined
          : fallback?.outputFormat;

    const references: CatalogVideoCapability["references"] = hasDeclaredInputs
        ? {
              ...fallback?.references,
              minImages: spec?.inputs?.image?.min ?? 0,
              maxImages: spec?.inputs?.image?.max ?? 0,
              maxVideos: spec?.inputs?.video?.max ?? 0,
              maxAudios: spec?.inputs?.audio?.max ?? 0,
          }
        : fallback?.references;

    const hasProcessingSignal = Boolean(spec?.options?.fpsBand) || operations.includes("enhance") || operations.includes("depth");
    const processing: CatalogVideoCapability["processing"] = hasProcessingSignal
        ? (() => {
              const isDepthOnly = operations.includes("depth") && !operations.includes("enhance");
              if (isDepthOnly) return { fpsPolicy: "keep_source", maxSourceSeconds: 600 };
              const fpsOptions = fpsOptionsFromBands(optionStringValues(spec?.options?.fpsBand));
              return fpsOptions.length
                  ? { fpsPolicy: "user_select", fpsOptions, maxSourceSeconds: 180 }
                  : { fpsPolicy: "keep_source", maxSourceSeconds: 180 };
          })()
        : undefined;

    return {
        ...fallback,
        operations,
        defaultOperation,
        resolutions,
        defaultResolution,
        ratios,
        defaultRatio,
        durationSupported: durationProjection.durationSupported,
        ...(durationProjection.duration ? { duration: durationProjection.duration } : { duration: undefined }),
        ...(generateAudio ? { generateAudio } : {}),
        ...(watermark ? { watermark } : {}),
        ...(promptExtend ? { promptExtend } : {}),
        ...(cameraFixed ? { cameraFixed } : {}),
        ...(returnLastFrame ? { returnLastFrame } : {}),
        ...(outputFormat ? { outputFormat } : {}),
        ...(references ? { references } : {}),
        ...(processing ? { processing } : {}),
        ...(item.videoDraft ? { draft: item.videoDraft } : {}),
    };
}

function projectImageCapability(
    item: PublicLogicalModel,
    spec: CapabilitySpec,
    defaultOptions: Record<string, string>,
    fallback: ImageCapabilityConfig,
): ImageCapabilityConfig {
    const hasDeclaredOptions = Boolean(spec.options && Object.keys(spec.options).length > 0);
    const hasDeclaredInputs = spec.inputs !== undefined || hasDeclaredOptions;

    const references: ImageCapabilityConfig["references"] = {
        promptMaxChars: fallback.references.promptMaxChars,
        maxImages: hasDeclaredInputs ? (spec.inputs?.image?.max ?? 0) : fallback.references.maxImages,
        maxImageBytes: fallback.references.maxImageBytes,
        maskSupported: hasDeclaredInputs ? (spec.inputs?.mask?.max ?? 0) > 0 : fallback.references.maskSupported,
    };

    const rawSizeValues = optionRawStrings(spec.options?.size);
    const concreteSizeValues = rawSizeValues.filter((value) => value !== "*");
    const hasDeclaredSize = Boolean(spec.imageSize || spec.options?.size);
    const size: ImageCapabilityConfig["size"] = hasDeclaredSize
        ? (() => {
              const allowCustom = Boolean(spec.imageSize?.allowCustom || rawSizeValues.includes("*"));
              const inferredParameter: ImageSizeParameter =
                  spec.imageSize?.parameter ||
                  (concreteSizeValues.some((value) => value.includes(":")) && !concreteSizeValues.some((value) => /^\d+x\d+$/i.test(value))
                      ? "aspect_ratio"
                      : "size");
              const presets: ImageResolutionOption[] | undefined = spec.imageSize?.presets?.length
                  ? spec.imageSize.presets.map((preset) => ({
                        tier: preset.tier || "",
                        ratio: preset.ratio || "",
                        size: preset.size,
                        width: preset.width || 0,
                        height: preset.height || 0,
                    }))
                  : undefined;
              const defaultSize =
                  (defaultOptions.size && (allowCustom || concreteSizeValues.includes(defaultOptions.size)) ? defaultOptions.size : "") ||
                  pickDefaultString(concreteSizeValues, undefined, fallback.size.default) ||
                  "auto";
              return {
                  parameter: inferredParameter,
                  values: concreteSizeValues,
                  default: defaultSize,
                  allowCustom,
                  ...(presets ? { presets } : {}),
                  ...(spec.imageSize?.defaultTier ? { defaultTier: spec.imageSize.defaultTier } : {}),
              };
          })()
        : hasDeclaredOptions && !spec.imageParameters?.length
          ? { parameter: "none", values: [], default: "auto", allowCustom: false }
          : fallback.size;

    const resolutionValues = optionStringValues(spec.options?.imageResolution);
    const resolution: ImageCapabilityConfig["resolution"] = spec.options?.imageResolution
        ? {
              supported: resolutionValues.length > 0,
              values: resolutionValues,
              default: pickDefaultString(resolutionValues, defaultOptions.imageResolution, fallback.resolution.default, true) || "auto",
          }
        : hasDeclaredOptions
          ? { supported: false, values: [], default: "auto" }
          : fallback.resolution;

    const qualityValues = optionStringValues(spec.options?.quality);
    const quality: ImageCapabilityConfig["quality"] = spec.options?.quality
        ? {
              supported: qualityValues.length > 0,
              values: qualityValues,
              default: pickDefaultString(qualityValues, defaultOptions.quality, fallback.quality.default, true) || "auto",
          }
        : hasDeclaredOptions
          ? { supported: false, values: [], default: "auto" }
          : fallback.quality;

    const transparentBackground: ImageCapabilityConfig["transparentBackground"] = spec.options?.transparentBackground
        ? (() => {
              const supported = optionSupportsTrue(spec.options.transparentBackground);
              return { supported, default: supported ? optionDefaultBool(item.defaultOptions?.transparentBackground, false) : false };
          })()
        : fallback.transparentBackground;

    const maxOutputs = (() => {
        const countOpt = spec.options?.count;
        if (!countOpt) return fallback.maxOutputs;
        if (typeof countOpt.max === "number" && Number.isFinite(countOpt.max) && countOpt.max > 0) {
            return Math.floor(countOpt.max);
        }
        const nums = optionNumberValues(countOpt);
        return nums.length ? Math.max(...nums) : fallback.maxOutputs;
    })();

    return {
        ...fallback,
        ...(spec.imageParameters?.length ? { parameters: spec.imageParameters } : {}),
        references,
        size,
        resolution,
        quality,
        transparentBackground,
        maxOutputs,
    };
}

/** 将公开逻辑模型投影为 catalog modelCost（不暴露路由/渠道）。 */
export function logicalModelToCatalogCost(item: PublicLogicalModel): CatalogModelCost {
    const spec = item.capabilitySpec;
    const capability = item.capability || spec?.capability || "text";
    const defaults = defaultModelCapabilityConfig("", item.id);
    const defaultOptions = stringDefaultOptions(item.defaultOptions);
    const capabilityConfig: Record<string, unknown> = {
        version: 1,
        ...(capability === "image" && spec && defaults.image
            ? {
                  image: projectImageCapability(item, spec, defaultOptions, defaults.image),
              }
            : {}),
        ...(capability === "video" && (spec || item.videoDraft)
            ? {
                  video: projectVideoCapability(item, spec, defaultOptions, defaults.video),
              }
            : {}),
        ...(capability === "text"
            ? {
                  text: {
                      ...defaults.text,
                      references: {
                          ...defaults.text?.references,
                          ...(spec?.inputs?.image ? { maxImages: spec.inputs.image.max } : {}),
                          ...(spec?.inputs?.video ? { maxVideos: spec.inputs.video.max } : {}),
                      },
                      ...(item.supportsThinking && item.thinkingLevels?.length
                          ? { thinking: { mode: "levels", levels: item.thinkingLevels, default: item.thinkingDefault || item.thinkingLevels[0] } }
                          : {}),
                  },
              }
            : {}),
        ...(item.workflow
            ? {
                  workflow: {
                      ...(item.workflow.kind ? { kind: item.workflow.kind } : {}),
                      ...(Array.isArray(item.workflow.fields) ? { fields: item.workflow.fields } : {}),
                  },
              }
            : {}),
    };
    return {
        model: item.id,
        capability,
        protocol: item.protocol || "",
        displayName: item.name || item.code,
        channelLabel: item.name || item.code,
        logicalModelId: item.id,
        logicalCapabilitySpec: spec as Record<string, unknown> | undefined,
        billingMode: item.billingMode,
        defaultOptions,
        ...(item.referenceVideoBilling !== undefined ? { referenceVideoBilling: item.referenceVideoBilling } : {}),
        logicalPriceTiers: (item.priceTiers || []).map((tier, index) => ({
            id: `${item.id}:${index}`,
            selector: tier.selector || {},
            videoSeconds: tier.videoSeconds,
            imagePricing: tier.imagePricing,
            billingMode: tier.billingMode || "credits",
            priceCurrency: tier.priceCurrency || "credits",
            unitPriceMicrocredits: tier.unitPriceMicrocredits || 0,
            inputTokenPriceMicrocredits: tier.inputTokenPriceMicrocredits,
            outputTokenPriceMicrocredits: tier.outputTokenPriceMicrocredits,
            cachedTokenPriceMicrocredits: tier.cachedTokenPriceMicrocredits,
            cacheWriteTokenPriceMicrocredits: tier.cacheWriteTokenPriceMicrocredits,
        })),
        displayPrice: item.displayPrice,
        priceLabel: item.priceLabel,
        available: item.available,
        capabilityConfig,
    };
}
