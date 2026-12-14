import type { AdminImageCapabilityConfig } from "@/lib/admin-image-capability";
import { catalogVideoCapability, videoProfileForOperation, videoSecondsAllowed, type CatalogVideoCapability } from "@/lib/catalog-capability";
import { imageHostControls, imageParameterAccepts, parseImageParameters, type ImageParameter } from "@/lib/image-parameters";
import { imageSizeValueForDeclaredPreset } from "@/lib/image-size-presets";
import { catalogImageProfile, normalizeImageValue, type CatalogImageProfile } from "@/lib/model-image-capability";
import { mergedImageCapabilityConfig } from "@/lib/model-image-selection";
import { catalogModelProtocol, type AiConfig } from "@/stores/use-config-store";

export type ImageSettings = {
    size?: string;
    quality?: string;
    imageResolution?: string;
    imageParameters?: string;
    count?: string;
    transparentBackground?: string;
};

const present = (value: string | undefined): value is string => value !== undefined && value !== "";
const neutral = (value: string | undefined) => !present(value) || value === "auto";
const match = (values: string[], value: string) => values.find((item) => item.toLowerCase() === value.toLowerCase());

function parameterTypeValid(field: ImageParameter, value: unknown) {
    return imageParameterAccepts({ ...field, values: undefined, min: undefined, max: undefined, step: undefined, maxLength: undefined }, value);
}

function adaptParameter(field: ImageParameter, raw: unknown) {
    const rawText = typeof raw === "string" ? raw : undefined;
    if (raw !== undefined && !parameterTypeValid(field, raw)) return raw;
    if (imageParameterAccepts(field, raw)) return raw;
    if (rawText !== undefined && field.values?.length) {
        const equivalent = field.values.find((candidate) => typeof candidate === "string" && candidate.toLowerCase() === rawText.toLowerCase());
        if (equivalent !== undefined) return equivalent;
    }
    return field.default;
}

function preserveBoolean(supported: boolean, defaultValue: boolean, raw?: string) {
    if (present(raw) && raw !== "true" && raw !== "false") return raw;
    return supported ? raw || String(defaultValue) : "false";
}

function imageSizeForSelection(profile: CatalogImageProfile, size: string, resolution?: string) {
    const remapped = imageSizeValueForDeclaredPreset(profile, size, resolution);
    if (remapped) return remapped;
    if (profile.size.values.includes(size)) return size;
    const declaredRatio = profile.size.presets?.find((preset) => preset.size === size)?.ratio;
    const pixels = /^(\d+)x(\d+)$/i.exec(size);
    const ratioMatches = (ratio: string) => {
        if (ratio === size || ratio === declaredRatio) return true;
        const pair = /^(\d+):(\d+)$/.exec(ratio);
        return Boolean(pixels && pair && Number(pixels[1]) * Number(pair[2]) === Number(pixels[2]) * Number(pair[1]));
    };
    const ratio = profile.size.values.find((candidate) => candidate.includes(":") && ratioMatches(candidate));
    if (ratio) return ratio;
    const tier = neutral(resolution) ? profile.size.defaultTier || profile.resolution.default : resolution;
    const preset = profile.size.presets?.find((item) => ratioMatches(item.ratio) && (!tier || tier === "auto" || item.tier.toLowerCase() === tier.toLowerCase()));
    if (preset && (profile.size.allowCustom || profile.size.values.includes(preset.size))) return preset.size;
    return size;
}

/** 影策 preserveImageSettings */
export function preserveImageSettings(profile: AdminImageCapabilityConfig, value: ImageSettings, protocol?: string) {
    const defaults = normalizeImageValue(profile, {}, protocol);
    const fields = ["size", "quality", "imageResolution", "imageParameters", "count", "transparentBackground"] as const;
    const result = { ...defaults, ...Object.fromEntries(fields.filter((field) => present(value[field])).map((field) => [field, value[field]])) } as typeof defaults & ImageSettings;
    if (!profile.parameters && !profile.quality.supported && profile.resolution.supported && (protocol === "grok-image" || protocol === "agnes-image")) {
        const legacyResolution = profile.resolution.values.find((item) => item.trim().toLowerCase() === value.quality?.trim().toLowerCase());
        if (legacyResolution) {
            result.quality = defaults.quality;
            if (neutral(value.imageResolution?.trim().toLowerCase())) result.imageResolution = legacyResolution;
        }
    }
    const resolution = profile.parameters?.find((field) => field.name === "imageResolution" && field.enabled !== false);
    if (resolution) result.imageResolution = String(adaptParameter(resolution, result.imageResolution || undefined) ?? "");
    else if (!profile.parameters && profile.resolution.supported && profile.resolution.values.length)
        result.imageResolution = match(profile.resolution.values, result.imageResolution || "") || profile.resolution.default;
    result.size = imageSizeForSelection(profile, result.size, result.imageResolution);
    if (present(result.quality)) result.quality = match(profile.quality.values, result.quality) ?? result.quality;
    if (present(result.imageResolution)) result.imageResolution = match(profile.resolution.values, result.imageResolution) ?? result.imageResolution;

    let extensions: Record<string, unknown> = {};
    let malformed = false;
    if (value.imageParameters !== undefined) {
        try {
            const parsed = JSON.parse(value.imageParameters || "{}");
            if (!parsed || typeof parsed !== "object" || Array.isArray(parsed)) throw new Error();
            extensions = parsed;
            if (
                profile.parameters?.some(
                    (field) => field.enabled !== false && imageHostControls.has(field.name) && extensions[field.name] !== undefined && !parameterTypeValid(field, extensions[field.name]),
                )
            ) {
                result.imageParameters = value.imageParameters;
                malformed = true;
            }
        } catch {
            result.imageParameters = value.imageParameters;
            malformed = true;
        }
    }

    if (profile.parameters?.length) {
        const adapted: Record<string, unknown> = {};
        for (const field of profile.parameters) {
            if (field.enabled === false) continue;
            let raw: unknown = extensions[field.name];
            if (imageHostControls.has(field.name)) {
                const text = result[field.name as keyof ImageSettings];
                raw =
                    text === undefined || text === ""
                        ? undefined
                        : field.type === "boolean"
                          ? text === "true"
                              ? true
                              : text === "false"
                                ? false
                                : text
                          : field.type === "integer" || field.type === "number"
                            ? Number.isFinite(Number(text))
                                ? Number(text)
                                : text
                            : text;
            }
            const selected = adaptParameter(field, raw);
            if (selected !== undefined) adapted[field.name] = selected;
        }
        for (const name of imageHostControls) {
            const fallback = name === "count" ? "1" : name === "transparentBackground" ? "false" : "";
            result[name as Exclude<keyof ImageSettings, "imageParameters">] = adapted[name] === undefined ? fallback : String(adapted[name]);
        }
        if (!malformed) result.imageParameters = JSON.stringify(Object.fromEntries(Object.entries(adapted).filter(([name]) => !imageHostControls.has(name))));
    } else {
        const choose = (raw: string | undefined, initial: string, allowed: (v: string) => boolean) => (present(raw) && allowed(raw) ? raw : initial);
        result.size = profile.size.parameter === "none" ? "auto" : choose(result.size, profile.size.default, (v) => profile.size.allowCustom || profile.size.values.includes(v));
        result.quality = profile.quality.supported
            ? choose(result.quality, profile.quality.default, (v) => !profile.quality.values.length || profile.quality.values.includes(v))
            : !profile.resolution.supported && profile.size.presets?.some((p) => p.tier === result.quality)
              ? result.quality
              : defaults.quality;
        result.imageResolution = profile.resolution.supported ? choose(result.imageResolution, profile.resolution.default, (v) => !profile.resolution.values.length || profile.resolution.values.includes(v)) : "";
        if (/^-?\d+$/.test(result.count) && (Number(result.count) < 1 || Number(result.count) > profile.maxOutputs)) result.count = "1";
        result.transparentBackground = preserveBoolean(profile.transparentBackground.supported, profile.transparentBackground.default, result.transparentBackground);
        if (!malformed) result.imageParameters = "{}";
    }
    return result;
}

type VideoSettings = { seconds?: string; ratio?: string; resolution?: string };
export type MediaSettingIssue = { field: string; label: string; value: string; message: string; suggested?: string; extension?: boolean };

function videoDurationSupported(profile: CatalogVideoCapability) {
    return profile.durationSupported !== false && Boolean(profile.duration);
}

function omitsVideoResolution(value: string | undefined, protocol?: string) {
    return value === "auto" && (protocol === "newapi" || protocol === "openai-video" || protocol === "newapi-channel-2");
}

export function compatibleVideoResolution(profile: CatalogVideoCapability, value: string) {
    const key = (input: string) =>
        input
            .trim()
            .toLowerCase()
            .replace(/^(\d+)p$/, "$1");
    return (profile.resolutions || []).find((candidate) => key(candidate) === key(value));
}

export function preserveVideoBoolean(supported: boolean | undefined, initial: boolean | undefined, raw?: string) {
    if (present(raw) && raw !== "true" && raw !== "false") return raw;
    return supported ? raw || String(Boolean(initial)) : "false";
}

export function preserveVideoSettings(profile: CatalogVideoCapability, value: VideoSettings, protocol?: string) {
    const seconds = present(value.seconds) ? value.seconds : String(profile.duration?.default ?? "");
    const ratios = profile.ratios || [];
    return {
        seconds: videoDurationSupported(profile) && /^-?\d+$/.test(seconds) && !videoSecondsAllowed(profile, Number(seconds)) ? String(profile.duration?.default ?? seconds) : seconds,
        ratio: present(value.ratio) && (!ratios.length || ratios.includes(value.ratio)) ? value.ratio : profile.defaultRatio || "",
        resolution: omitsVideoResolution(value.resolution, protocol)
            ? "auto"
            : present(value.resolution)
              ? (compatibleVideoResolution(profile, value.resolution) ?? (!(profile.resolutions || []).length ? value.resolution : profile.defaultResolution || ""))
              : profile.defaultResolution || "",
    };
}

const issue = (field: string, label: string, value: string, supported: string[], suggested?: string): MediaSettingIssue => ({
    field,
    label,
    value,
    suggested,
    message: `${label}“${value}”待调整：${supported.length ? `当前模型支持 ${supported.join("、")}` : "当前模型未提供此设置"}`,
});

export function imageSettingIssues(profile: AdminImageCapabilityConfig, input: ImageSettings, protocol?: string): MediaSettingIssue[] {
    const value = preserveImageSettings(profile, input, protocol);
    const issues: MediaSettingIssue[] = [];
    const defaults = normalizeImageValue(profile, {}, protocol);
    const add = (field: keyof ImageSettings, label: string, values: string[], allowed: boolean) => {
        const raw = value[field];
        if (present(raw) && !allowed) issues.push(issue(field, label, raw, values, defaults[field] ?? ""));
    };
    add("size", "比例/尺寸", profile.size.values, profile.size.parameter === "none" ? neutral(value.size) : profile.size.allowCustom || profile.size.values.includes(value.size || ""));
    add("imageResolution", "分辨率", profile.resolution.values, neutral(value.imageResolution) || Boolean(profile.resolution.supported && (!profile.resolution.values.length || match(profile.resolution.values, value.imageResolution!))));
    add(
        "quality",
        "质量",
        profile.quality.values,
        neutral(value.quality) ||
            Boolean(profile.quality.supported && (!profile.quality.values.length || match(profile.quality.values, value.quality))) ||
            Boolean(!profile.quality.supported && !profile.resolution.supported && profile.size.presets?.some((item) => item.tier === value.quality)),
    );
    add("transparentBackground", "透明背景", ["false"], value.transparentBackground === "false" || (value.transparentBackground === "true" && profile.transparentBackground.supported));
    add("count", "生成张数", [`1–${profile.maxOutputs}`], Number.isInteger(Number(value.count)) && Number(value.count) >= 1 && Number(value.count) <= profile.maxOutputs);
    let extensions: Record<string, unknown> = {};
    try {
        const parsed = JSON.parse(value.imageParameters || "{}");
        if (!parsed || typeof parsed !== "object" || Array.isArray(parsed)) throw new Error();
        extensions = parsed;
    } catch {
        issues.push({ field: "imageParameters", label: "扩展参数", value: value.imageParameters || "", message: "图片扩展参数格式无效，请重新设置", suggested: "{}" });
    }
    for (const [name, raw] of Object.entries(extensions)) {
        const field = profile.parameters?.find((item) => item.name === name && item.enabled !== false);
        if (imageHostControls.has(name) && (!field || parameterTypeValid(field, raw))) continue;
        if (!field || !imageParameterAccepts(field, raw)) issues.push({ ...issue(name, field?.label || name, String(raw), field?.values?.map(String) || [], field?.default === undefined ? undefined : String(field.default)), extension: true });
    }
    for (const field of profile.parameters || []) {
        if (field.enabled === false) continue;
        const host = imageHostControls.has(field.name);
        const text = host ? value[field.name as keyof ImageSettings] : undefined;
        const raw = host
            ? text === "" || text === undefined
                ? undefined
                : field.type === "boolean"
                  ? text === "true"
                      ? true
                      : text === "false"
                        ? false
                        : text
                  : field.type === "integer" || field.type === "number"
                    ? Number(text)
                    : text
            : extensions[field.name];
        if ((field.default !== undefined && !imageParameterAccepts(field, field.default)) || (field.required && (raw === undefined || raw === "")) || (host && raw !== undefined && !imageParameterAccepts(field, raw))) {
            issues.push({ ...issue(field.name, field.label, String(raw ?? "未填写"), field.values?.map(String) || []), extension: !host });
        }
    }
    return issues;
}

export function videoSettingIssues(profile: CatalogVideoCapability, input: VideoSettings & { generateAudio?: string; watermark?: string }, protocol?: string): MediaSettingIssue[] {
    const value = preserveVideoSettings(profile, input, protocol);
    const issues: MediaSettingIssue[] = [];
    const duration = profile.duration;
    if (videoDurationSupported(profile) && !videoSecondsAllowed(profile, Number(value.seconds))) {
        issues.push(
            issue(
                "videoSeconds",
                "时长",
                value.seconds,
                duration?.selection === "enum" ? (duration.values || []).map(String) : [`${duration?.min ?? ""}–${duration?.max ?? ""} 秒（步长 ${duration?.step || 1}）`],
                String(duration?.default ?? ""),
            ),
        );
    }
    if ((profile.ratios || []).length && !profile.ratios!.includes(value.ratio)) issues.push(issue("size", "比例", value.ratio, profile.ratios || [], profile.defaultRatio));
    if ((profile.resolutions || []).length && !omitsVideoResolution(value.resolution, protocol) && !compatibleVideoResolution(profile, value.resolution)) {
        issues.push(issue("vquality", "分辨率", value.resolution, profile.resolutions || [], profile.defaultResolution));
    }
    for (const [field, raw] of [
        ["videoGenerateAudio", input.generateAudio],
        ["videoWatermark", input.watermark],
    ] as const) {
        if (present(raw) && raw !== "true" && raw !== "false") issues.push(issue(field, "布尔参数", raw, ["true", "false"]));
    }
    return issues;
}

function imageSettingsFromConfig(config: AiConfig): ImageSettings {
    const merged = { ...(config.imageParameters || {}) };
    if (config.imageResolution) merged.imageResolution = config.imageResolution;
    return {
        size: config.size,
        quality: config.quality,
        imageResolution: config.imageResolution || merged.imageResolution,
        count: config.count,
        transparentBackground: merged.transparentBackground,
        imageParameters: JSON.stringify(merged),
    };
}

export function mediaSettingIssues(config: AiConfig, capability: string, model = config.model): MediaSettingIssue[] {
    if (capability !== "image" && capability !== "video") return [];
    const protocol = catalogModelProtocol(config, model, capability === "video" ? config.videoChannelId : config.imageChannelId) || undefined;
    if (capability === "video") {
        const video = catalogVideoCapability(config, model, config.videoChannelId);
        if (!video || video.processing) return [];
        const profile = videoProfileForOperation(video, config.videoMode) || video;
        return videoSettingIssues(profile, { seconds: config.videoSeconds, ratio: config.size, resolution: config.vquality, generateAudio: config.videoGenerateAudio, watermark: config.videoWatermark }, protocol);
    }
    const profile = mergedImageCapabilityConfig(config, model) || catalogImageProfile(config, model, config.imageChannelId);
    return profile ? imageSettingIssues(profile, imageSettingsFromConfig(config), protocol) : [];
}

export function resolvedMediaConfig(config: AiConfig, capability: string, model = config.model): AiConfig {
    const protocol = catalogModelProtocol(config, model, capability === "video" ? config.videoChannelId : config.imageChannelId) || undefined;
    if (capability === "video") {
        const video = catalogVideoCapability(config, model, config.videoChannelId);
        if (!video || video.processing) return config;
        const profile = videoProfileForOperation(video, config.videoMode) || video;
        const value = preserveVideoSettings(profile, { ratio: config.size, seconds: config.videoSeconds, resolution: config.vquality }, protocol);
        return {
            ...config,
            model,
            size: value.ratio,
            videoSeconds: value.seconds,
            vquality: value.resolution,
            videoGenerateAudio: preserveVideoBoolean(profile.generateAudio?.supported, profile.generateAudio?.default, config.videoGenerateAudio),
            videoWatermark: preserveVideoBoolean(profile.watermark?.supported, profile.watermark?.default, config.videoWatermark),
        };
    }
    if (capability === "image") {
        const profile = mergedImageCapabilityConfig(config, model) || catalogImageProfile(config, model, config.imageChannelId);
        if (!profile) return config;
        const adapted = preserveImageSettings(profile, imageSettingsFromConfig(config), protocol);
        const count = /^\d+$/.test(config.count) && Number(config.count) >= 1 ? config.count : adapted.count;
        const extensions = parseImageParameters(adapted.imageParameters);
        const imageParameters: Record<string, string> = {};
        for (const [key, raw] of Object.entries(extensions)) {
            if (!imageHostControls.has(key)) imageParameters[key] = String(raw);
        }
        return {
            ...config,
            model,
            size: adapted.size || config.size,
            quality: adapted.quality || config.quality,
            imageResolution: adapted.imageResolution || "",
            count: count || config.count,
            imageParameters: {
                ...imageParameters,
                ...(adapted.transparentBackground ? { transparentBackground: adapted.transparentBackground } : {}),
            },
        };
    }
    return config;
}

export function assertMediaSettings(config: AiConfig, capability: string, model = config.model) {
    const issues = mediaSettingIssues(config, capability, model);
    if (issues.length) throw new Error(issues.map((item) => item.message).join("；"));
}