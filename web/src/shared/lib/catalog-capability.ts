import { defaultModelCapabilityConfig } from "@/shared/lib/model-capability-defaults";
import { catalogModelCostFor } from "@/shared/lib/model-config-pure";
import type { AiConfig } from "@/shared/lib/model-config-pure";
import type { CatalogVideoCapability, PublicCatalogPriceTier } from "@/shared/types/model-contracts";

type CatalogCapabilityConfig = {
    version?: number;
    image?: Record<string, unknown>;
    video?: CatalogVideoCapability;
    text?: Record<string, unknown>;
};

const FRAME_INPUT_ROLES = new Set(["first_frame", "last_frame"]);

export function catalogCapabilityConfigForModel(config: AiConfig, modelKey: string, channelId?: string): CatalogCapabilityConfig | null {
    const cost = catalogModelCostFor(config, modelKey, channelId);
    const raw = cost?.capabilityConfig;
    if (raw && typeof raw === "object" && Object.keys(raw).length > 0) return raw as CatalogCapabilityConfig;
    const defaults = defaultModelCapabilityConfig(cost?.protocol || "", modelKey);
    return defaults as CatalogCapabilityConfig;
}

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

export function videoSecondsAllowed(video: CatalogVideoCapability | null | undefined, seconds: number) {
    const options = videoDurationOptions(video);
    if (!options.length) return true;
    return options.includes(seconds);
}

export function videoGenerateAudioSupported(video: CatalogVideoCapability | null | undefined) {
    return video?.generateAudio?.supported === true;
}

type VideoInputSummary = {
    imageCount: number;
    referenceImageCount?: number;
    videoCount: number;
    audioCount: number;
    characterCount?: number;
};

/** 按 operation 收紧 ratios / maxImages。 */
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

/** inferVideoOperation：按参考输入推断合同 operation。 */
function inferVideoOperation(input: VideoInputSummary) {
    const visualInputCount = Number(input.imageCount || 0) + Number(input.characterCount || 0);
    if (Number(input.videoCount || 0) > 0 || Number(input.referenceImageCount || 0) > 0 || visualInputCount > 2) return "reference_to_video";
    if (visualInputCount > 0) return "image_to_video";
    if (Number(input.audioCount || 0) > 0) return "audio_to_video";
    return "text_to_video";
}

const CANONICAL_VIDEO_OPERATIONS = new Set(["text_to_video", "image_to_video", "audio_to_video", "extend", "reference_to_video"]);

/** resolveVideoOperation：非规范 stored 保留；规范类按输入重推断；draft 不参与规范枚举，按输入重推断。 */
export function resolveVideoOperation(input: VideoInputSummary, storedOperation?: string) {
    const stored = String(storedOperation || "").trim();
    if (stored === "draft") {
        return inferVideoOperation(input);
    }
    if (stored === "reference_to_video" && Number(input.imageCount || 0) + Number(input.characterCount || 0) > 0) return stored;
    if (stored && !CANONICAL_VIDEO_OPERATIONS.has(stored)) return stored;
    return inferVideoOperation(input);
}

export function videoSupportsFrameReferences(video: CatalogVideoCapability | null | undefined) {
    return Object.values(video?.modeLimits || {}).some((limit) => (limit.inputRoles || []).some((role) => FRAME_INPUT_ROLES.has(role)));
}

export type VideoOperationInputSupport = {
    frames: boolean;
    images: boolean;
    videos: boolean;
    audios: boolean;
    roles: string[];
};

const VIDEO_FRAME_ROLES = new Set(["first_frame", "middle_frame", "last_frame"]);
const VIDEO_IMAGE_ROLES = new Set(["reference_image", "refer_image", "subject_reference", "style_reference", "element"]);
const VIDEO_VIDEO_ROLES = new Set(["reference_video", "feature_video", "base_video"]);
const VIDEO_AUDIO_ROLES = new Set(["reference_audio", "voice"]);

/** 按当前生成模式计算可用输入：优先合同 modeLimits.inputRoles，缺失时按 mode 回退。 */
export function videoOperationInputSupport(video: CatalogVideoCapability | null | undefined, operation: string): VideoOperationInputSupport {
    const explicit = operation ? video?.modeLimits?.[operation]?.inputRoles : undefined;
    if (Array.isArray(explicit)) {
        const roles = explicit.filter(Boolean);
        const has = (set: Set<string>) => roles.some((role) => set.has(role));
        return { frames: has(VIDEO_FRAME_ROLES), images: has(VIDEO_IMAGE_ROLES), videos: has(VIDEO_VIDEO_ROLES), audios: has(VIDEO_AUDIO_ROLES), roles };
    }
    if (!video || !operation) return { frames: false, images: false, videos: false, audios: false, roles: [] };
    if (operation === "text_to_video") return { frames: false, images: false, videos: false, audios: false, roles: [] };
    if (operation === "image_to_video") {
        if (videoContractSupportsFrameReferences(video)) return { frames: true, images: false, videos: false, audios: false, roles: [] };
        return { frames: false, images: true, videos: false, audios: false, roles: [] };
    }
    if (operation === "reference_to_video") return { frames: false, images: true, videos: true, audios: true, roles: [] };
    if (operation === "audio_to_video") return { frames: false, images: false, videos: false, audios: true, roles: [] };
    return { frames: false, images: true, videos: true, audios: true, roles: [] };
}

/** 视频工作台按合同展示生成模式：优先使用 modeLimits.inputRoles，未声明 modeLimits 时按图生/全能参考操作判断首尾帧。 */
export function videoContractSupportsFrameReferences(video: CatalogVideoCapability | null | undefined) {
    if (videoSupportsFrameReferences(video)) return true;
    if (!video) return false;
    if (video.modeLimits && Object.keys(video.modeLimits).length > 0) return false;
    const operations = video.operations || [];
    return operations.includes("image_to_video") || operations.includes("reference_to_video");
}

const VIDEO_OPERATION_LABELS: Record<string, string> = {
    text_to_video: "文生视频",
    image_to_video: "图生视频",
    audio_to_video: "音频生视频",
    reference_to_video: "全能参考",
    extend: "视频续写",
    enhance: "画质增强",
    depth: "深度估计",
    inpaint: "视频重绘",
    camera_motion: "运镜",
    style_transfer: "风格迁移",
    replace_element: "元素替换",
};

const VIDEO_INPUT_ROLE_LABELS: Record<string, string> = {
    first_frame: "首帧",
    middle_frame: "中间帧",
    last_frame: "尾帧",
    reference_image: "参考图",
    refer_image: "参考图",
    subject_reference: "主体参考",
    style_reference: "风格参考",
    reference_video: "参考视频",
    feature_video: "特征参考视频",
    base_video: "待编辑视频",
    element: "主体",
    voice: "音色",
    reference_audio: "参考音频",
};

export function videoOperationDisplayLabel(operation: string) {
    return VIDEO_OPERATION_LABELS[operation] || operation;
}

export function videoInputRoleDisplayLabel(role: string) {
    return VIDEO_INPUT_ROLE_LABELS[role] || role;
}

type VideoDraftCapability = {
    supported: boolean;
    previewResolution: string;
    finalResolutions: string[];
    referenceOnly: boolean;
};

/** 判定视频模型是否声明样片预览与升成片能力（允许 referenceOnly 仅参考生样片模型）。 */
export function videoSupportsDraftFinalize(video: CatalogVideoCapability | null | undefined) {
    const draft = video?.draft;
    return Boolean(draft && (draft.resolution || draft.finalResolutions?.length));
}

/** 读取视频样片可升级的成片分辨率列表（去空、去重、保序）。 */
export function videoDraftFinalResolutions(video: CatalogVideoCapability | null | undefined): string[] {
    const raw = video?.draft?.finalResolutions;
    if (!Array.isArray(raw)) return [];
    const seen = new Set<string>();
    const result: string[] = [];
    for (const item of raw) {
        const value = String(item || "").trim();
        if (!value || seen.has(value)) continue;
        seen.add(value);
        result.push(value);
    }
    return result;
}

/** 判定视频模型样片模式是否支持仅凭参考素材（可省略提示词）生成样片。 */
export function videoDraftSupportsReferenceOnly(video: CatalogVideoCapability | null | undefined): boolean {
    return videoSupportsDraftFinalize(video) && video?.draft?.referenceOnly === true;
}

/** 按配置与模型单一权威入口读取视频样片完整能力快照。 */
export function videoDraftCapabilityFor(config: AiConfig, model: string, channelId?: string): VideoDraftCapability {
    const video = catalogVideoCapability(config, model, channelId);
    if (!videoSupportsDraftFinalize(video)) {
        return { supported: false, previewResolution: "", finalResolutions: [], referenceOnly: false };
    }
    return {
        supported: true,
        previewResolution: String(video?.draft?.resolution || "").trim(),
        finalResolutions: videoDraftFinalResolutions(video),
        referenceOnly: videoDraftSupportsReferenceOnly(video),
    };
}

/** 规范化视频分辨率展示标签（如 480p -> 480P、720p -> 720P、1080p -> 1080P、4k -> 4K）。 */
export function formatVideoResolutionLabel(resolution: string): string {
    const trimmed = String(resolution || "").trim();
    if (!trimmed) return "";
    if (/^\d+(?:p|k)$/i.test(trimmed)) return trimmed.toUpperCase();
    return trimmed;
}

export function catalogPriceTiersForModel(config: AiConfig, modelKey: string, channelId?: string): PublicCatalogPriceTier[] {
    return catalogModelCostFor(config, modelKey, channelId)?.logicalPriceTiers || [];
}

function normalizeCatalogResolution(value: string) {
    const text = String(value || "").trim().toLowerCase();
    if (!text) return "";
    return text.endsWith("p") ? text.slice(0, -1) : text;
}

/** 与matchSKUSelector： 对齐：档位非空非 * 条件必须被请求提供且相等；缺键 = 不匹配（fail-closed）。 */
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
            if (key === "vquality") {
                return normalizeCatalogResolution(want) === normalizeCatalogResolution(need);
            }
            if ((key === "quality" || key === "resolution" || key === "imageResolution") && want.toLowerCase() === "1.5k" && (need === "2k" || need === "1k")) {
                return true;
            }
            return want === need;
        });
    });
}

type CatalogTextThinkingCapability = {
    supports: boolean;
    levels: string[];
    defaultLevel: string;
};

/** 读取文本模型思考能力声明（来自模型 capabilityConfig.text.thinking）。 */
export function catalogTextThinkingCapability(config: AiConfig, modelKey: string, channelId?: string): CatalogTextThinkingCapability {
    const text = catalogCapabilityConfigForModel(config, modelKey, channelId)?.text as { thinking?: unknown } | undefined;
    const thinking = text?.thinking && typeof text.thinking === "object" ? text.thinking as { mode?: unknown; levels?: unknown; default?: unknown } : undefined;
    const rawLevels = Array.isArray(thinking?.levels) ? thinking.levels : [];
    const levels = Array.from(new Set(rawLevels.map((level) => String(level || "").trim().toLowerCase()).filter(Boolean)));
    const mode = String(thinking?.mode || "").trim().toLowerCase();
    const supports = Boolean(thinking) && mode !== "none" && levels.length > 0;
    if (!supports) return { supports: false, levels: ["off"], defaultLevel: "off" };
    const defaultRaw = String(thinking?.default || "").trim().toLowerCase();
    const defaultLevel = defaultRaw && levels.includes(defaultRaw) ? defaultRaw : (levels.includes("off") ? "off" : levels[0]);
    return { supports: true, levels, defaultLevel };
}
