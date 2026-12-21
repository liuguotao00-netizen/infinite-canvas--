"use client";

import { App, Button, Form, Input, Select, Switch } from "antd";
import { useEffect, useRef, useState } from "react";

import { ModelPicker } from "@/shared/components/workbench/model-picker";
import { GrokTtsVoiceSelect } from "@/shared/components/workbench/grok-tts-voice-select";
import { MiniMaxTtsVoiceSelect } from "@/shared/components/workbench/minimax-tts-voice-select";
import { fetchUserConfig, syncUserModelConfig } from "@/shared/api/user-config";
import { clearStorageConfigCache } from "@/shared/media/image-storage";
import { audioFormatOptions, audioVoiceOptions, normalizeAudioSpeedValue } from "@/shared/lib/audio-generation";
import { isMimoVoiceDesignModel } from "@/shared/lib/mimo-tts";
import { catalogModelProtocol, type AiConfig, type ModelCapability } from "@/shared/lib/model-config-pure";
import { sanitizeModelConfigPatch } from "@/shared/lib/model-config-persist";
import { useConfigStore, useEffectiveConfig } from "@/shared/stores/use-config-store";
import { useUserStore } from "@/shared/stores/use-user-store";

type ModelGroup = {
    capability: ModelCapability;
    modelKey: "imageModel" | "videoModel" | "textModel" | "audioModel";
    channelKey: "imageChannelId" | "videoChannelId" | "textChannelId" | "audioChannelId";
    defaultLabel: string;
};

const modelGroups: ModelGroup[] = [
    { capability: "image", modelKey: "imageModel", channelKey: "imageChannelId", defaultLabel: "默认生图模型" },
    { capability: "video", modelKey: "videoModel", channelKey: "videoChannelId", defaultLabel: "默认视频模型" },
    { capability: "text", modelKey: "textModel", channelKey: "textChannelId", defaultLabel: "默认文本模型" },
    { capability: "audio", modelKey: "audioModel", channelKey: "audioChannelId", defaultLabel: "默认音频模型" },
];

export function AppPreferencesPanel({ active }: { active: boolean }) {
    const { message } = App.useApp();
    const [savingConfig, setSavingConfig] = useState(false);
    const accountConfigRef = useRef<{ ready: boolean }>({ ready: false });
    const config = useConfigStore((state) => state.config);
    const effectiveConfig = useEffectiveConfig();
    const updateConfig = useConfigStore((state) => state.updateConfig);
    const shouldPromptContinue = useConfigStore((state) => state.shouldPromptContinue);
    const setConfigDialogOpen = useConfigStore((state) => state.setConfigDialogOpen);
    const clearPromptContinue = useConfigStore((state) => state.clearPromptContinue);
    const token = useUserStore((state) => state.user?.id ?? "");
    const user = useUserStore((state) => state.user);
    const modelConfig = { ...config, publicChannels: effectiveConfig.publicChannels, models: effectiveConfig.models };
    const audioConfig = { ...modelConfig, model: config.audioModel, audioModel: config.audioModel, activeChannelId: modelConfig.audioChannelId || modelConfig.activeChannelId };
    const audioProtocol = catalogModelProtocol(audioConfig, config.audioModel, audioConfig.audioChannelId || audioConfig.activeChannelId);
    const useGrokVoices = audioProtocol.toLowerCase().includes("grok");
    const useMiniMaxVoices = audioProtocol.toLowerCase().includes("minimax");

    useEffect(() => {
        accountConfigRef.current = { ready: false };
        if (!active || !token || !user?.id) return;
        const accountToken = token;
        const accountId = user.id;
        let canceled = false;
        void fetchUserConfig()
            .then((payload) => {
                if (canceled || (useUserStore.getState().user?.id ?? "") !== accountToken || useUserStore.getState().user?.id !== accountId) return;
                const remoteConfig = payload.modelConfig;
                if (remoteConfig) {
                    const modelFields = sanitizeModelConfigPatch(remoteConfig as unknown);
                    if (canceled || (useUserStore.getState().user?.id ?? "") !== accountToken || useUserStore.getState().user?.id !== accountId) return;
                    Object.entries(modelFields).forEach(([key, value]) => updateConfig(key as keyof AiConfig, value as never));
                }
                accountConfigRef.current = { ready: true };
            })
            .catch(() => {});
        return () => {
            canceled = true;
        };
    }, [active, token, updateConfig, user?.id]);

    const finishConfig = async () => {
        const modelIncomplete = !modelConfig.imageModel.trim() || !modelConfig.videoModel.trim() || !modelConfig.textModel.trim();
        if (token && !accountConfigRef.current.ready) {
            message.warning("账号配置仍在加载，请稍后再保存");
            return;
        }
        setSavingConfig(true);
        try {
            if (token) {
                await syncUserModelConfig(config);
            }
            clearStorageConfigCache();
            setConfigDialogOpen(false);
            if (modelIncomplete) message.warning("部分模型尚未选择，配置已保存");
            else message.success(shouldPromptContinue ? "配置已保存，请继续刚才的请求" : "配置已保存");
            clearPromptContinue();
        } catch (error) {
            message.error(error instanceof Error ? "同步配置失败：" + error.message : "同步配置失败");
        } finally {
            setSavingConfig(false);
        }
    };

    return (
        <div className={active ? "flex h-full min-h-0 flex-col" : "hidden"}>
            <div className="hover-scrollbar min-h-0 flex-1 overflow-y-auto pr-1">
                <div className="mb-4">
                    <div className="text-base font-semibold text-zinc-950 dark:text-zinc-100">AI 与偏好</div>
                    <div className="mt-1 text-xs text-zinc-500">模型与画布默认行为</div>
                </div>
                <Form layout="vertical" requiredMark={false}>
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
                                <GrokTtsVoiceSelect config={audioConfig} model={config.audioModel} value={config.audioVoice || "eve"} enabled={active} onChange={(value) => updateConfig("audioVoice", value)} />
                            ) : useMiniMaxVoices ? (
                                <MiniMaxTtsVoiceSelect config={audioConfig} model={config.audioModel} value={config.audioVoice || "female-yujie"} enabled={active} onChange={(value) => updateConfig("audioVoice", value)} />
                            ) : (
                                <Select showSearch optionFilterProp="label" value={config.audioVoice} options={audioVoiceOptions} onChange={(value) => updateConfig("audioVoice", value)} />
                            )}
                        </Form.Item>
                        {isMimoVoiceDesignModel(config.audioModel) ? (
                            <Form.Item label="默认音色描述" className="mb-4">
                                <Input value={config.audioInstructions} placeholder="例如：年轻女性，声音清亮自然，有亲和力。" onChange={(event) => updateConfig("audioInstructions", event.target.value)} />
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
                    <Form.Item label="默认音频指令" className="mb-4">
                        <Input.TextArea rows={2} value={config.audioInstructions} placeholder="例如：自然、温暖、适合旁白。" onChange={(event) => updateConfig("audioInstructions", event.target.value)} />
                    </Form.Item>
                    <Form.Item label="视频同步音频" className="mb-0" extra="视频生成请求默认开启音频。">
                        <Switch checked={config.videoGenerateAudio === "true"} onChange={(checked) => updateConfig("videoGenerateAudio", checked ? "true" : "false")} />
                    </Form.Item>
                    <Form.Item label="系统提示词" className="mb-0">
                        <Input.TextArea rows={3} value={config.systemPrompt} placeholder="例如：你是一位擅长电影感写实摄影的视觉导演。" onChange={(event) => updateConfig("systemPrompt", event.target.value)} />
                    </Form.Item>
                </Form>
            </div>
            <div className="mt-4 flex shrink-0 justify-end border-t border-zinc-200 pt-3 dark:border-zinc-800">
                <Button type="primary" loading={savingConfig} onClick={() => void finishConfig()}>
                    完成
                </Button>
            </div>
        </div>
    );
}

function normalizeImageCount(value: string) {
    return String(Math.max(1, Math.min(15, Math.floor(Math.abs(Number(value)) || 3))));
}
