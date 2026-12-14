import { catalogModelCostFor, type AiConfig } from "@/stores/use-config-store";
import { enrichImageCapabilitySpec, projectCapabilityConfigFromSpec } from "@/lib/project-capability-config";
import type { PublicLogicalModelPriceTier } from "@/services/api/logical-models";
import type { PublicCatalogPriceTier } from "@/services/api/model-catalog";

export type CatalogVideoModeLimit = {
    maxImages?: number;
    inputRoles?: string[];
    ratios?: string[];
};

export type CatalogVideoCapability = {
    ratios?: string[];
    resolutions?: string[];
    operations?: string[];
    defaultOperation?: string;
    defaultRatio?: string;
    defaultResolution?: string;
    durationSupported?: boolean;
    duration?: {
        selection?: string;
        values?: number[];
        min?: number;
        max?: number;
        default?: number;
        step?: number;
    };
    references?: {
        minImages?: number;
        maxImages?: number;
        maxVideos?: number;
        maxAudios?: number;
        maxImageBytes?: number;
        maxVideoBytes?: number;
        maxAudioBytes?: number;
        maxTotalVideoDurationSeconds?: number;
        maxTotalAudioDurationSeconds?: number;
    };
    generateAudio?: { supported?: boolean; default?: boolean };
    watermark?: { supported?: boolean; default?: boolean };
    modeLimits?: Record<string, CatalogVideoModeLimit>;
    draft?: {
        resolution?: string;
        finalResolutions?: string[];
        referenceOnly?: boolean;
    } | null;
    processing?: {
        fpsPolicy?: string;
        fpsOptions?: number[];
        maxSourceSeconds?: number;
    } | null;
};

export type CatalogCapabilityConfig = {
    version?: number;
    image?: Record<string, unknown>;
    video?: CatalogVideoCapability;
    text?: Record<string, unknown>;
};

const FRAME_INPUT_ROLES = new Set(["first_frame", "last_frame"]);

export function catalogCapabilityConfigForModel(config: AiConfig, modelKey: string, channelId?: string): CatalogCapabilityConfig | null {
    const cost = catalogModelCostFor(config, modelKey, channelId);
    if (!cost) return null;
    const raw = cost.capabilityConfig;
    // 影策 A：系统渠道 SKU 整包 capabilityConfig；仅前台逻辑模型（有 logicalModelId）走 Spec 投影。
    if (raw && typeof raw === "object" && !cost.logicalModelId) {
        return raw as CatalogCapabilityConfig;
    }
    if (cost.logicalModelId && cost.logicalCapabilitySpec) {
        const spec = enrichImageCapabilitySpec(cost.logicalCapabilitySpec, cost.logicalCapabilityProfiles);
        return projectCapabilityConfigFromSpec(spec, cost.defaultOptions) as CatalogCapabilityConfig | null;
    }
    if (raw && typeof raw === "object") return raw as CatalogCapabilityConfig;
    if (cost.logicalCapabilitySpec) {
        const spec = enrichImageCapabilitySpec(cost.logicalCapabilitySpec, cost.logicalCapabilityProfiles);
        return projectCapabilityConfigFromSpec(spec, cost.defaultOptions) as CatalogCapabilityConfig | null;
    }
    return null;
}

export { projectCapabilityConfigFromSpec } from "@/lib/project-capability-config";

export function catalogVideoCapability(config: AiConfig, model: string, channelId?: string): CatalogVideoCapability | null {
    const video = catalogCapabilityConfigForModel(config, model, channelId || config.videoChannelId)?.video;
    return video && typeof video === "object" ? video : null;
}

export function imageLayerDecomposition(profile: { parameters?: Array<{ name?: string; enabled?: boolean; default?: unknown }> } | null | undefined) {
    return (profile?.parameters || []).some((item) => item?.name === "layerDecomposition" && item.enabled !== false && item.default === true);
}

export function videoDurationOptions(video: CatalogVideoCapability | null | undefined): number[] {
    const duration = video?.duration;
    if (!duration) return [];
    if (duration.selection === "range") {
        const min = Number(duration.min ?? 0);
        const max = Number(duration.max ?? min);
        const step = Math.max(1, Number(duration.step || 1));
        if (!Number.isFinite(min) || !Number.isFinite(max) || max < min) return [];
        const values: number[] = [];
        for (let value = min; value <= max && values.length < 500; value += step) values.push(value);
        return values;
    }
    return (duration.values || []).map((value) => Number(value)).filter((value) => Number.isFinite(value));
}

export function clampVideoSeconds(video: CatalogVideoCapability | null | undefined, value: string) {
    const trimmed = String(value ?? "").trim();
    const options = videoDurationOptions(video);
    if (!options.length) {
        if (trimmed === "-1") return "-1";
        const seconds = Math.floor(Number(trimmed));
        return Number.isFinite(seconds) ? String(seconds) : trimmed;
    }
    if (trimmed === "-1" && options.includes(-1)) return "-1";
    const seconds = Math.floor(Number(trimmed));
    const allowed = options.filter((item) => item !== -1);
    if (!allowed.length) return trimmed === "-1" ? "-1" : String(Number.isFinite(seconds) ? seconds : "");
    if (allowed.includes(seconds)) return String(seconds);
    const nearest = allowed.reduce((best, item) => (Math.abs(item - seconds) < Math.abs(best - seconds) ? item : best), allowed[0]);
    return String(nearest);
}

export function videoDurationHint(video: CatalogVideoCapability | null | undefined) {
    const options = videoDurationOptions(video);
    if (!options.length) return { values: [] as number[], range: "当前模型未配置时长" };
    if (video?.duration?.selection === "range") {
        const min = video.duration.min ?? options[0];
        const max = video.duration.max ?? options[options.length - 1];
        return { min, max, values: options, range: `${min}-${max} 秒` };
    }
    return { values: options, range: `${options.join("、")} 秒` };
}

export function videoSecondsAllowed(video: CatalogVideoCapability | null | undefined, seconds: number) {
    const options = videoDurationOptions(video);
    if (!options.length) return true;
    return options.includes(seconds);
}

export function videoGenerateAudioSupported(video: CatalogVideoCapability | null | undefined) {
    return video?.generateAudio?.supported === true;
}

export type VideoInputSummary = {
    imageCount: number;
    referenceImageCount?: number;
    videoCount: number;
    audioCount: number;
    characterCount?: number;
};

/** 按 operation 收紧 ratios / maxImages（影策 videoProfileForOperation）。 */
export function videoProfileForOperation(video: CatalogVideoCapability | null | undefined, operation?: string): CatalogVideoCapability | null {
    if (!video) return null;
    const op = String(operation || video.defaultOperation || "").trim();
    const limits = op ? video.modeLimits?.[op] : undefined;
    if (!limits) return video;
    const baseRatios = (video.ratios || []).map((item) => String(item).trim()).filter(Boolean);
    const allowed = (limits.ratios || []).map((item) => String(item).trim()).filter(Boolean);
    const ratios = allowed.length ? baseRatios.filter((ratio) => allowed.includes(ratio)) : baseRatios;
    const defaultRatio = String(video.defaultRatio || "").trim();
    const maxImages = Number(limits.maxImages || 0);
    const currentMax = Number(video.references?.maxImages || 0);
    return {
        ...video,
        ratios,
        defaultRatio: defaultRatio && ratios.includes(defaultRatio) ? defaultRatio : ratios[0] || "",
        references: {
            ...video.references,
            maxImages: maxImages > 0 && currentMax > 0 ? Math.min(currentMax, maxImages) : maxImages || currentMax,
        },
    };
}

/** 有 ratios 时：合法比例原样返回；空值用 defaultRatio；非法值不 snap，返回空让校验失败。 */
export function resolveVideoCapabilityRatio(video: CatalogVideoCapability | null | undefined, size: string) {
    const ratios = (video?.ratios || []).map((item) => String(item).trim()).filter(Boolean);
    const raw = String(size || "").trim();
    if (!ratios.length) return raw;
    if (raw && ratios.includes(raw)) return raw;
    if (!raw) {
        const fallback = String(video?.defaultRatio || "").trim();
        if (fallback && ratios.includes(fallback)) return fallback;
        return ratios[0] || "";
    }
    return "";
}

/** 影策 inferVideoOperation：按参考输入推断合同 operation。 */
export function inferVideoOperation(input: VideoInputSummary) {
    const visualInputCount = Number(input.imageCount || 0) + Number(input.characterCount || 0);
    if (Number(input.videoCount || 0) > 0 || Number(input.referenceImageCount || 0) > 0 || visualInputCount > 2) return "reference_to_video";
    if (visualInputCount > 0) return "image_to_video";
    if (Number(input.audioCount || 0) > 0) return "audio_to_video";
    return "text_to_video";
}

const CANONICAL_VIDEO_OPERATIONS = new Set(["text_to_video", "image_to_video", "audio_to_video", "extend", "reference_to_video"]);

/** 影策 resolveVideoOperation：非规范 stored 保留；规范类按输入重推断；draft/std/normal 视为空。 */
export function resolveVideoOperation(input: VideoInputSummary, storedOperation?: string) {
    const stored = String(storedOperation || "").trim();
    if (stored === "draft" || stored === "std" || stored === "normal") {
        return inferVideoOperation(input);
    }
    if (stored === "reference_to_video" && Number(input.imageCount || 0) + Number(input.characterCount || 0) > 0) return stored;
    if (stored && !CANONICAL_VIDEO_OPERATIONS.has(stored)) return stored;
    return inferVideoOperation(input);
}

export function videoReferenceLimits(video: CatalogVideoCapability | null | undefined) {
    const refs = video?.references || {};
    return {
        images: Number(refs.maxImages || 0),
        videos: Number(refs.maxVideos || 0),
        audios: Number(refs.maxAudios || 0),
        imageMaxBytes: Number(refs.maxImageBytes || 0),
        videoMaxBytes: Number(refs.maxVideoBytes || 0),
        audioMaxBytes: Number(refs.maxAudioBytes || 0),
        maxVideoDurationSeconds: Number(refs.maxTotalVideoDurationSeconds || 0),
        maxAudioDurationSeconds: Number(refs.maxTotalAudioDurationSeconds || 0),
    };
}

export function videoSupportsFrameReferences(video: CatalogVideoCapability | null | undefined) {
    return Object.values(video?.modeLimits || {}).some((limit) => (limit.inputRoles || []).some((role) => FRAME_INPUT_ROLES.has(role)));
}

export function videoSupportsDraftFinalize(video: CatalogVideoCapability | null | undefined) {
    const draft = video?.draft;
    if (!draft || draft.referenceOnly) return false;
    return Boolean(draft.resolution || draft.finalResolutions?.length);
}

export function catalogPriceTiersForModel(config: AiConfig, modelKey: string, channelId?: string): PublicCatalogPriceTier[] {
    const cost = catalogModelCostFor(config, modelKey, channelId);
    return (cost?.logicalPriceTiers || []).map((tier: PublicLogicalModelPriceTier | PublicCatalogPriceTier) => ({
        ...tier,
        priceCurrency: tier.priceCurrency || "",
    }));
}

function normalizeCatalogResolution(value: string) {
    const text = String(value || "").trim().toLowerCase();
    if (!text) return "";
    return text.endsWith("p") ? text.slice(0, -1) : text;
}

/** 与影策 matchSKUSelector 对齐：档位非空非 * 条件必须被请求提供且相等；缺键 = 不匹配（fail-closed）。 */
export function catalogHasPricedSelector(tiers: PublicCatalogPriceTier[], selector: Record<string, string | number | undefined>) {
    if (!tiers.length) return false;
    return tiers.some((tier) => {
        const rules = tier.selector || {};
        return Object.entries(rules).every(([key, value]) => {
            const need = String(value ?? "").trim();
            if (!need || need === "*") return true;
            const wantRaw = selector[key];
            if (wantRaw === undefined || wantRaw === null || wantRaw === "") return false;
            const want = String(wantRaw);
            if (key === "resolution" || key === "vquality") {
                return normalizeCatalogResolution(want) === normalizeCatalogResolution(need);
            }
            return want === need;
        });
    });
}
