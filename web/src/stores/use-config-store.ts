"use client";

import { message } from "antd";
import { useMemo } from "react";
import { create } from "zustand";
import { persist } from "zustand/middleware";

import { CLOUD_CONFIG_MANAGED_MESSAGE } from "@/lib/auth-gate";
import type { ModelChannelProtocol } from "@/lib/model-channel";
import type { AdminPublicModelChannelInfo, PublicSettings } from "@/services/api/admin";
import { logicalModelToCatalogCost } from "@/lib/model-capability-from-logical";
import { fetchPublicLogicalModels, stringDefaultOptions, type PublicLogicalModel } from "@/services/api/logical-models";
import { defaultImageParamsForModel } from "@/lib/model-image-capability";
import { fetchModelCatalog, type ModelCatalogResponse, type PublicCatalogPriceTier } from "@/services/api/model-catalog";
import { apiGet } from "@/services/api/request";
import { useAccountCenterStore } from "@/stores/use-account-center-store";
import { useUserStore } from "@/stores/use-user-store";

import type {
    AiConfig,
    CatalogModelCost,
    LocalModelChannel,
    ModelCapability,
    VideoMultiPromptItem,
    VideoElementReference,
    VideoElementItem,
} from "@/lib/model-config-pure";
import {
    CONFIG_STORE_KEY,
    PUBLIC_LOGICAL_CHANNEL_ID,
    defaultConfig,
    stripDeprecatedAiConfigFields,
    normalizeModelList,
    normalizeLocalChannels,
    catalogModelCostFor,
    modelIcon,
    logicalModelIDForConfig,
    modelMatchesCapability,
    filterModelsByCapability,
    filterChannelModelsByCapability,
    configIncludesModelCapability,
    configuredModelMatchesCapability,
    selectableModelsByCapability,
    resolveModelForCapability,
    resolveChannelMode,
    withResolvedChannelMode,
    channelIdForActiveModel,
    localChannelForActiveModel,
    channelProtocolForConfig,
    catalogModelProtocol,
    isGeminiLikeChannel,
    catalogProtocol,
    buildApiUrl,
} from "@/lib/model-config-pure";
export type {
    AiConfig,
    CatalogModelCost,
    LocalModelChannel,
    ModelCapability,
    VideoMultiPromptItem,
    VideoElementReference,
    VideoElementItem,
} from "@/lib/model-config-pure";
export {
    normalizeModelList,
    normalizeLocalChannels,
    catalogModelCostFor,
    modelIcon,
    logicalModelIDForConfig,
    modelMatchesCapability,
    filterModelsByCapability,
    filterChannelModelsByCapability,
    configIncludesModelCapability,
    configuredModelMatchesCapability,
    selectableModelsByCapability,
    resolveModelForCapability,
    resolveChannelMode,
    withResolvedChannelMode,
    channelIdForActiveModel,
    localChannelForActiveModel,
    channelProtocolForConfig,
    catalogModelProtocol,
    isGeminiLikeChannel,
    catalogProtocol,
    buildApiUrl,
    CONFIG_STORE_KEY,
    PUBLIC_LOGICAL_CHANNEL_ID,
    defaultConfig,
} from "@/lib/model-config-pure";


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

function mergeLogicalModelsIntoModelChannel(modelChannel: PublicSettings["modelChannel"], models: PublicLogicalModel[]): PublicSettings["modelChannel"] {
    const rest = (modelChannel?.channels || []).filter((channel) => channel.id !== PUBLIC_LOGICAL_CHANNEL_ID);
    const available = (models || []).filter((item) => item.available);
    if (!available.length) {
        return { ...modelChannel, channels: rest };
    }
    const modelCosts = available.map(logicalModelToCatalogCost);
    const logicalChannel = {
        id: PUBLIC_LOGICAL_CHANNEL_ID,
        name: "前台模型",
        baseUrl: "",
        models: modelCosts.map((item) => item.model),
        modelCosts,
        timeout: 600,
        enabled: true,
        remark: "",
    };
    return { ...modelChannel, channels: [logicalChannel, ...rest] };
}

function mergeModelCatalogIntoSettings(
    modelChannel: PublicSettings["modelChannel"],
    catalog: ModelCatalogResponse,
): PublicSettings["modelChannel"] {
    const catalogChannels = (catalog.channels || []).map((channel) => {
        const modelCosts: CatalogModelCost[] = [];
        for (const item of channel.models || []) {
            if (!item.available || !item.modelKey) continue;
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
                icon: item.icon,
            });
        }
        return {
            id: channel.id,
            apiFormat: (channel.apiFormat === "gemini" ? "gemini" : "openai") as "openai" | "gemini",
            name: channel.displayName || channel.name || "",
            baseUrl: "",
            models: modelCosts.map((item) => item.model),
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
    if (defaults.videoSeconds) patch.videoSeconds = defaults.videoSeconds;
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
    const matching = channels.filter((channel) => filterModelsByCapability(channel.models || [], capability, "", channel.modelCosts).includes(model));
    return matching.find((channel) => channel.id === currentId)?.id || matching[0]?.id || currentId || "";
}

function preferUnifiedChannelId(config: AiConfig, model: string, currentId: string, capability: ModelCapability) {
    const publicChannels = config.publicChannels || [];
    const localChannels = normalizeLocalChannels(config);
    const matching = [
        ...publicChannels.filter((channel) => filterModelsByCapability(channel.models || [], capability, "", channel.modelCosts).includes(model)),
        ...localChannels.filter((channel) => filterModelsByCapability(channel.models || [], capability, "", channel.modelCosts).includes(model)),
    ];
    return matching.find((channel) => channel.id === currentId)?.id || matching[0]?.id || currentId || "";
}

/** 按当前模型所属渠道判断走云端还是本地，支持同池混选 */
function remoteCanvasImageCount(value?: string) {
    const n = Math.floor(Math.abs(Number(value)) || Number(defaultConfig.canvasImageCount) || 1);
    return String(Math.max(1, Math.min(15, n || 1)));
}

function validDefault(model: string, models: string[]) {
    return models.includes(model) ? model : "";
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
                    let settings = await apiGet<PublicSettings>("/api/settings");
                    let catalog: ModelCatalogResponse | null = null;
                    try {
                        catalog = await fetchModelCatalog();
                    } catch {
                        catalog = null;
                    }
                    let modelChannel = settings.modelChannel;
                    if (catalog) {
                        modelChannel = mergeModelCatalogIntoSettings(modelChannel, catalog);
                    }
                    if (settings.features?.frontendModelsEnabled) {
                        try {
                            const token = useUserStore.getState().token || undefined;
                            const logical = await fetchPublicLogicalModels(token);
                            modelChannel = mergeLogicalModelsIntoModelChannel(modelChannel, logical.models || []);
                        } catch {
                            modelChannel = mergeLogicalModelsIntoModelChannel(modelChannel, []);
                        }
                    } else {
                        modelChannel = mergeLogicalModelsIntoModelChannel(modelChannel, []);
                    }
                    settings = { ...settings, modelChannel };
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
                const persistedConfig = stripDeprecatedAiConfigFields({ ...(persistedState.config || {}) } as Partial<AiConfig> & Record<string, unknown>) as Partial<AiConfig>;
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
                        systemPrompts: { ...defaultConfig.systemPrompts, ...(config.systemPrompts || {}) },
                        audioInstructions: config.audioInstructions || config.mimoVoiceDesignPrompt || "",
                        mimoVoiceDesignPrompt: "",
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

export function useEffectiveConfig() {
    const config = useConfigStore((state) => state.config);
    const modelChannel = useConfigStore((state) => state.publicSettings?.modelChannel || null);
    const token = useUserStore((state) => state.token);
    const user = useUserStore((state) => state.user);
    const loggedIn = Boolean(token && user);
    const canUseLocalChannel = Boolean(loggedIn && user?.allowCustomChannel);
    return useMemo(() => resolveEffectiveConfig(config, modelChannel, canUseLocalChannel, loggedIn), [canUseLocalChannel, config, loggedIn, modelChannel]);
}
