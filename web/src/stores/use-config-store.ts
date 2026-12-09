"use client";

import { message } from "antd";
import { useMemo } from "react";
import { create } from "zustand";
import { persist } from "zustand/middleware";

import { CLOUD_CONFIG_MANAGED_MESSAGE } from "@/lib/auth-gate";
import { directAIProviderForProtocol, isWorkflowProtocol, type DirectAIProvider, type ModelChannelProtocol } from "@/lib/model-channel";
import type { WorkflowRef, WorkflowSummary } from "@/lib/workflow-channel";
import type { PublicSettings } from "@/services/api/admin";
import { apiGet } from "@/services/api/request";
import { useAccountCenterStore } from "@/stores/use-account-center-store";
import { useUserStore } from "@/stores/use-user-store";

export type LocalModelChannel = {
    id: string;
    protocol: ModelChannelProtocol;
    name: string;
    baseUrl: string;
    apiKey: string;
    models: string[];
    modelCapabilities?: ModelCapabilities;
    uploadApiKey?: string;
    bridgeId?: string;
    comfyUrl?: string;
    workflowDir?: string;
    workflowSummaries?: WorkflowSummary[];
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
    imageWorkflowRef?: WorkflowRef;
    videoWorkflowRef?: WorkflowRef;
    audioWorkflowRef?: WorkflowRef;
    workflowSyncTouched?: boolean;
    audioVoice: string;
    audioFormat: string;
    audioSpeed: string;
    audioInstructions: string;
    grokTtsVoice: string;
    grokTtsLanguage: string;
    grokTtsFormat: string;
    grokTtsSpeed: string;
    glmTtsVoice: string;
    glmTtsFormat: string;
    glmTtsSpeed: string;
    mimoTtsVoice: string;
    mimoTtsFormat: string;
    mimoVoiceDesignPrompt: string;
    geminiTtsVoice: string;
    miniMaxTtsVoice: string;
    miniMaxTtsFormat: string;
    miniMaxTtsSpeed: string;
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
    videoCharacterOrientation: string;
    systemPrompt: string;
    models: string[];
    imageModels: string[];
    videoModels: string[];
    textModels: string[];
    audioModels: string[];
    quality: string;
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
        protocol?: LocalModelChannel["protocol"];
        name?: string;
        baseUrl?: string;
        models?: string[];
        modelCapabilities?: ModelCapabilities;
        parameterTranslationModels?: string[];
        workflows?: WorkflowSummary[];
        weight?: number;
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
    grokTtsVoice: "eve",
    grokTtsLanguage: "auto",
    grokTtsFormat: "mp3",
    grokTtsSpeed: "1",
    glmTtsVoice: "tongtong",
    glmTtsFormat: "wav",
    glmTtsSpeed: "1",
    mimoTtsVoice: "冰糖",
    mimoTtsFormat: "wav",
    mimoVoiceDesignPrompt: "",
    geminiTtsVoice: "Kore",
    miniMaxTtsVoice: "female-yujie",
    miniMaxTtsFormat: "mp3",
    miniMaxTtsSpeed: "1",
    videoSeconds: "6",
    videoMode: "std",
    videoNegativePrompt: "",
    videoMultiShot: "false",
    videoShotType: "intelligence",
    videoMultiPrompt: [{ prompt: "", duration: "1" }],
    videoElementList: [{ name: "", description: "", references: [] }],
    vquality: "720",
    videoGenerateAudio: "true",
    videoWatermark: "false",
    videoCharacterOrientation: "video",
    systemPrompt: "",
    models: [],
    imageModels: [],
    videoModels: [],
    textModels: [],
    audioModels: [],
    quality: "auto",
    size: "1:1",
    videoSize: "1280x720",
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

function resolveEffectiveConfig(config: AiConfig, modelChannel: PublicSettings["modelChannel"] | null, canUseLocalChannel: boolean, loggedIn: boolean) {
    const publicChannels = modelChannel?.channels || [];
    const localChannels = normalizeLocalChannels(config);
    const localModelChannels = localChannels.filter((channel) => !isWorkflowProtocol(channel.protocol));
    const canLocal = loggedIn && canUseLocalChannel;
    const remoteModels = modelChannel?.availableModels || [];
    const remoteTextModels = modelChannel ? filterChannelModelsByCapability(publicChannels, "text", remoteModels) : [];
    const remoteImageModels = modelChannel ? filterChannelModelsByCapability(publicChannels, "image", remoteModels) : [];
    const remoteVideoModels = modelChannel ? filterChannelModelsByCapability(publicChannels, "video", remoteModels) : [];
    const remoteAudioModels = modelChannel ? filterChannelModelsByCapability(publicChannels, "audio", remoteModels) : [];
    const localTextModels = filterChannelModelsByCapability(localModelChannels, "text");
    const localImageModels = filterChannelModelsByCapability(localModelChannels, "image");
    const localVideoModels = filterChannelModelsByCapability(localModelChannels, "video");
    const localAudioModels = filterChannelModelsByCapability(localModelChannels, "audio");
    const textModels = canLocal ? normalizeModelList([...remoteTextModels, ...localTextModels]) : remoteTextModels;
    const imageModels = canLocal ? normalizeModelList([...remoteImageModels, ...localImageModels]) : remoteImageModels;
    const videoModels = canLocal ? normalizeModelList([...remoteVideoModels, ...localVideoModels]) : remoteVideoModels;
    const audioModels = canLocal ? normalizeModelList([...remoteAudioModels, ...localAudioModels]) : remoteAudioModels;
    const models = canLocal ? normalizeModelList([...remoteModels, ...localModelChannels.flatMap((channel) => channel.models)]) : remoteModels;
    const fallbackTextModel = validDefault(modelChannel?.defaultTextModel || "", remoteTextModels) || preferredModel(remoteTextModels, isTextModelName) || remoteTextModels[0] || (canLocal ? localTextModels[0] || "" : "");
    const fallbackModel = validDefault(modelChannel?.defaultModel || "", remoteTextModels) || fallbackTextModel;
    const fallbackImageModel = validDefault(modelChannel?.defaultImageModel || "", remoteImageModels) || preferredModel(remoteImageModels, isImageModelName) || remoteImageModels[0] || (canLocal ? localImageModels[0] || "" : "");
    const fallbackVideoModel = validDefault(modelChannel?.defaultVideoModel || "", remoteVideoModels) || preferredModel(remoteVideoModels, isVideoModelName) || remoteVideoModels[0] || (canLocal ? localVideoModels[0] || "" : "");
    const fallbackAudioModel = validDefault(modelChannel?.defaultAudioModel || "", remoteAudioModels) || preferredModel(remoteAudioModels, isAudioModelName) || remoteAudioModels[0] || (canLocal ? localAudioModels[0] || "" : "");
    const next: AiConfig = {
        ...config,
        localChannels,
        publicChannels,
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
    const channels = (config.publicChannels || []).filter((channel) => !isWorkflowProtocol(channel.protocol || ""));
    const matching = channels.filter((channel) => filterModelsByCapability(channel.models || [], capability, channel.protocol || "", channel.modelCapabilities).includes(model));
    return matching.find((channel) => channel.id === currentId)?.id || matching[0]?.id || currentId || "";
}

function preferUnifiedChannelId(config: AiConfig, model: string, currentId: string, capability: ModelCapability) {
    const publicChannels = (config.publicChannels || []).filter((channel) => !isWorkflowProtocol(channel.protocol || ""));
    const localChannels = normalizeLocalChannels(config).filter((channel) => !isWorkflowProtocol(channel.protocol));
    const matching = [
        ...publicChannels.filter((channel) => filterModelsByCapability(channel.models || [], capability, channel.protocol || "", channel.modelCapabilities).includes(model)),
        ...localChannels.filter((channel) => filterModelsByCapability(channel.models || [], capability, channel.protocol || "", channel.modelCapabilities).includes(model)),
    ];
    return matching.find((channel) => channel.id === currentId)?.id || matching[0]?.id || currentId || "";
}

/** 按当前模型所属渠道判断走云端还是本地，支持同池混选 */
export function resolveChannelMode(config: AiConfig): "remote" | "local" {
    const channelId = channelIdForActiveModel(config);
    if (channelId && (config.publicChannels || []).some((channel) => channel.id === channelId)) return "remote";
    if (channelId && normalizeLocalChannels(config).some((channel) => channel.id === channelId)) return "local";
    if (config.model) {
        const inPublic = (config.publicChannels || []).some((channel) => !isWorkflowProtocol(channel.protocol || "") && (channel.models || []).includes(config.model));
        if (inPublic) return "remote";
        const inLocal = normalizeLocalChannels(config).some((channel) => !isWorkflowProtocol(channel.protocol) && channel.models.includes(config.model));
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

function preferredModel(models: string[], predicate: (model: string) => boolean) {
    return models.find(predicate) || "";
}

function isVideoModelName(model: string) {
    const value = model.toLowerCase();
    return (
        value === "wan2.2animate-v4-motion_retargeting" ||
        value === "magi-2" ||
        value === "apimart-zoe" ||
        value.includes("video") ||
        value.includes("seedance") ||
        value.includes("sora") ||
        value.includes("veo") ||
        value.includes("kling") ||
        value.includes("hailuo") ||
        value.includes("minimax-h3") ||
        value.includes("skyreels") ||
        value.includes("happyhorse") ||
        value.includes("runway") ||
        value.includes("aleph") ||
        value.includes("vidu") ||
        value.includes("pixverse") ||
        value.includes("omni-flash") ||
        value.includes("gemini-omni-video") ||
        value.includes("veo3.1") ||
        value.includes("veo-3.1") ||
        value.includes("infinitalk") ||
        value.includes("wan2-5") ||
        value.includes("wan2.5") ||
        value.includes("wan2-6") ||
        value.includes("wan2.6") ||
        value.includes("wan2-7") ||
        value.includes("wan2.7") ||
        value.includes("wan2-7-r2v") ||
        value.includes("wan2.7-r2v") ||
        value.includes("wan2-7-videoedit") ||
        value.includes("wan2.7-videoedit") ||
        value.includes("wan/2-5") ||
        value.includes("wan/2-6") ||
        value.includes("wan/2-7-text-to-video") ||
        value.includes("wan/2-7-image-to-video") ||
        value.includes("wan/2-7-videoedit") ||
        value.includes("wan/2-7-r2v") ||
        (value.includes("sd") && !value.includes("sdxl")) ||
        (value.includes("grok-imagine") && (value.includes("/upscale") || value.includes("/extend")))
    );
}

function isImageModelName(model: string) {
    const value = model.toLowerCase();
    return (
        !isVideoModelName(model) &&
        !isAudioModelName(model) &&
        (value.includes("image") ||
            value.includes("nano-banana") ||
            value.includes("seedream") ||
            value.includes("gpt-image") ||
            value.includes("cogview") ||
            value.includes("dall-e") ||
            value.includes("dalle") ||
            value.includes("imagen") ||
            value.includes("gemini-2.5-flash") ||
            value.includes("gemini-3-pro") ||
            value.includes("gemini-3.1-flash") ||
            value.includes("flux") ||
            value.includes("kontext") ||
            value.includes("4o-image") ||
            value.includes("4o image") ||
            value.includes("gpt-4o-image") ||
            value.includes("z-image") ||
            value.includes("qwen/image") ||
            value.includes("qwen2/image") ||
            value.includes("qwen/text-to-image") ||
            value.includes("qwen2/text-to-image") ||
            value.includes("ideogram") ||
            value.includes("recraft") ||
            value.includes("sdxl") ||
            value.includes("stable-diffusion") ||
            value.includes("midjourney") ||
            value.includes("wan2-7-image") ||
            value.includes("wan2.7-image") ||
            value.includes("wan/2-7-image") ||
            value.includes("topaz/image") ||
            value.includes("gemini-omni-character") ||
            (value.includes("grok-imagine") && !value.includes("video")))
    );
}

function isAudioModelName(model: string) {
    const value = model.toLowerCase();
    return (
        value.includes("audio") ||
        value.includes("tts") ||
        value.includes("speech") ||
        value.includes("voice") ||
        value.includes("music") ||
        value.includes("sound") ||
        value.includes("elevenlabs") ||
        value.includes("suno") ||
        value.includes("lyrics") ||
        value.includes("vocal") ||
        value.includes("midi") ||
        value.includes("wav")
    );
}

function isTextModelName(model: string) {
    return !isImageModelName(model) && !isVideoModelName(model) && !isAudioModelName(model);
}

export function modelMatchesCapability(model: string, capability?: ModelCapability, protocol = "", modelCapabilities: ModelCapabilities = {}) {
    if (!capability) return true;
    if (Object.hasOwn(modelCapabilities, model)) return modelCapabilities[model] === capability;
    if (protocol === "autodl") {
        if (capability === "audio") return model === "indextts2-v1";
        return capability === "video" && (model.startsWith("minimax_h3_") || model === "wan2.2animate-v4-motion_retargeting");
    }
    if (protocol === "gemini") {
        const value = model.toLowerCase();
        const video = /^models\/veo-|^veo-/.test(value);
        const audio = value.includes("tts");
        const image = !video && !audio && value.includes("image");
        if (capability === "video") return video;
        if (capability === "audio") return audio;
        if (capability === "image") return image;
        return !video && !audio && !image;
    }
    if (capability === "image") return isImageModelName(model);
    if (capability === "video") return isVideoModelName(model);
    if (capability === "audio") return isAudioModelName(model);
    return isTextModelName(model);
}

export function filterModelsByCapability(models: string[], capability?: ModelCapability, protocol = "", modelCapabilities: ModelCapabilities = {}) {
    return capability ? models.filter((model) => modelMatchesCapability(model, capability, protocol, modelCapabilities)) : models;
}

export function filterChannelModelsByCapability(channels: Array<{ protocol?: LocalModelChannel["protocol"]; models: string[]; modelCapabilities?: ModelCapabilities }>, capability: ModelCapability, allowedModels?: string[]) {
    const allowed = allowedModels ? new Set(allowedModels) : null;
    return normalizeModelList(channels.flatMap((channel) => (isWorkflowProtocol(channel.protocol || "") ? [] : filterModelsByCapability(channel.models, capability, channel.protocol || "", channel.modelCapabilities)))).filter(
        (model) => !allowed || allowed.has(model),
    );
}

export function selectableModelsByCapability(config: AiConfig, capability?: ModelCapability) {
    if (!capability) return config.models;
    const channels = [
        ...(config.publicChannels || []).map((channel) => ({ ...channel, models: channel.models || [] })),
        ...normalizeLocalChannels(config),
    ];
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
                    set({ publicSettings: await apiGet<PublicSettings>("/api/settings") });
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
                const modelChannels = localChannels.filter((channel) => !isWorkflowProtocol(channel.protocol));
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
                        grokTtsVoice: config.grokTtsVoice || defaultConfig.grokTtsVoice,
                        grokTtsLanguage: config.grokTtsLanguage || defaultConfig.grokTtsLanguage,
                        grokTtsFormat: config.grokTtsFormat || defaultConfig.grokTtsFormat,
                        grokTtsSpeed: config.grokTtsSpeed || defaultConfig.grokTtsSpeed,
                        glmTtsVoice: config.glmTtsVoice || defaultConfig.glmTtsVoice,
                        glmTtsFormat: config.glmTtsFormat || defaultConfig.glmTtsFormat,
                        glmTtsSpeed: config.glmTtsSpeed || defaultConfig.glmTtsSpeed,
                        geminiTtsVoice: config.geminiTtsVoice || defaultConfig.geminiTtsVoice,
                        systemPrompts: { ...defaultConfig.systemPrompts, ...(config.systemPrompts || {}) },
                        audioInstructions: config.audioInstructions || "",
                        videoSeconds: config.videoSeconds || "6",
                        videoMode: config.videoMode || "std",
                        videoNegativePrompt: config.videoNegativePrompt || "",
                        videoMultiShot: config.videoMultiShot || "false",
                        videoShotType: config.videoShotType || "intelligence",
                        videoMultiPrompt: Array.isArray(config.videoMultiPrompt) && config.videoMultiPrompt.length ? config.videoMultiPrompt : defaultConfig.videoMultiPrompt,
                        videoElementList: Array.isArray(config.videoElementList) && config.videoElementList.length ? config.videoElementList : defaultConfig.videoElementList,
                        vquality: config.vquality || "720",
                        videoGenerateAudio: config.videoGenerateAudio || defaultConfig.videoGenerateAudio,
                        videoWatermark: config.videoWatermark || "false",
                        videoCharacterOrientation: config.videoCharacterOrientation === "image" ? "image" : "video",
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
        protocol: channel.protocol || "openai",
        name: typeof channel.name === "string" ? channel.name : `本地渠道 ${index + 1}`,
        baseUrl: channel.baseUrl || "",
        apiKey: channel.apiKey || "",
        models: Array.isArray(channel.models) ? channel.models.filter(Boolean) : [],
        modelCapabilities: channel.modelCapabilities || {},
        ...(isWorkflowProtocol(channel.protocol || "")
            ? {
                  uploadApiKey: channel.uploadApiKey || "",
                  bridgeId: channel.bridgeId || "",
                  comfyUrl: channel.comfyUrl || "",
                  workflowDir: channel.workflowDir || "",
                  workflowSummaries: Array.isArray(channel.workflowSummaries) ? channel.workflowSummaries : [],
              }
            : {}),
    }));
    if (!normalized.length) {
        normalized.push({ id: "local-default", protocol: "openai", name: "本地直连", baseUrl: config.baseUrl || defaultConfig.baseUrl, apiKey: config.apiKey || "", models: Array.isArray(config.models) ? config.models.filter(Boolean) : [] });
    }
    return normalized;
}

export function channelIdForActiveModel(config: AiConfig) {
    const publicChannels = (config.publicChannels || []).filter((channel) => !isWorkflowProtocol(channel.protocol || ""));
    const localChannels = normalizeLocalChannels(config).filter((channel) => !isWorkflowProtocol(channel.protocol));
    const channels = [...publicChannels, ...localChannels];
    const selectedChannelId =
        config.model === config.imageModel ? config.imageChannelId : config.model === config.videoModel ? config.videoChannelId : config.model === config.audioModel ? config.audioChannelId : config.model === config.textModel ? config.textChannelId : "";
    const selectedChannel = channels.find((channel) => channel.id === selectedChannelId);
    if (config.activeChannelId && channels.some((channel) => channel.id === config.activeChannelId && channel.models?.includes(config.model))) return config.activeChannelId;
    if (selectedChannel?.protocol === "gemini" || selectedChannel?.protocol === "autodl") return selectedChannelId;
    if (!selectedChannel) {
        const geminiChannel = channels.find((channel) => channel.protocol === "gemini" && (channel.models || []).includes(config.model));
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
    const channels = normalizeLocalChannels(config).filter((channel) => !isWorkflowProtocol(channel.protocol));
    const preferredId = channelIdForActiveModel(config);
    return channels.find((channel) => channel.id === preferredId && channel.models.includes(config.model)) || channels.find((channel) => channel.models.includes(config.model)) || channels.find((channel) => channel.id === preferredId) || channels[0];
}

export function channelProtocolForConfig(config: AiConfig): LocalModelChannel["protocol"] {
    const channelId = channelIdForActiveModel(config);
    const publicChannel = (config.publicChannels || []).find((item) => item.id === channelId) || (resolveChannelMode(config) === "remote" ? (config.publicChannels || []).find((item) => !isWorkflowProtocol(item.protocol || "")) : undefined);
    if (publicChannel?.protocol) return publicChannel.protocol;
    return localChannelForActiveModel(config)?.protocol || "openai";
}

export type { DirectAIProvider } from "@/lib/model-channel";

export function directAIProviderForConfig(config: AiConfig): DirectAIProvider | null {
    return directAIProviderForProtocol(channelProtocolForConfig(config));
}
