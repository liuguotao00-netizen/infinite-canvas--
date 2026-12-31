import { App, Form } from "antd";
import PQueue from "p-queue";
import { createElement, useCallback, useEffect, useMemo, useState, type ReactNode } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { emptyChannel } from "@/features/admin/components/admin-settings/settings-constants";
import { normalizeChannel, normalizeChannelSettings } from "@/features/admin/components/admin-settings/settings-normalize";
import { useChannelCatalog } from "@/features/admin/components/admin-settings/use-channel-catalog";
import {
    adminSettingsQueryKeys,
    createAdminChannel,
    deleteAdminChannel,
    deleteAdminComfyBridge,
    duplicateAdminChannel,
    exportAdminChannels,
    importAdminChannels,
    listAdminChannels,
    listAdminComfyBridges,
    registerAdminComfyBridge,
    updateAdminChannel,
    type AdminChannelExportPayload,
    type AdminChannelImportResult,
    type AdminChannelsListPayload,
    type AdminComfyBridgeRegistration,
    type AdminComfyBridgeSummary,
    type AdminModelChannel,
} from "@/features/admin";
import { buildSaveBody, detailToForm, emptyCapabilityConfig, tierToPayload } from "@/features/admin/workspace/models/model-editor-form";
import { parseConfig } from "@/features/admin/workspace/models/capability-config-utils";
import { listAdminChannelModelBindableProtocols } from "@/features/admin/services/api/bindable-protocols";
import { ApiError, queryErrorMessage } from "@/shared/api/client";
import {
    createAdminChannelModel,
    fetchAdminChannelCatalog,
    getAdminChannelModel,
    listAdminAllChannelModels,
    testAdminChannelModel,
    type AdminChannelModelBindableProtocol,
    type AdminChannelModelListItem,
} from "@/features/admin/services/channel-models";
import { LOGIN_REQUIRED_MESSAGE } from "@/shared/auth/auth-gate";
import { useConfigStore } from "@/shared/stores/use-config-store";
import { useUserStore } from "@/shared/stores/use-user-store";

import { buildChannelInventoryByChannelId, resolveChannelInventory } from "./channel-inventory";

type ChannelDrawerFormValues = AdminModelChannel & {
    clearApiKey?: boolean;
    clearUploadApiKey?: boolean;
};

export type ChannelDrawerTab = "basic" | "keys" | "models";

type BlockingLogicalModelRef = {
    id?: string;
    code?: string;
    name?: string;
};

function canonicalBaseUrl(raw?: string): string {
    const trimmed = String(raw || "")
        .trim()
        .replace(/\/+$/, "");
    if (!trimmed) return "";
    try {
        const parsed = new URL(trimmed);
        return `${parsed.protocol.toLowerCase()}//${parsed.host.toLowerCase()}${parsed.pathname.replace(/\/+$/, "")}${parsed.search}`;
    } catch {
        return trimmed;
    }
}

function sanitizeLoadedChannels(channels: AdminModelChannel[] | undefined): AdminModelChannel[] {
    return normalizeChannelSettings({ channels }).channels.map((item) => ({
        ...item,
        apiKey: "",
        uploadApiKey: "",
        hasApiKey: item.hasApiKey === true,
        hasUploadApiKey: item.hasUploadApiKey === true,
    }));
}

function isOptimisticConflictError(error: unknown): boolean {
    if (error instanceof ApiError) {
        return error.status === 409 || error.reason === "conflict";
    }
    return false;
}

/** 从删除渠道 409 Conflict 错误体中提取阻塞的逻辑模型列表或在途任务数。 */
export function extractChannelDeleteConflict(error: unknown): {
    isConflict: boolean;
    blockingLogicalModels: BlockingLogicalModelRef[];
    activeTaskCount: number;
    message: string;
} {
    if (!(error instanceof ApiError)) {
        return {
            isConflict: false,
            blockingLogicalModels: [],
            activeTaskCount: 0,
            message: error instanceof Error ? error.message : "删除渠道失败",
        };
    }
    const isConflict = error.status === 409 || error.reason === "conflict";
    const data = error.data && typeof error.data === "object" ? (error.data as Record<string, unknown>) : null;
    const nestedDetails =
        data?.details && typeof data.details === "object" ? (data.details as Record<string, unknown>) : null;
    const rawBlocking = Array.isArray(data?.blockingLogicalModels)
        ? data.blockingLogicalModels
        : Array.isArray(nestedDetails?.blockingLogicalModels)
          ? nestedDetails.blockingLogicalModels
          : [];
    const blockingLogicalModels: BlockingLogicalModelRef[] = rawBlocking
        .filter((item): item is Record<string, unknown> => Boolean(item) && typeof item === "object")
        .map((item) => ({
            id: typeof item.id === "string" ? item.id : undefined,
            code: typeof item.code === "string" ? item.code : undefined,
            name: typeof item.name === "string" ? item.name : undefined,
        }));
    const rawTasks = data?.activeTaskCount ?? nestedDetails?.activeTaskCount;
    const activeTaskCount = typeof rawTasks === "number" && Number.isFinite(rawTasks) ? rawTasks : 0;
    return {
        isConflict,
        blockingLogicalModels,
        activeTaskCount,
        message: error.message || "删除渠道失败",
    };
}

/** 系统渠道单条 CRUD 管理 Hook（单源 TanStack Query，无 useState 双源状态）。 */
export function useChannelSettings() {
    const token = useUserStore((state) => state.user?.id ?? "");
    const { message, modal } = App.useApp();
    const queryClient = useQueryClient();
    const [channelForm] = Form.useForm<ChannelDrawerFormValues>();
    const [editingChannelId, setEditingChannelId] = useState<string | null>(null);
    const [isChannelDrawerOpen, setIsChannelDrawerOpen] = useState(false);
    const [drawerInitialTab, setDrawerInitialTab] = useState<ChannelDrawerTab>("basic");
    const [conflictMessage, setConflictMessage] = useState("");
    const [testChannelIndex, setTestChannelIndex] = useState<number | null>(null);
    const [testKeyword, setTestKeyword] = useState("");
    const [selectedTestModels, setSelectedTestModels] = useState<string[]>([]);
    const [testingModels, setTestingModels] = useState<string[]>([]);
    const [testResults, setTestResults] = useState<Record<string, { status: "success" | "error"; duration?: string; message: string }>>({});
    const [isImportModalOpen, setIsImportModalOpen] = useState(false);
    const [importJsonText, setImportJsonText] = useState("");
    const [lastImportResult, setLastImportResult] = useState<AdminChannelImportResult | null>(null);
    const [lastRegisteredBridge, setLastRegisteredBridge] = useState<AdminComfyBridgeRegistration | null>(null);

    const channelsQuery = useQuery({
        queryKey: adminSettingsQueryKeys.channels(token),
        queryFn: async ({ signal }): Promise<AdminChannelsListPayload> => {
            const data = await listAdminChannels(signal);
            return { channels: sanitizeLoadedChannels(data.channels) };
        },
        enabled: Boolean(token),
    });

    const channels = useMemo(() => channelsQuery.data?.channels ?? [], [channelsQuery.data]);

    const inventoryQuery = useQuery({
        queryKey: ["admin", "channel-inventory", token],
        queryFn: ({ signal }) => listAdminAllChannelModels(undefined, signal),
        enabled: Boolean(token),
    });
    const inventoryRows: AdminChannelModelListItem[] = inventoryQuery.data?.models || [];
    const inventoryByChannelId = useMemo(() => buildChannelInventoryByChannelId(inventoryRows), [inventoryRows]);

    const comfyBridgesQuery = useQuery({
        queryKey: ["admin", "comfy-bridges", token],
        queryFn: ({ signal }) => listAdminComfyBridges(signal),
        enabled: Boolean(token && isChannelDrawerOpen),
    });
    const comfyBridges: AdminComfyBridgeSummary[] = comfyBridgesQuery.data || [];

    const bindableProtocolsQuery = useQuery({
        queryKey: ["admin", "bindable-protocols", token],
        queryFn: ({ signal }) => listAdminChannelModelBindableProtocols(undefined, signal),
        enabled: Boolean(token && isChannelDrawerOpen),
        staleTime: 60_000,
    });
    const bindableProtocols: AdminChannelModelBindableProtocol[] = useMemo(
        () => (bindableProtocolsQuery.data || []).filter((item) => item.enabled),
        [bindableProtocolsQuery.data],
    );

    useEffect(() => {
        const text = queryErrorMessage(channelsQuery.error, "读取渠道列表失败");
        if (text) message.error(text);
    }, [channelsQuery.error, channelsQuery.isError, message]);

    const refreshInventory = useCallback(async () => {
        if (!token) return;
        try {
            await inventoryQuery.refetch();
        } catch {
            /* 保留上一轮统计 */
        }
    }, [inventoryQuery, token]);

    const syncChannelsFromServer = useCallback(async () => {
        if (!token) return [] as AdminModelChannel[];
        const latest = await queryClient.fetchQuery({
            queryKey: adminSettingsQueryKeys.channels(token),
            queryFn: async ({ signal }): Promise<AdminChannelsListPayload> => {
                const data = await listAdminChannels(signal);
                return { channels: sanitizeLoadedChannels(data.channels) };
            },
            staleTime: 0,
        });
        return latest.channels;
    }, [queryClient, token]);

    const refreshAllAfterMutation = useCallback(async () => {
        await Promise.all([
            syncChannelsFromServer(),
            refreshInventory(),
            useConfigStore
                .getState()
                .loadPublicSettings()
                .catch(() => undefined),
        ]);
        void queryClient.invalidateQueries({ queryKey: adminSettingsQueryKeys.channels(token) });
        void queryClient.invalidateQueries({ queryKey: ["admin", "channels"] });
        void queryClient.invalidateQueries({ queryKey: ["admin", "channel-models"] });
        void queryClient.invalidateQueries({ queryKey: ["admin", "logical-models"] });
    }, [queryClient, refreshInventory, syncChannelsFromServer, token]);

    const editingChannel = useMemo(
        () => (editingChannelId ? channels.find((item) => item.id === editingChannelId) ?? null : null),
        [channels, editingChannelId],
    );
    const channelBaseUrl = Form.useWatch("baseUrl", channelForm);
    const baseUrlChanged = useMemo(() => {
        if (!editingChannel) return false;
        return canonicalBaseUrl(channelBaseUrl) !== canonicalBaseUrl(editingChannel.baseUrl);
    }, [channelBaseUrl, editingChannel]);
    const { modelLabel } = useChannelCatalog(channels);

    const openChannelDrawer = (index: number | null, initialTab?: ChannelDrawerTab) => {
        setConflictMessage("");
        setLastRegisteredBridge(null);
        if (index === null) {
            setEditingChannelId(null);
            setDrawerInitialTab("basic");
            setIsChannelDrawerOpen(true);
            channelForm.setFieldsValue({
                ...emptyChannel,
                apiKey: "",
                uploadApiKey: "",
                clearApiKey: false,
                clearUploadApiKey: false,
            });
            return;
        }
        const target = channels[index];
        if (!target) return;
        setEditingChannelId(target.id);
        setDrawerInitialTab(initialTab || "basic");
        setIsChannelDrawerOpen(true);
        channelForm.setFieldsValue({
            ...normalizeChannel(target),
            apiKey: "",
            uploadApiKey: "",
            clearApiKey: false,
            clearUploadApiKey: false,
        });
    };

    const reloadEditingChannel = async () => {
        const list = await syncChannelsFromServer();
        setConflictMessage("");
        if (!editingChannelId) return;
        const latest = list.find((item) => item.id === editingChannelId);
        if (!latest) {
            message.warning("该渠道已被其他管理员删除");
            closeChannelDrawer();
            return;
        }
        channelForm.setFieldsValue({
            ...normalizeChannel(latest),
            apiKey: "",
            uploadApiKey: "",
            clearApiKey: false,
            clearUploadApiKey: false,
        });
        message.info("已刷新该渠道的最新配置，请核对后重新保存");
    };

    const closeChannelDrawer = () => {
        setIsChannelDrawerOpen(false);
        setEditingChannelId(null);
        setConflictMessage("");
        setLastRegisteredBridge(null);
        channelForm.resetFields();
    };

    const registerComfyBridgeMutation = useMutation({
        mutationFn: async (name: string) => {
            if (!token) throw new Error(LOGIN_REQUIRED_MESSAGE);
            const trimmed = name.trim();
            if (!trimmed) throw new Error("请输入 Bridge 名称");
            const registered = await registerAdminComfyBridge(trimmed);
            setLastRegisteredBridge(registered);
            channelForm.setFieldValue("bridgeId", registered.bridge.id);
            await queryClient.invalidateQueries({ queryKey: ["admin", "comfy-bridges", token] });
            return registered;
        },
        onSuccess: (registered) => {
            message.success(`已注册 Comfy Bridge「${registered.bridge.name}」并自动选中，请立即复制保存一次性 Token`);
        },
        onError: (error) => {
            message.error(error instanceof Error ? error.message : "注册 Comfy Bridge 失败");
        },
    });

    const deleteComfyBridgeMutation = useMutation({
        mutationFn: async (id: string) => {
            if (!token) throw new Error(LOGIN_REQUIRED_MESSAGE);
            await deleteAdminComfyBridge(id);
            if (channelForm.getFieldValue("bridgeId") === id) {
                channelForm.setFieldValue("bridgeId", "");
            }
            setLastRegisteredBridge((prev) => (prev?.bridge.id === id ? null : prev));
            await queryClient.invalidateQueries({ queryKey: ["admin", "comfy-bridges", token] });
            return id;
        },
        onSuccess: () => {
            message.success("已删除 Comfy Bridge");
        },
        onError: (error) => {
            message.error(error instanceof Error ? error.message : "删除 Comfy Bridge 失败");
        },
    });

    const saveChannelMutation = useMutation({
        mutationFn: async (
            values: ChannelDrawerFormValues & { _targetChannelId?: string; _expectedUpdatedAt?: string },
        ) => {
            if (!token) throw new Error(LOGIN_REQUIRED_MESSAGE);
            const targetId = values._targetChannelId || editingChannelId;
            const normalized = normalizeChannel(values);
            const trimmedKey = normalized.apiKey.trim();
            const trimmedUploadKey = (normalized.uploadApiKey || "").trim();
            const keyLineCount = trimmedKey
                ? trimmedKey
                      .split(/\r?\n/)
                      .map((line) => line.trim())
                      .filter(Boolean).length
                : 0;
            if (keyLineCount > 100) {
                throw new Error(`单次最多提交 100 把 API Key（当前 ${keyLineCount} 行）`);
            }
            if (!targetId) {
                const created = await createAdminChannel({
                    name: normalized.name,
                    apiFormat: normalized.apiFormat || "openai",
                    baseUrl: normalized.baseUrl,
                    ...(trimmedKey ? { apiKey: trimmedKey } : {}),
                    keySelectionMode: values.keySelectionMode || "round_robin",
                    ...(trimmedUploadKey ? { uploadApiKey: trimmedUploadKey } : {}),
                    timeout: normalized.timeout,
                    enabled: normalized.enabled,
                    remark: normalized.remark,
                    bridgeId: normalized.bridgeId || undefined,
                    mediaTransport: normalized.mediaTransport,
                });
                await refreshAllAfterMutation();
                return created;
            }
            // 乐观锁版本必须读取抽屉打开时的表单快照，严禁实时读 channelsQuery 列表项被后台刷新覆盖。
            const expectedUpdatedAt = String(values._expectedUpdatedAt || values.updatedAt || "").trim();
            if (!expectedUpdatedAt) {
                throw new Error("缺少乐观锁版本，请刷新页面后重试");
            }
            const updated = await updateAdminChannel(targetId, {
                expectedUpdatedAt,
                name: normalized.name,
                apiFormat: normalized.apiFormat || "openai",
                baseUrl: normalized.baseUrl,
                ...(trimmedKey ? { apiKey: trimmedKey } : {}),
                ...(values.clearApiKey ? { clearApiKey: true } : {}),
                keySelectionMode: values.keySelectionMode || "round_robin",
                ...(trimmedUploadKey ? { uploadApiKey: trimmedUploadKey } : {}),
                ...(values.clearUploadApiKey ? { clearUploadApiKey: true } : {}),
                timeout: normalized.timeout,
                enabled: normalized.enabled,
                remark: normalized.remark,
                bridgeId: values.bridgeId !== undefined ? normalized.bridgeId : "",
                mediaTransport: normalized.mediaTransport,
            });
            await refreshAllAfterMutation();
            return updated;
        },
        onError: (error) => {
            if (isOptimisticConflictError(error)) {
                const text = "该渠道已被其他管理员修改，请刷新后重试";
                setConflictMessage(text);
                message.error(text);
                return;
            }
            message.error(error instanceof Error ? error.message : "保存渠道失败");
        },
    });

    const deleteChannelMutation = useMutation({
        mutationFn: async (id: string) => {
            if (!token) throw new Error(LOGIN_REQUIRED_MESSAGE);
            await deleteAdminChannel(id);
            await refreshAllAfterMutation();
        },
        onSuccess: () => {
            message.success("已删除渠道并清空密钥");
        },
        onError: (error) => {
            const conflict = extractChannelDeleteConflict(error);
            if (conflict.isConflict && (conflict.blockingLogicalModels.length > 0 || conflict.activeTaskCount > 0)) {
                const sections: ReactNode[] = [];
                if (conflict.activeTaskCount > 0) {
                    sections.push(
                        createElement(
                            "p",
                            { key: "active-tasks", className: "m-0 text-xs font-medium text-amber-700 dark:text-amber-300" },
                            `仍有 ${conflict.activeTaskCount} 个在途任务正在使用该渠道，请等待任务结束或取消后再删除。`,
                        ),
                    );
                }
                if (conflict.blockingLogicalModels.length > 0) {
                    sections.push(
                        createElement(
                            "p",
                            { key: "blocking-intro", className: "m-0 text-xs" },
                            "以下活跃前台逻辑模型正在引用该渠道下的渠道模型，请先在「前台模型」中移除对应供应线路后再删除渠道：",
                        ),
                        createElement(
                            "ul",
                            { key: "blocking-list", className: "m-0 list-disc space-y-1 pl-4 text-xs" },
                            conflict.blockingLogicalModels.map((item, idx) => {
                                const label =
                                    item.name && item.code
                                        ? `${item.name} (${item.code})`
                                        : item.name || item.code || item.id || "未知模型";
                                return createElement("li", { key: item.id || item.code || idx }, label);
                            }),
                        ),
                    );
                }
                const title =
                    conflict.blockingLogicalModels.length > 0 && conflict.activeTaskCount > 0
                        ? "无法删除该渠道（存在引用中的前台模型与在途任务）"
                        : conflict.activeTaskCount > 0
                          ? "无法删除该渠道（存在在途任务）"
                          : "无法删除该渠道（存在引用中的前台模型）";
                modal.warning({
                    title,
                    width: 520,
                    okText: "我知道了",
                    content: createElement("div", { className: "space-y-2 pt-2" }, ...sections),
                });
                return;
            }
            message.error(conflict.message);
        },
    });

    const duplicateChannelMutation = useMutation({
        mutationFn: async (id: string) => {
            if (!token) throw new Error(LOGIN_REQUIRED_MESSAGE);
            const duplicated = await duplicateAdminChannel(id);
            await refreshAllAfterMutation();
            return duplicated;
        },
        onSuccess: (duplicated) => {
            message.success(`已克隆渠道「${duplicated.name}」（副本默认停用且不含密钥，请补齐 API Key 后启用）`);
        },
        onError: (error) => {
            message.error(error instanceof Error ? error.message : "克隆渠道失败");
        },
    });

    const exportChannelsMutation = useMutation({
        mutationFn: async (channelIds?: string[]) => {
            if (!token) throw new Error(LOGIN_REQUIRED_MESSAGE);
            const payload = await exportAdminChannels(channelIds);
            const blob = new Blob([JSON.stringify(payload, null, 2)], { type: "application/json;charset=utf-8" });
            const url = URL.createObjectURL(blob);
            const anchor = document.createElement("a");
            anchor.href = url;
            anchor.download = `channels-export-${new Date().toISOString().slice(0, 10)}.json`;
            document.body.appendChild(anchor);
            anchor.click();
            anchor.remove();
            URL.revokeObjectURL(url);
            return payload;
        },
        onSuccess: (payload) => {
            message.success(`已导出 ${payload.channels.length} 个渠道（不含任何敏感密钥）`);
        },
        onError: (error) => {
            message.error(error instanceof Error ? error.message : "导出渠道失败");
        },
    });

    const importChannelsMutation = useMutation({
        mutationFn: async (rawText: string) => {
            if (!token) throw new Error(LOGIN_REQUIRED_MESSAGE);
            let parsed: AdminChannelExportPayload;
            try {
                parsed = JSON.parse(rawText) as AdminChannelExportPayload;
            } catch {
                throw new Error("导入内容不是有效的 JSON");
            }
            const result = await importAdminChannels(parsed);
            setLastImportResult(result);
            await refreshAllAfterMutation();
            return result;
        },
        onSuccess: (result) => {
            const summary = `新增 ${result.createdChannels.length} 个、更新 ${result.updatedChannels.length} 个渠道，同步 ${result.savedModels} 个模型`;
            const warningCount = result.warnings?.length || 0;
            const errorCount = result.errors?.length || 0;
            if (errorCount > 0 || warningCount > 0) {
                const extras = [
                    warningCount > 0 ? `${warningCount} 条警告` : "",
                    errorCount > 0 ? `${errorCount} 条错误` : "",
                ]
                    .filter(Boolean)
                    .join("、");
                message.warning(`${summary}，另有 ${extras}`);
            } else {
                message.success(`增量导入完成：${summary}`);
            }
        },
        onError: (error) => {
            message.error(error instanceof Error ? error.message : "导入渠道失败");
        },
    });

    const saveChannel = async (options?: {
        keepOpen?: boolean;
        targetChannelId?: string;
        expectedUpdatedAt?: string;
        silent?: boolean;
        overrideApiKey?: string;
    }) => {
        setConflictMessage("");
        const validated = await channelForm.validateFields();
        const values: ChannelDrawerFormValues = { ...channelForm.getFieldsValue(true), ...validated };
        if (options?.overrideApiKey !== undefined) {
            values.apiKey = options.overrideApiKey;
        }
        const saved = await saveChannelMutation.mutateAsync({
            ...values,
            _targetChannelId: options?.targetChannelId,
            _expectedUpdatedAt: options?.expectedUpdatedAt,
        });
        if (!options?.keepOpen) {
            channelForm.setFieldsValue({ apiKey: "", uploadApiKey: "", clearApiKey: false, clearUploadApiKey: false });
            if (!options?.silent) {
                message.success(editingChannelId || options?.targetChannelId ? "已更新渠道" : `已新增渠道「${saved.name}」`);
            }
            closeChannelDrawer();
        } else if (!options?.silent) {
            message.success(options?.targetChannelId ? "已更新渠道连接配置" : `已创建渠道「${saved.name}」`);
        }
        return saved;
    };

    const fetchWizardChannelModels = async (
        channelId: string,
    ): Promise<{ models: string[]; latestInventory: AdminChannelModelListItem[] }> => {
        if (!token) throw new Error(LOGIN_REQUIRED_MESSAGE);
        const diff = await fetchAdminChannelCatalog(channelId);
        const refetched = await inventoryQuery.refetch().catch(() => null);
        return {
            models: diff?.models || [],
            latestInventory: refetched?.data?.models || inventoryRows,
        };
    };

    const batchCreateWizardModels = async (
        channelId: string,
        items: Array<{ id: string; capability: string; protocol: string }>,
    ): Promise<{
        created: number;
        succeededIds: string[];
        failedItems: Array<{ id: string; error: string }>;
        errors: string[];
    }> => {
        if (!token) throw new Error(LOGIN_REQUIRED_MESSAGE);
        // 使用既有 p-queue 限制 4 并发批量导入，既提升多模型导入速度又避免瞬时压垮后端。
        const queue = new PQueue({ concurrency: 4 });
        const succeededIds: string[] = [];
        const failedItems: Array<{ id: string; error: string }> = [];
        const errors: string[] = [];
        await Promise.all(
            items.map((item) => {
                const key = item.id.trim();
                if (!key) return Promise.resolve();
                return queue.add(async () => {
                    try {
                        await createAdminChannelModel(channelId, {
                            modelKey: key,
                            providerModelKey: key,
                            displayName: key,
                            capability: item.capability,
                            protocol: item.protocol,
                            enabled: false,
                            priceCurrency: "credits",
                            billingMode: item.capability === "text" ? "token" : "fixed_request",
                            capabilityConfig: item.capability === "audio" ? null : emptyCapabilityConfig(),
                            priceTiers: [],
                        });
                        succeededIds.push(key);
                    } catch (err) {
                        const errorMsg = err instanceof Error ? err.message : "创建失败";
                        failedItems.push({ id: key, error: errorMsg });
                        errors.push(`${key}：${errorMsg}`);
                    }
                });
            }),
        );
        await refreshAllAfterMutation();
        return { created: succeededIds.length, succeededIds, failedItems, errors };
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
            const detail = await getAdminChannelModel(row.id);
            const values = detailToForm(detail);
            const capabilityConfig = values.capability !== "audio" ? parseConfig(values.capabilityConfigText || "{}") : null;
            const priceTiers = (values.tiers || []).map((tier, index) => tierToPayload(tier, index, values.billingMode));
            const result = await testAdminChannelModel(
                channel.id,
                buildSaveBody({ ...values, modelKey: detail.modelKey }, capabilityConfig, priceTiers),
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
            setTestResults((current) => ({
                ...current,
                [model]: { status: "error", message: error instanceof Error ? error.message : "测试失败" },
            }));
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
        loadError: channelsQuery.isError ? queryErrorMessage(channelsQuery.error, "读取渠道列表失败") : "",
        isLoading: channelsQuery.isFetching,
        isSaving: saveChannelMutation.isPending,
        isDeleting: deleteChannelMutation.isPending,
        isDuplicating: duplicateChannelMutation.isPending,
        isExporting: exportChannelsMutation.isPending,
        isImporting: importChannelsMutation.isPending,
        loadSettings: () => channelsQuery.refetch(),
        channelForm,
        editingChannel,
        editingChannelId,
        isChannelDrawerOpen,
        drawerInitialTab,
        conflictMessage,
        baseUrlChanged,
        comfyBridges,
        isLoadingComfyBridges: comfyBridgesQuery.isFetching,
        isRegisteringComfyBridge: registerComfyBridgeMutation.isPending,
        isDeletingComfyBridge: deleteComfyBridgeMutation.isPending,
        lastRegisteredBridge,
        clearLastRegisteredBridge: () => setLastRegisteredBridge(null),
        registerComfyBridge: (name: string) => registerComfyBridgeMutation.mutateAsync(name),
        deleteComfyBridge: (id: string) => deleteComfyBridgeMutation.mutateAsync(id),
        refreshComfyBridges: () => comfyBridgesQuery.refetch(),
        testChannelIndex,
        testKeyword,
        setTestKeyword,
        selectedTestModels,
        setSelectedTestModels,
        testingModels,
        testResults,
        channelBaseUrl,
        testChannel,
        testInventory,
        testModels,
        inventoryByChannelId,
        inventoryRows,
        bindableProtocols,
        modelLabel,
        isImportModalOpen,
        setIsImportModalOpen,
        importJsonText,
        setImportJsonText,
        lastImportResult,
        setLastImportResult,
        openChannelDrawer,
        reloadEditingChannel,
        closeChannelDrawer,
        saveChannel,
        fetchWizardChannelModels,
        batchCreateWizardModels,
        deleteChannel: (id: string) => deleteChannelMutation.mutateAsync(id),
        duplicateChannel: (id: string) => duplicateChannelMutation.mutateAsync(id),
        exportChannels: (ids?: string[]) => exportChannelsMutation.mutateAsync(ids),
        importChannels: (rawText: string) => importChannelsMutation.mutateAsync(rawText),
        openTestDialog,
        closeTestDialog,
        testModelOnline,
        batchTestModels,
    };
}

export type ChannelSettingsState = ReturnType<typeof useChannelSettings>;
