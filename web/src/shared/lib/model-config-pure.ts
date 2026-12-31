import type { ModelChannelProtocol } from "@/shared/lib/model-channel";
import type { ImageParameterValue } from "@/shared/types/image-capability";
import type { PublicCatalogModelTag, PublicCatalogPriceTier, PublicModelAvailability } from "@/shared/types/model-contracts";

export const PUBLIC_LOGICAL_CHANNEL_ID = "logical";

export type CatalogModelCost = {
    model: string;
    capability: string;
    protocol?: string;
    capabilityConfig?: Record<string, unknown>;
    logicalCapabilitySpec?: Record<string, unknown>;
    logicalModelId?: string;
    defaultOptions?: Record<string, string>;
    logicalPriceTiers?: PublicCatalogPriceTier[];
    billingMode?: string;
    displayPrice?: number;
    priceLabel?: string;
    available?: boolean;
    displayName?: string;
    channelLabel?: string;
    tags?: PublicCatalogModelTag[];
    description?: string;
    sortOrder?: number;
    icon?: string;
    availability?: PublicModelAvailability;
    referenceVideoBilling?: boolean;
};
export type VideoMultiPromptItem = { prompt: string; duration: string };
export type VideoElementReference = { id: string; kind: "image" | "video" | "audio"; name: string; type: string; dataUrl?: string; url?: string; storageKey?: string; bytes?: number; width?: number; height?: number; durationMs?: number };
export type VideoElementItem = { name: string; description: string; references: VideoElementReference[] };

export type AiConfig = {
    model: string;
    imageModel: string;
    videoModel: string;
    textModel: string;
    audioModel: string;
    audioVoice: string;
    audioFormat: string;
    audioSpeed: string;
    audioInstructions: string;
    audioMode?: "tts" | "unified_edit" | string;
    audioLanguage?: string;
    audioDialect?: string;
    transparentBackground?: string;
    videoSeconds: string;
    videoMode: string;
    videoNegativePrompt: string;
    videoMultiShot: string;
    videoShotType: string;
    videoMultiPrompt: VideoMultiPromptItem[];
    videoElementList: VideoElementItem[];
    vquality: string;
    videoGenerateAudio: string;
    videoWatermark: string;
    videoPromptExtend?: string;
    videoOutputFormat?: string;
    videoCameraFixed?: string;
    videoReturnLastFrame?: string;
    fpsBand?: string;
    videoCharacterOrientation: string;
    systemPrompt: string;
    models: string[];
    imageModels: string[];
    videoModels: string[];
    textModels: string[];
    audioModels: string[];
    quality: string;
    /** 合同 imageResolution / 宿主参数。 */
    imageResolution?: string;
    /** 合同 image.parameters 当前值（强类型 string | number | boolean，硬切写入 CreateTask input.imageParameters）。 */
    imageParameters: Record<string, ImageParameterValue>;
    /** 画布工作流自定义暴露字段值（键名为 `field:<nodeId>:<fieldName>`）。 */
    workflowFieldValues?: Record<string, unknown>;
    imageOutputFormat?: string;
    size: string;
    videoSize: string;
    count: string;
    canvasImageCount: string;
    systemPrompts: {
        image: string;
        video: string;
        text: string;
        workflow: string;
        workflowAgent: string;
    };
    publicChannels: Array<{
        id?: string;
        protocol?: ModelChannelProtocol | "";
        name?: string;
        baseUrl?: string;
        models?: string[];
        /** 目录模型单行真相源（硬切）。 */
        modelCosts?: CatalogModelCost[];
        timeout?: number;
        enabled?: boolean;
        remark?: string;
    }>;
    displayGroupOrder?: string[];
    /** 服务端只读公开策略投影：开启后对 PNG/JPEG/WebP 等可压缩位图前端拦截放宽至 32MiB（与后端自动压缩门槛一致）。 */
    imageCompressEnabled?: boolean;
    activeChannelId: string;
    imageChannelId: string;
    videoChannelId: string;
    textChannelId: string;
    audioChannelId: string;
};

export const CONFIG_STORE_KEY = "mfncanvas:ai_config_store";
export type ModelCapability = "image" | "video" | "text" | "audio";

export const defaultConfig: AiConfig = {
    model: "",
    imageModel: "",
    videoModel: "",
    textModel: "",
    audioModel: "",
    audioVoice: "alloy",
    audioFormat: "mp3",
    audioSpeed: "1",
    audioInstructions: "",
    audioMode: "tts",
    audioLanguage: "",
    audioDialect: "",
    transparentBackground: "",
    videoSeconds: "6",
    videoMode: "",
    videoNegativePrompt: "",
    videoMultiShot: "false",
    videoShotType: "intelligence",
    videoMultiPrompt: [{ prompt: "", duration: "1" }],
    videoElementList: [{ name: "", description: "", references: [] }],
    vquality: "720p",
    videoGenerateAudio: "true",
    videoWatermark: "false",
    videoPromptExtend: "",
    videoOutputFormat: "",
    videoCameraFixed: "",
    videoReturnLastFrame: "",
    fpsBand: "",
    videoCharacterOrientation: "video",
    systemPrompt: "",
    models: [],
    imageModels: [],
    videoModels: [],
    textModels: [],
    audioModels: [],
    quality: "auto",
    imageResolution: "",
    imageParameters: {},
    size: "1:1",
    videoSize: "16:9",
    count: "1",
    canvasImageCount: "1",
    systemPrompts: {
        image: "",
        video: "",
        text: "",
        workflow: "",
        workflowAgent: "",
    },
    publicChannels: [],
    activeChannelId: "",
    imageChannelId: "",
    videoChannelId: "",
    textChannelId: "",
    audioChannelId: "",
};

export function normalizeModelList(models: string[]) {
    return Array.from(new Set((models || []).map((model) => model.trim()).filter(Boolean)));
}

export function catalogModelCostFor(config: AiConfig, modelKey: string, channelId?: string): CatalogModelCost | null {
    const key = String(modelKey || "").trim();
    if (!key) return null;
    const channels = [...(config.publicChannels || [])];
    const preferred = channelId ? channels.find((channel) => channel.id === channelId) : undefined;
    const ordered = preferred ? [preferred, ...channels.filter((channel) => channel !== preferred)] : channels;
    for (const channel of ordered) {
        const cost = (channel.modelCosts || []).find((item) => item.model === key);
        if (cost) return cost;
    }
    return null;
}

export function modelIcon(config: AiConfig, model: string, channelId?: string) {
    return catalogModelCostFor(config, model, channelId)?.icon?.trim() || "";
}

/** 返回模型目录中配置的人类可读名称；未配置显示名时回退原始模型标识。 */
export function modelDisplayName(config: AiConfig, model: string, channelId?: string): string {
    const key = String(model || "").trim();
    if (!key) return "";
    return catalogModelCostFor(config, key, channelId)?.displayName?.trim() || key;
}

export function logicalModelIDForConfig(config: AiConfig, model = config.model, channelId?: string): string {
    const key = String(model || "").trim();
    if (!key) return "";
    const cost = catalogModelCostFor(config, key, channelId || channelIdForActiveModel({ ...config, model: key }));
    return cost?.logicalModelId?.trim() || "";
}

export function modelMatchesCapability(model: string, capability?: ModelCapability, _protocol = "", modelCosts: CatalogModelCost[] = []) {
    if (!capability) return true;
    const row = modelCosts.find((item) => item.model === model);
    return row?.capability === capability;
}

export function filterModelsByCapability(models: string[], capability?: ModelCapability, _protocol = "", modelCosts: CatalogModelCost[] = []) {
    return capability ? models.filter((model) => modelMatchesCapability(model, capability, "", modelCosts)) : models;
}

export function filterChannelModelsByCapability(
    channels: Array<{ models?: string[]; modelCosts?: CatalogModelCost[] }>,
    capability: ModelCapability,
    allowedModels?: string[],
) {
    const allowed = allowedModels ? new Set(allowedModels) : null;
    return normalizeModelList(channels.flatMap((channel) => filterModelsByCapability(channel.models || [], capability, "", channel.modelCosts || []))).filter((model) => !allowed || allowed.has(model));
}

export function configIncludesModelCapability(config: AiConfig, model: string, capability: ModelCapability) {
    const channels = [...(config.publicChannels || [])];
    return channels.some((channel) => (channel.models || []).includes(model) && modelMatchesCapability(model, capability, "", channel.modelCosts || []));
}

export function configuredModelMatchesCapability(config: AiConfig, model: string, capability: ModelCapability) {
    return selectableModelsByCapability(config, capability).includes(model);
}

export function selectableModelsByCapability(config: AiConfig, capability?: ModelCapability) {
    if (!capability) return config.models;
    const channels = [...(config.publicChannels || []).map((channel) => ({ ...channel, models: channel.models || [] }))];
    return filterChannelModelsByCapability(channels, capability, config.models);
}

export function resolveModelForCapability(config: AiConfig, currentModel: string | undefined, capability: ModelCapability) {
    const configuredModel = capability === "image" ? config.imageModel : capability === "video" ? config.videoModel : capability === "audio" ? config.audioModel : config.textModel;
    const selectableModels = selectableModelsByCapability(config, capability);
    const matches = (model: string | undefined) => Boolean(model && (selectableModels.includes(model) || configIncludesModelCapability(config, model, capability)));
    if (matches(currentModel)) return currentModel!;
    if (matches(configuredModel)) return configuredModel;
    return selectableModels[0] || "";
}

export function channelIdForActiveModel(config: AiConfig) {
    const channels = config.publicChannels || [];
    if (config.activeChannelId && channels.some((channel) => channel.id === config.activeChannelId && channel.models?.includes(config.model))) return config.activeChannelId;
    if (configIncludesModelCapability(config, config.model, "image") && config.imageChannelId) return config.imageChannelId;
    if (configIncludesModelCapability(config, config.model, "video") && config.videoChannelId) return config.videoChannelId;
    if (configIncludesModelCapability(config, config.model, "audio") && config.audioChannelId) return config.audioChannelId;
    if (configIncludesModelCapability(config, config.model, "text") && config.textChannelId) return config.textChannelId;
    if (config.activeChannelId) return config.activeChannelId;
    if (config.model === config.videoModel) return config.videoChannelId;
    if (config.model === config.textModel) return config.textChannelId;
    if (config.model === config.audioModel) return config.audioChannelId;
    return config.imageChannelId;
}

export function channelProtocolForConfig(config: AiConfig): ModelChannelProtocol {
    const channelId = channelIdForActiveModel(config);
    const protocol = catalogModelProtocol(config, config.model, channelId);
    if (protocol === "gemini" || protocol.startsWith("gemini-")) {
        return "gemini";
    }
    return "openai";
}

export function catalogModelProtocol(config: AiConfig, model: string, channelId?: string) {
    const key = model.trim();
    const cost = catalogModelCostFor(config, key, channelId);
    if (cost?.protocol) return cost.protocol;
    const channels = [...(config.publicChannels || [])];
    const preferred = channelId ? channels.find((channel) => channel.id === channelId) : undefined;
    const fallback = preferred || channels.find((channel) => (channel.models || []).includes(key));
    return fallback ? catalogProtocol(fallback, key) : "openai";
}

/** 只认 modelCosts[].protocol；无则按 channel.protocol（仅 gemini）回退为 openai。 */
export function catalogProtocol(channel: { protocol?: string; modelCosts?: CatalogModelCost[] }, model = "") {
    if (model) {
        const fromCost = (channel.modelCosts || []).find((item) => item.model === model)?.protocol;
        if (fromCost) return fromCost;
    }
    if (channel.protocol === "gemini") return "gemini";
    return "openai";
}
