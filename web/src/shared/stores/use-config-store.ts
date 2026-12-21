"use client";

import { useMemo } from "react";
import { create } from "zustand";
import { createJSONStorage, persist } from "zustand/middleware";


import type { PublicSettings } from "@/shared/types/public-settings";
import { fetchPublicStorageConfig, type PublicStorageConfig } from "@/shared/api/storage-config";
import { logicalModelToCatalogCost } from "@/shared/lib/model-capability-from-logical";
import { fetchPublicLogicalModels, stringDefaultOptions, type PublicLogicalModel } from "@/shared/api/logical-models";
import { defaultImageParamsForModel } from "@/shared/lib/model-image-capability";

import { fetchModelCatalog, type ModelCatalogResponse } from "@/shared/api/model-catalog";
import { apiGet } from "@/shared/api/client";
import { indexedDbStorage } from "@/shared/lib/indexed-db-storage";
import { parsePersistedAiConfig, serializePersistedAiConfig } from "@/shared/lib/model-config-persist";
import { useAccountCenterStore } from "@/shared/stores/use-account-center-store";

import type { AiConfig, CatalogModelCost, ModelCapability } from "@/shared/lib/model-config-pure";
import { CONFIG_STORE_KEY, PUBLIC_LOGICAL_CHANNEL_ID, defaultConfig, normalizeModelList, catalogModelCostFor, filterModelsByCapability, filterChannelModelsByCapability } from "@/shared/lib/model-config-pure";




type ConfigStore = {
    config: AiConfig;
    publicSettings: PublicSettings | null;
    storageConfig: PublicStorageConfig | null;
    isPublicSettingsLoading: boolean;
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
    if (defaults.operation) {
        patch.videoMode = defaults.operation;
    } else if (cost?.capability === "video") {
        patch.videoMode = "";
    }
    return patch;
}

function resolveEffectiveConfig(config: AiConfig, modelChannel: PublicSettings["modelChannel"] | null) {
    const publicChannels = modelChannel?.channels || [];
    const models = normalizeModelList(publicChannels.flatMap((channel) => channel.models || []));
    const textModels = modelChannel ? filterChannelModelsByCapability(publicChannels, "text") : [];
    const imageModels = modelChannel ? filterChannelModelsByCapability(publicChannels, "image") : [];
    const videoModels = modelChannel ? filterChannelModelsByCapability(publicChannels, "video") : [];
    const audioModels = modelChannel ? filterChannelModelsByCapability(publicChannels, "audio") : [];
    const fallbackTextModel = textModels[0] || "";
    const fallbackImageModel = imageModels[0] || "";
    const fallbackVideoModel = videoModels[0] || "";
    const fallbackAudioModel = audioModels[0] || "";
    const next: AiConfig = {
        ...config,
        publicChannels: publicChannels as AiConfig["publicChannels"],
        models,
        imageModels,
        videoModels,
        textModels,
        audioModels,
        model: textModels.includes(config.model) ? config.model : fallbackTextModel,
        imageModel: imageModels.includes(config.imageModel) ? config.imageModel : fallbackImageModel,
        videoModel: videoModels.includes(config.videoModel) ? config.videoModel : fallbackVideoModel,
        textModel: textModels.includes(config.textModel) ? config.textModel : fallbackTextModel,
        audioModel: audioModels.includes(config.audioModel) ? config.audioModel : fallbackAudioModel,
    };
    if (modelChannel) {
        next.systemPrompt = "";
        next.systemPrompts = { ...defaultConfig.systemPrompts, ...(modelChannel.systemPrompts || {}) };
        next.imageChannelId = preferPublicChannelId(next, next.imageModel, next.imageChannelId, "image");
        next.videoChannelId = preferPublicChannelId(next, next.videoModel, next.videoChannelId, "video");
        next.textChannelId = preferPublicChannelId(next, next.textModel, next.textChannelId, "text");
        next.audioChannelId = preferPublicChannelId(next, next.audioModel, next.audioChannelId, "audio");
    }
    return next;
}

function preferPublicChannelId(config: AiConfig, model: string, currentId: string, capability: ModelCapability) {
    const channels = config.publicChannels || [];
    const matching = channels.filter((channel) => filterModelsByCapability(channel.models || [], capability, "", channel.modelCosts).includes(model));
    return matching.find((channel) => channel.id === currentId)?.id || matching[0]?.id || currentId || "";
}

function isAiConfigReady(_config: AiConfig, model: string) {
    return Boolean(model.trim());
}

let publicSettingsRequestSeq = 0;

export const useConfigStore = create<ConfigStore>()(
    persist(
        (set) => ({
            config: defaultConfig,
            publicSettings: null,
            storageConfig: null,
            isPublicSettingsLoading: false,
            shouldPromptContinue: false,
            updateConfig: (key, value) =>
                set((state) => ({
                    config: {
                        ...state.config,
                        [key]: value,
                    },
                })),
            loadPublicSettings: async () => {
                // 竞态保护：只允许最新一次请求写入，旧请求/失败不覆盖新配置。
                const seq = ++publicSettingsRequestSeq;
                set({ isPublicSettingsLoading: true });
                try {
                    let settings = await apiGet<PublicSettings>("/api/settings");
                    if (seq !== publicSettingsRequestSeq) return;
                    let catalog: ModelCatalogResponse | null = null;
                    try {
                        catalog = await fetchModelCatalog();
                    } catch {
                        catalog = null;
                    }
                    if (seq !== publicSettingsRequestSeq) return;
                    let modelChannel = settings.modelChannel;
                    if (catalog) {
                        modelChannel = mergeModelCatalogIntoSettings(modelChannel, catalog);
                    }
                    if (settings.features?.frontendModelsEnabled) {
                        try {
                            const logical = await fetchPublicLogicalModels();
                            if (seq !== publicSettingsRequestSeq) return;
                            modelChannel = mergeLogicalModelsIntoModelChannel(modelChannel, logical.models || []);
                        } catch {
                            modelChannel = mergeLogicalModelsIntoModelChannel(modelChannel, []);
                        }
                    } else {
                        modelChannel = mergeLogicalModelsIntoModelChannel(modelChannel, []);
                    }
                    const storageConfig = await fetchPublicStorageConfig().catch(() => null);
                    if (seq !== publicSettingsRequestSeq) return;
                    settings = { ...settings, modelChannel };
                    set({ publicSettings: settings, storageConfig });
                } catch {
                    // 公开配置失败时保留上一次成功配置，不覆盖已有状态。
                } finally {
                    if (seq === publicSettingsRequestSeq) set({ isPublicSettingsLoading: false });
                }
            },
            isAiConfigReady: (config, model) => isAiConfigReady(config, model),
            openConfigDialog: (shouldPromptContinue = false) => {
                // 配置弹窗单一状态：直接打开账户中心 preferences 分区，不再维护独立 isConfigOpen。
                useAccountCenterStore.getState().openAccountCenter("preferences");
                set({ shouldPromptContinue });
            },
            setConfigDialogOpen: (isOpen) => {
                if (isOpen) {
                    useAccountCenterStore.getState().openAccountCenter("preferences");
                    return;
                }
                const accountCenter = useAccountCenterStore.getState();
                if (accountCenter.open && accountCenter.section === "preferences") accountCenter.closeAccountCenter();
            },
            clearPromptContinue: () => set({ shouldPromptContinue: false }),
        }),
        {
            name: CONFIG_STORE_KEY,
            // 账号配置属于敏感账号数据：持久化走账号 scope 隔离 IndexedDB，不写入 localStorage。
            storage: createJSONStorage(() => indexedDbStorage),
            partialize: (state) => ({ config: serializePersistedAiConfig(state.config) }),
            merge: (persisted, current) => ({
                ...current,
                // zod 硬切校验：只保留当前 schema 字段。
                config: parsePersistedAiConfig(persisted),
            }),
        },
    ),
);

export function useEffectiveConfig() {
    const config = useConfigStore((state) => state.config);
    const modelChannel = useConfigStore((state) => state.publicSettings?.modelChannel || null);
    return useMemo(() => resolveEffectiveConfig(config, modelChannel), [config, modelChannel]);
}
