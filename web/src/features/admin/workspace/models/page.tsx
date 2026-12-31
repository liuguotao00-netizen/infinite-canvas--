import { ArrowUpDown, RefreshCw } from "lucide-react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { ProTable } from "@ant-design/pro-components";
import { App, Button, Flex, Input, Select, Space, Tooltip, Typography } from "antd";
import { useCallback, useEffect, useMemo, useState, type Key } from "react";
import { useLocation, useNavigate, useSearchParams } from "react-router";

import {
    adminSettingsQueryKeys,
    fetchAdminModelGroupOrder,
    listAdminChannels,
    type AdminModelGroupOrderConfig,
} from "@/features/admin";
import {
    deleteAdminChannelModel,
    fetchAdminChannelModelHealth,
    listAdminAllChannelModels,
    setAdminChannelModelEnabled,
    type AdminChannelModelBindableProtocol,
    type AdminChannelModelHealth,
    type AdminChannelModelListItem,
} from "@/features/admin/services/channel-models";
import { listAdminChannelModelBindableProtocols } from "@/features/admin/services/api/bindable-protocols";
import { queryErrorMessage } from "@/shared/api/client";
import { useConfigStore } from "@/shared/stores/use-config-store";
import { useUserStore } from "@/shared/stores/use-user-store";

import { ChannelModelBatchEditDialog } from "./channel-model-batch-edit-dialog";
import { ModelGroupOrderDialog } from "./model-group-order-dialog";
import { capabilityFilterOptions, enabledFilterOptions, healthKey, type CapabilityFilter, type EnabledFilter } from "./model-page-utils";
import { buildChannelModelColumns } from "./model-table-columns";

const VALID_CAPABILITIES = new Set<CapabilityFilter>(["all", "text", "image", "video", "audio"]);
const VALID_ENABLED = new Set<EnabledFilter>(["all", "enabled", "disabled"]);

function parseCapabilityFilter(raw: string | null): CapabilityFilter {
    const value = (raw || "").trim() as CapabilityFilter;
    return VALID_CAPABILITIES.has(value) ? value : "all";
}

function parseEnabledFilter(raw: string | null): EnabledFilter {
    const value = (raw || "").trim() as EnabledFilter;
    return VALID_ENABLED.has(value) ? value : "all";
}

export default function AdminModelsPage() {
    const { message, modal } = App.useApp();
    const navigate = useNavigate();
    const location = useLocation();
    const [searchParams, setSearchParams] = useSearchParams();
    const queryClient = useQueryClient();
    const token = useUserStore((state) => state.user?.id ?? "");
    const [groupOrderOpen, setGroupOrderOpen] = useState(false);
    const [channelFilter, setChannelFilter] = useState(() => searchParams.get("channelId")?.trim() || "all");
    const [capabilityFilter, setCapabilityFilter] = useState<CapabilityFilter>(() => parseCapabilityFilter(searchParams.get("capability")));
    const [enabledFilter, setEnabledFilter] = useState<EnabledFilter>(() => parseEnabledFilter(searchParams.get("enabled")));
    const [keyword, setKeyword] = useState(() => searchParams.get("q") || "");
    const [debouncedKeyword, setDebouncedKeyword] = useState(() => searchParams.get("q") || "");
    const [unhealthyOnly, setUnhealthyOnly] = useState(() => searchParams.get("unhealthy") === "1");
    const [selectedRowKeys, setSelectedRowKeys] = useState<Key[]>([]);
    const [batchEditItems, setBatchEditItems] = useState<AdminChannelModelListItem[]>([]);

    // 浏览器前进/后退或外部带参跳转时，从 URL searchParams 同步回筛选状态。
    const searchKey = searchParams.toString();
    useEffect(() => {
        const nextChannel = searchParams.get("channelId")?.trim() || "all";
        const nextCap = parseCapabilityFilter(searchParams.get("capability"));
        const nextEnabled = parseEnabledFilter(searchParams.get("enabled"));
        const nextQ = searchParams.get("q") || "";
        const nextUnhealthy = searchParams.get("unhealthy") === "1";
        setChannelFilter((prev) => (prev === nextChannel ? prev : nextChannel));
        setCapabilityFilter((prev) => (prev === nextCap ? prev : nextCap));
        setEnabledFilter((prev) => (prev === nextEnabled ? prev : nextEnabled));
        setKeyword((prev) => (prev === nextQ ? prev : nextQ));
        setDebouncedKeyword((prev) => (prev === nextQ ? prev : nextQ));
        setUnhealthyOnly((prev) => (prev === nextUnhealthy ? prev : nextUnhealthy));
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [searchKey]);

    // 筛选状态变化时单向同步至 URL searchParams（replace 避免污染历史栈）。
    useEffect(() => {
        const next = new URLSearchParams();
        if (channelFilter !== "all") next.set("channelId", channelFilter);
        if (capabilityFilter !== "all") next.set("capability", capabilityFilter);
        if (enabledFilter !== "all") next.set("enabled", enabledFilter);
        const trimmedQ = debouncedKeyword.trim();
        if (trimmedQ) next.set("q", trimmedQ);
        if (unhealthyOnly) next.set("unhealthy", "1");
        if (next.toString() !== searchParams.toString()) {
            setSearchParams(next, { replace: true });
        }
    }, [capabilityFilter, channelFilter, debouncedKeyword, enabledFilter, searchParams, setSearchParams, unhealthyOnly]);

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
        staleTime: 30_000,
    });

    const healthQuery = useQuery({
        queryKey: ["admin", "channel-model-health", token],
        queryFn: ({ signal }) => fetchAdminChannelModelHealth(undefined, signal),
        enabled: Boolean(token),
        staleTime: 60_000,
    });

    const settingsQuery = useQuery({
        queryKey: adminSettingsQueryKeys.channels(token),
        queryFn: ({ signal }) => listAdminChannels(signal),
        enabled: Boolean(token),
        staleTime: 60_000,
    });

    const groupOrderQuery = useQuery({
        queryKey: ["admin", "model-group-order", token],
        queryFn: ({ signal }) => fetchAdminModelGroupOrder(signal),
        enabled: Boolean(token),
        staleTime: 60_000,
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
        enabled: Boolean(token && batchEditItems.length > 0),
        staleTime: 60_000,
    });

    useEffect(() => {
        const error = modelsQuery.error || healthQuery.error || settingsQuery.error || bindableProtocolsQuery.error;
        const text = queryErrorMessage(error, "加载失败");
        if (text) message.error(text);
    }, [bindableProtocolsQuery.error, healthQuery.error, message, modelsQuery.error, settingsQuery.error]);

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
    const channelFilterOptions = useMemo(
        () => [{ label: "全部渠道", value: "all" }, ...channels.map((channel) => ({ label: channel.name, value: channel.id }))],
        [channels],
    );
    const bindableProtocols: AdminChannelModelBindableProtocol[] = bindableProtocolsQuery.data || [];
    const loading = modelsQuery.isFetching || healthQuery.isFetching || settingsQuery.isFetching || bindableProtocolsQuery.isFetching;
    const protocolError = queryErrorMessage(bindableProtocolsQuery.error, "无法读取调用协议");

    const load = useCallback(async () => {
        if (!token) return;
        await Promise.all([
            modelsQuery.refetch({ cancelRefetch: false }),
            healthQuery.refetch({ cancelRefetch: false }),
            settingsQuery.refetch({ cancelRefetch: false }),
            groupOrderQuery.refetch({ cancelRefetch: false }),
            groupOrderOpen ? allModelsForGroupOrderQuery.refetch({ cancelRefetch: false }) : Promise.resolve(),
            batchEditItems.length > 0 ? bindableProtocolsQuery.refetch({ cancelRefetch: false }) : Promise.resolve(),
        ]);
    }, [
        allModelsForGroupOrderQuery,
        batchEditItems.length,
        bindableProtocolsQuery,
        groupOrderOpen,
        groupOrderQuery,
        healthQuery,
        modelsQuery,
        settingsQuery,
        token,
    ]);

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

    const openEdit = useCallback(
        (row: AdminChannelModelListItem) => {
            navigate(`/admin/models/${encodeURIComponent(row.id)}`, {
                state: location.search ? { returnSearch: location.search } : undefined,
            });
        },
        [location.search, navigate],
    );

    const openCreate = () => {
        const params = new URLSearchParams();
        if (channelFilter !== "all") params.set("channelId", channelFilter);
        const query = params.toString();
        const target = query ? `/admin/models/new?${query}` : "/admin/models/new";
        navigate(target, {
            state: location.search ? { returnSearch: location.search } : undefined,
        });
    };

    const toggleEnabled = useCallback(
        async (row: AdminChannelModelListItem, enabled: boolean) => {
            if (!token) return;
            try {
                await setAdminChannelModelEnabled(row.id, enabled);
                void useConfigStore
                    .getState()
                    .loadPublicSettings()
                    .catch(() => undefined);
                await load();
            } catch (error) {
                message.error(queryErrorMessage(error, "更新启停失败") || "更新启停失败");
            }
        },
        [load, message, token],
    );

    const handleDelete = useCallback(
        (row: AdminChannelModelListItem) => {
            if (!token) return;
            modal.confirm({
                title: `删除模型「${row.displayName?.trim() || row.modelKey}」？`,
                content: `渠道：${row.channelName || row.channelId} · 删除后无法恢复。`,
                okText: "确认删除",
                okButtonProps: { danger: true },
                cancelText: "取消",
                onOk: async () => {
                    try {
                        await deleteAdminChannelModel(row.channelId, row.id);
                        message.success("已删除");
                        setSelectedRowKeys((prev) => prev.filter((key) => key !== row.id));
                        void useConfigStore
                            .getState()
                            .loadPublicSettings()
                            .catch(() => undefined);
                        await load();
                    } catch (error) {
                        message.error(queryErrorMessage(error, "删除失败") || "删除失败");
                    }
                },
            });
        },
        [load, message, modal, token],
    );

    const batchContextKey = `${channelFilter}|${capabilityFilter}|${enabledFilter}|${keyword}|${unhealthyOnly}`;
    const selectedModels = useMemo(
        () => filtered.filter((item) => selectedRowKeys.includes(item.id)),
        [filtered, selectedRowKeys],
    );

    const columns = useMemo(
        () =>
            buildChannelModelColumns({
                healthMap,
                onEdit: openEdit,
                onDelete: handleDelete,
                onToggleEnabled: (row, enabled) => void toggleEnabled(row, enabled),
            }),
        [handleDelete, healthMap, openEdit, toggleEnabled],
    );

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
                    options={false}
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
                        void useConfigStore
                            .getState()
                            .loadPublicSettings()
                            .catch(() => undefined);
                        await load();
                    }}
                />
            ) : null}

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
