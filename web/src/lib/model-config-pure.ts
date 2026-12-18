import type { ModelChannelProtocol } from "@/lib/model-channel";
import type { PublicCatalogPriceTier } from "@/services/api/model-catalog";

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
    icon?: string;
};
export type LocalModelChannel = {
    id: string;
    /** 渠道只做连接。执行协议在 channel_models，这里保持为空。 */
    protocol: ModelChannelProtocol | "";
    /** 模型目录格式：OpenAI /models 或 Gemini /v1beta/models */
    apiFormat?: "openai" | "gemini";
    name: string;
    baseUrl: string;
    apiKey: string;
    models: string[];
    /** 每模型协议/能力真相源（硬切，对齐影策 modelCosts）。 */
    modelCosts?: CatalogModelCost[];
};

export type VideoMultiPromptItem = { prompt: string; duration: string };
export type VideoElementReference = { id: string; kind: "image" | "video" | "audio"; name: string; type: string; dataUrl?: string; url?: string; storageKey?: string; bytes?: number; width?: number; height?: number; durationMs?: number };
export type VideoElementItem = { name: string; description: string; references: VideoElementReference[] };

export type AiConfig = {
    channelMode: "remote" | "local";
    baseUrl: string;
    apiKey: string;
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
    mimoVoiceDesignPrompt: string;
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
    fpsBand?: string;
    videoCharacterOrientation: string;
    systemPrompt: string;
    models: string[];
    imageModels: string[];
    videoModels: string[];
    textModels: string[];
    audioModels: string[];
    quality: string;
    /** 合同 imageResolution / 宿主参数（硬切与影策 preserveImageSettings 对齐）。 */
    imageResolution?: string;
    /** 合同 image.parameters 当前值（硬切写入 CreateTask input.imageParameters）。 */
    imageParameters: Record<string, string>;
    imageOutputFormat?: string;
    size: string;
    videoSize: string;
    count: string;
    canvasImageCount: string;
    timeout: string;
    apiMode: string;
    streamImages: string;
    streamPartialImages: string;
    responseFormatB64Json: string;
    codexCli: string;
    systemPrompts: {
        image: string;
        video: string;
        text: string;
        workflow: string;
        workflowAgent: string;
    };
    localChannels: LocalModelChannel[];
    publicChannels: Array<{
        id?: string;
        protocol?: LocalModelChannel["protocol"] | "";
        apiFormat?: "openai" | "gemini";
        name?: string;
        baseUrl?: string;
        models?: string[];
        /** 目录模型单行真相源（硬切）。 */
        modelCosts?: CatalogModelCost[];
        timeout?: number;
        enabled?: boolean;
        remark?: string;
    }>;
    activeChannelId: string;
    imageChannelId: string;
    videoChannelId: string;
    textChannelId: string;
    audioChannelId: string;
};

export const CONFIG_STORE_KEY = "mfncanvas:ai_config_store";
export type ModelCapability = "image" | "video" | "text" | "audio";

export const defaultConfig: AiConfig = {
    channelMode: "local",
    baseUrl: "https://api.openai.com",
    apiKey: "",
    model: "gpt-image-2",
    imageModel: "gpt-image-2",
    videoModel: "grok-imagine-video",
    textModel: "gpt-5.5",
    audioModel: "gpt-4o-mini-tts",
    audioVoice: "alloy",
    audioFormat: "mp3",
    audioSpeed: "1",
    audioInstructions: "",
    audioMode: "tts",
    audioLanguage: "",
    audioDialect: "",
    transparentBackground: "",
    mimoVoiceDesignPrompt: "",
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
    timeout: "600",
    apiMode: "images",
    streamImages: "",
    streamPartialImages: "1",
    responseFormatB64Json: "",
    codexCli: "",
    systemPrompts: {
        image: "",
        video: "",
        text: "",
        workflow: "",
        workflowAgent: "",
    },
    localChannels: [],
    publicChannels: [],
    activeChannelId: "",
    imageChannelId: "",
    videoChannelId: "",
    textChannelId: "",
    audioChannelId: "",
};

export function stripDeprecatedAiConfigFields<T extends Record<string, unknown>>(config: T): T {
    const next = { ...config };
    delete (next as { nodeRegenerateBehavior?: unknown }).nodeRegenerateBehavior;
    return next;
}

export function normalizeModelList(models: string[]) {
    return Array.from(new Set((models || []).map((model) => model.trim()).filter(Boolean)));
}

export function normalizeLocalChannels(config: Partial<AiConfig>): LocalModelChannel[] {
    const channels = Array.isArray(config.localChannels) ? config.localChannels : [];
    const normalized: LocalModelChannel[] = channels.map((channel, index) => {
        const models = Array.isArray(channel.models) ? channel.models.filter(Boolean) : [];
        return {
            id: channel.id || `local-${index + 1}`,
            name: typeof channel.name === "string" ? channel.name : `本地渠道 ${index + 1}`,
            baseUrl: channel.baseUrl || "",
            apiKey: channel.apiKey || "",
            models,
            modelCosts: Array.isArray(channel.modelCosts) ? channel.modelCosts.filter((item) => item?.model) : undefined,
            protocol: "" as const,
            apiFormat: channel.apiFormat === "gemini" ? "gemini" : "openai",
        };
    });
    if (!normalized.length) {
        normalized.push({
            id: "local-default",
            protocol: "",
            apiFormat: "openai",
            name: "本地直连",
            baseUrl: config.baseUrl || defaultConfig.baseUrl,
            apiKey: config.apiKey || "",
            models: Array.isArray(config.models) ? config.models.filter(Boolean) : [],
        });
    }
    return normalized;
}

export function catalogModelCostFor(config: AiConfig, modelKey: string, channelId?: string): CatalogModelCost | null {
    const key = String(modelKey || "").trim();
    if (!key) return null;
    const channels = [...(config.publicChannels || []), ...normalizeLocalChannels(config)];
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
    const channels = [...(config.publicChannels || []), ...normalizeLocalChannels(config)];
    return channels.some((channel) => (channel.models || []).includes(model) && modelMatchesCapability(model, capability, "", channel.modelCosts || []));
}

export function configuredModelMatchesCapability(config: AiConfig, model: string, capability: ModelCapability) {
    return selectableModelsByCapability(config, capability).includes(model);
}

export function selectableModelsByCapability(config: AiConfig, capability?: ModelCapability) {
    if (!capability) return config.models;
    const channels = [...(config.publicChannels || []).map((channel) => ({ ...channel, models: channel.models || [] })), ...normalizeLocalChannels(config)];
    return filterChannelModelsByCapability(channels, capability, config.models);
}

export function resolveModelForCapability(config: AiConfig, currentModel: string | undefined, capability: ModelCapability) {
    const configuredModel = capability === "image" ? config.imageModel : capability === "video" ? config.videoModel : capability === "audio" ? config.audioModel : config.textModel;
    const fallbackModel = capability === "image" ? defaultConfig.imageModel : capability === "video" ? defaultConfig.videoModel : capability === "audio" ? defaultConfig.audioModel : defaultConfig.textModel;
    const selectableModels = selectableModelsByCapability(config, capability);
    const matches = (model: string | undefined) => Boolean(model && (selectableModels.includes(model) || configIncludesModelCapability(config, model, capability)));
    if (matches(currentModel)) return currentModel!;
    if (matches(configuredModel)) return configuredModel;
    return selectableModels[0] || (matches(fallbackModel) ? fallbackModel : "");
}

export function resolveChannelMode(config: AiConfig): "remote" | "local" {
    const channelId = channelIdForActiveModel(config);
    if (channelId && (config.publicChannels || []).some((channel) => channel.id === channelId)) return "remote";
    if (channelId && normalizeLocalChannels(config).some((channel) => channel.id === channelId)) return "local";
    if (config.model) {
        const inPublic = (config.publicChannels || []).some((channel) => (channel.models || []).includes(config.model));
        if (inPublic) return "remote";
        const inLocal = normalizeLocalChannels(config).some((channel) => channel.models.includes(config.model));
        if (inLocal) return "local";
    }
    return config.channelMode === "local" ? "local" : "remote";
}

export function withResolvedChannelMode(config: AiConfig): AiConfig {
    const channelMode = resolveChannelMode(config);
    return channelMode === config.channelMode ? config : { ...config, channelMode };
}

export function channelIdForActiveModel(config: AiConfig) {
    const publicChannels = config.publicChannels || [];
    const localChannels = normalizeLocalChannels(config);
    const channels = [...publicChannels, ...localChannels];
    const selectedChannelId =
        config.model === config.imageModel ? config.imageChannelId : config.model === config.videoModel ? config.videoChannelId : config.model === config.audioModel ? config.audioChannelId : config.model === config.textModel ? config.textChannelId : "";
    const selectedChannel = channels.find((channel) => channel.id === selectedChannelId);
    if (config.activeChannelId && channels.some((channel) => channel.id === config.activeChannelId && channel.models?.includes(config.model))) return config.activeChannelId;
    if (selectedChannel && isGeminiLikeChannel(selectedChannel)) return selectedChannelId;
    if (!selectedChannel) {
        const geminiChannel = channels.find((channel) => isGeminiLikeChannel(channel) && (channel.models || []).includes(config.model));
        if (geminiChannel) return geminiChannel.id || "";
    }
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

export function localChannelForActiveModel(config: AiConfig) {
    const channels = normalizeLocalChannels(config);
    const preferredId = channelIdForActiveModel(config);
    return channels.find((channel) => channel.id === preferredId && channel.models.includes(config.model)) || channels.find((channel) => channel.models.includes(config.model)) || channels.find((channel) => channel.id === preferredId) || channels[0];
}

export function channelProtocolForConfig(config: AiConfig): ModelChannelProtocol {
    const channelId = channelIdForActiveModel(config);
    const publicChannel = (config.publicChannels || []).find((item) => item.id === channelId) || (resolveChannelMode(config) === "remote" ? (config.publicChannels || [])[0] : undefined);
    if (publicChannel) {
        return isGeminiLikeChannel(publicChannel) ? "gemini" : "openai";
    }
    const local = localChannelForActiveModel(config);
    if (!local) return "openai";
    return isGeminiLikeChannel(local) ? "gemini" : "openai";
}

export function catalogModelProtocol(config: AiConfig, model: string, channelId?: string) {
    const key = model.trim();
    const cost = catalogModelCostFor(config, key, channelId);
    if (cost?.protocol) return cost.protocol;
    const channels = [...(config.publicChannels || []), ...normalizeLocalChannels(config)];
    const preferred = channelId ? channels.find((channel) => channel.id === channelId) : undefined;
    const fallback = preferred || channels.find((channel) => (channel.models || []).includes(key));
    return fallback ? catalogProtocol(fallback, key) : "openai";
}

export function isGeminiLikeChannel(channel: { protocol?: string; apiFormat?: string }) {
    return channel.apiFormat === "gemini";
}

/** 只认 modelCosts[].protocol；无则按 apiFormat。不读 modelProtocols。 */
export function catalogProtocol(channel: { protocol?: string; apiFormat?: string; modelCosts?: CatalogModelCost[] }, model = "") {
    if (model) {
        const fromCost = (channel.modelCosts || []).find((item) => item.model === model)?.protocol;
        if (fromCost) return fromCost;
    }
    if (isGeminiLikeChannel(channel)) return "gemini";
    return "openai";
}

export function buildApiUrl(baseUrl: string, path: string) {
    let normalizedBaseUrl = baseUrl.trim().replace(/\/+$/, "");
    normalizedBaseUrl = normalizeVersionedBaseUrl(normalizedBaseUrl);
    const lowerBaseUrl = normalizedBaseUrl.toLowerCase();
    const apiBaseUrl = lowerBaseUrl.endsWith("/v1") || lowerBaseUrl.endsWith("/api/v3") || lowerBaseUrl.endsWith("/api/plan/v3") || lowerBaseUrl.endsWith("/api/paas/v4") ? normalizedBaseUrl : `${normalizedBaseUrl}/v1`;
    return `${apiBaseUrl}${path}`;
}

function normalizeVersionedBaseUrl(baseUrl: string) {
    try {
        const url = new URL(baseUrl);
        const path = url.pathname.replace(/\/+$/, "");
        const lowerPath = path.toLowerCase();
        for (const versionPath of ["/api/plan/v3", "/api/paas/v4"]) {
            const versionIndex = lowerPath.indexOf(versionPath);
            if (versionIndex < 0) continue;
            const end = versionIndex + versionPath.length;
            if (lowerPath.length !== end && lowerPath[end] !== "/") continue;
            url.pathname = path.slice(0, end);
            url.search = "";
            url.hash = "";
            return url.toString().replace(/\/+$/, "");
        }
        return baseUrl;
    } catch {
        return baseUrl;
    }
}
