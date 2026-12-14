"use client";

import { message } from "antd";
import { useMemo } from "react";
import { create } from "zustand";
import { persist } from "zustand/middleware";

import { CLOUD_CONFIG_MANAGED_MESSAGE } from "@/lib/auth-gate";
import type { ModelChannelProtocol } from "@/lib/model-channel";
import type { AdminPublicModelChannelInfo, PublicSettings } from "@/services/api/admin";
import {
    listPublicLogicalModels,
    stringDefaultOptions,
    type CapabilitySpec,
    type PublicLogicalModel,
    type PublicLogicalModelPriceTier,
} from "@/services/api/logical-models";
import { defaultImageParamsForModel } from "@/lib/model-image-capability";
import { enrichImageCapabilitySpec, projectCapabilityConfigFromSpec } from "@/lib/project-capability-config";
import { fetchModelCatalog, type ModelCatalogResponse, type PublicCatalogPriceTier } from "@/services/api/model-catalog";

export type CatalogModelCost = {
    model: string;
    capability: string;
    protocol?: string;
    capabilityConfig?: Record<string, unknown>;
    /** 仅 frontendModelsEnabled 时存在；渠道目录 SKU 走 capabilityConfig（影策 A）。 */
    logicalCapabilitySpec?: CapabilitySpec;
    logicalCapabilityProfiles?: CapabilitySpec[];
    defaultOptions?: Record<string, string>;
    logicalPriceTiers?: Array<PublicLogicalModelPriceTier | PublicCatalogPriceTier>;
    displayPrice?: number;
    priceLabel?: string;
    available?: boolean;
    displayName?: string;
    channelLabel?: string;
    logicalModelId?: string;
    pricePolicy?: string;
    billingMode?: string;
    referenceVideoBilling?: boolean;
};
import { apiGet } from "@/services/api/request";
import { useAccountCenterStore } from "@/stores/use-account-center-store";
import { useUserStore } from "@/stores/use-user-store";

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
    modelCapabilities?: ModelCapabilities;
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
    nodeRegenerateBehavior: "new-node" | "overwrite";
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
        modelCapabilities?: ModelCapabilities;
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
export type ModelCapabilities = Partial<Record<string, ModelCapability>>;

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
    nodeRegenerateBehavior: "new-node",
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

type ConfigStore = {
    config: AiConfig;
    publicSettings: PublicSettings | null;
    isPublicSettingsLoading: boolean;
    isConfigOpen: boolean;
    shouldPromptContinue: boolean;
    updateConfig: <K extends keyof AiConfig>(key: K, value: AiConfig[K]) => void;
    loadPublicSettings: () => Promise<void>;
    isAiConfigReady: (config: AiConfig, model: string) => boolean;
    openConfigDialog: (shouldPromptContinue?: boolean) => void;
    setConfigDialogOpen: (isOpen: boolean) => void;
    clearPromptContinue: () => void;
};

export const FRONTEND_MODELS_CHANNEL_ID = "frontend-models";

function mergeLogicalModelsIntoSettings(
    modelChannel: PublicSettings["modelChannel"],
    models: PublicLogicalModel[],
): PublicSettings["modelChannel"] {
    const modelCosts: CatalogModelCost[] = [];
    const modelCapabilities: ModelCapabilities = {};
    for (const item of models || []) {
        if (!item?.available || !item.modelKey) continue;
        const defaults = stringDefaultOptions(item.defaultOptions);
        const logicalCapabilitySpec = enrichImageCapabilitySpec(item.capabilitySpec, item.capabilityProfiles);
        const projected = projectCapabilityConfigFromSpec(logicalCapabilitySpec, defaults);
        // Spec 投影优先；仅当 Spec 缺失/投影为空时回退渠道侧 capabilityConfig。
        const capabilityConfig =
            projected ||
            (item.capabilityConfig && typeof item.capabilityConfig === "object" ? item.capabilityConfig : undefined);
        modelCapabilities[item.modelKey] = item.capability as ModelCapability;
        modelCosts.push({
            model: item.modelKey,
            capability: item.capability,
            protocol: item.protocol || "",
            capabilityConfig,
            logicalCapabilitySpec,
            logicalCapabilityProfiles: item.capabilityProfiles || [],
            defaultOptions: defaults,
            logicalPriceTiers: item.priceTiers || [],
            displayPrice: item.displayPrice,
            priceLabel: item.priceLabel,
            available: item.available,
            displayName: item.displayName,
            logicalModelId: item.id,
            pricePolicy: item.pricePolicy,
            billingMode: item.billingMode,
            referenceVideoBilling: item.referenceVideoBilling,
        });
    }
    return {
        ...modelChannel,
        channels: modelCosts.length
            ? [{
                id: FRONTEND_MODELS_CHANNEL_ID,
                apiFormat: "openai",
                name: "",
                baseUrl: "",
                models: modelCosts.map((item) => item.model),
                modelCapabilities,
                modelCosts,
                timeout: 600,
                enabled: true,
                remark: "",
            }]
            : [],
    };
}

function mergeModelCatalogIntoSettings(
    modelChannel: PublicSettings["modelChannel"],
    catalog: ModelCatalogResponse,
): PublicSettings["modelChannel"] {
    const catalogChannels = (catalog.channels || []).map((channel) => {
        const modelCosts: CatalogModelCost[] = [];
        const modelCapabilities: ModelCapabilities = {};
        for (const item of channel.models || []) {
            if (!item.available || !item.modelKey) continue;
            modelCapabilities[item.modelKey] = item.capability as ModelCapability;
            modelCosts.push({
                model: item.modelKey,
                capability: item.capability,
                protocol: item.protocol || "",
                capabilityConfig: item.capabilityConfig && typeof item.capabilityConfig === "object" ? item.capabilityConfig : undefined,
                defaultOptions: stringDefaultOptions(item.defaultOptions),
                logicalPriceTiers: item.priceTiers || [],
                displayPrice: item.displayPrice,
                priceLabel: item.priceLabel,
                available: item.available,
                displayName: item.displayName,
                channelLabel: item.channelLabel,
            });
        }
        return {
            id: channel.id,
            apiFormat: (channel.apiFormat === "gemini" ? "gemini" : "openai") as "openai" | "gemini",
            name: channel.displayName || channel.name || "",
            baseUrl: "",
            models: modelCosts.map((item) => item.model),
            modelCapabilities,
            modelCosts,
            timeout: 600,
            enabled: true,
            remark: "",
        };
    });
    return {
        ...modelChannel,
        channels: catalogChannels,
    };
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

/** 选模时用合同 defaultOptions 覆盖脏全局默认（硬切，不做读时兼容换算）。 */
export function applyCatalogDefaultOptions(config: AiConfig, modelKey: string, channelId?: string): Partial<AiConfig> {
    const cost = catalogModelCostFor(config, modelKey, channelId);
    const defaults = cost?.defaultOptions || {};
    const patch: Partial<AiConfig> = {};
    if (defaults.size) {
        patch.size = defaults.size;
        if (cost?.capability === "video") patch.videoSize = defaults.size;
    }
    if (defaults.vquality) patch.vquality = defaults.vquality;
    if (defaults.resolution && !defaults.vquality) patch.vquality = defaults.resolution;
    if (defaults.videoSeconds) patch.videoSeconds = defaults.videoSeconds;
    if (defaults.seconds && !defaults.videoSeconds) patch.videoSeconds = defaults.seconds;
    if (defaults.videoGenerateAudio) patch.videoGenerateAudio = defaults.videoGenerateAudio;
    if (defaults.quality) patch.quality = defaults.quality;
    if (defaults.count) patch.count = defaults.count;
    if (cost?.capability === "image") Object.assign(patch, defaultImageParamsForModel(config, modelKey, channelId));
    if (defaults.operation && defaults.operation !== "std" && defaults.operation !== "normal") {
        patch.videoMode = defaults.operation;
    } else if (cost?.capability === "video") {
        patch.videoMode = "";
    }
    return patch;
}

function resolveEffectiveConfig(config: AiConfig, modelChannel: PublicSettings["modelChannel"] | null, canUseLocalChannel: boolean, loggedIn: boolean) {
    const publicChannels = modelChannel?.channels || [];
    const localChannels = normalizeLocalChannels(config);
    const localModelChannels = localChannels;
    const canLocal = loggedIn && canUseLocalChannel;
    const remoteModels = normalizeModelList(publicChannels.flatMap((channel) => channel.models || []));
    const remoteTextModels = modelChannel ? filterChannelModelsByCapability(publicChannels, "text") : [];
    const remoteImageModels = modelChannel ? filterChannelModelsByCapability(publicChannels, "image") : [];
    const remoteVideoModels = modelChannel ? filterChannelModelsByCapability(publicChannels, "video") : [];
    const remoteAudioModels = modelChannel ? filterChannelModelsByCapability(publicChannels, "audio") : [];
    const localTextModels = filterChannelModelsByCapability(localModelChannels, "text");
    const localImageModels = filterChannelModelsByCapability(localModelChannels, "image");
    const localVideoModels = filterChannelModelsByCapability(localModelChannels, "video");
    const localAudioModels = filterChannelModelsByCapability(localModelChannels, "audio");
    const textModels = canLocal ? normalizeModelList([...remoteTextModels, ...localTextModels]) : remoteTextModels;
    const imageModels = canLocal ? normalizeModelList([...remoteImageModels, ...localImageModels]) : remoteImageModels;
    const videoModels = canLocal ? normalizeModelList([...remoteVideoModels, ...localVideoModels]) : remoteVideoModels;
    const audioModels = canLocal ? normalizeModelList([...remoteAudioModels, ...localAudioModels]) : remoteAudioModels;
    const models = canLocal ? normalizeModelList([...remoteModels, ...localModelChannels.flatMap((channel) => channel.models)]) : remoteModels;
    const fallbackTextModel = validDefault(modelChannel?.defaultTextModel || "", remoteTextModels) || remoteTextModels[0] || (canLocal ? localTextModels[0] || "" : "");
    const fallbackModel = validDefault(modelChannel?.defaultModel || "", remoteTextModels) || fallbackTextModel;
    const fallbackImageModel = validDefault(modelChannel?.defaultImageModel || "", remoteImageModels) || remoteImageModels[0] || (canLocal ? localImageModels[0] || "" : "");
    const fallbackVideoModel = validDefault(modelChannel?.defaultVideoModel || "", remoteVideoModels) || remoteVideoModels[0] || (canLocal ? localVideoModels[0] || "" : "");
    const fallbackAudioModel = validDefault(modelChannel?.defaultAudioModel || "", remoteAudioModels) || remoteAudioModels[0] || (canLocal ? localAudioModels[0] || "" : "");
    const next: AiConfig = {
        ...config,
        localChannels,
        publicChannels: publicChannels as AiConfig["publicChannels"],
        models,
        imageModels,
        videoModels,
        textModels,
        audioModels,
        model: textModels.includes(config.model) ? config.model : fallbackModel,
        imageModel: imageModels.includes(config.imageModel) ? config.imageModel : fallbackImageModel,
        videoModel: videoModels.includes(config.videoModel) ? config.videoModel : fallbackVideoModel,
        textModel: textModels.includes(config.textModel) ? config.textModel : fallbackTextModel || fallbackModel,
        audioModel: audioModels.includes(config.audioModel) ? config.audioModel : fallbackAudioModel,
        channelMode: "remote",
    };
    if (!canLocal && modelChannel) {
        next.streamImages = modelChannel.streamImages ? "1" : "";
        next.responseFormatB64Json = modelChannel.responseFormatB64Json ? "1" : "";
        next.codexCli = modelChannel.codexCli ? "1" : "";
        next.videoGenerateAudio = modelChannel.videoGenerateAudio ? "true" : "false";
        next.canvasImageCount = remoteCanvasImageCount(modelChannel.canvasImageCount);
        next.nodeRegenerateBehavior = modelChannel.nodeRegenerateBehavior === "overwrite" ? "overwrite" : "new-node";
        next.systemPrompt = "";
        next.systemPrompts = { ...defaultConfig.systemPrompts, ...(modelChannel.systemPrompts || {}) };
        next.imageChannelId = preferPublicChannelId(next, next.imageModel, next.imageChannelId, "image");
        next.videoChannelId = preferPublicChannelId(next, next.videoModel, next.videoChannelId, "video");
        next.textChannelId = preferPublicChannelId(next, next.textModel, next.textChannelId, "text");
        next.audioChannelId = preferPublicChannelId(next, next.audioModel, next.audioChannelId, "audio");
    } else if (canLocal) {
        next.imageChannelId = preferUnifiedChannelId(next, next.imageModel, next.imageChannelId, "image");
        next.videoChannelId = preferUnifiedChannelId(next, next.videoModel, next.videoChannelId, "video");
        next.textChannelId = preferUnifiedChannelId(next, next.textModel, next.textChannelId, "text");
        next.audioChannelId = preferUnifiedChannelId(next, next.audioModel, next.audioChannelId, "audio");
    }
    next.channelMode = resolveChannelMode(next);
    return next;
}

function preferPublicChannelId(config: AiConfig, model: string, currentId: string, capability: ModelCapability) {
    const channels = config.publicChannels || [];
    const matching = channels.filter((channel) => filterModelsByCapability(channel.models || [], capability, catalogProtocol(channel, model), channel.modelCapabilities).includes(model));
    return matching.find((channel) => channel.id === currentId)?.id || matching[0]?.id || currentId || "";
}

function preferUnifiedChannelId(config: AiConfig, model: string, currentId: string, capability: ModelCapability) {
    const publicChannels = config.publicChannels || [];
    const localChannels = normalizeLocalChannels(config);
    const matching = [
        ...publicChannels.filter((channel) => filterModelsByCapability(channel.models || [], capability, catalogProtocol(channel, model), channel.modelCapabilities).includes(model)),
        ...localChannels.filter((channel) => filterModelsByCapability(channel.models || [], capability, catalogProtocol(channel, model), channel.modelCapabilities).includes(model)),
    ];
    return matching.find((channel) => channel.id === currentId)?.id || matching[0]?.id || currentId || "";
}

/** 按当前模型所属渠道判断走云端还是本地，支持同池混选 */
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

function remoteCanvasImageCount(value?: string) {
    const n = Math.floor(Math.abs(Number(value)) || Number(defaultConfig.canvasImageCount) || 1);
    return String(Math.max(1, Math.min(15, n || 1)));
}

function validDefault(model: string, models: string[]) {
    return models.includes(model) ? model : "";
}

export function modelMatchesCapability(model: string, capability?: ModelCapability, _protocol = "", modelCapabilities: ModelCapabilities = {}) {
    if (!capability) return true;
    // 硬切：只认行上/目录下发的 capability，禁止按模型名猜测。
    if (Object.hasOwn(modelCapabilities, model)) return modelCapabilities[model] === capability;
    return false;
}

export function filterModelsByCapability(models: string[], capability?: ModelCapability, protocol = "", modelCapabilities: ModelCapabilities = {}) {
    return capability ? models.filter((model) => modelMatchesCapability(model, capability, protocol, modelCapabilities)) : models;
}

export function filterChannelModelsByCapability(
    channels: Array<{ protocol?: LocalModelChannel["protocol"]; apiFormat?: "openai" | "gemini"; models: string[]; modelCapabilities?: ModelCapabilities }>,
    capability: ModelCapability,
    allowedModels?: string[],
) {
    const allowed = allowedModels ? new Set(allowedModels) : null;
    return normalizeModelList(channels.flatMap((channel) => filterModelsByCapability(channel.models, capability, catalogProtocol(channel), channel.modelCapabilities))).filter(
        (model) => !allowed || allowed.has(model),
    );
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
    const channels = [...(config.publicChannels || []), ...config.localChannels];
    const matches = (model: string | undefined) =>
        Boolean(model && (selectableModels.length || channels.some((channel) => channel.models?.includes(model) && channel.modelCapabilities?.[model]) ? selectableModels.includes(model) : modelMatchesCapability(model, capability)));
    if (matches(currentModel)) return currentModel!;
    if (matches(configuredModel)) return configuredModel;
    return selectableModels[0] || (matches(fallbackModel) ? fallbackModel : "");
}

function isAiConfigReady(config: AiConfig, model: string) {
    const scoped = withResolvedChannelMode({ ...config, model });
    if (scoped.channelMode === "remote") return Boolean(model.trim());
    const channel = localChannelForActiveModel(scoped);
    return Boolean(model.trim() && channel?.baseUrl.trim() && channel?.apiKey.trim());
}

export const useConfigStore = create<ConfigStore>()(
    persist(
        (set, get) => ({
            config: defaultConfig,
            publicSettings: null,
            isPublicSettingsLoading: false,
            isConfigOpen: false,
            shouldPromptContinue: false,
            updateConfig: (key, value) =>
                set((state) => ({
                    config: {
                        ...state.config,
                        [key]: value,
                    },
                })),
            loadPublicSettings: async () => {
                if (get().isPublicSettingsLoading) return;
                set({ isPublicSettingsLoading: true });
                try {
                    const settings = await apiGet<PublicSettings>("/api/settings");
                    // 影策 A：默认 false，创作端读系统渠道 model-catalog + capabilityConfig。
                    const frontendModelsEnabled = settings.features?.frontendModelsEnabled ?? false;
                    if (frontendModelsEnabled) {
                        try {
                            const listed = await listPublicLogicalModels();
                            settings.modelChannel = mergeLogicalModelsIntoSettings(settings.modelChannel, listed.models || []);
                        } catch {
                            settings.modelChannel = { ...settings.modelChannel, channels: [] };
                        }
                    } else {
                        // 显式关闭时才走系统渠道目录。
                        let catalog: ModelCatalogResponse | null = null;
                        try {
                            catalog = await fetchModelCatalog();
                        } catch {
                            catalog = null;
                        }
                        if (catalog) {
                            settings.modelChannel = mergeModelCatalogIntoSettings(settings.modelChannel, catalog);
                        }
                    }
                    set({ publicSettings: settings });
                } finally {
                    set({ isPublicSettingsLoading: false });
                }
            },
            isAiConfigReady: (config, model) => isAiConfigReady(config, model),
            openConfigDialog: (shouldPromptContinue = false) => {
                const user = useUserStore.getState().user;
                if (!user) return;
                if (!user.allowCustomChannel) {
                    message.warning(CLOUD_CONFIG_MANAGED_MESSAGE);
                    return;
                }
                set({ isConfigOpen: true, shouldPromptContinue });
                useAccountCenterStore.getState().openAccountCenter("preferences");
            },
            setConfigDialogOpen: (isConfigOpen) => {
                set({ isConfigOpen });
                if (!isConfigOpen) {
                    const account = useAccountCenterStore.getState();
                    if (account.open && account.section === "preferences") account.closeAccountCenter();
                }
            },
            clearPromptContinue: () => set({ shouldPromptContinue: false }),
        }),
        {
            name: CONFIG_STORE_KEY,
            partialize: (state) => ({ config: state.config }),
            merge: (persisted, current) => {
                const persistedState = (persisted || {}) as Partial<ConfigStore>;
                const persistedConfig = (persistedState.config || {}) as Partial<AiConfig>;
                const config = { ...defaultConfig, ...persistedConfig };
                const localChannels = normalizeLocalChannels(config);
                const modelChannels = localChannels;
                const localModels = normalizeModelList(modelChannels.flatMap((channel) => channel.models));
                return {
                    ...current,
                    config: {
                        ...config,
                        localChannels,
                        models: localModels,
                        baseUrl: modelChannels[0]?.baseUrl || config.baseUrl,
                        apiKey: modelChannels[0]?.apiKey || config.apiKey,
                        imageChannelId: config.imageChannelId || modelChannels[0]?.id || "",
                        videoChannelId: config.videoChannelId || modelChannels[0]?.id || "",
                        textChannelId: config.textChannelId || modelChannels[0]?.id || "",
                        audioChannelId: config.audioChannelId || modelChannels[0]?.id || "",
                        activeChannelId: config.activeChannelId || "",
                        channelMode: config.channelMode || "remote",
                        imageModel: config.imageModel || config.model,
                        videoModel: config.videoModel || "grok-imagine-video",
                        textModel: config.textModel || config.model,
                        audioModel: config.audioModel || defaultConfig.audioModel,
                        audioVoice: config.audioVoice || defaultConfig.audioVoice,
                        audioFormat: config.audioFormat || defaultConfig.audioFormat,
                        audioSpeed: config.audioSpeed || defaultConfig.audioSpeed,
                        mimoVoiceDesignPrompt: config.mimoVoiceDesignPrompt || defaultConfig.mimoVoiceDesignPrompt,
                        systemPrompts: { ...defaultConfig.systemPrompts, ...(config.systemPrompts || {}) },
                        audioInstructions: config.audioInstructions || "",
                        videoSeconds: config.videoSeconds || "6",
                        videoMode: config.videoMode === "std" || config.videoMode === "normal" ? "" : (config.videoMode || ""),
                        videoNegativePrompt: config.videoNegativePrompt || "",
                        videoMultiShot: config.videoMultiShot || "false",
                        videoShotType: config.videoShotType || "intelligence",
                        videoMultiPrompt: Array.isArray(config.videoMultiPrompt) && config.videoMultiPrompt.length ? config.videoMultiPrompt : defaultConfig.videoMultiPrompt,
                        videoElementList: Array.isArray(config.videoElementList) && config.videoElementList.length ? config.videoElementList : defaultConfig.videoElementList,
                        vquality: (() => {
                            const raw = String(config.vquality || "").trim();
                            if (!raw || raw === "720") return "720p";
                            if (/^\d+$/.test(raw)) return `${raw}p`;
                            return raw;
                        })(),
                        videoGenerateAudio: config.videoGenerateAudio || defaultConfig.videoGenerateAudio,
                        videoWatermark: config.videoWatermark || "false",
                        fpsBand: config.fpsBand || "",
                        videoCharacterOrientation: config.videoCharacterOrientation === "image" ? "image" : "video",
                        videoSize: (() => {
                            const raw = String(config.videoSize || "").trim();
                            if (!raw || /^\d+x\d+$/i.test(raw)) return defaultConfig.videoSize;
                            return raw;
                        })(),
                        canvasImageCount: config.canvasImageCount || "1",
                        imageModels: filterChannelModelsByCapability(modelChannels, "image"),
                        videoModels: filterChannelModelsByCapability(modelChannels, "video"),
                        textModels: filterChannelModelsByCapability(modelChannels, "text"),
                        audioModels: filterChannelModelsByCapability(modelChannels, "audio"),
                    },
                };
            },
        },
    ),
);

function normalizeModelList(models: string[]) {
    return Array.from(new Set((models || []).map((model) => model.trim()).filter(Boolean)));
}

export function useEffectiveConfig() {
    const config = useConfigStore((state) => state.config);
    const modelChannel = useConfigStore((state) => state.publicSettings?.modelChannel || null);
    const token = useUserStore((state) => state.token);
    const user = useUserStore((state) => state.user);
    const loggedIn = Boolean(token && user);
    const canUseLocalChannel = Boolean(loggedIn && user?.allowCustomChannel);
    return useMemo(() => resolveEffectiveConfig(config, modelChannel, canUseLocalChannel, loggedIn), [canUseLocalChannel, config, loggedIn, modelChannel]);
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

export function normalizeLocalChannels(config: Partial<AiConfig>): LocalModelChannel[] {
    const channels = Array.isArray(config.localChannels) ? config.localChannels : [];
    const normalized: LocalModelChannel[] = channels.map((channel, index) => ({
        id: channel.id || `local-${index + 1}`,
        name: typeof channel.name === "string" ? channel.name : `本地渠道 ${index + 1}`,
        baseUrl: channel.baseUrl || "",
        apiKey: channel.apiKey || "",
        models: Array.isArray(channel.models) ? channel.models.filter(Boolean) : [],
        modelCapabilities: channel.modelCapabilities || {},
        modelCosts: Array.isArray(channel.modelCosts) ? channel.modelCosts.filter((item) => item?.model) : undefined,
        protocol: "" as const,
        apiFormat: channel.apiFormat === "gemini" ? "gemini" : "openai",
    }));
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
    if (modelMatchesCapability(config.model, "image") && config.imageChannelId) return config.imageChannelId;
    if (modelMatchesCapability(config.model, "video") && config.videoChannelId) return config.videoChannelId;
    if (modelMatchesCapability(config.model, "audio") && config.audioChannelId) return config.audioChannelId;
    if (modelMatchesCapability(config.model, "text") && config.textChannelId) return config.textChannelId;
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
