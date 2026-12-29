import { catalogVideoCapability } from "@/shared/lib/catalog-capability";
import { catalogModelProtocol, selectableModelsByCapability, type AiConfig } from "@/shared/lib/model-config-pure";
import { fpsBandForFps } from "@/shared/lib/video-fps";
import type { CanvasNodeData } from "@/shared/types/canvas";
import type { ReferenceVideo } from "@/shared/types/media";

type VideoProcessingOperation = "enhance" | "depth";
export type VideoEnhanceBitrateLevel = "low" | "medium" | "high";
export type VideoEnhanceParams = {
    model: string;
    resolution: string;
    fps?: number;
    bitrateLevel?: VideoEnhanceBitrateLevel;
    bitrate?: number;
};
export type VideoDepthParams = { model: string };

const DEFAULT_VIDEO_PROCESSING_MAX_SOURCE_SECONDS = 180;
const VIDEO_DEPTH_MAX_SOURCE_SECONDS = 600;
export const VIDEO_ENHANCE_BITRATE_LEVELS: VideoEnhanceBitrateLevel[] = ["low", "medium", "high"];
const VIDEO_ENHANCE_DEFAULT_RESOLUTIONS = ["720p", "1080p", "2k", "4k"];

const BITRATE_LEVELS = new Set<string>(VIDEO_ENHANCE_BITRATE_LEVELS);

function hasVideoSource(node: Pick<CanvasNodeData, "metadata"> | undefined) {
    return Boolean(node?.metadata?.content?.trim() || node?.metadata?.storageKey?.trim());
}

function findModelChannel(config: AiConfig, model: string) {
    const channels = config.publicChannels || [];
    const preferred = config.videoChannelId ? channels.find((channel) => channel.id === config.videoChannelId) : undefined;
    const ordered = preferred ? [preferred, ...channels.filter((channel) => channel !== preferred)] : channels;
    return ordered.find((channel) => (channel.models || []).includes(model) || (channel.modelCosts || []).some((cost) => cost.model === model));
}

/** 只列出明确声明对应处理模式（defaultOperation）且启用渠道的系统视频模型，避免增强/深度混用。 */
export function videoProcessingModels(config: AiConfig, operation: VideoProcessingOperation): string[] {
    return selectableModelsByCapability(config, "video").filter((model) => {
        const profile = catalogVideoCapability(config, model);
        if (!profile?.processing || profile.defaultOperation !== operation) return false;
        const channel = findModelChannel(config, model);
        return Boolean(channel?.id) && channel?.enabled !== false;
    });
}

export function videoEnhanceProfile(config: AiConfig, model: string) {
    const video = catalogVideoCapability(config, model);
    const processing = video?.processing || { fpsPolicy: "keep_source" };
    return {
        resolutions: video?.resolutions?.length ? video.resolutions : [...VIDEO_ENHANCE_DEFAULT_RESOLUTIONS],
        defaultResolution: video?.defaultResolution || "1080p",
        processing: {
            fpsPolicy: processing.fpsPolicy || "keep_source",
            fpsOptions: processing.fpsOptions || [],
            maxSourceSeconds: processing.maxSourceSeconds || DEFAULT_VIDEO_PROCESSING_MAX_SOURCE_SECONDS,
        },
        maxSourceSeconds: processing.maxSourceSeconds || DEFAULT_VIDEO_PROCESSING_MAX_SOURCE_SECONDS,
    };
}

export function videoDepthMaxSourceSeconds(config: AiConfig, model: string) {
    const processing = catalogVideoCapability(config, model)?.processing;
    return processing?.maxSourceSeconds || VIDEO_DEPTH_MAX_SOURCE_SECONDS;
}

/** 目标分辨率档对应的短边像素，用于禁用低于源视频的档位。 */
export function videoEnhanceResolutionShortEdge(resolution: string) {
    const value = resolution.trim().toLowerCase();
    if (value === "2k") return 1440;
    if (value === "4k") return 2160;
    const numeric = Number.parseInt(value, 10);
    return Number.isFinite(numeric) ? numeric : 0;
}

export function videoEnhanceFpsBand(fps?: number) {
    return fpsBandForFps(fps && fps > 0 ? fps : 30);
}

export function videoEnhanceSourceError(node: CanvasNodeData, maxSourceSeconds: number) {
    if (node.type !== "video") return "需要视频节点";
    if (!hasVideoSource(node)) return "视频节点为空，无法画质增强";
    const durationMs = node.metadata?.durationMs || 0;
    if (!Number.isFinite(durationMs) || durationMs <= 0) return "无法读取源视频时长，请先播放或重新上传视频";
    if (durationMs > maxSourceSeconds * 1000) return `源视频时长超过 ${maxSourceSeconds} 秒上限，请先截取片段后再增强`;
    const width = node.metadata?.naturalWidth || 0;
    const height = node.metadata?.naturalHeight || 0;
    if (width > 0 && height > 0) {
        const short = Math.min(width, height);
        const long = Math.max(width, height);
        if (short < 360 || short > 1080 || long > 1920) return `源视频分辨率 ${width}×${height} 不受支持：短边需在 360–1080、长边不超过 1920`;
    }
    return "";
}

export function videoDepthSourceError(node: CanvasNodeData, maxSourceSeconds: number) {
    if (node.type !== "video") return "需要视频节点";
    if (!hasVideoSource(node)) return "视频节点为空，无法生成相对深度视频";
    const durationMs = node.metadata?.durationMs || 0;
    if (!Number.isFinite(durationMs) || durationMs <= 0) return "无法读取源视频时长，请先播放或重新上传视频";
    if (durationMs > maxSourceSeconds * 1000) return `源视频时长超过 ${maxSourceSeconds} 秒上限，请先截取片段`;
    return "";
}

/** 处理任务源视频引用：完整携带时长/尺寸/字节，供后端能力准入与按秒计费读取。 */
export function videoProcessingSourceReference(node: CanvasNodeData): ReferenceVideo {
    const metadata = node.metadata || {};
    return {
        id: node.id,
        name: `${node.title || "video"}.mp4`,
        type: metadata.mimeType || "video/mp4",
        url: metadata.content || "",
        ...(metadata.storageKey ? { storageKey: metadata.storageKey } : {}),
        ...(metadata.bytes ? { bytes: metadata.bytes } : {}),
        ...(metadata.naturalWidth ? { width: metadata.naturalWidth } : {}),
        ...(metadata.naturalHeight ? { height: metadata.naturalHeight } : {}),
        ...(metadata.durationMs ? { durationMs: metadata.durationMs } : {}),
    };
}

/** providerOptions 按协议命名空间传递，后端只保留当前协议字段并校验。 */
function videoEnhanceProviderOptions(config: AiConfig, params: Pick<VideoEnhanceParams, "model" | "fps" | "bitrateLevel" | "bitrate">): Record<string, Record<string, unknown>> {
    const protocol = catalogModelProtocol(config, params.model, findModelChannel(config, params.model)?.id || config.videoChannelId);
    const options: Record<string, unknown> = {};
    if (typeof params.fps === "number" && Number.isFinite(params.fps)) options.fps = params.fps;
    if (typeof params.bitrate === "number" && Number.isFinite(params.bitrate)) options.bitrate = params.bitrate;
    else if (params.bitrateLevel && BITRATE_LEVELS.has(params.bitrateLevel)) options.bitrate_level = params.bitrateLevel;
    return protocol && Object.keys(options).length ? { [protocol]: options } : {};
}

type VideoEnhancePlan = {
    operation: "enhance";
    model: string;
    prompt: string;
    titleSuffix: string;
    seconds: number;
    sourceNodeId: string;
    source: ReferenceVideo;
    config: AiConfig;
    params: Required<Pick<VideoEnhanceParams, "model" | "resolution">> & Omit<VideoEnhanceParams, "model" | "resolution">;
    providerOptions: Record<string, Record<string, unknown>>;
    metadata: NonNullable<CanvasNodeData["metadata"]>["videoEnhance"];
};
type VideoDepthPlan = {
    operation: "depth";
    model: string;
    prompt: string;
    titleSuffix: string;
    seconds: number;
    sourceNodeId: string;
    source: ReferenceVideo;
    config: AiConfig;
    params: VideoDepthParams;
    providerOptions: Record<string, Record<string, unknown>>;
    metadata: NonNullable<CanvasNodeData["metadata"]>["videoDepth"];
};
export type VideoProcessingPlan = VideoEnhancePlan | VideoDepthPlan;

function resolvedConfigForModel(base: AiConfig, model: string, patch: Partial<AiConfig>): AiConfig {
    const channelId = findModelChannel(base, model)?.id || "";
    return {
        ...base,
        ...patch,
        model,
        videoModel: model,
        ...(channelId ? { videoChannelId: channelId, activeChannelId: channelId } : {}),
    };
}

function planEnhance(config: AiConfig, node: CanvasNodeData, input: VideoEnhanceParams): VideoEnhancePlan {
    const model = input.model.trim();
    if (!model || !videoProcessingModels(config, "enhance").includes(model)) throw new Error("所选模型不支持画质增强或渠道不可用");
    const profile = videoEnhanceProfile(config, model);
    const sourceError = videoEnhanceSourceError(node, profile.maxSourceSeconds);
    if (sourceError) throw new Error(sourceError);
    const resolution = input.resolution.trim();
    if (!resolution) throw new Error("请选择目标分辨率");
    if (!profile.resolutions.some((item) => item.toLowerCase() === resolution.toLowerCase())) throw new Error("当前模型不支持所选输出分辨率");
    const params: VideoEnhancePlan["params"] = { model, resolution };
    const policy = profile.processing.fpsPolicy;
    if (policy === "user_select") {
        if (input.fps === undefined || !Number.isFinite(input.fps) || !Number.isInteger(input.fps) || !profile.processing.fpsOptions.includes(input.fps)) {
            throw new Error("请选择后台允许的输出帧率");
        }
        params.fps = input.fps;
    } else if (policy === "keep_source") {
        params.fps = undefined;
    } else {
        throw new Error("视频处理帧率策略无效，请联系管理员");
    }
    if (input.bitrate !== undefined) {
        if (!Number.isFinite(input.bitrate) || !Number.isInteger(input.bitrate) || input.bitrate < 10 || input.bitrate > 150000) {
            throw new Error("精确码率需为 10-150000 之间的整数（kbps）");
        }
        params.bitrate = input.bitrate;
    } else if (input.bitrateLevel !== undefined) {
        if (!BITRATE_LEVELS.has(input.bitrateLevel)) throw new Error("码率档位仅支持 low、medium、high");
        params.bitrateLevel = input.bitrateLevel;
    }
    const durationMs = node.metadata?.durationMs || 1000;
    const seconds = Math.max(1, Math.ceil(durationMs / 1000));
    const providerOptions = videoEnhanceProviderOptions(config, params);
    return {
        operation: "enhance",
        model,
        prompt: `画质增强（${resolution}）`,
        titleSuffix: `画质增强 ${resolution.toUpperCase()}`,
        seconds,
        sourceNodeId: node.id,
        source: videoProcessingSourceReference(node),
        config: resolvedConfigForModel(config, model, { videoMode: "enhance", vquality: resolution, videoSeconds: String(seconds) }),
        params,
        providerOptions,
        metadata: {
            sourceNodeId: node.id,
            model,
            resolution,
            ...(params.fps !== undefined ? { fps: params.fps } : {}),
            ...(params.bitrate !== undefined ? { bitrate: params.bitrate } : {}),
            ...(params.bitrateLevel ? { bitrateLevel: params.bitrateLevel } : {}),
        },
    };
}

function planDepth(config: AiConfig, node: CanvasNodeData, input: VideoDepthParams): VideoDepthPlan {
    const model = input.model.trim();
    if (!model || !videoProcessingModels(config, "depth").includes(model)) throw new Error("所选模型不支持相对深度或渠道不可用");
    const maxSeconds = videoDepthMaxSourceSeconds(config, model);
    const sourceError = videoDepthSourceError(node, maxSeconds);
    if (sourceError) throw new Error(sourceError);
    const durationMs = node.metadata?.durationMs || 1000;
    const seconds = Math.max(1, Math.ceil(durationMs / 1000));
    return {
        operation: "depth",
        model,
        prompt: "相对深度视频",
        titleSuffix: "相对深度",
        seconds,
        sourceNodeId: node.id,
        source: videoProcessingSourceReference(node),
        config: resolvedConfigForModel(config, model, { videoMode: "depth", vquality: "", size: "", videoSeconds: String(seconds) }),
        params: { model },
        providerOptions: {},
        metadata: { sourceNodeId: node.id, model },
    };
}

/** 增强/深度统一请求规划：模型/渠道能力、源时长与分辨率、帧率码率策略全部在提交前校验。 */
export function planVideoProcessingRequest(
    config: AiConfig,
    node: CanvasNodeData,
    request: { operation: "enhance"; params: VideoEnhanceParams } | { operation: "depth"; params: VideoDepthParams },
): VideoProcessingPlan {
    return request.operation === "enhance" ? planEnhance(config, node, request.params) : planDepth(config, node, request.params);
}

/** 重试处理结果节点时恢复操作类型与 providerOptions（不沿用普通生成模型规格）。 */
export function videoProcessingRetryMetadata(config: AiConfig, node: CanvasNodeData): { videoEditOperation?: string; providerOptions?: Record<string, Record<string, unknown>> } {
    const enhance = node.metadata?.videoEnhance;
    if (enhance) {
        return {
            videoEditOperation: "enhance",
            providerOptions: videoEnhanceProviderOptions(config, {
                model: enhance.model,
                fps: enhance.fps,
                bitrateLevel: enhance.bitrateLevel,
                bitrate: enhance.bitrate,
            }),
        };
    }
    if (node.metadata?.videoDepth) return { videoEditOperation: "depth" };
    return {};
}
