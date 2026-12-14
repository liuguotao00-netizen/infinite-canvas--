"use client";

import { App, Button, Form, Input, Radio, Select, Switch } from "antd";
import { useEffect, useRef, useState } from "react";

import { ChannelModelSelectorModal } from "@/components/channel-model-selector-modal";
import { GrokTtsVoiceSelect } from "@/components/grok-tts-voice-select";
import { MiniMaxTtsVoiceSelect } from "@/components/minimax-tts-voice-select";
import { ModelPicker } from "@/components/model-picker";
import { useUserProtocolCatalog } from "@/hooks/use-user-protocol-catalog";
import { channelModelProtocolSelectOptions } from "@/lib/channel-model-protocol-options";
import { fetchImageModels } from "@/services/api/image";
import { fetchUserConfig, syncUserModelConfig } from "@/services/api/user-config";
import { clearStorageConfigCache as clearFileStorageCache } from "@/services/file-storage";
import { clearStorageConfigCache as clearImageStorageCache } from "@/services/image-storage";
import { audioFormatOptions, audioVoiceOptions, normalizeAudioSpeedValue } from "@/lib/audio-generation";
import { isMimoVoiceDesignModel } from "@/lib/mimo-tts";
import { localApiFormatOptions, modelChannelDefaultBaseUrls, type LocalApiFormat } from "@/lib/model-channel";
import { catalogModelProtocol, filterChannelModelsByCapability, normalizeLocalChannels, useConfigStore, useEffectiveConfig, type AiConfig, type CatalogModelCost, type LocalModelChannel, type ModelCapabilities, type ModelCapability } from "@/stores/use-config-store";
import { useUserStore } from "@/stores/use-user-store";

type ModelGroup = {
    capability: ModelCapability;
    modelKey: "imageModel" | "videoModel" | "textModel" | "audioModel";
    channelKey: "imageChannelId" | "videoChannelId" | "textChannelId" | "audioChannelId";
    modelsKey: "imageModels" | "videoModels" | "textModels" | "audioModels";
    defaultLabel: string;
    optionsLabel: string;
};

const modelGroups: ModelGroup[] = [
    { capability: "image", modelKey: "imageModel", channelKey: "imageChannelId", modelsKey: "imageModels", defaultLabel: "默认生图模型", optionsLabel: "生图模型可选项" },
    { capability: "video", modelKey: "videoModel", channelKey: "videoChannelId", modelsKey: "videoModels", defaultLabel: "默认视频模型", optionsLabel: "视频模型可选项" },
    { capability: "text", modelKey: "textModel", channelKey: "textChannelId", modelsKey: "textModels", defaultLabel: "默认文本模型", optionsLabel: "文本模型可选项" },
    { capability: "audio", modelKey: "audioModel", channelKey: "audioChannelId", modelsKey: "audioModels", defaultLabel: "默认音频模型", optionsLabel: "音频模型可选项" },
];

export function AppPreferencesPanel({ active }: { active: boolean }) {
    const { message } = App.useApp();
    const [loadingModels, setLoadingModels] = useState(false);
    const [savingConfig, setSavingConfig] = useState(false);
    const [modelSelectChannelId, setModelSelectChannelId] = useState("");
    const accountConfigRef = useRef<{ ready: boolean }>({ ready: false });
    const config = useConfigStore((state) => state.config);
    const effectiveConfig = useEffectiveConfig();
    const updateConfig = useConfigStore((state) => state.updateConfig);
    const { protocols: userProtocols, loading: userProtocolsLoading } = useUserProtocolCatalog(active);
    const isConfigOpen = active;
    const shouldPromptContinue = useConfigStore((state) => state.shouldPromptContinue);
    const setConfigDialogOpen = useConfigStore((state) => state.setConfigDialogOpen);
    const clearPromptContinue = useConfigStore((state) => state.clearPromptContinue);
    const token = useUserStore((state) => state.token);
    const user = useUserStore((state) => state.user);
    const modelConfig = { ...config, publicChannels: effectiveConfig.publicChannels, models: effectiveConfig.models };
    const audioConfig = { ...modelConfig, model: config.audioModel, audioModel: config.audioModel, activeChannelId: modelConfig.audioChannelId || modelConfig.activeChannelId };
    const audioProtocol = catalogModelProtocol(audioConfig, config.audioModel, audioConfig.audioChannelId || audioConfig.activeChannelId);
    const useGrokVoices = audioProtocol.toLowerCase().includes("grok");
    const useMiniMaxVoices = audioProtocol.toLowerCase().includes("minimax");
    const modelSelectChannel = normalizeLocalChannels(config).find((channel) => channel.id === modelSelectChannelId);

    useEffect(() => {
        accountConfigRef.current = { ready: false };
        if (!isConfigOpen || !token || !user?.id) return;
        const accountToken = token;
        const accountId = user.id;
        let canceled = false;
        void fetchUserConfig(accountToken)
            .then((payload) => {
                if (canceled || useUserStore.getState().token !== accountToken || useUserStore.getState().user?.id !== accountId) return;
                const remoteConfig = payload.modelConfig;
                if (remoteConfig) {
                    const modelFields = { ...remoteConfig };
                    delete (modelFields as { channelTranslations?: unknown }).channelTranslations;
                    delete (modelFields as { workflowSyncTouched?: unknown }).workflowSyncTouched;
                    if (canceled || useUserStore.getState().token !== accountToken || useUserStore.getState().user?.id !== accountId) return;
                    Object.entries(modelFields).forEach(([key, value]) => updateConfig(key as keyof AiConfig, value as never));
                }
                accountConfigRef.current = { ready: true };
            })
            .catch(() => {});
        return () => {
            canceled = true;
        };
    }, [isConfigOpen, token, updateConfig, user?.id]);

    const finishConfig = async () => {
        const localIncomplete = normalizeLocalChannels(config).some((channel) => !channel.baseUrl.trim() || !channel.apiKey.trim());
        const modelIncomplete = !modelConfig.imageModel.trim() || !modelConfig.videoModel.trim() || !modelConfig.textModel.trim();
        if (token && !accountConfigRef.current.ready) {
            message.warning("账号配置仍在加载，请稍后再保存");
            return;
        }
        setSavingConfig(true);
        try {
            if (token) {
                await syncUserModelConfig(token, config);
            }
            clearImageStorageCache();
            clearFileStorageCache();
            setConfigDialogOpen(false);
            if (localIncomplete || modelIncomplete) message.warning("部分模型或本地渠道密钥尚未配置完整，配置已保存");
            else message.success(shouldPromptContinue ? "配置已保存，请继续刚才的请求" : "配置已保存");
            clearPromptContinue();
        } catch (error) {
            message.error(error instanceof Error ? "同步配置失败：" + error.message : "同步配置失败");
        } finally {
            setSavingConfig(false);
        }
    };

    const refreshModels = async () => {
        const allChannels = normalizeLocalChannels(config);
        const channels = allChannels;
        if (channels.some((channel) => !channel.baseUrl.trim() || !channel.apiKey.trim())) {
            message.error("请先填写所有本地渠道的 Base URL 和 API Key");
            return;
        }
        setLoadingModels(true);
        try {
            const results = await Promise.allSettled(channels.map(async (channel) => fetchImageModels(configForLocalChannel(config, channel))));
            const updated = new Map(channels.map((channel, index) => [channel.id, results[index]] as const));
            updateLocalChannels(
                allChannels.map((channel) => {
                    const result = updated.get(channel.id);
                    return result?.status === "fulfilled" ? { ...channel, models: result.value } : channel;
                }),
            );
            const failedCount = results.filter((result) => result.status === "rejected").length;
            if (failedCount) message.warning(`${failedCount} 个渠道拉取失败，已保留原有模型，可在“选择”中手动增加模型`);
            else message.success("模型列表已更新");
        } finally {
            setLoadingModels(false);
        }
    };

    const updateLocalChannels = (channels: LocalModelChannel[]) => {
        const normalized = normalizeLocalChannels({ ...config, localChannels: channels });
        const modelChannels = normalized;
        const models = uniqueModels(modelChannels.flatMap((channel) => channel.models));
        const nextImageModels = filterChannelModelsByCapability(modelChannels, "image");
        const nextVideoModels = filterChannelModelsByCapability(modelChannels, "video");
        const nextTextModels = filterChannelModelsByCapability(modelChannels, "text");
        const nextAudioModels = filterChannelModelsByCapability(modelChannels, "audio");
        const imageModel = nextImageModels.includes(config.imageModel) ? config.imageModel : nextImageModels[0] || "";
        const videoModel = nextVideoModels.includes(config.videoModel) ? config.videoModel : nextVideoModels[0] || "";
        const textModel = nextTextModels.includes(config.textModel) ? config.textModel : nextTextModels[0] || "";
        const audioModel = nextAudioModels.includes(config.audioModel) ? config.audioModel : nextAudioModels[0] || "";
        updateConfig("localChannels", normalized);
        updateConfig("models", models);
        updateConfig("imageModels", nextImageModels);
        updateConfig("videoModels", nextVideoModels);
        updateConfig("textModels", nextTextModels);
        updateConfig("audioModels", nextAudioModels);
        updateConfig("imageModel", imageModel);
        updateConfig("videoModel", videoModel);
        updateConfig("textModel", textModel);
        updateConfig("audioModel", audioModel);
        updateConfig("imageChannelId", channelIdForLocalModel(modelChannels, imageModel, config.imageChannelId, "image"));
        updateConfig("videoChannelId", channelIdForLocalModel(modelChannels, videoModel, config.videoChannelId, "video"));
        updateConfig("textChannelId", channelIdForLocalModel(modelChannels, textModel, config.textChannelId, "text"));
        updateConfig("audioChannelId", channelIdForLocalModel(modelChannels, audioModel, config.audioChannelId, "audio"));
        updateConfig("baseUrl", modelChannels[0]?.baseUrl || config.baseUrl);
        updateConfig("apiKey", modelChannels[0]?.apiKey || config.apiKey);
    };

    const patchLocalChannel = (id: string, patch: Partial<LocalModelChannel>) => {
        updateLocalChannels(normalizeLocalChannels(config).map((channel) => (channel.id === id ? { ...channel, ...patch } : channel)));
    };

    const addLocalChannel = () => {
        updateLocalChannels([...normalizeLocalChannels(config), { id: "local-" + Date.now(), protocol: "", apiFormat: "openai", name: "新渠道", baseUrl: modelChannelDefaultBaseUrls.openai, apiKey: "", models: [] }]);
    };

    const removeLocalChannel = (id: string) => {
        updateLocalChannels(normalizeLocalChannels(config).filter((channel) => channel.id !== id));
    };

    const openLocalModelSelector = (channel: LocalModelChannel) => setModelSelectChannelId(channel.id);

    const closeLocalModelSelector = () => setModelSelectChannelId("");

    const confirmLocalModelSelector = (models: string[], modelCapabilities: ModelCapabilities) => {
        if (!modelSelectChannelId) return;
        const channel = normalizeLocalChannels(config).find((item) => item.id === modelSelectChannelId);
        const previousCosts = channel?.modelCosts || [];
        const modelCosts: CatalogModelCost[] = models.map((model) => {
            const existing = previousCosts.find((item) => item.model === model);
            return {
                model,
                capability: modelCapabilities[model] || existing?.capability || "",
                protocol: existing?.protocol || "",
                ...(existing?.capabilityConfig ? { capabilityConfig: existing.capabilityConfig } : {}),
                ...(existing?.defaultOptions ? { defaultOptions: existing.defaultOptions } : {}),
            };
        });
        patchLocalChannel(modelSelectChannelId, { models, modelCapabilities, modelCosts });
        closeLocalModelSelector();
    };

    const patchLocalModelCost = (channelId: string, model: string, patch: Partial<CatalogModelCost>) => {
        const channel = normalizeLocalChannels(config).find((item) => item.id === channelId);
        if (!channel) return;
        const capability = channel.modelCapabilities?.[model] || "";
        const current = channel.modelCosts?.find((item) => item.model === model) || { model, capability, protocol: "" };
        const modelCosts = [...(channel.modelCosts || []).filter((item) => item.model !== model), { ...current, ...patch, model }];
        patchLocalChannel(channelId, { modelCosts: modelCosts.filter((item) => channel.models.includes(item.model)) });
    };

    const fetchLocalModelList = async () => {
        if (!modelSelectChannel) return;
        if (!modelSelectChannel.baseUrl.trim() || !modelSelectChannel.apiKey.trim()) {
            message.error("请先填写该渠道的 Base URL 和 API Key");
            return;
        }
        return uniqueModels(await fetchImageModels(configForLocalChannel(config, modelSelectChannel)));
    };

    const nestedSelectors = modelSelectChannel ? (
        <ChannelModelSelectorModal
            key={`${user?.id || "guest"}:${modelSelectChannel.id}`}
            channel={modelSelectChannel}
            models={modelSelectChannel.models}
            onCancel={closeLocalModelSelector}
            onConfirm={confirmLocalModelSelector}
            onFetchModels={fetchLocalModelList}
        />
    ) : null;

    return (
        <>
            <div className={active ? "flex h-full min-h-0 flex-col" : "hidden"}>
                <div className="hover-scrollbar min-h-0 flex-1 overflow-y-auto pr-1">
                    <div className="mb-4">
                        <div className="text-base font-semibold text-stone-950 dark:text-stone-100">AI 与偏好</div>
                        <div className="mt-1 text-xs text-stone-500">本地渠道、模型与画布默认行为</div>
                    </div>
                    <Form layout="vertical" requiredMark={false}>
                        <>
                            <div className="mb-5 space-y-3 rounded-lg border border-stone-200 p-3 dark:border-stone-800">
                                <div className="flex items-center justify-between gap-3">
                                    <div>
                                        <div className="text-sm font-medium">本地模型渠道</div>
                                        <div className="mt-1 text-xs text-stone-500">可为生图、视频、文本、音频分别选择不同渠道的模型。</div>
                                    </div>
                                    <Button size="small" onClick={addLocalChannel}>
                                        新增渠道
                                    </Button>
                                </div>
                                {normalizeLocalChannels(config).map((channel, index) => (
                                    <div key={channel.id} className="space-y-2 rounded-md bg-stone-50 p-2 dark:bg-stone-900">
                                        <div className="grid gap-2 md:grid-cols-[130px_minmax(0,1fr)_auto]">
                                            <Input value={channel.name} placeholder="渠道名称" onChange={(event) => patchLocalChannel(channel.id, { name: event.target.value })} />
                                            <div className="grid gap-2 md:grid-cols-[160px_minmax(0,1fr)_minmax(0,1fr)]">
                                                <Select
                                                    value={channel.apiFormat === "gemini" ? "gemini" : "openai"}
                                                    options={[...localApiFormatOptions]}
                                                    onChange={(apiFormat: LocalApiFormat) => {
                                                        const current = channel.baseUrl.trim().replace(/\/+$/, "");
                                                        const stock = current === "" || current === modelChannelDefaultBaseUrls.openai.replace(/\/+$/, "") || current === modelChannelDefaultBaseUrls.gemini.replace(/\/+$/, "");
                                                        patchLocalChannel(channel.id, { protocol: "", apiFormat, ...(stock ? { baseUrl: modelChannelDefaultBaseUrls[apiFormat] } : {}) });
                                                    }}
                                                />
                                                <Input value={channel.baseUrl} placeholder="Base URL" onChange={(event) => patchLocalChannel(channel.id, { baseUrl: event.target.value })} />
                                                <Input.Password value={channel.apiKey} placeholder="API Key" onChange={(event) => patchLocalChannel(channel.id, { apiKey: event.target.value })} />
                                            </div>
                                            <div className="flex flex-wrap gap-2 md:flex-nowrap">
                                                <Button size="small" onClick={() => openLocalModelSelector(channel)}>
                                                    选择
                                                </Button>
                                                <Button size="small" danger disabled={index === 0 && normalizeLocalChannels(config).length === 1} onClick={() => removeLocalChannel(channel.id)}>
                                                    删除
                                                </Button>
                                            </div>
                                        </div>
                                        <div className="text-xs text-stone-500">{`已保存 ${channel.models.length} 个模型；每个模型须绑定 user.custom-channel 协议`}</div>
                                        {channel.models.length ? (
                                            <div className="space-y-2 border-t border-stone-200 pt-2 dark:border-stone-800">
                                                {channel.models.map((modelName) => {
                                                    const cost = channel.modelCosts?.find((item) => item.model === modelName);
                                                    const capability = (channel.modelCapabilities?.[modelName] || cost?.capability || "") as ModelCapability | "";
                                                    return (
                                                        <div key={modelName} className="grid gap-2 md:grid-cols-[minmax(0,1fr)_160px_minmax(220px,1.2fr)] md:items-center">
                                                            <div className="truncate text-xs font-medium text-stone-800 dark:text-stone-200" title={modelName}>{modelName}</div>
                                                            <Select
                                                                size="small"
                                                                value={capability || undefined}
                                                                placeholder="能力"
                                                                options={[
                                                                    { value: "image", label: "图片" },
                                                                    { value: "video", label: "视频" },
                                                                    { value: "text", label: "文本" },
                                                                    { value: "audio", label: "音频" },
                                                                ]}
                                                                onChange={(value: ModelCapability) => {
                                                                    patchLocalChannel(channel.id, {
                                                                        modelCapabilities: { ...(channel.modelCapabilities || {}), [modelName]: value },
                                                                    });
                                                                    patchLocalModelCost(channel.id, modelName, { capability: value });
                                                                }}
                                                            />
                                                            <Select
                                                                size="small"
                                                                showSearch
                                                                loading={userProtocolsLoading}
                                                                value={cost?.protocol || undefined}
                                                                placeholder="执行协议"
                                                                options={channelModelProtocolSelectOptions(userProtocols, capability)}
                                                                onChange={(protocol: string) => patchLocalModelCost(channel.id, modelName, { protocol, capability: capability || cost?.capability || "" })}
                                                            />
                                                        </div>
                                                    );
                                                })}
                                            </div>
                                        ) : null}
                                    </div>
                                ))}
                            </div>
                            <div className="mb-5 flex items-center justify-between gap-3 rounded-lg border border-stone-200 px-3 py-2 dark:border-stone-800">
                                <div className="min-w-0">
                                    <div className="text-sm font-medium">模型列表</div>
                                    <div className="mt-1 text-xs text-stone-500">当前已保存 {config.models.length} 个模型</div>
                                </div>
                                <div className="flex shrink-0 flex-wrap items-center justify-end gap-2">
                                    <Button size="small" loading={loadingModels} onClick={() => void refreshModels()}>
                                        拉取全部渠道
                                    </Button>
                                </div>
                            </div>
                            <div className="grid gap-4 md:grid-cols-2 xl:grid-cols-4">
                                {modelGroups.map((group) => (
                                    <Form.Item key={group.modelKey} label={group.defaultLabel} className="mb-4">
                                        <ModelPicker
                                            config={modelConfig}
                                            value={modelConfig[group.modelKey]}
                                            channelId={modelConfig[group.channelKey]}
                                            onChange={(model, channelId) => {
                                                updateConfig(group.modelKey, model);
                                                if (channelId) updateConfig(group.channelKey, channelId);
                                            }}
                                            capability={group.capability}
                                            fullWidth
                                        />
                                    </Form.Item>
                                ))}
                            </div>
                            <div className="grid gap-4 md:grid-cols-4">
                                <Form.Item label="画布默认生图张数" extra="新建画布生图和配置节点默认使用，单个节点仍可单独覆盖。" className="mb-4">
                                    <Input
                                        type="number"
                                        min={1}
                                        max={15}
                                        value={config.canvasImageCount}
                                        onChange={(event) => updateConfig("canvasImageCount", event.target.value)}
                                        onBlur={(event) => updateConfig("canvasImageCount", normalizeImageCount(event.target.value))}
                                    />
                                </Form.Item>
                                <Form.Item label="默认音频声音" className="mb-4">
                                    {useGrokVoices ? (
                                        <GrokTtsVoiceSelect config={audioConfig} model={config.audioModel} value={config.audioVoice || "eve"} enabled={isConfigOpen} onChange={(value) => updateConfig("audioVoice", value)} />
                                    ) : useMiniMaxVoices ? (
                                        <MiniMaxTtsVoiceSelect config={audioConfig} model={config.audioModel} value={config.audioVoice || "female-yujie"} enabled={isConfigOpen} onChange={(value) => updateConfig("audioVoice", value)} />
                                    ) : (
                                        <Select showSearch optionFilterProp="label" value={config.audioVoice} options={audioVoiceOptions} onChange={(value) => updateConfig("audioVoice", value)} />
                                    )}
                                </Form.Item>
                                {isMimoVoiceDesignModel(config.audioModel) ? (
                                    <Form.Item label="默认音色描述" className="mb-4">
                                        <Input value={config.mimoVoiceDesignPrompt} placeholder="例如：年轻女性，声音清亮自然，有亲和力。" onChange={(event) => updateConfig("mimoVoiceDesignPrompt", event.target.value)} />
                                    </Form.Item>
                                ) : null}
                                <Form.Item label="默认音频格式" className="mb-4">
                                    <Select value={config.audioFormat} options={audioFormatOptions} onChange={(value) => updateConfig("audioFormat", value)} />
                                </Form.Item>
                                <Form.Item label="默认音频语速" className="mb-4">
                                    <Input
                                        type="number"
                                        min={0.25}
                                        max={4}
                                        step={0.05}
                                        value={config.audioSpeed}
                                        onChange={(event) => updateConfig("audioSpeed", event.target.value)}
                                        onBlur={(event) => updateConfig("audioSpeed", normalizeAudioSpeedValue(event.target.value))}
                                    />
                                </Form.Item>
                            </div>
                            <Form.Item label="已有内容的节点再次生成时" className="mb-4">
                                <Radio.Group
                                    value={config.nodeRegenerateBehavior}
                                    onChange={(event) => updateConfig("nodeRegenerateBehavior", event.target.value)}
                                    style={{ display: "grid", gridTemplateColumns: "repeat(2, minmax(0, 1fr))", width: "100%", gap: 8 }}
                                >
                                    <Radio value="overwrite">
                                        <span className="block text-sm font-medium">覆盖当前节点</span>
                                        <span className="mt-0.5 block text-xs opacity-60">直接替换该节点的内容和参数，想保留旧结果时，先复制或切换节点模式</span>
                                    </Radio>
                                    <Radio value="new-node">
                                        <span className="block text-sm font-medium">新建衍生节点</span>
                                        <span className="mt-0.5 block text-xs opacity-60">保留当前节点，新建一个节点承接生成结果，适合做变体或分支</span>
                                    </Radio>
                                </Radio.Group>
                            </Form.Item>
                            <div className="mb-4 grid gap-3 md:grid-cols-4">
                                <FeatureSwitch title="流式传输" description="开启后请求中追加 stream，支持读取中间图片并避免长时间无数据。" checked={Boolean(config.streamImages)} onChange={(checked) => updateConfig("streamImages", checked ? "1" : "")} />
                                <FeatureSwitch
                                    title="返回 Base64 图片"
                                    description="开启后 Image API 请求会追加 response_format: b64_json。"
                                    checked={Boolean(config.responseFormatB64Json)}
                                    onChange={(checked) => updateConfig("responseFormatB64Json", checked ? "1" : "")}
                                />
                                <FeatureSwitch title="Codex CLI 兼容模式" description="开启后减少不兼容参数，并追加防提示词改写前缀。" checked={Boolean(config.codexCli)} onChange={(checked) => updateConfig("codexCli", checked ? "1" : "")} />
                                <FeatureSwitch title="视频音频生成" description="视频默认生成同步音频。" checked={config.videoGenerateAudio === "true"} onChange={(checked) => updateConfig("videoGenerateAudio", String(checked))} />
                            </div>
                            <Form.Item label="默认音频指令" className="mb-4">
                                <Input.TextArea rows={2} value={config.audioInstructions} placeholder="例如：自然、温暖、适合旁白。" onChange={(event) => updateConfig("audioInstructions", event.target.value)} />
                            </Form.Item>
                            <Form.Item label="系统提示词" className="mb-0">
                                <Input.TextArea rows={3} value={config.systemPrompt} placeholder="例如：你是一位擅长电影感写实摄影的视觉导演。" onChange={(event) => updateConfig("systemPrompt", event.target.value)} />
                            </Form.Item>
                        </>
                    </Form>
                </div>
                <div className="mt-4 flex shrink-0 justify-end border-t border-stone-200 pt-3 dark:border-stone-800">
                    <Button type="primary" loading={savingConfig} onClick={() => void finishConfig()}>
                        完成
                    </Button>
                </div>
            </div>
            {nestedSelectors}
        </>
    );
}

function FeatureSwitch({ title, description, checked, onChange }: { title: string; description: string; checked: boolean; onChange: (checked: boolean) => void }) {
    return (
        <div className="rounded-lg border border-stone-200 px-3 py-2 dark:border-stone-800">
            <div className="flex items-center justify-between gap-3">
                <div className="text-sm font-medium">{title}</div>
                <Switch checked={checked} onChange={onChange} />
            </div>
            <div className="mt-1 text-xs leading-5 text-stone-500">{description}</div>
        </div>
    );
}

function configForLocalChannel(config: AiConfig, channel: LocalModelChannel): AiConfig {
    return {
        ...config,
        channelMode: "local",
        baseUrl: channel.baseUrl,
        apiKey: channel.apiKey,
        localChannels: [{ ...channel }],
        imageChannelId: channel.id,
        videoChannelId: channel.id,
        textChannelId: channel.id,
        audioChannelId: channel.id,
        model: channel.models[0] || config.model,
    };
}

function channelIdForLocalModel(channels: LocalModelChannel[], model: string, currentId: string, capability: ModelCapability) {
    const matching = channels.filter((channel) => !model || filterChannelModelsByCapability([channel], capability).includes(model));
    return matching.find((channel) => channel.id === currentId)?.id || matching[0]?.id || "";
}

function normalizeImageCount(value: string) {
    return String(Math.max(1, Math.min(15, Math.floor(Math.abs(Number(value)) || 3))));
}

function uniqueModels(models: string[]) {
    return Array.from(new Set(models.map((model) => model.trim()).filter(Boolean)));
}
