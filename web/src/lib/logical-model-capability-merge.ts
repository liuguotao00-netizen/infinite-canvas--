import { imageParameterConstraints, imageParametersForSpec, type ImageParameter } from "@/lib/image-parameters";
import type { CapabilityImageSize, CapabilitySpec, OptionConstraint } from "@/services/api/logical-models";

export function emptyCapabilitySpec(capability: string): CapabilitySpec {
    return { version: 1, capability, operations: [], inputs: {}, options: {} };
}

function uniqueScalars(values: unknown[]) {
    const seen = new Set<string>();
    const out: unknown[] = [];
    for (const value of values) {
        const key = typeof value === "string" ? value.toLowerCase() : JSON.stringify(value);
        if (seen.has(key)) continue;
        seen.add(key);
        out.push(value);
    }
    return out;
}

function mergeImageSize(specs: CapabilitySpec[]): CapabilityImageSize | undefined {
    const parts = specs.map((item) => item.imageSize).filter((item): item is CapabilityImageSize => Boolean(item));
    if (!parts.length) return undefined;
    const parameters = [...new Set(parts.map((item) => item.parameter).filter(Boolean))];
    const presets = [...new Map(parts.flatMap((item) => item.presets || []).map((preset) => [`${preset.tier}:${preset.ratio}:${preset.size}`, preset])).values()];
    return {
        parameter: parameters.includes("aspect_ratio") ? "aspect_ratio" : parameters[0],
        allowCustom: parts.some((item) => item.allowCustom),
        defaultTier: parts.every((item) => item.defaultTier === parts[0].defaultTier) ? parts[0].defaultTier : undefined,
        presets,
    };
}

/** 影策 mergeCapabilitySpecs：从多条供应线路合并前台 CapabilitySpec。 */
export function mergeCapabilitySpecs(capability: string, specs: CapabilitySpec[]): CapabilitySpec {
    const matching = specs.filter((item) => item.capability === capability);
    if (!matching.length) return emptyCapabilitySpec(capability);
    const result = emptyCapabilitySpec(capability);
    result.operations = Array.from(new Set(matching.flatMap((item) => item.operations || [])));
    for (const spec of matching) {
        for (const [name, constraint] of Object.entries(spec.inputs || {})) {
            const current = result.inputs![name];
            result.inputs![name] = {
                min: Math.min(current?.min ?? constraint.min, constraint.min),
                max: Math.max(current?.max ?? constraint.max, constraint.max),
            };
        }
        for (const [name, constraint] of Object.entries(spec.options || {})) {
            const current = result.options![name];
            const values = uniqueScalars([...(current?.values || []), ...(constraint.values || [])]);
            result.options![name] = {
                min: current?.min !== undefined && constraint.min !== undefined ? Math.min(current.min, constraint.min) : current?.min ?? constraint.min,
                max: current?.max !== undefined && constraint.max !== undefined ? Math.max(current.max, constraint.max) : current?.max ?? constraint.max,
                step: current?.step ?? constraint.step,
                ...(values.length ? { values } : {}),
            };
        }
    }
    result.imageSize = mergeImageSize(matching);
    if (capability === "image" && matching.some((spec) => spec.imageParameters?.length)) {
        const fields = new Map<string, ImageParameter>();
        const conflicts = new Set<string>();
        for (const field of matching.flatMap((spec) => (spec.imageParameters || []) as ImageParameter[]).filter((p) => p.enabled !== false)) {
            const previous = fields.get(field.name);
            if (previous && previous.type !== field.type) {
                conflicts.add(field.name);
                continue;
            }
            fields.set(field.name, previous ? { ...previous, pricing: Boolean(previous.pricing && field.pricing) } : field);
        }
        for (const name of conflicts) {
            fields.delete(name);
            delete result.options![name];
        }
        result.imageParameters = [...fields.values()];
        result.imageParameters = imageParametersForSpec(result);
        result.options = { ...result.options, ...imageParameterConstraints(result.imageParameters as ImageParameter[]) };
    }
    return result;
}

function compactInputs(values: Record<string, { min: number; max: number } | undefined>) {
    return Object.fromEntries(Object.entries(values).filter((entry): entry is [string, { min: number; max: number }] => Boolean(entry[1] && (entry[1].max > 0 || entry[1].min > 0))));
}

function compactOptions(values: Record<string, OptionConstraint | undefined>) {
    return Object.fromEntries(Object.entries(values).filter((entry): entry is [string, OptionConstraint] => Boolean(entry[1])));
}

function asList(value: unknown): unknown[] {
    return Array.isArray(value) ? value : [];
}

/** 影策 CapabilitySpecFromModelCapabilityConfig 的前端投影：图/视/音/文。 */
export function capabilitySpecFromChannelCapabilityConfig(capability: string, config: Record<string, unknown> | null | undefined): CapabilitySpec {
    const spec = emptyCapabilitySpec(capability);
    if (capability === "audio") {
        spec.options = compactOptions({
            audioVoice: { values: ["*"] },
            audioFormat: { values: ["mp3", "wav", "opus", "aac", "flac", "pcm"] },
            audioSpeed: { min: 0.25, max: 4, step: 0.05 },
            audioInstructions: { values: ["*"] },
        });
        return spec;
    }
    if (!config) return spec;
    if (capability === "text") {
        const text = (config.text || {}) as Record<string, any>;
        spec.inputs = compactInputs({
            image: { min: 0, max: Number(text.references?.maxImages) || 0 },
            video: { min: 0, max: Number(text.references?.maxVideos) || 0 },
        });
        return spec;
    }
    if (capability === "video") {
        const video = (config.video || {}) as Record<string, any>;
        spec.operations = asList(video.operations).map(String).filter(Boolean);
        spec.inputs = compactInputs({
            image: { min: Number(video.references?.minImages) || 0, max: Number(video.references?.maxImages) || 0 },
            video: { min: 0, max: Number(video.references?.maxVideos) || 0 },
            audio: { min: 0, max: Number(video.references?.maxAudios) || 0 },
        });
        const duration: OptionConstraint | undefined =
            video.duration?.selection === "enum" || asList(video.duration?.values).length
                ? { values: asList(video.duration?.values) }
                : video.duration?.min || video.duration?.max
                  ? { min: Number(video.duration?.min) || 0, max: Number(video.duration?.max) || 0, step: Number(video.duration?.step) || 1 }
                  : undefined;
        spec.options = compactOptions({
            videoSeconds: duration,
            size: asList(video.ratios).length ? { values: asList(video.ratios) } : undefined,
            vquality: asList(video.resolutions).length ? { values: asList(video.resolutions) } : undefined,
            videoGenerateAudio: { values: video.generateAudio?.supported ? [false, true] : [false] },
            videoWatermark: { values: video.watermark?.supported ? [false, true] : [false] },
            ...(video.processing ? { fpsBand: { values: ["le30", "le60", "le120"] } } : {}),
        });
        return spec;
    }
    if (capability !== "image") return spec;
    const image = (config.image || {}) as Record<string, any>;
    const sizeValues = asList(image.size?.values);
    const qualityValues = asList(image.quality?.values);
    const resolutionValues = asList(image.resolution?.values);
    spec.inputs = compactInputs({
        image: { min: 0, max: Number(image.references?.maxImages) || 0 },
        mask: { min: 0, max: image.references?.maskSupported ? 1 : 0 },
    });
    if (sizeValues.length) spec.options!.size = { values: sizeValues };
    if (image.quality?.supported && qualityValues.length) spec.options!.quality = { values: qualityValues };
    if (image.resolution?.supported && resolutionValues.length) spec.options!.imageResolution = { values: resolutionValues };
    if (image.maxOutputs) spec.options!.count = { min: 1, max: Number(image.maxOutputs) || 1, step: 1 };
    spec.options!.transparentBackground = { values: image.transparentBackground?.supported ? [false, true] : [false] };
    if (Array.isArray(image.parameters) && image.parameters.length) {
        spec.imageParameters = image.parameters;
        spec.options = { ...spec.options, ...imageParameterConstraints(image.parameters) };
    }
    if (image.size?.presets?.length || image.size?.parameter) {
        spec.imageSize = {
            parameter: image.size.parameter || "size",
            allowCustom: Boolean(image.size.allowCustom),
            presets: image.size.presets,
            defaultTier: image.size.defaultTier,
        };
    }
    return spec;
}