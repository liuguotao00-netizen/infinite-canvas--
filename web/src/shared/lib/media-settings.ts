import { catalogVideoCapability, videoProfileForOperation, videoSecondsAllowed } from "@/shared/lib/catalog-capability";
import { imageHostControls, imageParameterAccepts, parseImageParameters } from "@/shared/lib/image-parameters";
import type { ImageCapabilityConfig, ImageParameter, ImageParameterValue } from "@/shared/types/image-capability";
import type { CatalogVideoCapability } from "@/shared/types/model-contracts";
import { imageSizeValueForDeclaredPreset } from "@/shared/lib/image-size-presets";
import { catalogImageProfile, normalizeImageValue, type CatalogImageProfile } from "@/shared/lib/model-image-capability";
import { mergedImageCapabilityConfig } from "@/shared/lib/model-image-selection";
import { catalogModelProtocol, type AiConfig } from "@/shared/lib/model-config-pure";

export type ImageSettings = {
    size?: string;
    quality?: string;
    imageResolution?: string;
    /** 强类型扩展参数字典（兼容读取历史 JSON 字符串）。 */
    imageParameters?: Record<string, ImageParameterValue> | string;
    count?: string;
    transparentBackground?: string;
};

type ImageHostField = Exclude<keyof ImageSettings, "imageParameters">;

const present = (value: string | undefined): value is string => value !== undefined && value !== "";
const neutral = (value: string | undefined) => !present(value) || value === "auto";
const match = (values: string[], value: string) => values.find((item) => item.toLowerCase() === value.toLowerCase());

/** 解析 ImageSettings.imageParameters（优先直消费对象，仅历史字符串才 JSON.parse）。 */
function decodeImageExtensions(raw: ImageSettings["imageParameters"]): { extensions: Record<string, unknown>; malformed: boolean } {
    if (raw === undefined) return { extensions: {}, malformed: false };
    if (typeof raw === "string") {
        if (!raw.trim()) return { extensions: {}, malformed: false };
        try {
            const parsed = JSON.parse(raw);
            if (!parsed || typeof parsed !== "object" || Array.isArray(parsed)) return { extensions: {}, malformed: true };
            return { extensions: parsed as Record<string, unknown>, malformed: false };
        } catch {
            return { extensions: {}, malformed: true };
        }
    }
    if (typeof raw !== "object" || Array.isArray(raw)) return { extensions: {}, malformed: true };
    return { extensions: raw as Record<string, unknown>, malformed: false };
}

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
    if (profile.size.values.includes(size)) return size;
    const encoded = imageSizeValueForDeclaredPreset(profile, size, neutral(resolution) ? "" : resolution);
    if (encoded && (profile.size.allowCustom || profile.size.values.includes(encoded))) return encoded;
    return size;
}

/** preserveImageSettings：按模型能力合同归一化图片设置，全链路保留原生 ImageParameterValue 类型（零 JSON.stringify 乒乓）。 */
export function preserveImageSettings(profile: ImageCapabilityConfig, value: ImageSettings, protocol?: string) {
    const defaults = normalizeImageValue(profile, {}, protocol);
    const hostFields: readonly ImageHostField[] = ["size", "quality", "imageResolution", "count", "transparentBackground"];
    const result = {
        ...defaults,
        ...Object.fromEntries(hostFields.filter((field) => present(value[field])).map((field) => [field, value[field]])),
        ...(value.imageParameters !== undefined ? { imageParameters: value.imageParameters } : {}),
    } as Omit<typeof defaults, "imageParameters"> & { imageParameters?: ImageSettings["imageParameters"] };
    const resolution = profile.parameters?.find((field) => field.name === "imageResolution" && field.enabled !== false);
    if (resolution) result.imageResolution = String(adaptParameter(resolution, result.imageResolution || undefined) ?? "");
    else if (!profile.parameters && profile.resolution.supported && profile.resolution.values.length)
        result.imageResolution = match(profile.resolution.values, result.imageResolution || "") || profile.resolution.default;
    result.size = imageSizeForSelection(profile, result.size, result.imageResolution);
    if (present(result.quality)) result.quality = match(profile.quality.values, result.quality) ?? result.quality;
    if (present(result.imageResolution)) result.imageResolution = match(profile.resolution.values, result.imageResolution) ?? result.imageResolution;

    const decoded = decodeImageExtensions(value.imageParameters);
    const extensions = decoded.extensions;
    let malformed = decoded.malformed;
    if (!malformed && value.imageParameters !== undefined) {
        if (
            profile.parameters?.some(
                (field) => field.enabled !== false && imageHostControls.has(field.name) && extensions[field.name] !== undefined && !parameterTypeValid(field, extensions[field.name]),
            )
        ) {
            result.imageParameters = value.imageParameters;
            malformed = true;
        }
    } else if (malformed) {
        result.imageParameters = value.imageParameters;
    }

    if (profile.parameters?.length) {
        const adapted: Record<string, ImageParameterValue> = {};
        for (const field of profile.parameters) {
            if (field.enabled === false) continue;
            let raw: unknown = extensions[field.name];
            if (imageHostControls.has(field.name)) {
                const text = result[field.name as ImageHostField];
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
            if (selected !== undefined) adapted[field.name] = selected as ImageParameterValue;
        }
        for (const name of imageHostControls) {
            const fallback = name === "count" ? "1" : name === "transparentBackground" ? "false" : "";
            result[name as ImageHostField] = adapted[name] === undefined ? fallback : String(adapted[name]);
        }
        if (!malformed) {
            result.imageParameters = Object.fromEntries(Object.entries(adapted).filter(([name]) => !imageHostControls.has(name))) as Record<string, ImageParameterValue>;
        }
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
        if (!malformed) result.imageParameters = {};
    }
    return result;
}

type VideoSettings = { seconds?: string; ratio?: string; resolution?: string };
type MediaSettingIssue = { field: string; label: string; value: string; message: string; suggested?: string; extension?: boolean };

function videoDurationSupported(profile: CatalogVideoCapability) {
    return profile.durationSupported !== false;
}

function omitsVideoResolution(value: string | undefined, protocol?: string) {
    // These request adapters explicitly omit an automatic resolution. Other
    // protocols still adapt an unsupported value to their configured default.
    return value === "auto" && (protocol === "newapi" || protocol === "openai-video" || protocol === "newapi-channel-2");
}

// 分辨率只按当前规范值（如 720p / 2k）精确匹配，不再兼容旧的无 p 数字写法。
function compatibleVideoResolution(profile: CatalogVideoCapability, value: string) {
    const key = (input: string) => input.trim().toLowerCase();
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
        seconds: profile.durationSupported !== false && /^-?\d+$/.test(seconds) && !videoSecondsAllowed(profile, Number(seconds)) ? String(profile.duration?.default ?? seconds) : seconds,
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

function imageSettingIssues(profile: ImageCapabilityConfig, input: ImageSettings, protocol?: string): MediaSettingIssue[] {
    const value = preserveImageSettings(profile, input, protocol);
    const issues: MediaSettingIssue[] = [];
    const defaults = normalizeImageValue(profile, {}, protocol);
    const add = (field: ImageHostField, label: string, values: string[], allowed: boolean) => {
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
    const decoded = decodeImageExtensions(value.imageParameters);
    const extensions = decoded.extensions;
    if (decoded.malformed) {
        issues.push({
            field: "imageParameters",
            label: "扩展参数",
            value: typeof value.imageParameters === "string" ? value.imageParameters : "",
            message: "图片扩展参数格式无效，请重新设置",
            suggested: "{}",
        });
    }
    for (const [name, raw] of Object.entries(extensions)) {
        const field = profile.parameters?.find((item) => item.name === name && item.enabled !== false);
        if (imageHostControls.has(name) && (!field || parameterTypeValid(field, raw))) continue;
        if (!field || !imageParameterAccepts(field, raw)) issues.push({ ...issue(name, field?.label || name, String(raw), field?.values?.map(String) || [], field?.default === undefined ? undefined : String(field.default)), extension: true });
    }
    for (const field of profile.parameters || []) {
        if (field.enabled === false) continue;
        const host = imageHostControls.has(field.name);
        const text = host ? value[field.name as ImageHostField] : undefined;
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

function videoSettingIssues(profile: CatalogVideoCapability, input: VideoSettings & { generateAudio?: string; watermark?: string }, protocol?: string): MediaSettingIssue[] {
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
    const merged: Record<string, ImageParameterValue> = { ...(config.imageParameters || {}) };
    if (config.imageResolution) merged.imageResolution = config.imageResolution;
    const rawTransparent = merged.transparentBackground ?? config.transparentBackground;
    const rawResolution = config.imageResolution || (typeof merged.imageResolution === "string" ? merged.imageResolution : "");
    return {
        size: config.size,
        quality: config.quality,
        imageResolution: rawResolution,
        count: config.count,
        transparentBackground: rawTransparent === undefined || rawTransparent === "" ? undefined : String(rawTransparent),
        imageParameters: merged,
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
            videoSize: value.ratio,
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
        const imageParameters: Record<string, ImageParameterValue> = {};
        for (const [key, raw] of Object.entries(extensions)) {
            if (!imageHostControls.has(key)) imageParameters[key] = raw;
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
                ...(adapted.transparentBackground ? { transparentBackground: adapted.transparentBackground === "true" } : {}),
            },
        };
    }
    return config;
}

