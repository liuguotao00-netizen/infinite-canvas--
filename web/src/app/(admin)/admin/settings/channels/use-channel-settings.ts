"use client";

import { App, Form, type FormInstance } from "antd";
import { useEffect, useState } from "react";

import { emptyChannel } from "@/components/admin-settings/settings-constants";
import { collectChannelModels, collectChannelWorkflows, collectKnownModels, filterModels, mergeChannelApiKeys, normalizeChannel, normalizeSettings, uniqueModels } from "@/components/admin-settings/settings-normalize";
import { useChannelCatalog } from "@/components/admin-settings/use-channel-catalog";
import { LOGIN_REQUIRED_MESSAGE } from "@/lib/auth-gate";
import { isWorkflowProtocol, modelChannelApiKeyUrls } from "@/lib/model-channel";
import { fetchChannelModels, saveAdminChannelSettings, testChannelModel, type AdminModelChannel, type AdminSettings } from "@/services/api/admin";
import { clearStorageConfigCache as clearMediaStorageConfigCache } from "@/services/file-storage";
import { clearStorageConfigCache as clearImageStorageConfigCache } from "@/services/image-storage";
import { useConfigStore } from "@/stores/use-config-store";
import { useUserStore } from "@/stores/use-user-store";

type UseChannelSettingsOptions = {
    form: FormInstance<AdminSettings>;
    settings: AdminSettings;
    onSettingsChange: (settings: AdminSettings) => void;
};

export function useChannelSettings({ form, settings, onSettingsChange }: UseChannelSettingsOptions) {
    const token = useUserStore((state) => state.token);
    const { message } = App.useApp();
    const [channels, setChannels] = useState<AdminModelChannel[]>([]);
    const [channelForm] = Form.useForm<AdminModelChannel>();
    const [editingChannelIndex, setEditingChannelIndex] = useState<number | null>(null);
    const [isChannelDrawerOpen, setIsChannelDrawerOpen] = useState(false);
    const [workflowChannelDraft, setWorkflowChannelDraft] = useState<AdminModelChannel>(emptyChannel);
    const [testChannelIndex, setTestChannelIndex] = useState<number | null>(null);
    const [testKeyword, setTestKeyword] = useState("");
    const [selectedTestModels, setSelectedTestModels] = useState<string[]>([]);
    const [testingModels, setTestingModels] = useState<string[]>([]);
    const [testResults, setTestResults] = useState<Record<string, { status: "success" | "error"; duration?: string; message: string }>>({});
    const [isModelSelectorOpen, setIsModelSelectorOpen] = useState(false);
    const [knownModels, setKnownModels] = useState<string[]>([]);

    const channelProtocol = Form.useWatch("protocol", channelForm);
    const channelBaseUrl = Form.useWatch("baseUrl", channelForm);
    const { modelLabel } = useChannelCatalog(channels, { protocol: channelProtocol, baseUrl: channelBaseUrl });
    const channelApiKeyUrl = channelProtocol ? modelChannelApiKeyUrls[channelProtocol] : undefined;

    // 设置加载/保存完成后，把渠道列表同步到本模块，避免渠道状态散落在页面壳里。
    useEffect(() => {
        setChannels(settings.private.channels);
        setKnownModels((current) => uniqueModels([...current, ...collectKnownModels(settings)]));
    }, [settings]);

    const rememberModels = (models: string[]) => {
        setKnownModels((current) => uniqueModels([...current, ...models]));
    };

    const rememberKnownModels = (nextSettings: AdminSettings) => {
        rememberModels(collectKnownModels(nextSettings));
    };

    // TokenDance OAuth 回调结果只影响渠道抽屉，放在渠道模块内处理。
    useEffect(() => {
        if (!token) return;
        const url = new URL(window.location.href);
        const flow = url.searchParams.get("tokendance_oauth");
        const storageKey = flow ? `tokendance:oauth-result:${flow}` : "";
        const raw = storageKey ? sessionStorage.getItem(storageKey) : null;
        if (!raw) return;

        try {
            const result = JSON.parse(raw) as {
                key?: string;
                draft?: Partial<AdminModelChannel>;
                editingChannelIndex?: number | null;
            };
            if (!result.key || !result.draft) throw new Error("TokenDance 授权结果不完整");

            const channel = normalizeChannel({ ...result.draft, apiKey: result.key });
            setEditingChannelIndex(typeof result.editingChannelIndex === "number" ? result.editingChannelIndex : null);
            channelForm.setFieldsValue(channel);
            setWorkflowChannelDraft(channel);
            setIsChannelDrawerOpen(true);
            rememberModels(channel.models);
            message.success("TokenDance 登录成功，API Key 已填入");
        } catch (error) {
            message.error(error instanceof Error ? error.message : "TokenDance 授权结果读取失败");
        } finally {
            sessionStorage.removeItem(storageKey);
            url.searchParams.delete("tokendance_oauth");
            window.history.replaceState(null, "", `${url.pathname}${url.search}${url.hash}`);
        }
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [channelForm, message, token]);

    const openChannelDrawer = (index: number | null) => {
        setEditingChannelIndex(index);
        setIsChannelDrawerOpen(true);
        const channel = index === null ? emptyChannel : normalizeChannel(channels[index]);
        channelForm.setFieldsValue(channel);
        setWorkflowChannelDraft(channel);
        rememberModels(channel.models);
    };

    const closeChannelDrawer = () => {
        setIsChannelDrawerOpen(false);
        setEditingChannelIndex(null);
        channelForm.resetFields();
    };

    const persistChannels = async (nextChannels: AdminModelChannel[]) => {
        if (!token) throw new Error(LOGIN_REQUIRED_MESSAGE);
        const values = normalizeSettings(form.getFieldsValue(true) as AdminSettings);
        const nextChannelModels = collectChannelModels(nextChannels);
        const nextChannelWorkflows = collectChannelWorkflows(nextChannels);
        const nextSettings = normalizeSettings({
            ...values,
            public: {
                ...values.public,
                modelChannel: {
                    ...values.public.modelChannel,
                    availableModels: filterModels(values.public.modelChannel.availableModels, nextChannelModels),
                    availableWorkflows: filterModels(
                        values.public.modelChannel.availableWorkflows,
                        nextChannelWorkflows.map((item) => item.value),
                    ),
                },
            },
            private: { ...values.private, channels: nextChannels },
        });
        const saved = normalizeSettings(await saveAdminChannelSettings(token, nextSettings));
        clearImageStorageConfigCache();
        clearMediaStorageConfigCache();
        const merged = mergeChannelApiKeys(nextChannels, saved);
        setChannels(merged.private.channels);
        rememberKnownModels(merged);
        onSettingsChange(merged);
        await useConfigStore
            .getState()
            .loadPublicSettings()
            .catch(() => undefined);
        message.success("已保存");
    };

    const saveChannel = async () => {
        const values = await channelForm.validateFields();
        const channel = normalizeChannel(
            isWorkflowProtocol(values.protocol)
                ? { ...workflowChannelDraft, ...channelForm.getFieldsValue(true), ...values }
                : { ...values, modelCapabilities: channelForm.getFieldValue("modelCapabilities"), parameterTranslation: channelForm.getFieldValue("parameterTranslation") },
        );
        if (channel.protocol === "runninghub" && (!channel.baseUrl.trim() || (!channel.apiKey.trim() && editingChannelIndex === null))) {
            message.error("请填写 RunningHub Base URL 和积分 API Key");
            return;
        }
        rememberModels(channel.models);
        const nextChannels = [...channels];
        if (editingChannelIndex === null) nextChannels.push(channel);
        else nextChannels[editingChannelIndex] = channel;
        await persistChannels(nextChannels);
        closeChannelDrawer();
    };

    const fetchChannelModelList = async () => {
        if (!token) return;
        const channel = channelForm.getFieldsValue();
        if (!channel?.baseUrl) {
            message.warning("请先填写接口地址");
            return;
        }
        if (editingChannelIndex === null && !channel?.apiKey) {
            message.warning("请先填写 API Key");
            return;
        }
        return fetchChannelModels(token, { index: editingChannelIndex ?? undefined, channel: normalizeChannel(channel) });
    };

    const openChannelModelSelector = () => setIsModelSelectorOpen(true);

    const closeChannelModelSelector = () => setIsModelSelectorOpen(false);

    const confirmChannelModelSelector = (models: string[], modelCapabilities: AdminModelChannel["modelCapabilities"], parameterTranslation: string) => {
        channelForm.setFieldsValue({ models, modelCapabilities, parameterTranslation });
        rememberModels(models);
        closeChannelModelSelector();
    };

    const openTestDialog = (index: number) => {
        const channel = normalizeChannel(channels[index]);
        if (!channel.baseUrl || channel.models.length === 0) {
            message.warning("请先填写接口地址和至少一个模型");
            return;
        }
        setTestChannelIndex(index);
        setTestKeyword("");
        setSelectedTestModels([]);
        setTestingModels([]);
        setTestResults({});
    };

    const closeTestDialog = () => {
        setTestChannelIndex(null);
        setTestKeyword("");
        setSelectedTestModels([]);
        setTestingModels([]);
        setTestResults({});
    };

    const testModelOnline = async (model: string) => {
        if (testChannelIndex === null) return;
        if (!token) return;
        const channel = normalizeChannel(channels[testChannelIndex]);
        setTestingModels((current) => [...current, model]);
        try {
            const startedAt = performance.now();
            const result = await testChannelModel(token, { index: testChannelIndex, channel, model });
            setTestResults((current) => ({ ...current, [model]: { status: "success", duration: `${((performance.now() - startedAt) / 1000).toFixed(2)}s`, message: result } }));
        } catch (error) {
            setTestResults((current) => ({ ...current, [model]: { status: "error", message: error instanceof Error ? error.message : "测试失败" } }));
        } finally {
            setTestingModels((current) => current.filter((item) => item !== model));
        }
    };

    const batchTestModels = async () => {
        for (const model of selectedTestModels) {
            await testModelOnline(model);
        }
    };

    const testChannel = testChannelIndex === null ? null : normalizeChannel(channels[testChannelIndex]);
    const testModels = (testChannel?.models || []).filter((model) => `${model} ${modelLabel(model, testChannel)}`.toLowerCase().includes(testKeyword.trim().toLowerCase()));

    return {
        token,
        channels,
        channelForm,
        editingChannelIndex,
        isChannelDrawerOpen,
        workflowChannelDraft,
        setWorkflowChannelDraft,
        testChannelIndex,
        testKeyword,
        setTestKeyword,
        selectedTestModels,
        setSelectedTestModels,
        testingModels,
        testResults,
        isModelSelectorOpen,
        knownModels,
        channelProtocol,
        channelBaseUrl,
        channelApiKeyUrl,
        testChannel,
        testModels,
        modelLabel,
        setChannels,
        rememberModels,
        openChannelDrawer,
        closeChannelDrawer,
        saveChannel,
        fetchChannelModelList,
        openChannelModelSelector,
        closeChannelModelSelector,
        confirmChannelModelSelector,
        openTestDialog,
        closeTestDialog,
        testModelOnline,
        batchTestModels,
        persistChannels,
    };
}

export type ChannelSettingsState = ReturnType<typeof useChannelSettings>;
