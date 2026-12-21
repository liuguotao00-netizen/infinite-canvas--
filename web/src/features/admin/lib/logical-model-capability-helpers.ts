import { imageParameterConstraints } from "@/shared/lib/image-parameters";
import { imageSizePresets, STANDARD_IMAGE_SIZE_VALUES } from "@/shared/lib/image-size-presets";
import type { AdminChannelModelDetail } from "@/shared/api/channel-models";
import type { CapabilitySpec, OptionConstraint } from "@/shared/api/logical-models";

export type CapabilityKind = CapabilitySpec["capability"];

function compactInputs(values: Record<string, { min: number; max: number } | undefined>) {
    const next: Record<string, { min: number; max: number }> = {};
    for (const [key, value] of Object.entries(values)) {
        if (value && Number.isFinite(value.min) && Number.isFinite(value.max)) next[key] = value;
    }
    return next;
}

function compactOptions(values: Record<string, OptionConstraint | undefined>) {
    const next: Record<string, OptionConstraint> = {};
    for (const [key, value] of Object.entries(values)) {
        if (value && (value.values?.length || value.min !== undefined || value.max !== undefined)) next[key] = value;
    }
    return next;
}

function normalizeScalar(value: unknown) {
    return typeof value === "boolean" || typeof value === "number" ? value : String(value ?? "").trim();
}

function imageSizeOptionValues(values: string[], allowCustom: boolean) {
    const concreteValues = Array.from(new Set(values.map((value) => String(normalizeScalar(value)).trim()).filter((value) => value && value !== "*")));
    const result = concreteValues.length || !allowCustom ? concreteValues : [...STANDARD_IMAGE_SIZE_VALUES];
    if (allowCustom) result.push("*");
    return result;
}

export function emptyCapabilitySpec(capability: CapabilityKind): CapabilitySpec {
    return { version: 1, capability, operations: [], inputs: {}, options: {} };
}

export function capabilitySpecFromChannelModel(item?: Pick<AdminChannelModelDetail, "capability" | "capabilityConfig">): CapabilitySpec | null {
    if (!item?.capability) return null;
    const capability = item.capability as CapabilityKind;
    const config = item.capabilityConfig;
    if (capability === "text") {
        const text = config?.text as { references?: { maxImages?: number; maxVideos?: number } } | undefined;
        if (!text?.references) return null;
        return {
            version: 1,
            capability,
            inputs: compactInputs({
                image: { min: 0, max: text.references.maxImages ?? 0 },
                video: { min: 0, max: text.references.maxVideos ?? 0 },
            }),
            options: {},
        };
    }
    if (capability === "image") {
        const image = config?.image as import("@/shared/lib/admin-image-capability").AdminImageCapabilityConfig | undefined;
        if (!image) return null;
        if (image.parameters?.length)
            return {
                version: 1,
                capability,
                inputs: compactInputs({
                    image: { min: 0, max: image.references.maxImages },
                    mask: { min: 0, max: image.references.maskSupported ? 1 : 0 },
                }),
                imageParameters: image.parameters.map(({ binding: _binding, models: _models, encoding: _encoding, ...p }) => p),
                options: imageParameterConstraints(image.parameters),
                imageSize:
                    image.size.parameter === "none"
                        ? undefined
                        : {
                              parameter: image.size.parameter,
                              allowCustom: image.size.allowCustom,
                              presets: imageSizePresets(image).map((preset) => ({ tier: preset.tier, ratio: preset.ratio, size: preset.size, width: preset.width, height: preset.height })),
                              defaultTier: image.size.defaultTier,
                          },
            };
        return {
            version: 1,
            capability,
            inputs: compactInputs({
                image: { min: 0, max: image.references.maxImages },
                mask: { min: 0, max: image.references.maskSupported ? 1 : 0 },
            }),
            options: compactOptions({
                size: image.size.parameter === "none" ? undefined : { values: imageSizeOptionValues(image.size.values, image.size.allowCustom) },
                quality: image.quality.supported ? { values: image.quality.values } : undefined,
                transparentBackground: { values: image.transparentBackground.supported ? [false, true] : [false] },
                count: { min: 1, max: image.maxOutputs, step: 1 },
            }),
            imageSize:
                image.size.parameter === "none"
                    ? undefined
                    : {
                          parameter: image.size.parameter,
                          allowCustom: image.size.allowCustom,
                          presets: image.size.presets?.map((preset) => ({ tier: preset.tier, ratio: preset.ratio, size: preset.size, width: preset.width, height: preset.height })),
                      },
        };
    }
    if (capability === "video") {
        const video = config?.video as import("@/shared/lib/catalog-capability").CatalogVideoCapability | undefined;
        if (!video) return null;
        const durationSpec = video.duration || {};
        const references = video.references || {};
        const resolutions = video.resolutions || [];
        const generateAudio = video.generateAudio || {};
        const watermark = video.watermark || {};
        const duration: OptionConstraint =
            durationSpec.selection === "enum" ? { values: durationSpec.values || [] } : { min: durationSpec.min ?? 0, max: durationSpec.max ?? 0, step: durationSpec.step ?? 1 };
        return {
            version: 1,
            capability,
            operations: video.operations,
            inputs: compactInputs({
                image: { min: references.minImages ?? 0, max: references.maxImages ?? 0 },
                video: { min: 0, max: references.maxVideos ?? 0 },
                audio: { min: 0, max: references.maxAudios ?? 0 },
            }),
            options: compactOptions({
                videoSeconds: duration,
                size: { values: video.ratios },
                vquality: resolutions.length ? { values: resolutions } : undefined,
                videoGenerateAudio: { values: generateAudio.supported ? [false, true] : [false] },
                videoWatermark: { values: watermark.supported ? [false, true] : [false] },
            }),
        };
    }
    return emptyCapabilitySpec("audio");
}

export function mergeCapabilitySpecs(capability: CapabilityKind, specs: CapabilitySpec[]): CapabilitySpec {
    const matching = specs.filter((item) => item.capability === capability);
    if (!matching.length) return emptyCapabilitySpec(capability);
    const result = emptyCapabilitySpec(capability);
    result.operations = Array.from(new Set(matching.flatMap((item) => item.operations || [])));
    const inputNames = ["image", "video", "audio", "mask"] as const;
    for (const name of inputNames) {
        const constraints = matching.map((item) => item.inputs?.[name]).filter(Boolean) as Array<{ min: number; max: number }>;
        if (!constraints.length) continue;
        result.inputs![name] = {
            min: Math.min(...constraints.map((item) => item.min)),
            max: Math.max(...constraints.map((item) => item.max)),
        };
    }
    const optionNames = new Set(matching.flatMap((item) => Object.keys(item.options || {})));
    for (const name of optionNames) {
        const constraints = matching.map((item) => item.options?.[name]).filter(Boolean) as OptionConstraint[];
        if (!constraints.length) continue;
        const values = constraints.flatMap((item) => item.values || []);
        if (values.length) result.options![name] = { values: Array.from(new Set(values.map((v) => normalizeScalar(v)))) };
        else
            result.options![name] = {
                min: Math.min(...constraints.map((item) => item.min ?? 0)),
                max: Math.max(...constraints.map((item) => item.max ?? 0)),
                step: constraints[0]?.step,
            };
    }
    const imageParameters = matching.flatMap((item) => item.imageParameters || []);
    if (imageParameters.length) {
        const merged = new Map<string, (typeof imageParameters)[number]>();
        for (const parameter of imageParameters) {
            if (!parameter?.name || merged.has(parameter.name)) continue;
            merged.set(parameter.name, parameter);
        }
        result.imageParameters = [...merged.values()];
    }
    const sized = matching.map((item) => item.imageSize).filter(Boolean) as NonNullable<CapabilitySpec["imageSize"]>[];
    if (sized.length) {
        const presets = new Map<string, NonNullable<NonNullable<CapabilitySpec["imageSize"]>["presets"]>[number]>();
        for (const item of sized) {
            for (const preset of item.presets || []) {
                if (!preset?.size) continue;
                const key = `${preset.tier || ""}:${preset.ratio || ""}:${preset.size}`;
                if (!presets.has(key)) presets.set(key, preset);
            }
        }
        const first = sized[0];
        result.imageSize = {
            parameter: first.parameter,
            allowCustom: sized.some((item) => item.allowCustom === true),
            defaultTier: first.defaultTier,
            presets: [...presets.values()],
        };
    }
    return result;
}