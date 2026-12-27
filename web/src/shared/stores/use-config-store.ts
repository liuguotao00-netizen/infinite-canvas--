import { useMemo } from "react";
import { create } from "zustand";
import { createJSONStorage, persist } from "zustand/middleware";


import type { PublicSettings } from "@/shared/types/public-settings";
import { fetchPublicStorageConfig, type PublicStorageConfig } from "@/shared/api/storage-config";
import { logicalModelToCatalogCost } from "@/shared/lib/model-capability-from-logical";
import { fetchPublicLogicalModels, stringDefaultOptions, type PublicLogicalModel } from "@/shared/api/logical-models";

import { fetchModelCatalog, type ModelCatalogResponse } from "@/shared/api/model-catalog";
import { apiGet } from "@/shared/api/client";
import { indexedDbStorage } from "@/shared/lib/indexed-db-storage";
import { parsePersistedAiConfig, serializePersistedAiConfig } from "@/shared/lib/model-config-persist";
import { useAccountCenterStore } from "@/shared/stores/use-account-center-store";
import { useUserStore } from "@/shared/stores/use-user-store";

import type { AiConfig, CatalogModelCost, ModelCapability } from "@/shared/lib/model-config-pure";
import { CONFIG_STORE_KEY, PUBLIC_LOGICAL_CHANNEL_ID, defaultConfig, normalizeModelList, filterModelsByCapability, filterChannelModelsByCapability } from "@/shared/lib/model-config-pure";




type ConfigStore = {
    config: AiConfig;
    publicSettings: PublicSettings | null;
    storageConfig: PublicStorageConfig | null;
    isPublicSettingsLoading: boolean;
    /** 公开配置与模型目录加载状态（供 ModelPicker 展示加载中/失败重试态）。 */
    catalogStatus: "idle" | "loading" | "ready" | "error";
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
            const priceTiers = item.priceTiers || [];
            const billingMode = priceTiers.find((tier) => tier.billingMode)?.billingMode;
            modelCosts.push({
                model: item.modelKey,
                capability: item.capability,
                protocol: item.protocol || "",
                capabilityConfig: item.capabilityConfig && typeof item.capabilityConfig === "object" ? item.capabilityConfig : undefined,
                defaultOptions: stringDefaultOptions(item.defaultOptions),
                logicalPriceTiers: priceTiers,
                ...(billingMode ? { billingMode } : {}),
                displayPrice: item.displayPrice,
                priceLabel: item.priceLabel,
                available: item.available,
                displayName: item.displayName,
                channelLabel: item.channelLabel,
                tags: Array.isArray(item.tags) ? item.tags : [],
                description: item.description || "",
                sortOrder: typeof item.sortOrder === "number" ? item.sortOrder : 0,
                icon: item.icon,
                availability: item.availability,
                referenceVideoBilling: item.referenceVideoBilling,
            });
        }
        return {
            id: channel.id,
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
        displayGroupOrder: Array.isArray(catalog.displayGroupOrder) ? catalog.displayGroupOrder : [],
    };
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
        displayGroupOrder: modelChannel?.displayGroupOrder || [],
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
            catalogStatus: "idle",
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
                set({ isPublicSettingsLoading: true, catalogStatus: "loading" });
                try {
                    const settings = await apiGet<PublicSettings>("/api/settings");
                    if (seq !== publicSettingsRequestSeq) return;
                    // 阶段 1：拿到公开配置后立即发布（先让首页 Banner、登录注册配置等公开内容 0 延迟上屏），不阻塞于后续模型目录与存储配置。
                    set((state) => ({
                        publicSettings: {
                            ...settings,
                            modelChannel: state.publicSettings?.modelChannel?.channels?.length
                                ? { ...settings.modelChannel, channels: state.publicSettings.modelChannel.channels }
                                : settings.modelChannel,
                        },
                    }));

                    // 阶段 2：并行拉取已登录模型目录（未登录直接跳过，杜绝 401 与二次 refresh 误触会话失效）、前台逻辑模型与存储配置。
                    const isAuthenticated = Boolean(useUserStore.getState().user?.id);
                    let catalogFailed = false;
                    const [catalog, logical, storageConfig] = await Promise.all([
                        isAuthenticated
                            ? fetchModelCatalog().catch(() => {
                                  catalogFailed = true;
                                  return null;
                              })
                            : Promise.resolve<ModelCatalogResponse | null>(null),
                        isAuthenticated && settings.features?.frontendModelsEnabled
                            ? fetchPublicLogicalModels().catch(() => {
                                  catalogFailed = true;
                                  return null;
                              })
                            : Promise.resolve(null),
                        fetchPublicStorageConfig().catch(() => null),
                    ]);
                    if (seq !== publicSettingsRequestSeq) return;
                    let modelChannel = settings.modelChannel;
                    if (catalog) {
                        modelChannel = mergeModelCatalogIntoSettings(modelChannel, catalog);
                    }
                    modelChannel = mergeLogicalModelsIntoModelChannel(modelChannel, logical?.models || []);
                    set({ publicSettings: { ...settings, modelChannel }, storageConfig, catalogStatus: catalogFailed ? "error" : "ready" });
                } catch {
                    // 公开配置失败时保留上一次成功配置，不覆盖已有状态；仅更新目录加载状态为 error 供 UI 提示重试。
                    if (seq === publicSettingsRequestSeq) set({ catalogStatus: "error" });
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
            merge: (persisted, current) => {
                // 空库 / 清空缓存 / 测试环境空 IndexedDB 时，异步 rehydrate 返回 undefined/null：
                // 直接保留 current，严禁用 defaultConfig 覆写 rehydrate 完成前已变更的 current.config。
                if (!persisted || typeof persisted !== "object") {
                    return current;
                }
                const record = persisted as { state?: { config?: unknown }; config?: unknown };
                if (record.state?.config === undefined && record.config === undefined) {
                    return current;
                }
                return {
                    ...current,
                    // zod 硬切校验：只保留当前 schema 字段；zustand persist 传入的 persisted 为已解包的 { config } 或 { state: { config } }。
                    config: parsePersistedAiConfig(record.state !== undefined ? persisted : { state: persisted }),
                };
            },
        },
    ),
);

export function useEffectiveConfig() {
    const config = useConfigStore((state) => state.config);
    const modelChannel = useConfigStore((state) => state.publicSettings?.modelChannel || null);
    return useMemo(() => resolveEffectiveConfig(config, modelChannel), [config, modelChannel]);
}
