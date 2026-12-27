import { imageLayerDecomposition } from "@/shared/lib/catalog-capability";
import { catalogImageProfile, type CatalogImageProfile } from "@/shared/lib/model-image-capability";
import { catalogCapabilityConfigForModel, catalogVideoCapability } from "@/shared/lib/catalog-capability";
import { catalogModelCostFor, configuredModelMatchesCapability, type AiConfig } from "@/shared/lib/model-config-pure";

type CapabilitySelection = { model: string; channelId?: string };

type GenerationCapabilityRequest = {
    mode: "image" | "video" | "audio" | "text";
    imageCount?: number;
    videoCount?: number;
    audioCount?: number;
    textCount?: number;
    hasMask?: boolean;
    /** 非底图图层需要真实透明输出。 */
    requiresTransparentOutput?: boolean;
    strategy?: "single" | "native-layer-decomposition" | "layered-layer-generation";
    /** 允许显式增加本地/额外去背景步骤，而不是静默改模型。 */
    allowBackgroundRemovalPostProcess?: boolean;
};

type CapabilityGapCode =
    | "missing-model"
    | "model-unavailable"
    | "media-input-unsupported"
    | "image-capacity-exceeded"
    | "mask-unsupported"
    | "transparent-output-unsupported"
    | "native-decomposition-unavailable"
    | "layered-generation-unavailable"
    | "text-input-unsupported"
    | "video-input-unsupported"
    | "audio-input-unsupported";

type CapabilityGap = { code: CapabilityGapCode; message: string };

type ImageExecutionCapabilities = {
    available: boolean;
    acceptsReferenceImages: boolean;
    maxReferenceImages: number;
    supportsMask: boolean;
    supportsTransparentOutput: boolean;
    supportsNativeLayerDecomposition: boolean;
    /** 可接收参考图编辑即可作为逐层生成策略候选；不是原生拆层能力。 */
    supportsLayeredGeneration: boolean;
    maxOutputs: number;
    /** 原生拆层协议名称，仅用于诊断展示，不按模型名称推断。 */
    nativeDecompositionProtocol: string;
};

type GenerationCapabilityAssessment = {
    eligible: boolean;
    gaps: CapabilityGap[];
    capabilities?: ImageExecutionCapabilities;
    needsBackgroundRemovalPostProcess: boolean;
};

function positiveCount(value: unknown) {
    const count = Number(value ?? 0);
    return Number.isFinite(count) && count > 0 ? Math.floor(count) : 0;
}

function textCapability(config: AiConfig, selection: CapabilitySelection) {
    return catalogCapabilityConfigForModel(config, selection.model, selection.channelId || config.textChannelId)?.text as
        | { references?: { maxImages?: number }; image?: { references?: { maxImages?: number } } }
        | undefined;
}

function textMaxImages(config: AiConfig, selection: CapabilitySelection) {
    const text = textCapability(config, selection);
    const explicit = Number(text?.references?.maxImages ?? text?.image?.references?.maxImages ?? NaN);
    return Number.isFinite(explicit) ? Math.max(0, Math.floor(explicit)) : 0;
}

export function imageExecutionCapabilities(config: AiConfig, model: string, channelId?: string): ImageExecutionCapabilities {
    const cost = catalogModelCostFor(config, model, channelId || config.imageChannelId);
    const profile: CatalogImageProfile | null = cost ? catalogImageProfile(config, model, channelId || config.imageChannelId) : null;
    if (!cost || !profile) {
        return {
            available: false,
            acceptsReferenceImages: false,
            maxReferenceImages: 0,
            supportsMask: false,
            supportsTransparentOutput: false,
            supportsNativeLayerDecomposition: false,
            supportsLayeredGeneration: false,
            maxOutputs: 0,
            nativeDecompositionProtocol: "",
        };
    }
    const rawProtocol = catalogModelCostFor(config, model, channelId || config.imageChannelId)?.protocol || "";
    const nativeProtocol = rawProtocol === "image-tools-layer-decomposition" ? "image-tools" : imageLayerDecomposition(profile) ? "seedream" : "";
    const maxReferenceImages = Math.max(0, Math.floor(Number(profile.references.maxImages || 0)));
    const acceptsReferenceImages = maxReferenceImages > 0;
    return {
        available: true,
        acceptsReferenceImages,
        maxReferenceImages,
        supportsMask: acceptsReferenceImages && profile.references.maskSupported === true,
        supportsTransparentOutput: profile.transparentBackground.supported === true,
        supportsNativeLayerDecomposition: nativeProtocol !== "",
        supportsLayeredGeneration: acceptsReferenceImages,
        maxOutputs: Math.max(1, Math.floor(Number(profile.maxOutputs || 1))),
        nativeDecompositionProtocol: nativeProtocol,
    };
}

function imageGaps(capabilities: ImageExecutionCapabilities, request: GenerationCapabilityRequest, gaps: CapabilityGap[]) {
    const imageCount = positiveCount(request.imageCount);
    if (request.videoCount && positiveCount(request.videoCount) > 0) {
        gaps.push({ code: "video-input-unsupported", message: "所选图片模型不支持参考视频输入" });
    }
    if (request.audioCount && positiveCount(request.audioCount) > 0) {
        gaps.push({ code: "audio-input-unsupported", message: "所选图片模型不支持参考音频输入" });
    }
    if (!capabilities.available) {
        gaps.push({ code: "model-unavailable", message: "未找到所选图片模型的能力描述" });
        return false;
    }
    if (imageCount > 0 && !capabilities.acceptsReferenceImages) {
        gaps.push({ code: "media-input-unsupported", message: "所选模型不支持参考图片输入" });
    }
    if (imageCount > capabilities.maxReferenceImages && capabilities.maxReferenceImages >= 0 && imageCount > 0) {
        gaps.push({ code: "image-capacity-exceeded", message: `参考图片数量超过所选模型上限 ${capabilities.maxReferenceImages} 张` });
    }
    if (request.hasMask && !capabilities.supportsMask) {
        gaps.push({ code: "mask-unsupported", message: "所选模型不支持蒙版编辑" });
    }
    if (request.strategy === "native-layer-decomposition" && !capabilities.supportsNativeLayerDecomposition) {
        gaps.push({ code: "native-decomposition-unavailable", message: "所选模型未声明原生一次多层拆分能力" });
    }
    if (request.strategy === "layered-layer-generation" && !capabilities.supportsLayeredGeneration) {
        gaps.push({ code: "layered-generation-unavailable", message: "所选图片模型不能接收参考图，无法逐层生成" });
    }
    return true;
}

/** 模型能力判定：参数面板、拆层策略、报价和提交都使用同一描述；不按模型名称猜能力。 */
export function assessGenerationCapability(config: AiConfig, selection: CapabilitySelection, request: GenerationCapabilityRequest): GenerationCapabilityAssessment {
    const model = selection.model?.trim() || "";
    if (!model) return { eligible: false, gaps: [{ code: "missing-model", message: "尚未选择模型" }], needsBackgroundRemovalPostProcess: false };
    const gaps: CapabilityGap[] = [];
    let capabilities: ImageExecutionCapabilities | undefined;
    if (!configuredModelMatchesCapability(config, model, request.mode)) {
        gaps.push({ code: "model-unavailable", message: "所选模型不在当前可用模型中" });
    }
    if (request.mode === "image") {
        capabilities = imageExecutionCapabilities(config, model, selection.channelId);
        imageGaps(capabilities, request, gaps);
        const needsBackgroundRemovalPostProcess = Boolean(request.requiresTransparentOutput && capabilities.available && !capabilities.supportsTransparentOutput);
        if (request.requiresTransparentOutput) {
            if (!capabilities.available || !capabilities.acceptsReferenceImages) {
                if (!gaps.some((gap) => gap.code === "media-input-unsupported" || gap.code === "model-unavailable")) {
                    gaps.push({ code: "transparent-output-unsupported", message: "所选模型不能提取或输出透明图层" });
                }
            } else if (needsBackgroundRemovalPostProcess && !request.allowBackgroundRemovalPostProcess) {
                gaps.push({ code: "transparent-output-unsupported", message: "所选模型不直接输出透明背景，需要另行确认去背景处理" });
            }
        }
        return { eligible: gaps.length === 0, gaps, capabilities, needsBackgroundRemovalPostProcess };
    }
    if (request.mode === "video") {
        const video = catalogVideoCapability(config, model, selection.channelId || config.videoChannelId);
        if (!video) {
            gaps.push({ code: "model-unavailable", message: "未找到所选视频模型的能力描述" });
        } else {
            const maxImages = Math.max(0, Math.floor(Number(video.references?.maxImages || 0)));
            const maxVideos = Math.max(0, Math.floor(Number(video.references?.maxVideos || 0)));
            const maxAudios = Math.max(0, Math.floor(Number(video.references?.maxAudios || 0)));
            if (positiveCount(request.imageCount) > maxImages) gaps.push({ code: "image-capacity-exceeded", message: `参考图片数量超过所选模型上限 ${maxImages} 张` });
            if (positiveCount(request.videoCount) > maxVideos) gaps.push({ code: "video-input-unsupported", message: "参考视频数量超过所选模型上限" });
            if (positiveCount(request.audioCount) > maxAudios) gaps.push({ code: "audio-input-unsupported", message: "参考音频数量超过所选模型上限" });
            if (request.hasMask) gaps.push({ code: "mask-unsupported", message: "视频模型不支持图片蒙版编辑" });
        }
        return { eligible: gaps.length === 0, gaps, needsBackgroundRemovalPostProcess: false };
    }
    if (request.mode === "text") {
        const maxImages = textMaxImages(config, selection);
        if (positiveCount(request.imageCount) > maxImages) {
            gaps.push({
                code: maxImages <= 0 ? "media-input-unsupported" : "image-capacity-exceeded",
                message: maxImages <= 0 ? "所选文本模型未配置识图输入" : `参考图片数量超过所选模型上限 ${maxImages} 张`,
            });
        }
        if (request.strategy === "native-layer-decomposition" || request.strategy === "layered-layer-generation") {
            gaps.push({ code: "native-decomposition-unavailable", message: "文本识图只负责规划，不能作为图片拆层执行模型" });
        }
        return { eligible: gaps.length === 0, gaps, needsBackgroundRemovalPostProcess: false };
    }
    return { eligible: gaps.length === 0, gaps, needsBackgroundRemovalPostProcess: false };
}

