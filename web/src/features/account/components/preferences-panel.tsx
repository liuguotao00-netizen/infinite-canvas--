import { App, Button, Form, Input, Select, Switch } from "antd";
import { Check, ChevronDown, Loader2 } from "lucide-react";
import { useCallback, useEffect, useRef, useState } from "react";

import { fetchUserConfig, syncUserModelConfig } from "@/shared/api/user-config";
import { GrokTtsVoiceSelect } from "@/shared/components/workbench/grok-tts-voice-select";
import { MiniMaxTtsVoiceSelect } from "@/shared/components/workbench/minimax-tts-voice-select";
import { ModelPicker } from "@/shared/components/workbench/model-picker";
import { audioFormatOptions, audioVoiceOptions, normalizeAudioSpeedValue } from "@/shared/lib/audio-generation";
import { isMimoVoiceDesignModel } from "@/shared/lib/mimo-tts";
import { sanitizeModelConfigPatch } from "@/shared/lib/model-config-persist";
import { catalogModelProtocol, type AiConfig, type ModelCapability } from "@/shared/lib/model-config-pure";
import { clearStorageConfigCache } from "@/shared/media/image-storage";
import { cn } from "@/shared/lib/utils";
import { useConfigStore, useEffectiveConfig } from "@/shared/stores/use-config-store";
import { useUserStore } from "@/shared/stores/use-user-store";

type ModelGroup = {
    capability: ModelCapability;
    modelKey: "imageModel" | "videoModel" | "textModel" | "audioModel";
    channelKey: "imageChannelId" | "videoChannelId" | "textChannelId" | "audioChannelId";
    shortLabel: string;
    modalLabel: string;
};

const modelGroups: ModelGroup[] = [
    { capability: "image", modelKey: "imageModel", channelKey: "imageChannelId", shortLabel: "图像", modalLabel: "默认生图模型" },
    { capability: "video", modelKey: "videoModel", channelKey: "videoChannelId", shortLabel: "视频", modalLabel: "默认视频模型" },
    { capability: "text", modelKey: "textModel", channelKey: "textChannelId", shortLabel: "文本", modalLabel: "默认文本模型" },
    { capability: "audio", modelKey: "audioModel", channelKey: "audioChannelId", shortLabel: "音频", modalLabel: "默认音频模型" },
];

type PreferencesTab = "models" | "voice";
type SyncStatus = "idle" | "saving" | "saved" | "error";

const PREF_TABS: Array<{ key: PreferencesTab; label: string }> = [
    { key: "models", label: "模型与画布" },
    { key: "voice", label: "语音与提示词" },
];

type AppPreferencesPanelProps = {
    active?: boolean;
    /** page: 独立个人中心偏好页（操作后自动同步云端）；modal: 缺模型应急快捷配置弹窗。 */
    mode?: "page" | "modal";
};

export function AppPreferencesPanel({ active = true, mode = "page" }: AppPreferencesPanelProps) {
    const { message } = App.useApp();
    const [savingConfig, setSavingConfig] = useState(false);
    const [syncStatus, setSyncStatus] = useState<SyncStatus>("idle");
    const [activeTab, setActiveTab] = useState<PreferencesTab>("models");
    const accountConfigRef = useRef<{ ready: boolean }>({ ready: false });
    const debounceTimerRef = useRef<number | null>(null);
    const syncSeqRef = useRef(0);

    const config = useConfigStore((state) => state.config);
    const effectiveConfig = useEffectiveConfig();
    const updateConfig = useConfigStore((state) => state.updateConfig);
    const shouldPromptContinue = useConfigStore((state) => state.shouldPromptContinue);
    const setConfigDialogOpen = useConfigStore((state) => state.setConfigDialogOpen);
    const clearPromptContinue = useConfigStore((state) => state.clearPromptContinue);
    const token = useUserStore((state) => state.user?.id ?? "");
    const user = useUserStore((state) => state.user);
    const modelConfig = { ...config, publicChannels: effectiveConfig.publicChannels, models: effectiveConfig.models };
    const audioConfig = {
        ...modelConfig,
        model: config.audioModel,
        audioModel: config.audioModel,
        activeChannelId: modelConfig.audioChannelId || modelConfig.activeChannelId,
    };
    const audioProtocol = catalogModelProtocol(audioConfig, config.audioModel, audioConfig.audioChannelId || audioConfig.activeChannelId);
    const useGrokVoices = audioProtocol.toLowerCase().includes("grok");
    const useMiniMaxVoices = audioProtocol.toLowerCase().includes("minimax");
    const isModal = mode === "modal";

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

    useEffect(() => {
        return () => {
            if (debounceTimerRef.current !== null) window.clearTimeout(debounceTimerRef.current);
        };
    }, []);

    const persistLatestConfig = useCallback(async () => {
        if (!token || !accountConfigRef.current.ready) return;
        const seq = ++syncSeqRef.current;
        setSyncStatus("saving");
        try {
            await syncUserModelConfig(useConfigStore.getState().config);
            clearStorageConfigCache();
            if (seq === syncSeqRef.current) setSyncStatus("saved");
        } catch (error) {
            if (seq === syncSeqRef.current) {
                setSyncStatus("error");
                message.error(error instanceof Error ? "同步配置失败：" + error.message : "同步配置失败");
            }
        }
    }, [message, token]);

    const scheduleAutoSync = useCallback(
        (immediate = false) => {
            if (isModal) return;
            if (debounceTimerRef.current !== null) {
                window.clearTimeout(debounceTimerRef.current);
                debounceTimerRef.current = null;
            }
            if (immediate) {
                void persistLatestConfig();
                return;
            }
            debounceTimerRef.current = window.setTimeout(() => {
                debounceTimerRef.current = null;
                void persistLatestConfig();
            }, 600);
        },
        [isModal, persistLatestConfig],
    );

    const applyField = useCallback(
        <K extends keyof AiConfig>(key: K, value: AiConfig[K], immediate = true) => {
            updateConfig(key, value);
            scheduleAutoSync(immediate);
        },
        [scheduleAutoSync, updateConfig],
    );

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

    const audioVoiceControl = useGrokVoices ? (
        <GrokTtsVoiceSelect
            config={audioConfig}
            model={config.audioModel}
            value={config.audioVoice || "eve"}
            enabled={active}
            onChange={(value) => applyField("audioVoice", value, true)}
        />
    ) : useMiniMaxVoices ? (
        <MiniMaxTtsVoiceSelect
            config={audioConfig}
            model={config.audioModel}
            value={config.audioVoice || "female-yujie"}
            enabled={active}
            onChange={(value) => applyField("audioVoice", value, true)}
        />
    ) : (
        <Select
            showSearch
            optionFilterProp="label"
            suffixIcon={<ChevronDown className="size-3.5 text-zinc-400" />}
            value={config.audioVoice}
            options={audioVoiceOptions}
            onChange={(value) => applyField("audioVoice", value, true)}
            className="w-full"
        />
    );

    if (isModal) {
        return (
            <div className={active ? "flex h-full min-h-0 flex-col" : "hidden"}>
                <div className="hover-scrollbar min-h-0 flex-1 overflow-y-auto pr-1">
                    <Form layout="vertical" requiredMark={false}>
                        <div className="grid gap-4 md:grid-cols-2">
                            {modelGroups.map((group) => (
                                <Form.Item key={group.modelKey} label={group.modalLabel} className="mb-4">
                                    <ModelPicker
                                        config={modelConfig}
                                        value={modelConfig[group.modelKey]}
                                        channelId={modelConfig[group.channelKey]}
                                        onChange={(model, channelId) => {
                                            updateConfig(group.modelKey, model);
                                            if (channelId) updateConfig(group.channelKey, channelId);
                                        }}
                                        capability={group.capability}
                                        className="!h-9 !rounded-lg"
                                        fullWidth
                                    />
                                </Form.Item>
                            ))}
                        </div>
                        <div className="grid gap-4 md:grid-cols-4">
                            <Form.Item label="画布默认生图张数" extra="新建节点默认使用，单节点可覆盖。" className="mb-4">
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
                                {audioVoiceControl}
                            </Form.Item>
                            <Form.Item label="默认音频格式" className="mb-4">
                                <Select
                                    suffixIcon={<ChevronDown className="size-3.5 text-zinc-400" />}
                                    value={config.audioFormat}
                                    options={audioFormatOptions}
                                    onChange={(value) => updateConfig("audioFormat", value)}
                                />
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
                        <Form.Item label="视频同步音频" className="mb-4" extra="视频生成请求默认开启音频。">
                            <Switch checked={config.videoGenerateAudio === "true"} onChange={(checked) => updateConfig("videoGenerateAudio", checked ? "true" : "false")} />
                        </Form.Item>
                        <Form.Item label="系统提示词" className="mb-0">
                            <Input.TextArea
                                rows={3}
                                value={config.systemPrompt}
                                placeholder="例如：你是一位擅长电影感写实摄影的视觉导演。"
                                onChange={(event) => updateConfig("systemPrompt", event.target.value)}
                            />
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

    return (
        <div className="space-y-5">
            {/* 页内轻 Tab + 右侧极轻自动同步状态 */}
            <div className="flex flex-wrap items-center justify-between gap-3">
                <div
                    role="tablist"
                    aria-label="AI 偏好分类"
                    className="inline-flex rounded-lg bg-zinc-100/90 p-0.5 dark:bg-zinc-900"
                >
                    {PREF_TABS.map((tab) => {
                        const activeItem = activeTab === tab.key;
                        return (
                            <button
                                key={tab.key}
                                type="button"
                                role="tab"
                                aria-selected={activeItem}
                                onClick={() => setActiveTab(tab.key)}
                                className={cn(
                                    "h-7 rounded-md px-3 text-xs font-medium transition-colors",
                                    activeItem
                                        ? "!bg-white !text-zinc-950 shadow-[0_1px_2px_rgba(0,0,0,0.06)] dark:!bg-zinc-800 dark:!text-zinc-50"
                                        : "!bg-transparent !text-zinc-500 hover:!text-zinc-900 dark:!text-zinc-400 dark:hover:!text-zinc-100",
                                )}
                            >
                                {tab.label}
                            </button>
                        );
                    })}
                </div>

                {syncStatus === "saving" ? (
                    <span className="inline-flex items-center gap-1.5 text-xs text-zinc-400 dark:text-zinc-500">
                        <Loader2 className="size-3 animate-spin" />
                        <span>同步中…</span>
                    </span>
                ) : syncStatus === "saved" ? (
                    <span className="inline-flex items-center gap-1 text-xs text-zinc-400 dark:text-zinc-500">
                        <Check className="size-3 text-emerald-500" />
                        <span>已自动保存</span>
                    </span>
                ) : syncStatus === "error" ? (
                    <button
                        type="button"
                        onClick={() => void persistLatestConfig()}
                        className="cursor-pointer !bg-transparent text-xs !text-red-500 hover:!text-red-600"
                    >
                        同步失败，点击重试
                    </button>
                ) : null}
            </div>

            {activeTab === "models" ? (
                <div className="space-y-6">
                    {/* 分组 1：默认模型 */}
                    <section>
                        <div className="mb-2 px-1 text-xs font-medium text-zinc-500 dark:text-zinc-400">默认模型</div>
                        <div className="divide-y divide-zinc-200/60 overflow-hidden rounded-xl border border-zinc-200/75 bg-zinc-50/55 dark:divide-zinc-800/70 dark:border-zinc-800/80 dark:bg-zinc-900/45">
                            {modelGroups.map((group) => (
                                <div
                                    key={group.modelKey}
                                    className="flex flex-wrap items-center justify-between gap-4 px-4 py-3"
                                >
                                    <span className="text-[13.5px] font-medium text-zinc-900 dark:text-zinc-100">
                                        {group.shortLabel}
                                    </span>
                                    <div className="w-full sm:w-[280px]">
                                        <ModelPicker
                                            config={modelConfig}
                                            value={modelConfig[group.modelKey]}
                                            channelId={modelConfig[group.channelKey]}
                                            onChange={(model, channelId) => {
                                                updateConfig(group.modelKey, model);
                                                if (channelId) updateConfig(group.channelKey, channelId);
                                                scheduleAutoSync(true);
                                            }}
                                            capability={group.capability}
                                            className="!h-8 !rounded-lg !bg-white dark:!bg-zinc-950"
                                            fullWidth
                                        />
                                    </div>
                                </div>
                            ))}
                        </div>
                    </section>

                    {/* 分组 2：画布与视频 */}
                    <section>
                        <div className="mb-2 px-1 text-xs font-medium text-zinc-500 dark:text-zinc-400">画布与视频</div>
                        <div className="divide-y divide-zinc-200/60 overflow-hidden rounded-xl border border-zinc-200/75 bg-zinc-50/55 dark:divide-zinc-800/70 dark:border-zinc-800/80 dark:bg-zinc-900/45">
                            <div className="flex flex-wrap items-center justify-between gap-4 px-4 py-3">
                                <div className="min-w-0">
                                    <div className="text-[13.5px] font-medium text-zinc-900 dark:text-zinc-100">画布出图张数</div>
                                    <div className="mt-0.5 text-xs text-zinc-500 dark:text-zinc-400">
                                        新建节点默认使用（1–15 张），单节点可单独覆盖
                                    </div>
                                </div>
                                <Input
                                    aria-label="画布默认生图张数"
                                    type="number"
                                    min={1}
                                    max={15}
                                    value={config.canvasImageCount}
                                    onChange={(event) => applyField("canvasImageCount", event.target.value, false)}
                                    onBlur={(event) => applyField("canvasImageCount", normalizeImageCount(event.target.value), true)}
                                    className="!h-8 !w-20 !rounded-lg !bg-white text-center font-mono tabular-nums dark:!bg-zinc-950"
                                />
                            </div>

                            <div className="flex items-center justify-between gap-4 px-4 py-3">
                                <div className="min-w-0">
                                    <div className="text-[13.5px] font-medium text-zinc-900 dark:text-zinc-100">视频同步音频</div>
                                    <div className="mt-0.5 text-xs text-zinc-500 dark:text-zinc-400">
                                        视频生成默认开启伴音
                                    </div>
                                </div>
                                <Switch
                                    checked={config.videoGenerateAudio === "true"}
                                    onChange={(checked) => applyField("videoGenerateAudio", checked ? "true" : "false", true)}
                                />
                            </div>
                        </div>
                    </section>
                </div>
            ) : (
                <div className="space-y-6">
                    {/* 分组 1：语音合成 */}
                    <section>
                        <div className="mb-2 px-1 text-xs font-medium text-zinc-500 dark:text-zinc-400">语音合成</div>
                        <div className="divide-y divide-zinc-200/60 overflow-hidden rounded-xl border border-zinc-200/75 bg-zinc-50/55 dark:divide-zinc-800/70 dark:border-zinc-800/80 dark:bg-zinc-900/45">
                            <div className="flex flex-wrap items-center justify-between gap-4 px-4 py-3">
                                <span className="text-[13.5px] font-medium text-zinc-900 dark:text-zinc-100">音色</span>
                                <div className="w-full sm:w-[240px]">{audioVoiceControl}</div>
                            </div>

                            <div className="flex flex-wrap items-center justify-between gap-4 px-4 py-3">
                                <span className="text-[13.5px] font-medium text-zinc-900 dark:text-zinc-100">输出格式</span>
                                <div className="w-full sm:w-[240px]">
                                    <Select
                                        suffixIcon={<ChevronDown className="size-3.5 text-zinc-400" />}
                                        value={config.audioFormat}
                                        options={audioFormatOptions}
                                        onChange={(value) => applyField("audioFormat", value, true)}
                                        className="w-full"
                                    />
                                </div>
                            </div>

                            <div className="flex flex-wrap items-center justify-between gap-4 px-4 py-3">
                                <div>
                                    <div className="text-[13.5px] font-medium text-zinc-900 dark:text-zinc-100">语速</div>
                                    <div className="mt-0.5 text-xs text-zinc-500 dark:text-zinc-400">范围 0.25–4x</div>
                                </div>
                                <Input
                                    aria-label="默认音频语速"
                                    type="number"
                                    min={0.25}
                                    max={4}
                                    step={0.05}
                                    value={config.audioSpeed}
                                    onChange={(event) => applyField("audioSpeed", event.target.value, false)}
                                    onBlur={(event) => applyField("audioSpeed", normalizeAudioSpeedValue(event.target.value), true)}
                                    className="!h-8 !w-24 !rounded-lg !bg-white text-center font-mono tabular-nums dark:!bg-zinc-950"
                                />
                            </div>

                            {isMimoVoiceDesignModel(config.audioModel) ? (
                                <div className="space-y-2 px-4 py-3">
                                    <div className="text-[13.5px] font-medium text-zinc-900 dark:text-zinc-100">音色描述</div>
                                    <Input
                                        value={config.audioInstructions}
                                        placeholder="例如：年轻女性，声音清亮自然，有亲和力。"
                                        onChange={(event) => applyField("audioInstructions", event.target.value, false)}
                                        onBlur={() => scheduleAutoSync(true)}
                                        className="!h-8 !rounded-lg !bg-white dark:!bg-zinc-950"
                                    />
                                </div>
                            ) : null}

                            <div className="space-y-2 px-4 py-3">
                                <div className="text-[13.5px] font-medium text-zinc-900 dark:text-zinc-100">朗读指令</div>
                                <Input.TextArea
                                    rows={2}
                                    value={config.audioInstructions}
                                    placeholder="例如：自然、温暖、适合旁白。"
                                    onChange={(event) => applyField("audioInstructions", event.target.value, false)}
                                    onBlur={() => scheduleAutoSync(true)}
                                    className="!rounded-lg !bg-white dark:!bg-zinc-950"
                                />
                            </div>
                        </div>
                    </section>

                    {/* 分组 2：系统提示词 */}
                    <section>
                        <div className="mb-2 flex items-center justify-between px-1">
                            <span className="text-xs font-medium text-zinc-500 dark:text-zinc-400">系统提示词</span>
                            <span className="font-mono text-[11px] tabular-nums text-zinc-400 dark:text-zinc-500">
                                {config.systemPrompt.length} 字
                            </span>
                        </div>
                        <div className="rounded-xl border border-zinc-200/75 bg-zinc-50/55 p-4 dark:border-zinc-800/80 dark:bg-zinc-900/45">
                            <Input.TextArea
                                rows={5}
                                value={config.systemPrompt}
                                placeholder="例如：你是一位擅长电影感写实摄影的视觉导演。"
                                onChange={(event) => applyField("systemPrompt", event.target.value, false)}
                                onBlur={() => scheduleAutoSync(true)}
                                className="!rounded-lg !bg-white dark:!bg-zinc-950"
                            />
                        </div>
                    </section>
                </div>
            )}
        </div>
    );
}

function normalizeImageCount(value: string) {
    return String(Math.max(1, Math.min(15, Math.floor(Math.abs(Number(value)) || 3))));
}
