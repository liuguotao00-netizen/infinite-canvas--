"use client";

import { App, Form, type FormInstance } from "antd";
import { useCallback, useEffect, useState } from "react";

import { emptyChannel } from "@/components/admin-settings/settings-constants";
import { mergeChannelApiKeys, normalizeChannel, normalizeSettings } from "@/components/admin-settings/settings-normalize";
import { useChannelCatalog } from "@/components/admin-settings/use-channel-catalog";
import { LOGIN_REQUIRED_MESSAGE } from "@/lib/auth-gate";
import { fetchAdminSettings, saveAdminChannelSettings, type AdminModelChannel, type AdminSettings } from "@/services/api/admin";
import {
    fetchAdminChannelCatalog,
    getAdminChannelModel,
    importAdminChannelModels,
    listAdminAllChannelModels,
    setAdminChannelRetiredModels,
    testAdminChannelModel,
    type AdminChannelModelListItem,
    type ChannelCatalogDiff,
} from "@/services/api/channel-models";
import { detailToForm, tierToPayload } from "@/app/(admin)/admin/models/model-editor-form";
import { clearStorageConfigCache } from "@/services/image-storage";
import { useConfigStore } from "@/stores/use-config-store";
import { useUserStore } from "@/stores/use-user-store";

import { buildChannelInventoryByChannelId, resolveChannelInventory, type ChannelInventoryByChannelId } from "./channel-inventory";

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
    const [testChannelIndex, setTestChannelIndex] = useState<number | null>(null);
    const [testKeyword, setTestKeyword] = useState("");
    const [selectedTestModels, setSelectedTestModels] = useState<string[]>([]);
    const [testingModels, setTestingModels] = useState<string[]>([]);
    const [testResults, setTestResults] = useState<Record<string, { status: "success" | "error"; duration?: string; message: string }>>({});
    const [isModelSelectorOpen, setIsModelSelectorOpen] = useState(false);
    const [fetchedCatalogModelIds, setFetchedCatalogModelIds] = useState<string[]>([]);
    const [catalogDiff, setCatalogDiff] = useState<ChannelCatalogDiff | null>(null);
    const [inventoryByChannelId, setInventoryByChannelId] = useState<ChannelInventoryByChannelId>({});
    const [inventoryRows, setInventoryRows] = useState<AdminChannelModelListItem[]>([]);

    const refreshInventory = useCallback(async () => {
        if (!token) return;
        try {
            const result = await listAdminAllChannelModels(token);
            const rows = result.models || [];
            setInventoryRows(rows);
            setInventoryByChannelId(buildChannelInventoryByChannelId(rows));
        } catch {
            /* 保留上一轮统计 */
        }
    }, [token]);

    const syncSettingsFromServer = useCallback(async () => {
        if (!token) return;
        const refreshed = normalizeSettings(await fetchAdminSettings(token));
        setChannels(refreshed.private.channels);
        onSettingsChange(refreshed);
        form.setFieldsValue(refreshed);
    }, [token, form, onSettingsChange]);

    const channelBaseUrl = Form.useWatch("baseUrl", channelForm);
    const { modelLabel } = useChannelCatalog(channels);

    useEffect(() => {
        setChannels(settings.private.channels);
    }, [settings]);

    useEffect(() => {
        void refreshInventory();
    }, [refreshInventory]);

    const openChannelDrawer = (index: number | null) => {
        setEditingChannelIndex(index);
        setIsChannelDrawerOpen(true);
        const channel = index === null ? emptyChannel : normalizeChannel(channels[index]);
        channelForm.setFieldsValue(channel);
    };

    const closeChannelDrawer = () => {
        setIsChannelDrawerOpen(false);
        setEditingChannelIndex(null);
        channelForm.resetFields();
    };

    const persistChannels = async (nextChannels: AdminModelChannel[]) => {
        if (!token) throw new Error(LOGIN_REQUIRED_MESSAGE);
        const values = normalizeSettings(form.getFieldsValue(true) as AdminSettings);
        const nextSettings = normalizeSettings({
            ...values,
            private: { ...values.private, channels: nextChannels },
        });
        const saved = normalizeSettings(await saveAdminChannelSettings(token, nextSettings));
        clearStorageConfigCache();
        const merged = mergeChannelApiKeys(nextChannels, saved);
        setChannels(merged.private.channels);
        onSettingsChange(merged);
        await refreshInventory();
        await useConfigStore
            .getState()
            .loadPublicSettings()
            .catch(() => undefined);
        message.success("已保存");
        return merged.private.channels;
    };

    const saveChannel = async () => {
        const values = await channelForm.validateFields();
        const channel = normalizeChannel(values);
        const retiredModels = channel.retiredModels || [];
        const nextChannels = [...channels];
        const targetIndex = editingChannelIndex;
        if (targetIndex === null) nextChannels.push(channel);
        else nextChannels[targetIndex] = channel;
        const savedChannels = await persistChannels(nextChannels);
        const savedChannel =
            targetIndex === null ? savedChannels[savedChannels.length - 1] : savedChannels[targetIndex];
        if (savedChannel?.id) {
            await setAdminChannelRetiredModels(savedChannel.id, retiredModels, token);
            await syncSettingsFromServer();
        }
        closeChannelDrawer();
    };

    const resolveEditingChannelId = () => {
        const draft = normalizeChannel(channelForm.getFieldsValue(true));
        if (draft.id) return draft.id;
        if (editingChannelIndex !== null) {
            return normalizeChannel(channels[editingChannelIndex]).id || "";
        }
        return "";
    };

    const fetchChannelModelList = async () => {
        if (!token) return;
        const channelId = resolveEditingChannelId();
        if (!channelId) {
            message.warning("请先保存渠道后再读取模型目录");
            return;
        }
        const channel = channelForm.getFieldsValue();
        if (!channel?.baseUrl) {
            message.warning("请先填写接口地址");
            return;
        }
        const diff = await fetchAdminChannelCatalog(channelId, token);
        const keys = diff?.models || [];
        setCatalogDiff(diff);
        setFetchedCatalogModelIds(keys);
        if (diff.disabled?.length) {
            message.warning(`已自动停用 ${diff.disabled.length} 个上游已消失的模型`);
        }
        await refreshInventory();
        try {
            await syncSettingsFromServer();
        } catch {
            /* 库存列已更新，渠道列表可稍后刷新 */
        }
        return keys;
    };

    const resolveExistingImportKeys = () => {
        const channelId = resolveEditingChannelId();
        const inventory = channelId ? inventoryByChannelId[channelId] : undefined;
        const rows = inventory?.modelKeys ?? [];
        return rows.flatMap((key) => [key]);
    };

    const openChannelModelSelector = () => {
        setCatalogDiff(null);
        setIsModelSelectorOpen(true);
    };
    const closeChannelModelSelector = () => setIsModelSelectorOpen(false);

    const confirmChannelModelSelector = async (models: string[]) => {
        if (!token) return;
        const channelId = resolveEditingChannelId();
        if (!channelId) {
            message.warning("请先保存渠道后再导入模型");
            return;
        }
        const result = await importAdminChannelModels(channelId, models, token);
        closeChannelModelSelector();
        await refreshInventory();
        message.success(`已导入 ${result.added} 个模型到模型管理（默认停用，请配置协议/合同/价档后再启用）`);
    };

    const openTestDialog = (index: number) => {
        const channel = normalizeChannel(channels[index]);
        if (!channel.baseUrl) {
            message.warning("请先填写接口地址");
            return;
        }
        if (resolveChannelInventory(inventoryByChannelId, channel).total === 0) {
            message.warning("请先拉取模型目录");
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
        const row = inventoryRows.find(
            (item) =>
                item.channelId === channel.id &&
                (item.modelKey === model || item.providerModelKey === model),
        );
        if (!row) {
            message.warning("请先在「模型管理」为该渠道创建并配置库存行");
            return;
        }
        setTestingModels((current) => [...current, model]);
        try {
            const detail = await getAdminChannelModel(row.id, token);
            const values = detailToForm(detail);
            let capabilityConfig: Record<string, unknown> | null = null;
            if (values.capability !== "audio") {
                capabilityConfig = JSON.parse(values.capabilityConfigText || "{}") as Record<string, unknown>;
            }
            const priceTiers = (values.tiers || []).map((tier, index) => tierToPayload(tier, index, values.billingMode));
            const result = await testAdminChannelModel(
                channel.id,
                {
                    modelKey: detail.modelKey,
                    displayName: values.displayName,
                    description: values.description,
                    providerModelKey: values.providerModelKey,
                    channelLabel: values.channelLabel,
                    icon: values.icon,
                    sortOrder: values.sortOrder,
                    tags: (detail.tags || []).map((tag) => ({ text: tag.text, color: tag.color })),
                    capability: values.capability,
                    protocol: values.protocol,
                    protocolRelease: values.protocolRelease,
                    enabled: values.enabled,
                    referenceVideoBilling: values.referenceVideoBilling,
                    priceCurrency: values.priceCurrency,
                    billingMode: values.billingMode,
                    capabilityConfig,
                    priceTiers,
                },
                token,
            );
            setTestResults((current) => ({
                ...current,
                [model]: {
                    status: "success",
                    duration: `${(result.durationMs / 1000).toFixed(2)}s`,
                    message: "上游响应成功",
                },
            }));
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
    const testInventory = testChannel ? resolveChannelInventory(inventoryByChannelId, testChannel) : null;
    const testModels = (testInventory?.modelKeys ?? []).filter((model) => model.toLowerCase().includes(testKeyword.trim().toLowerCase()));

    return {
        token,
        channels,
        channelForm,
        editingChannelIndex,
        isChannelDrawerOpen,
        testChannelIndex,
        testKeyword,
        setTestKeyword,
        selectedTestModels,
        setSelectedTestModels,
        testingModels,
        testResults,
        isModelSelectorOpen,
        fetchedCatalogModelIds,
        catalogDiff,
        existingImportKeys: resolveExistingImportKeys(),
        channelBaseUrl,
        testChannel,
        testInventory,
        testModels,
        inventoryByChannelId,
        inventoryRows,
        modelLabel,
        setChannels,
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