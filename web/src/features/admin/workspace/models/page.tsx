import { adminProTableOptions } from "@/features/admin/lib/protable-config";
import { ArrowUpDown, RefreshCw } from "lucide-react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { ProTable } from "@ant-design/pro-components";
import { App, Button, Flex, Form, Input, Select, Space, Tooltip, Typography } from "antd";
import { useEffect, useMemo, useState, type Key } from "react";

import {
    adminSettingsQueryKeys,
    fetchAdminModelGroupOrder,
    listAdminChannels,
    type AdminModelChannel,
    type AdminModelGroupOrderConfig,
} from "@/features/admin";
import { createAdminChannelModel, deleteAdminChannelModel, fetchAdminChannelModelHealth, fetchAdminChannelProtocolSuggestion, getAdminChannelModel, listAdminAllChannelModels, patchAdminChannelModel, setAdminChannelModelEnabled, testAdminChannelModel, type AdminChannelModelBindableProtocol, type AdminChannelModelHealth, type AdminChannelModelListItem } from "@/features/admin/services/channel-models";
import { listAdminChannelModelBindableProtocols } from "@/features/admin/services/api/bindable-protocols";
import { listAdminRequestProtocols, type RequestProtocol } from "@/features/admin/services/api/request-protocols";
import { queryErrorMessage } from "@/shared/api/client";
import { priceSelectorIssueMessages } from "@/features/admin/lib/channel-model-price-selector";
import { tierCostReady } from "@/features/admin/lib/channel-model-billing";


import { useUserStore } from "@/shared/stores/use-user-store";

import { fetchAdminCapabilityDefaults } from "@/features/admin/services/api/capability-templates";




import { ChannelModelBatchEditDialog } from "./channel-model-batch-edit-dialog";

import { detailToForm, emptyCapabilityConfig, emptyTier, tierToPayload } from "./model-editor-form";
import type { EditorForm } from "@/features/admin/types/admin-model-editor";





import "./model-editor-modal.css";



import { capabilityFilterOptions, enabledFilterOptions, healthKey, type CapabilityFilter, type EnabledFilter } from "./model-page-utils";
import { buildChannelModelColumns } from "./model-table-columns";
import { useModelPageOptions } from "./use-model-page-options";
import { buildSaveBody } from "./model-save-body";
import { ChannelModelEditorModal } from "./channel-model-editor-modal";
import { ModelGroupOrderDialog } from "./model-group-order-dialog";

export default function AdminModelsPage() {
    const { message } = App.useApp();
    const queryClient = useQueryClient();
    const token = useUserStore((state) => state.user?.id ?? "");
    const [groupOrderOpen, setGroupOrderOpen] = useState(false);
    const [channelFilter, setChannelFilter] = useState("all");
    const [capabilityFilter, setCapabilityFilter] = useState<CapabilityFilter>("all");
    const [enabledFilter, setEnabledFilter] = useState<EnabledFilter>("all");
    const [keyword, setKeyword] = useState("");
    const [debouncedKeyword, setDebouncedKeyword] = useState("");
    const [unhealthyOnly, setUnhealthyOnly] = useState(false);
    const [open, setOpen] = useState(false);
    const [saving, setSaving] = useState(false);
    const [editing, setEditing] = useState<AdminChannelModelListItem | null>(null);
    const [selectedRowKeys, setSelectedRowKeys] = useState<Key[]>([]);
    const [batchEditItems, setBatchEditItems] = useState<AdminChannelModelListItem[]>([]);
    const [capabilitySection, setCapabilitySection] = useState<"parameters" | "inputs" | "templates">("parameters");
    const [capabilityNeedsReview, setCapabilityNeedsReview] = useState(false);
    const [form] = Form.useForm<EditorForm>();
    const watchedCapability = Form.useWatch("capability", form) || "text";
    const watchedProtocol = Form.useWatch("protocol", form) || "";
    const watchedReferenceVideoBilling = Form.useWatch("referenceVideoBilling", form) === true;
    const watchedCapabilityConfigText = Form.useWatch("capabilityConfigText", form) || "{}";
    const watchedProviderModelKey = Form.useWatch("providerModelKey", form) || "";

    const listQuery = useMemo(() => {
        const q = debouncedKeyword.trim();
        return {
            channelId: channelFilter !== "all" ? channelFilter : undefined,
            capability: capabilityFilter !== "all" ? capabilityFilter : undefined,
            enabled: enabledFilter === "enabled" ? ("1" as const) : enabledFilter === "disabled" ? ("0" as const) : undefined,
            q: q || undefined,
        };
    }, [channelFilter, capabilityFilter, enabledFilter, debouncedKeyword]);

    const modelsQuery = useQuery({
        queryKey: ["admin", "channel-models", token, listQuery],
        queryFn: ({ signal }) => listAdminAllChannelModels(listQuery, signal),
        enabled: Boolean(token),
    });

    const healthQuery = useQuery({
        queryKey: ["admin", "channel-model-health", token],
        queryFn: ({ signal }) => fetchAdminChannelModelHealth(undefined, signal),
        enabled: Boolean(token),
    });

    const settingsQuery = useQuery({
        queryKey: adminSettingsQueryKeys.channels(token),
        queryFn: ({ signal }) => listAdminChannels(signal),
        enabled: Boolean(token),
    });

    const groupOrderQuery = useQuery({
        queryKey: ["admin", "model-group-order", token],
        queryFn: ({ signal }) => fetchAdminModelGroupOrder(signal),
        enabled: Boolean(token),
    });

    // 分组排序弹窗使用无筛选全量渠道模型列表，避免受搜索词/渠道/能力/启停筛选影响。
    const allModelsForGroupOrderQuery = useQuery({
        queryKey: ["admin", "channel-models", "all-for-group-order", token],
        queryFn: ({ signal }) => listAdminAllChannelModels(undefined, signal),
        enabled: Boolean(token) && groupOrderOpen,
    });

    const bindableProtocolsQuery = useQuery({
        queryKey: ["admin", "bindable-protocols", token],
        queryFn: ({ signal }) => listAdminChannelModelBindableProtocols(undefined, signal),
        enabled: Boolean(token),
    });

    const editorBindableProtocolsQuery = useQuery({
        queryKey: ["admin", "bindable-protocols", token, watchedCapability],
        queryFn: ({ signal }) => listAdminChannelModelBindableProtocols(watchedCapability, signal),
        enabled: Boolean(token) && open,
    });

    const requestProtocolsQuery = useQuery({
        queryKey: ["admin", "request-protocols", token],
        queryFn: ({ signal }) => listAdminRequestProtocols(signal),
        enabled: Boolean(token),
    });

    useEffect(() => {
        const error = modelsQuery.error || healthQuery.error || settingsQuery.error || bindableProtocolsQuery.error || editorBindableProtocolsQuery.error || requestProtocolsQuery.error;
        const text = queryErrorMessage(error, "加载失败");
        if (text) message.error(text);
    }, [bindableProtocolsQuery.error, editorBindableProtocolsQuery.error, healthQuery.error, message, modelsQuery.error, requestProtocolsQuery.error, settingsQuery.error]);

    const items = modelsQuery.data?.models || [];
    const healthMap = useMemo(() => {
        const next = new Map<string, AdminChannelModelHealth>();
        for (const item of healthQuery.data?.items || []) {
            next.set(healthKey(item.channelId, item.modelKey), item);
        }
        return next;
    }, [healthQuery.data]);
    const privateChannels = settingsQuery.data?.channels || [];
    const channels = useMemo(() => privateChannels.map((channel) => ({ id: channel.id, name: channel.name || channel.id })), [privateChannels]);
    const channelById = useMemo(() => Object.fromEntries(privateChannels.map((channel) => [channel.id, channel])) as Record<string, AdminModelChannel>, [privateChannels]);
    const bindableProtocols: AdminChannelModelBindableProtocol[] = bindableProtocolsQuery.data || [];
    const editorBindableProtocols: AdminChannelModelBindableProtocol[] = editorBindableProtocolsQuery.data || [];
    const requestProtocols: RequestProtocol[] = requestProtocolsQuery.data || [];
    const loading = modelsQuery.isFetching || healthQuery.isFetching || settingsQuery.isFetching || bindableProtocolsQuery.isFetching || editorBindableProtocolsQuery.isFetching || requestProtocolsQuery.isFetching;
    const protocolError = queryErrorMessage(bindableProtocolsQuery.error, "无法读取调用协议");
    const editorProtocolError = queryErrorMessage(editorBindableProtocolsQuery.error, "无法读取调用协议");

    const load = async () => {
        if (!token) return;
        await Promise.all([
            modelsQuery.refetch({ cancelRefetch: false }),
            healthQuery.refetch({ cancelRefetch: false }),
            settingsQuery.refetch({ cancelRefetch: false }),
            groupOrderQuery.refetch({ cancelRefetch: false }),
            groupOrderOpen ? allModelsForGroupOrderQuery.refetch({ cancelRefetch: false }) : Promise.resolve(),
            bindableProtocolsQuery.refetch({ cancelRefetch: false }),
            open ? editorBindableProtocolsQuery.refetch({ cancelRefetch: false }) : Promise.resolve(),
            requestProtocolsQuery.refetch({ cancelRefetch: false }),
        ]);
    };

    useEffect(() => {
        const timer = window.setTimeout(() => setDebouncedKeyword(keyword), 300);
        return () => window.clearTimeout(timer);
    }, [keyword]);

    const groupOrderConfig: AdminModelGroupOrderConfig = useMemo(
        () => groupOrderQuery.data || { modelGroupOrder: [], displayGroupOrder: [] },
        [groupOrderQuery.data],
    );

    const availableDisplayGroups = useMemo(() => {
        const source = allModelsForGroupOrderQuery.data?.models || [];
        return Array.from(new Set(source.map((item) => (item.displayName || "").trim() || "未分类")));
    }, [allModelsForGroupOrderQuery.data]);

    const filtered = useMemo(() => {
        const base = !unhealthyOnly
            ? items
            : items.filter((item) => {
                  const health = healthMap.get(healthKey(item.channelId, item.modelKey));
                  return health?.successRate24h != null && health.successRate24h < 0.8;
              });
        const order = groupOrderConfig.modelGroupOrder || [];
        if (!order.length) return base;
        const orderIndex = new Map(order.map((name, idx) => [name, idx]));
        return [...base].sort((left, right) => {
            const leftGroup = (left.displayName || "").trim() || "未分类";
            const rightGroup = (right.displayName || "").trim() || "未分类";
            const li = orderIndex.get(leftGroup);
            const ri = orderIndex.get(rightGroup);
            if (li !== undefined && ri !== undefined && li !== ri) return li - ri;
            if (li !== undefined && ri === undefined) return -1;
            if (li === undefined && ri !== undefined) return 1;
            return 0;
        });
    }, [groupOrderConfig.modelGroupOrder, healthMap, items, unhealthyOnly]);

    const refreshCapabilityDefaults = (protocol: string, capability: string, modelKey?: string) => {
        if (!token || !protocol) {
            form.setFieldValue("capabilityConfigText", JSON.stringify(emptyCapabilityConfig(), null, 2));
            setCapabilityNeedsReview(true);
            return;
        }
        void fetchAdminCapabilityDefaults(protocol, capability, modelKey)
            .then((result) => {
                form.setFieldValue("capabilityConfigText", JSON.stringify(result.capabilityConfig || emptyCapabilityConfig(), null, 2));
                setCapabilityNeedsReview(true);
            })
            .catch(() => form.setFieldValue("capabilityConfigText", JSON.stringify(emptyCapabilityConfig(), null, 2)));
    };

    const openEdit = async (row: AdminChannelModelListItem) => {
        if (!token) return;
        setEditing(row);
        setOpen(true);
        setCapabilitySection("parameters");
        setCapabilityNeedsReview(false);
        try {
            const detail = await getAdminChannelModel(row.id);
            const formValues = detailToForm(detail);
            form.setFieldsValue(formValues);
            const providerKey = (detail.providerModelKey || detail.modelKey || "").trim();
            if (!detail.protocol && providerKey) {
                try {
                    const suggestion = await fetchAdminChannelProtocolSuggestion(row.channelId, providerKey, detail.capability);
                    if (suggestion.protocol) {
                        form.setFieldValue("protocol", suggestion.protocol);
                        refreshCapabilityDefaults(suggestion.protocol, detail.capability, detail.modelKey);
                        message.info(
                            suggestion.source === "selection"
                                ? "已根据历史绑定恢复调用协议"
                                : "已根据同渠道历史配置建议调用协议，保存前请核对",
                        );
                    } else if (suggestion.source === "conflict") {
                        message.warning(suggestion.reason || "存在多个历史协议候选，请手动选择");
                    } else if (suggestion.source === "invalid") {
                        message.warning(suggestion.reason || "历史协议已不可用，请重新选择");
                    }
                } catch {
                    // 协议建议失败不阻塞编辑
                }
            }
        } catch (error) {
            message.error(queryErrorMessage(error, "读取失败") || "读取失败");
            setOpen(false);
        }
    };

    const openCreate = () => {
        setEditing(null);
        setOpen(true);
        setCapabilitySection("parameters");
        setCapabilityNeedsReview(false);
        const defaultChannel = channelFilter !== "all" ? channelFilter : channels[0]?.id || "";
        form.resetFields();
        form.setFieldsValue({
            channelId: defaultChannel,
            modelKey: "",
            displayName: "未分类",
            capability: "text",
            enabled: false,
            priceCurrency: "credits",
            billingMode: "fixed_request",
            tagLabels: [],
            tagColor: "blue",
            capabilityConfigText: JSON.stringify(emptyCapabilityConfig(), null, 2),
            tiers: [emptyTier()],
        });
    };

    const persistSave = async () => {
        if (!token) return;
        if (!editing) {
            const channelId = String(form.getFieldValue("channelId") || "").trim();
            const modelKey = String(form.getFieldValue("modelKey") || "").trim();
            if (!channelId || !modelKey) {
                message.error("新建时请填写渠道与模型键");
                return;
            }
        }
        let values: EditorForm;
        try {
            values = await form.validateFields();
        } catch {
            return;
        }
        let capabilityConfig: Record<string, unknown> | null = null;
        if (values.capability !== "audio") {
            try {
                const parsed = JSON.parse(values.capabilityConfigText || "{}");
                if (parsed === null || typeof parsed !== "object" || Array.isArray(parsed)) {
                    message.error("能力配置须为 JSON 对象");
                    return;
                }
                capabilityConfig = parsed as Record<string, unknown>;
            } catch {
                message.error("能力配置 JSON 无法解析");
                return;
            }
        }
        const selectorIssues = priceSelectorIssueMessages({
            capability: values.capability,
            capabilityConfig,
            tiers: values.tiers || [],
        });
        if (selectorIssues.length) {
            message.error(selectorIssues[0]);
            return;
        }
        if (values.enabled) {
            const hasSettleTier = (values.tiers || []).some(
                (tier) =>
                    tier.enabled !== false &&
                    (tier.priceConfigured === true || tierCostReady(tier.billingMode || values.billingMode, values.capability === "video", tier)),
            );
            if (!hasSettleTier) {
                message.error("启用前请先配置至少一个有效价档或成本价档");
                return;
            }
            if (!values.protocol) {
                message.error("启用前请先选择请求协议");
                return;
            }
        }
        const priceTiers = (values.tiers || []).map((tier, index) => tierToPayload(tier, index, values.billingMode));
        const body = buildSaveBody(values, capabilityConfig, priceTiers);
        setSaving(true);
        try {
            if (editing) {
                await patchAdminChannelModel(editing.channelId, editing.id, body);
            } else {
                await createAdminChannelModel(String(values.channelId || "").trim(), body);
            }
            message.success("已保存");
            setCapabilityNeedsReview(false);
            setOpen(false);
            await load();
        } catch (error) {
            message.error(queryErrorMessage(error, "保存失败") || "保存失败");
        } finally {
            setSaving(false);
        }
    };

    const onSave = async () => {
        await persistSave();
    };

    const onDelete = async () => {
        if (!token || !editing) return;
        setSaving(true);
        try {
            await deleteAdminChannelModel(editing.channelId, editing.id);
            message.success("已删除");
            setOpen(false);
            await load();
        } catch (error) {
            message.error(queryErrorMessage(error, "删除失败") || "删除失败");
        } finally {
            setSaving(false);
        }
    };

    const onTestModel = async () => {
        if (!token || !editing) return;
        let values: EditorForm;
        try {
            values = await form.validateFields();
        } catch {
            return;
        }
        let capabilityConfig: Record<string, unknown> | null = null;
        if (values.capability !== "audio") {
            try {
                capabilityConfig = JSON.parse(values.capabilityConfigText || "{}") as Record<string, unknown>;
            } catch {
                message.error("能力配置 JSON 无法解析");
                return;
            }
        }
        const priceTiers = (values.tiers || []).map((tier, index) => tierToPayload(tier, index, values.billingMode));
        const body = buildSaveBody(values, capabilityConfig, priceTiers);
        body.modelKey = editing.modelKey;
        setSaving(true);
        try {
            const result = await testAdminChannelModel(editing.channelId, body);
            message.success(`测试成功，耗时 ${(result.durationMs / 1000).toFixed(2)}s`);
        } catch (error) {
            message.error(queryErrorMessage(error, "测试失败") || "测试失败");
        } finally {
            setSaving(false);
        }
    };

    const toggleEnabled = async (row: AdminChannelModelListItem, enabled: boolean) => {
        if (!token) return;
        try {
            await setAdminChannelModelEnabled(row.id, enabled);
            await load();
        } catch (error) {
            message.error(queryErrorMessage(error, "更新启停失败") || "更新启停失败");
        }
    };

    const { protocolReleases, protocolReleaseOptions, channelFilterOptions } = useModelPageOptions({ open, watchedProtocol, requestProtocols, channels });

    const batchContextKey = `${channelFilter}|${capabilityFilter}|${enabledFilter}|${keyword}|${unhealthyOnly}`;
    const selectedModels = useMemo(
        () => filtered.filter((item) => selectedRowKeys.includes(item.id)),
        [filtered, selectedRowKeys],
    );

    const columns = buildChannelModelColumns({ healthMap, onEdit: (row) => void openEdit(row), onToggleEnabled: (row, enabled) => void toggleEnabled(row, enabled) });

    return (
        <main className="p-3 md:p-6">
            <Flex vertical gap={12}>
                <Typography.Paragraph type="secondary" className="!mb-0">
                    按渠道管理库存、协议、能力与售价。健康度仅管理端可见。
                </Typography.Paragraph>
                <ProTable<AdminChannelModelListItem>
                    rowKey="id"
                    loading={loading}
                    search={false}
                    options={adminProTableOptions()}
                    cardProps={{ variant: "borderless" }}
                    headerTitle={
                        <Space wrap>
                            <Select
                                className="min-w-[120px]"
                                value={capabilityFilter}
                                options={capabilityFilterOptions}
                                onChange={(value) => setCapabilityFilter(value as CapabilityFilter)}
                            />
                            <Select
                                className="min-w-[120px]"
                                value={enabledFilter}
                                options={enabledFilterOptions}
                                onChange={(value) => setEnabledFilter(value as EnabledFilter)}
                            />
                            <Select
                                showSearch
                                optionFilterProp="label"
                                className="min-w-[160px]"
                                value={channelFilter}
                                options={channelFilterOptions}
                                onChange={setChannelFilter}
                            />
                        </Space>
                    }
                    rowSelection={{
                        selectedRowKeys,
                        onChange: (keys) => setSelectedRowKeys(keys),
                        preserveSelectedRowKeys: true,
                    }}
                    tableAlertRender={({ selectedRowKeys: keys }) => (
                        <Space>
                            <span>已选 {keys.length} 项</span>
                            <Button
                                type="link"
                                size="small"
                                disabled={!keys.length || keys.length > 100}
                                onClick={() => {
                                    if (!selectedModels.length) {
                                        message.warning("所选模型不在当前筛选结果中，请重新勾选");
                                        return;
                                    }
                                    if (selectedModels.length > 100) {
                                        message.warning("单次最多批量修改 100 个模型");
                                        return;
                                    }
                                    setBatchEditItems(selectedModels);
                                }}
                            >
                                批量修改
                            </Button>
                            <Button type="link" size="small" onClick={() => setSelectedRowKeys([])}>
                                取消选择
                            </Button>
                        </Space>
                    )}
                    toolBarRender={() => [
                        <Input.Search
                            key="search"
                            allowClear
                            className="min-w-[220px]"
                            placeholder="搜索模型标识或展示名"
                            value={keyword}
                            onChange={(event) => setKeyword(event.target.value)}
                        />,
                        <Button key="group-order" icon={<ArrowUpDown size={14} />} onClick={() => setGroupOrderOpen(true)}>
                            分组排序
                        </Button>,
                        <Button key="unhealthy" type={unhealthyOnly ? "primary" : "default"} onClick={() => setUnhealthyOnly((value) => !value)}>
                            24h 成功率 &lt; 80%
                        </Button>,
                        <Button
                            key="batch"
                            disabled={!selectedModels.length || selectedModels.length > 100}
                            onClick={() => setBatchEditItems(selectedModels)}
                        >
                            批量修改{selectedModels.length ? `（${selectedModels.length}）` : ""}
                        </Button>,
                        <Tooltip key="reload" title="刷新">
                            <Button icon={<RefreshCw size={14} />} loading={loading} onClick={() => void load()} aria-label="刷新" />
                        </Tooltip>,
                        <Button key="create" type="primary" onClick={openCreate}>
                            新建模型
                        </Button>,
                    ]}
                    pagination={{ pageSize: 20, showTotal: (total) => `共 ${total} 条` }}
                    dataSource={filtered}
                    columns={columns}
                />
            </Flex>

            {batchEditItems.length > 0 ? (
                <ChannelModelBatchEditDialog
                    items={batchEditItems}
                    currentItems={items}
                    contextKey={batchContextKey}
                    protocols={bindableProtocols}
                    protocolLoading={bindableProtocolsQuery.isFetching}
                    protocolError={protocolError}
                    onClose={() => setBatchEditItems([])}
                    onSaved={async () => {
                        setSelectedRowKeys([]);
                        await load();
                    }}
                />
            ) : null}

            <ChannelModelEditorModal
                open={open}
                saving={saving}
                editing={editing}
                form={form}
                channels={channels}
                capabilitySection={capabilitySection}
                setCapabilitySection={setCapabilitySection}
                capabilityNeedsReview={capabilityNeedsReview}
                watchedCapability={watchedCapability}
                watchedProtocol={watchedProtocol}
                watchedReferenceVideoBilling={watchedReferenceVideoBilling}
                watchedCapabilityConfigText={watchedCapabilityConfigText}
                watchedProviderModelKey={watchedProviderModelKey}
                protocolReleases={protocolReleases}
                protocolReleaseOptions={protocolReleaseOptions}
                bindableProtocols={editorBindableProtocols}
                protocolLoading={editorBindableProtocolsQuery.isFetching}
                protocolError={editorProtocolError}
                requestProtocols={requestProtocols}
                channelById={channelById}
                token={token}
                refreshCapabilityDefaults={refreshCapabilityDefaults}
                onClose={() => setOpen(false)}
                onDelete={() => void onDelete()}
                onTestModel={() => void onTestModel()}
                onSave={() => void onSave()}
            />

            <ModelGroupOrderDialog
                open={groupOrderOpen}
                groups={availableDisplayGroups}
                config={groupOrderConfig}
                onClose={() => setGroupOrderOpen(false)}
                onSaved={(next) => {
                    queryClient.setQueryData<AdminModelGroupOrderConfig>(["admin", "model-group-order", token], next);
                }}
            />
        </main>
    );
}