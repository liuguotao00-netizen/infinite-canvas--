import { catalogVideoCapability, videoGenerateAudioSupported, videoSupportsDraftFinalize } from "@/shared/lib/catalog-capability";
import { resolveGenerationChannelId } from "@/shared/lib/generation-history-core";
import type { AiConfig, VideoElementItem } from "@/shared/lib/model-config-pure";
import { boolConfig } from "@/shared/lib/seedance-video";

/** 统一分辨率键：仅保留小写规范值（如 720p / 2k）；不再接受/换算旧数字无 p 写法。 */
export function normalizeVideoResolutionValue(value: string) {
    return value.trim().toLowerCase();
}

export function normalizeCharacterOrientation(value: string | undefined) {
    return value === "image" ? "image" : "video";
}

export function defaultKlingElementList(): VideoElementItem[] {
    return [{ name: "", description: "", references: [] }];
}

export function normalizeKlingElementList(value: VideoElementItem[] | undefined) {
    if (!Array.isArray(value) || !value.length) return defaultKlingElementList();
    return value.slice(0, 3).map((item) => ({ name: item?.name || "", description: item?.description || "", references: Array.isArray(item?.references) ? item.references.slice(0, 4) : [] }));
}

/** 视频配置归一化：解析当前渠道、草稿能力与视频参数，供工作台与画布共用同一最终请求配置。 */
export function buildVideoConfig(config: AiConfig, model: string): AiConfig {
    const videoChannelId = resolveGenerationChannelId(config, model, config.videoChannelId, config.activeChannelId);
    config = { ...config, model, videoModel: model, videoChannelId: videoChannelId || config.videoChannelId, activeChannelId: videoChannelId || config.activeChannelId };
    const video = catalogVideoCapability(config, model, videoChannelId || config.videoChannelId);
    const draftAllowed = videoSupportsDraftFinalize(video);
    let videoMode = config.videoMode || "";
    if (videoMode === "draft" && !draftAllowed) videoMode = "";
    return {
        ...config,
        model,
        videoModel: model,
        videoChannelId,
        activeChannelId: videoChannelId,
        size: config.size || "",
        videoSeconds: config.videoSeconds,
        videoMode,
        videoNegativePrompt: config.videoNegativePrompt || "",
        videoMultiShot: config.videoMultiShot || "false",
        videoShotType: config.videoShotType || "intelligence",
        videoMultiPrompt: normalizeKlingMultiPrompts(config.videoMultiPrompt),
        videoElementList: normalizeKlingElementList(config.videoElementList),
        vquality: normalizeVideoResolutionValue(config.vquality || ""),
        videoGenerateAudio: videoGenerateAudioSupported(video) ? String(boolConfig(config.videoGenerateAudio, false)) : "false",
        videoWatermark: String(boolConfig(config.videoWatermark, false)),
        videoPromptExtend: config.videoPromptExtend === "true" || config.videoPromptExtend === "false" ? config.videoPromptExtend : "",
        videoOutputFormat: (config.videoOutputFormat || "").trim().toLowerCase(),
        videoCameraFixed: config.videoCameraFixed === "true" || config.videoCameraFixed === "false" ? config.videoCameraFixed : "",
        videoReturnLastFrame: config.videoReturnLastFrame === "true" || config.videoReturnLastFrame === "false" ? config.videoReturnLastFrame : "",
        videoCharacterOrientation: normalizeCharacterOrientation(config.videoCharacterOrientation),
    };
}

export function normalizeVideoCount(value: string | number) {
    const count = Math.floor(Number(value) || 1);
    return Math.max(1, Math.min(6, count));
}

function defaultKlingMultiPrompts() {
    return [{ prompt: "", duration: "1" }];
}

function normalizeKlingMultiPromptDuration(value: string | undefined) {
    const duration = Math.floor(Number(value) || 1);
    return String(Math.max(1, Math.min(15, duration)));
}

export function normalizeKlingMultiPrompts(value: AiConfig["videoMultiPrompt"] | undefined) {
    if (!Array.isArray(value) || !value.length) return defaultKlingMultiPrompts();
    return value.map((item) => ({ prompt: item?.prompt || "", duration: normalizeKlingMultiPromptDuration(item?.duration) }));
}
