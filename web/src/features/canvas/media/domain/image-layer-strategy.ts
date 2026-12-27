import { imageLayerDecomposition } from "@/shared/lib/catalog-capability";
import { catalogImageProfile } from "@/shared/lib/model-image-capability";
import { catalogModelProtocol, type AiConfig } from "@/shared/lib/model-config-pure";
import { assessGenerationCapability, imageExecutionCapabilities } from "@/features/canvas/lib/model-capability-resolution";

export const LAYER_DECOMPOSITION_PROTOCOL = "image-tools-layer-decomposition";
export const IMAGE_LAYER_REGION_INSTRUCTIONS =
    "若目标含 <bbox>左 上 右 下</bbox>，它是整张参考图的 0–1000 相对坐标，不是像素：像素 x=坐标×参考图宽度/1000，像素 y=坐标×参考图高度/1000。区域只用于定位本层，不能把该区域裁成新画布、居中或放大；保持原始画布和对象位置。";

export type ImageLayerRegion = {
    bbox: [number, number, number, number];
    shape: "rect" | "rounded-rect" | "ellipse";
    /** 圆角半径相对于短边，与规划预览尺寸无关。 */
    radiusRatio?: number;
};

export type ImageLayerExtraction = {
    method: "generate" | "source" | "source-region";
    region?: ImageLayerRegion;
};

export type ImageLayerGeneration = { prompt: string; background: "opaque" | "transparent" };
export type ImageLayerSource = { dataUrl: string; storageKey?: string; mimeType?: string };
export type ImageLayerBackgroundPatch = { source: ImageLayerSource; regions: ImageLayerRegion[] };

export function validateImageLayerRegion(value: ImageLayerRegion): ImageLayerRegion {
    const box = value?.bbox;
    if (!Array.isArray(box) || box.length !== 4 || box.some((n) => !Number.isFinite(n) || n < 0 || n > 1000) || box[2] - box[0] < 2 || box[3] - box[1] < 2) {
        throw new Error("原图提取区域无效，请在原图框选或填写 0–1000 的左、上、右、下坐标");
    }
    if (!["rect", "rounded-rect", "ellipse"].includes(value.shape)) throw new Error("原图提取区域形状无效");
    if (value.shape === "rounded-rect" && (typeof value.radiusRatio !== "number" || !Number.isFinite(value.radiusRatio) || value.radiusRatio < 0 || value.radiusRatio > 0.5)) {
        throw new Error("圆角比例必须在 0–0.5 之间");
    }
    return { bbox: [...box] as ImageLayerRegion["bbox"], shape: value.shape, ...(value.shape === "rounded-rect" ? { radiusRatio: value.radiusRatio } : {}) };
}

/** 未指定策略时沿用模型路径；无效的显式策略不能回退为付费调用。 */
export function resolveImageLayerExtractions(count: number, input?: ImageLayerExtraction[], removals?: boolean[]) {
    if (!Number.isInteger(count) || count < 2 || count > 8 || (input && input.length !== count) || (removals && removals.length !== count)) {
        throw new Error("拆层方式与目标数量不一致");
    }
    return Array.from({ length: count }, (_, index): ImageLayerExtraction => {
        const extraction: ImageLayerExtraction = input ? input[index] : { method: "generate" };
        if (!extraction || typeof extraction !== "object") throw new Error(`第 ${index + 1} 层提取方式缺失`);
        if (extraction.method === "generate") return { method: "generate" };
        if (extraction.method === "source" && index === 0) {
            if (removals?.some((remove, i) => i > 0 && remove)) throw new Error("保留原图底图时不能同时移除对象，请改用模型修补底图或取消移除");
            return { method: "source" };
        }
        if (extraction.method === "source-region" && index > 0 && extraction.region) return { method: "source-region", region: validateImageLayerRegion(extraction.region) };
        throw new Error(`第 ${index + 1} 层提取方式或区域无效，请核对后再开始拆分`);
    });
}

export function imageLayerExtractionTargets(targets: string[], extractions: ImageLayerExtraction[]) {
    return targets.map((target, index) =>
        extractions[index]?.method === "source-region" && extractions[index].region
            ? `${target.replace(/，?区域\s*<bbox>[^<]*<\/bbox>/g, "").trim()}，区域 <bbox>${extractions[index].region!.bbox.join(" ")}</bbox>`
            : target,
    );
}

/** 被移除且具有明确原图区域的对象范围：用于约束背景修补提示，不改变原件。 */
export function imageLayerBackgroundPatchRegions(extractions: ImageLayerExtraction[], removals: boolean[]): ImageLayerRegion[] {
    if (extractions[0]?.method !== "generate") return [];
    const indices = removals.flatMap((remove, i) => (i > 0 && remove ? [i] : []));
    if (!indices.length || indices.some((i) => extractions[i]?.method !== "source-region" || !extractions[i].region)) return [];
    return indices.map((i) => validateImageLayerRegion(extractions[i].region!));
}

/** 只有所有待移除对象均有明确几何区域时，才限制生成底图的改动范围。 */
export function imageLayerBackgroundPatch(source: ImageLayerSource, extractions: ImageLayerExtraction[], removals: boolean[]): ImageLayerBackgroundPatch | undefined {
    const regions = imageLayerBackgroundPatchRegions(extractions, removals);
    if (!regions.length) return;
    return { source, regions };
}

export function imageLayerModelCalls(extractions: ImageLayerExtraction[], removal: boolean) {
    return extractions.reduce((sum, extraction, i) => sum + (extraction.method === "generate" ? 1 + (i > 0 && removal ? 1 : 0) : 0), 0);
}

/** 每层只有本层提示词和透明度；模型、尺寸、质量和张数仍由用户配置及源图决定。 */
export function parseImageLayerGeneration(value: unknown, index: number): ImageLayerGeneration {
    if (!value || typeof value !== "object" || Array.isArray(value)) throw new Error(`规划第 ${index + 1} 层缺少独立生成参数，未提交拆图任务`);
    const item = value as Record<string, unknown>;
    if (typeof item.prompt !== "string" || !item.prompt.trim() || item.prompt.length > 2400) throw new Error(`规划第 ${index + 1} 层的独立提示词无效，未提交拆图任务`);
    const background = index === 0 ? "opaque" : "transparent";
    if (item.background !== background) throw new Error(`规划第 ${index + 1} 层的透明度参数与图层角色冲突，未提交拆图任务`);
    if (Object.keys(item).some((key) => key !== "prompt" && key !== "background")) throw new Error(`规划第 ${index + 1} 层包含不支持的生成参数，未提交拆图任务`);
    return { prompt: item.prompt.trim(), background };
}

export function imageLayerGenerationConfig(config: AiConfig, generation: ImageLayerGeneration, index: number): AiConfig {
    const validated = parseImageLayerGeneration(generation, index);
    return { ...config, count: "1", transparentBackground: validated.background === "transparent" ? "true" : "false" };
}

export function experimentalLayerPrompt(generation: ImageLayerGeneration, bbox?: [number, number, number, number]) {
    const contract =
        generation.background === "opaque"
            ? "这是完整、不透明的背景底图，每个像素必须 alpha=255。移除指定对象并补全遮挡处，保留其他环境、底色、光照、纹理和设计结构。待移除对象若是完整照片、卡片或面板，移除整块及内部内容；补全为原有底色或环境，不重新添加已移除对象，不添加不存在的物体。不要透明背景或半透明底图。"
            : "这是独立透明对象：仅保留本层目标，去除非目标内容，空白区域必须为真实 alpha=0，保留自然边缘与接地阴影。目标若为整张照片、卡片或面板，复制整块面板的全部原始内容（主体、内部场景、边框与圆角），内部保持不透明，只让面板外透明；不做面板内部主体抠图，不把面板里的主体单独放大。";
    return `本次仅输出一张独立图层。${contract}\n本层任务：${generation.prompt}${bbox ? `\n本层定位区域 <bbox>${bbox.join(" ")}</bbox>。` : ""}\n${IMAGE_LAYER_REGION_INSTRUCTIONS}保持参考图完整画布尺寸、原始位置、比例和细节，不扩图、不裁切、不居中重排。输出 PNG，不要拼版、文字标注或绘制棋盘格。`;
}

/** OpenAI Images 的 false 默认可能仍是 auto；拆层底图明确请求 opaque。 */
export function imageLayerProviderMetadata(config: AiConfig, index: number) {
    const protocol = catalogModelProtocol(config, config.model, config.imageChannelId);
    return protocol === "openai-image" ? { providerOptions: { [protocol]: { background: index === 0 ? "opaque" : "transparent" } } } : {};
}

export function imageLayerRemovalPrompt(target: string) {
    return `移除图片背景，保留本层目标完整轮廓、细节和边缘，输出透明背景。目标为：${target}。${IMAGE_LAYER_REGION_INSTRUCTIONS}本次参考图片已经提取了这一层，只去除非目标内容。目标若为整张照片、卡片或面板，保留整块面板及其内部全部不透明场景、主体、边框与圆角，仅使面板外透明，不做照片内部主体抠图。保持参考图完整画布尺寸、目标位置、比例和接地阴影，不裁切、不居中、不重绘其他对象；输出 PNG，空白区域必须为 alpha=0，不要绘制棋盘格或纯色背景来冒充透明。`;
}

export type LayerDecompositionProtocol = "image-tools" | "seedream" | "";

function channelContainingModel(config: AiConfig, model: string, preferred?: string) {
    const channels = config.publicChannels || [];
    const preferredChannel = preferred ? channels.find((channel) => channel.id === preferred) : undefined;
    const matching = channels.find((channel) => (channel.modelCosts || []).some((cost) => cost.model === model) || (channel.models || []).includes(model));
    return preferredChannel || matching;
}

/** 专用 image-tools 协议优先；Seedream 兼容模型必须由模型能力明确开启 layerDecomposition。 */
export function layerDecompositionProtocol(config: AiConfig, model: string, channelId?: string): LayerDecompositionProtocol {
    const key = model.trim();
    if (!key) return "";
    const channel = channelContainingModel(config, key, channelId)?.id;
    const protocol = catalogModelProtocol(config, key, channel);
    if (protocol === LAYER_DECOMPOSITION_PROTOCOL) return "image-tools";
    const profile = catalogImageProfile(config, key, channel || config.imageChannelId);
    if (profile && imageLayerDecomposition(profile)) return "seedream";
    return "";
}

export function supportsLayerDecomposition(config: AiConfig, model: string) {
    return Boolean(model.trim()) && catalogModelProtocol(config, model, channelContainingModel(config, model)?.id) === LAYER_DECOMPOSITION_PROTOCOL;
}

export function supportsSeedreamLayerDecomposition(config: AiConfig, model: string) {
    return Boolean(model.trim()) && layerDecompositionProtocol(config, model) === "seedream";
}

export function supportsImageLayerDecompositionModel(config: AiConfig, model: string) {
    return Boolean(layerDecompositionProtocol(config, model));
}

type ImageLayerModelStrategy = "native" | "layered" | "";

/** 拆层执行模型策略：原生一次多层优先；普通参考图编辑模型可走逐层执行，不按名称猜测能力。 */
export function imageLayerModelStrategy(config: AiConfig, model: string, channelId?: string): ImageLayerModelStrategy {
    const key = model.trim();
    if (!key) return "";
    if (layerDecompositionProtocol(config, key, channelId)) return "native";
    return imageExecutionCapabilities(config, key, channelId).supportsLayeredGeneration ? "layered" : "";
}

export function supportsImageLayerLayeredModel(config: AiConfig, model: string, channelId?: string) {
    return imageLayerModelStrategy(config, model, channelId) === "layered";
}

/** 任意可执行拆层策略的图片模型（原生或逐层）。 */
export function supportsImageLayerExecutionModel(config: AiConfig, model: string, channelId?: string) {
    return imageLayerModelStrategy(config, model, channelId) !== "";
}


export function imageLayerLayeredGenerationError(config: AiConfig, model: string, channelId: string | undefined, options: { requiresTransparentOutput: boolean }) {
    const assessment = assessGenerationCapability(
        config,
        { model, ...(channelId ? { channelId } : {}) },
        {
            mode: "image",
            imageCount: 1,
            strategy: "layered-layer-generation",
            requiresTransparentOutput: options.requiresTransparentOutput,
        },
    );
    return assessment.eligible ? "" : assessment.gaps[0]?.message || "所选图片模型不能用于逐层拆分";
}

/** 逐层生成配置：保持模型与渠道，固定单层单张；不添加原生拆层参数，不静默改写模型。 */
export function imageLayerLayeredGenerationConfig(
    config: AiConfig,
    model: string,
    parameters?: { channelId?: string; size?: string; quality?: string },
): AiConfig {
    const key = model.trim();
    if (!key) throw new Error("请选择可用于图层拆分的图片模型");
    const channelId = parameters?.channelId?.trim() || channelConfigId(config, key) || config.imageChannelId || config.activeChannelId;
    if (!imageExecutionCapabilities(config, key, channelId).supportsLayeredGeneration) {
        throw new Error("所选模型不能接收参考图片，无法逐层生成");
    }
    return {
        ...config,
        model: key,
        imageModel: key,
        ...(channelId ? { imageChannelId: channelId, activeChannelId: channelId } : {}),
        ...(parameters?.size ? { size: parameters.size } : {}),
        ...(parameters?.quality ? { quality: parameters.quality } : {}),
        count: "1",
    };
}

function channelConfigId(config: AiConfig, model: string) {
    return config.publicChannels?.find((channel) => (channel.modelCosts || []).some((cost) => cost.model === model) || (channel.models || []).includes(model))?.id;
}

/** 图层拆分模型配置：固定单任务，保持选定渠道；Seedream 兼容模型按已声明能力开启拆层参数。 */
export function layerDecompositionConfig(
    config: AiConfig,
    model: string,
    parameters?: { channelId?: string; size?: string; quality?: string; maxImages?: number },
): AiConfig {
    const key = model.trim();
    if (!key) throw new Error("请选择支持图层拆分的图片模型");
    const channelId = channelContainingModel(config, key, parameters?.channelId)?.id || parameters?.channelId || config.imageChannelId || config.activeChannelId;
    const protocol = layerDecompositionProtocol(config, key, channelId);
    if (!protocol) throw new Error("请选择支持图层拆分的图片模型");
    const profile = catalogImageProfile(config, key, channelId);
    const declared = new Map((profile?.parameters || []).filter((field) => field.enabled !== false).map((field) => [field.name, field]));
    const imageParameters: Record<string, unknown> = { ...(config.imageParameters || {}) };
    if (protocol === "seedream") {
        if (declared.has("layerDecomposition")) imageParameters.layerDecomposition = true;
        if (declared.has("maxImages")) imageParameters.maxImages = Math.max(2, Math.min(10, parameters?.maxImages || 10));
        if (declared.has("layerSize")) imageParameters.layerSize = "auto";
        if (declared.has("outputFormat")) imageParameters.outputFormat = "png";
    }
    return {
        ...config,
        model: key,
        imageModel: key,
        ...(channelId ? { imageChannelId: channelId, activeChannelId: channelId } : {}),
        ...(parameters?.size ? { size: parameters.size } : {}),
        ...(parameters?.quality ? { quality: parameters.quality } : {}),
        count: "1",
        imageParameters: imageParameters as AiConfig["imageParameters"],
    };
}
