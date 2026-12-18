"use client";

import { EditOutlined, ReloadOutlined } from "@ant-design/icons";
import { ProTable, type ProColumns } from "@ant-design/pro-components";
import { Alert, App, Button, Flex, Form, Input, InputNumber, Modal, Segmented, Select, Space, Switch, Tabs, Tag, Tooltip, Typography } from "antd";
import { useEffect, useMemo, useState, type Key } from "react";

import { fetchAdminSettings, type AdminModelChannel } from "@/services/api/admin";
import {
    CHANNEL_MODEL_TAG_COLORS,
    createAdminChannelModel,
    deleteAdminChannelModel,
    fetchAdminChannelModelHealth,
    fetchAdminChannelProtocolSuggestion,
    getAdminChannelModel,
    listAdminAllChannelModels,
    patchAdminChannelModel,
    setAdminChannelModelEnabled,
    testAdminChannelModel,
    type AdminChannelModelBindableProtocol,
    type AdminChannelModelHealth,
    type AdminChannelModelListItem,
    type SaveAdminChannelModelBody,
} from "@/services/api/channel-models";
import { clearAdminChannelModelProtocolCache, loadAdminChannelModelProtocols } from "@/services/api/plugin-catalog";
import { listAdminRequestProtocols, type RequestProtocol } from "@/services/api/request-protocols";
import { priceSelectorIssueMessages } from "@/lib/channel-model-price-selector";
import { bindableProtocolSupportsCapability } from "@/lib/channel-model-protocol-options";
import { isWorkflowProviderProtocol } from "@/lib/model-channel";
import { useUserStore } from "@/stores/use-user-store";

import { fetchAdminCapabilityDefaults } from "@/services/api/capability-templates";

import { CapabilityConfigForm } from "./capability-config-form";
import { CapabilitySectionsBar } from "./capability-sections-bar";
import { manifestImageParametersFromProtocol } from "./admin-image-parameter-fields";
import { ChannelModelBatchEditDialog } from "./channel-model-batch-edit-dialog";
import { SectionHeading } from "./capability-field-chrome";
import { detailToForm, emptyCapabilityConfig, emptyTier, tierToPayload } from "./model-editor-form";
import type { EditorForm } from "@/types/admin-model-editor";
import { ModelProtocolBrowser } from "./model-protocol-browser";
import { PriceTierFields } from "./price-tier-fields";
import { PricingTemplatePanel } from "./pricing-template-panel";

import "./model-editor-modal.css";
import { TokenPriceRulesEditor } from "./token-price-rules-editor";
import { ChannelModelIdentity } from "./channel-model-identity";
import { ModelIconPicker } from "@/components/model-logo";

type CapabilityFilter = "all" | "text" | "image" | "video";
type EnabledFilter = "all" | "enabled" | "disabled";

const capabilityOptions = [
    { label: "文本", value: "text" },
    { label: "图片", value: "image" },
    { label: "视频", value: "video" },
    { label: "音频", value: "audio" },
];

const capabilityFilterOptions = [
    { label: "全部能力", value: "all" },
    { label: "文本", value: "text" },
    { label: "图片", value: "image" },
    { label: "视频", value: "video" },
];

const enabledFilterOptions = [
    { label: "全部启停", value: "all" },
    { label: "已启用", value: "enabled" },
    { label: "已停用", value: "disabled" },
];

const billingModeOptions = [
    { label: "按次", value: "fixed_request" },
    { label: "按秒", value: "per_second" },
    { label: "按 Token", value: "token" },
    { label: "图片用量", value: "image_usage" },
];

const currencyOptions = [
    { label: "算力点", value: "credits" },
    { label: "USD", value: "USD" },
    { label: "CNY", value: "CNY" },
];

function healthKey(channelId: string, modelKey: string) {
    return `${channelId}::${modelKey}`;
}

function parseCapabilityConfig(raw: string): Record<string, unknown> | null {
    try {
        const parsed = JSON.parse(raw || "{}");
        return parsed && typeof parsed === "object" && !Array.isArray(parsed) ? (parsed as Record<string, unknown>) : null;
    } catch {
        return null;
    }
}

function formatRate(rate: number | null | undefined) {
    if (rate == null || Number.isNaN(rate)) return "—";
    return `${Math.round(rate * 1000) / 10}%`;
}

export default function AdminModelsPage() {
    const { message } = App.useApp();
    const token = useUserStore((state) => state.token);
    const [items, setItems] = useState<AdminChannelModelListItem[]>([]);
    const [healthMap, setHealthMap] = useState<Map<string, AdminChannelModelHealth>>(new Map());
    const [channels, setChannels] = useState<{ id: string; name: string }[]>([]);
    const [channelById, setChannelById] = useState<Record<string, AdminModelChannel>>({});
    const [bindableProtocols, setBindableProtocols] = useState<AdminChannelModelBindableProtocol[]>([]);
    const [requestProtocols, setRequestProtocols] = useState<RequestProtocol[]>([]);
    const [loading, setLoading] = useState(false);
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

    const load = async () => {
        if (!token) return;
        setLoading(true);
        try {
            clearAdminChannelModelProtocolCache();
            const [modelsResult, healthResult, settings, bindableProtocolsResult, protocolResult] = await Promise.all([
                listAdminAllChannelModels(token, listQuery),
                fetchAdminChannelModelHealth(token),
                fetchAdminSettings(token),
                loadAdminChannelModelProtocols(token),
                listAdminRequestProtocols(token),
            ]);
            setItems(modelsResult.models || []);
            const nextHealth = new Map<string, AdminChannelModelHealth>();
            for (const item of healthResult.items || []) {
                nextHealth.set(healthKey(item.channelId, item.modelKey), item);
            }
            setHealthMap(nextHealth);
            const privateChannels = settings.private?.channels || [];
            setChannels(privateChannels.map((channel) => ({ id: channel.id, name: channel.name || channel.id })));
            setChannelById(Object.fromEntries(privateChannels.map((channel) => [channel.id, channel])));
            setBindableProtocols(bindableProtocolsResult || []);
            setRequestProtocols(protocolResult || []);
        } catch (error) {
            message.error(error instanceof Error ? error.message : "加载失败");
        } finally {
            setLoading(false);
        }
    };

    useEffect(() => {
        const timer = window.setTimeout(() => setDebouncedKeyword(keyword), 300);
        return () => window.clearTimeout(timer);
    }, [keyword]);

    useEffect(() => {
        void load();
    }, [token, listQuery]);

    const filtered = useMemo(() => {
        if (!unhealthyOnly) return items;
        return items.filter((item) => {
            const health = healthMap.get(healthKey(item.channelId, item.modelKey));
            return health?.successRate24h != null && health.successRate24h < 0.8;
        });
    }, [items, unhealthyOnly, healthMap]);

    const refreshCapabilityDefaults = (protocol: string, capability: string, modelKey?: string) => {
        if (!token || !protocol) {
            form.setFieldValue("capabilityConfigText", JSON.stringify(emptyCapabilityConfig(), null, 2));
            setCapabilityNeedsReview(true);
            return;
        }
        void fetchAdminCapabilityDefaults(protocol, capability, modelKey, token)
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
            const detail = await getAdminChannelModel(row.id, token);
            const formValues = detailToForm(detail);
            form.setFieldsValue(formValues);
            const providerKey = (detail.providerModelKey || detail.modelKey || "").trim();
            if (!detail.protocol && providerKey) {
                try {
                    const suggestion = await fetchAdminChannelProtocolSuggestion(row.channelId, providerKey, detail.capability, token);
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
            message.error(error instanceof Error ? error.message : "读取失败");
            setOpen(false);
        }
    };

    const buildSaveBody = (values: EditorForm, capabilityConfig: Record<string, unknown> | null, priceTiers: SaveAdminChannelModelBody["priceTiers"]): SaveAdminChannelModelBody => {
        const tagColor = CHANNEL_MODEL_TAG_COLORS.includes((values.tagColor || "blue") as (typeof CHANNEL_MODEL_TAG_COLORS)[number])
            ? (values.tagColor || "blue")
            : "blue";
        const tags = (values.tagLabels || [])
            .map((text) => text.trim())
            .filter(Boolean)
            .slice(0, 5)
            .map((text) => ({ text, color: tagColor }));
        return {
            ...(values.modelKey?.trim() ? { modelKey: values.modelKey.trim() } : {}),
            displayName: values.displayName,
            description: values.description,
            providerModelKey: values.providerModelKey,
            channelLabel: values.channelLabel,
            icon: values.icon,
            sortOrder: Number(values.sortOrder) || 0,
            tags,
            capability: values.capability,
            protocol: values.protocol,
            protocolRelease: values.protocolRelease,
            enabled: values.enabled,
            referenceVideoBilling: values.capability === "video" && values.referenceVideoBilling === true,
            priceCurrency: values.priceCurrency,
            billingMode: values.billingMode,
            capabilityConfig,
            priceTiers,
        };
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
            const hasPrice = (values.tiers || []).some((tier) => tier.enabled !== false && tier.priceConfigured === true);
            if (!hasPrice) {
                message.error("启用前请先配置至少一个有效价档");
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
                await patchAdminChannelModel(editing.channelId, editing.id, body, token);
            } else {
                await createAdminChannelModel(String(values.channelId || "").trim(), body, token);
            }
            message.success("已保存");
            setCapabilityNeedsReview(false);
            setOpen(false);
            await load();
        } catch (error) {
            message.error(error instanceof Error ? error.message : "保存失败");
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
            await deleteAdminChannelModel(editing.channelId, editing.id, token);
            message.success("已删除");
            setOpen(false);
            await load();
        } catch (error) {
            message.error(error instanceof Error ? error.message : "删除失败");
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
            const result = await testAdminChannelModel(editing.channelId, body, token);
            message.success(`测试成功，耗时 ${(result.durationMs / 1000).toFixed(2)}s`);
        } catch (error) {
            message.error(error instanceof Error ? error.message : "测试失败");
        } finally {
            setSaving(false);
        }
    };

    const toggleEnabled = async (row: AdminChannelModelListItem, enabled: boolean) => {
        if (!token) return;
        try {
            await setAdminChannelModelEnabled(row.id, enabled, token);
            await load();
        } catch (error) {
            message.error(error instanceof Error ? error.message : "更新启停失败");
        }
    };

    const protocolReleases = useMemo(() => {
        const protocol = open ? watchedProtocol : "";
        if (!protocol) return [];
        const item = requestProtocols.find((entry) => entry.providerId === protocol);
        return item?.releases || [];
    }, [requestProtocols, watchedProtocol, open]);

    const protocolReleaseOptions = useMemo(
        () =>
            protocolReleases.map((release) => ({
                value: release.sha256,
                label: `v${release.version} · ${release.sha256.slice(0, 12)}${release.current ? "（当前）" : ""}`,
            })),
        [protocolReleases],
    );

    const channelFilterOptions = useMemo(
        () => [{ label: "全部渠道", value: "all" }, ...channels.map((channel) => ({ label: channel.name, value: channel.id }))],
        [channels],
    );

    const batchContextKey = `${channelFilter}|${capabilityFilter}|${enabledFilter}|${keyword}|${unhealthyOnly}`;
    const selectedModels = useMemo(
        () => filtered.filter((item) => selectedRowKeys.includes(item.id)),
        [filtered, selectedRowKeys],
    );

    const columns: ProColumns<AdminChannelModelListItem>[] = [
        { title: "渠道", dataIndex: "channelName", ellipsis: true, width: 120 },
        {
            title: "模型",
            dataIndex: "modelKey",
            ellipsis: true,
            width: 280,
            render: (_, row) => <ChannelModelIdentity item={row} />,
        },
        {
            title: "能力",
            dataIndex: "capability",
            width: 80,
            render: (_, row) => capabilityOptions.find((item) => item.value === row.capability)?.label || row.capability || "—",
        },
        { title: "协议", dataIndex: "protocol", width: 140, ellipsis: true, render: (_, row) => row.protocol || "—" },
        {
            title: "模型启停",
            width: 90,
            render: (_, row) => <Switch size="small" checked={row.enabled} onChange={(checked) => void toggleEnabled(row, checked)} />,
        },
        {
            title: "渠道启用",
            width: 96,
            render: (_, row) => (row.channelEnabled ? <Tag color="success">是</Tag> : <Tag>停用</Tag>),
        },
        {
            title: "24h 成功率",
            width: 120,
            render: (_, row) => {
                const health = healthMap.get(healthKey(row.channelId, row.modelKey));
                if (!health || health.successRate24h == null) return "—";
                const tone = health.successRate24h < 0.8 ? "error" : "success";
                return (
                    <Tag color={tone}>
                        {formatRate(health.successRate24h)} · {health.requests24h}
                    </Tag>
                );
            },
        },
        {
            title: "操作",
            width: 100,
            valueType: "option",
            render: (_, row) => [
                <Button key="edit" type="link" icon={<EditOutlined />} onClick={() => void openEdit(row)}>
                    编辑
                </Button>,
            ],
        },
    ];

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
                            <Button icon={<ReloadOutlined />} loading={loading} onClick={() => void load()} aria-label="刷新" />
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
                    protocolLoading={loading}
                    protocolError=""
                    onClose={() => setBatchEditItems([])}
                    onSaved={async () => {
                        setSelectedRowKeys([]);
                        await load();
                    }}
                />
            ) : null}

            <Modal
                title={editing ? "编辑模型" : "新建模型"}
                open={open}
                centered
                width={1280}
                destroyOnHidden
                rootClassName="admin-model-editor-modal"
                maskClosable={!saving}
                keyboard={!saving}
                closable={!saving}
                onCancel={() => setOpen(false)}
                styles={{
                    container: { padding: 0, overflow: "hidden" },
                    body: { padding: 0, minHeight: 0, flex: 1 },
                    header: { margin: 0 },
                    footer: { margin: 0 },
                }}
                footer={
                    <Flex justify="space-between" align="center" gap={12} wrap="wrap">
                        <label className="admin-model-editor-footer-status">
                            <Form form={form} component={false}>
                                <Form.Item className="!mb-0" name="enabled" valuePropName="checked" rules={[{ required: true, message: "请选择启停状态" }]}>
                                    <Switch disabled={saving} />
                                </Form.Item>
                            </Form>
                            <span>
                                <strong>启用模型</strong>
                                <br />
                                <small>保存后生效</small>
                            </span>
                        </label>
                        <Space>
                            {editing ? (
                                <>
                                    <Button danger disabled={saving} onClick={() => void onDelete()}>
                                        删除
                                    </Button>
                                    <Button disabled={saving} onClick={() => void onTestModel()}>
                                        测试模型
                                    </Button>
                                </>
                            ) : null}
                            <Button onClick={() => setOpen(false)} disabled={saving}>
                                取消
                            </Button>
                            <Button type="primary" loading={saving} onClick={() => void onSave()}>
                                {editing ? "保存修改" : "创建模型"}
                            </Button>
                        </Space>
                    </Flex>
                }
            >
                <Form className="admin-model-editor-form" form={form} layout="vertical" disabled={saving}>
                    <Tabs
                        animated={false}
                        items={[
                            {
                                key: "identity",
                                label: "基本信息",
                                forceRender: true,
                                children: (
                                    <div className="admin-model-editor-tab-content">
                                        <section className="admin-model-editor-section">
                                            <SectionHeading title="模型身份" description="区分产品侧展示标识与上游实际调用 ID。" />
                                            <div className="admin-model-identity-grid is-three">
                                                {editing ? (
                                                    <Form.Item
                                                        label="产品模型标识"
                                                        tooltip="不同渠道使用相同标识时，创作端归为同一个产品模型。"
                                                    >
                                                        <Input value={editing.modelKey} disabled />
                                                    </Form.Item>
                                                ) : (
                                                    <>
                                                        <Form.Item name="channelId" label="所属渠道" rules={[{ required: true, message: "请选择渠道" }]}>
                                                            <Select options={channels.map((c) => ({ label: c.name, value: c.id }))} />
                                                        </Form.Item>
                                                        <Form.Item
                                                            name="modelKey"
                                                            label="产品模型标识"
                                                            rules={[{ required: true, message: "请填写模型键" }]}
                                                            tooltip="渠道内唯一；创建后不可修改。"
                                                        >
                                                            <Input placeholder="例如 happywan" />
                                                        </Form.Item>
                                                    </>
                                                )}
                                                <Form.Item
                                                    name="providerModelKey"
                                                    label="上游模型 ID"
                                                    tooltip="实际发送给供应商；留空时使用产品模型标识。价格档可配置独立上游 ID，命中时优先于此处。"
                                                >
                                                    <Input placeholder="留空则使用产品模型标识" />
                                                </Form.Item>
                                                <Form.Item
                                                    name="displayName"
                                                    label="模型展示名（一级目录）"
                                                    tooltip="创作端按展示名分组的一级目录；留空保存为「未分类」，不回落 modelKey。"
                                                    rules={[{ required: true, message: "必填" }]}
                                                >
                                                    <Input />
                                                </Form.Item>
                                            </div>
                                            <Form.Item name="sortOrder" hidden>
                                                <InputNumber />
                                            </Form.Item>
                                            <div className="admin-model-identity-grid is-three">
                                                <Form.Item name="channelLabel" label="渠道展示标签">
                                                    <Input placeholder="二级渠道选项中的短标签" />
                                                </Form.Item>
                                                <Form.Item name="icon" label="图标">
                                                    <ModelIconPicker />
                                                </Form.Item>
                                                <Form.Item name="capability" label="模型能力" rules={[{ required: true, message: "请选择能力" }]}>
                                                    <Select
                                                        options={capabilityOptions}
                                                        onChange={(value) => {
                                                            const capability = String(value);
                                                            let protocol = String(form.getFieldValue("protocol") || "");
                                                            const match = bindableProtocols.find((item) => item.providerId === protocol);
                                                            if (match && !bindableProtocolSupportsCapability(match, capability)) {
                                                                protocol = "";
                                                                form.setFieldValue("protocol", undefined);
                                                            }
                                                            refreshCapabilityDefaults(protocol, capability, editing?.modelKey);
                                                        }}
                                                    />
                                                </Form.Item>
                                            </div>
                                            <div className="admin-model-identity-grid is-two">
                                                <Form.Item name="tagLabels" label="展示标签">
                                                    <Select mode="tags" placeholder="输入后回车，最多 5 个" tokenSeparators={[","]} maxCount={5} />
                                                </Form.Item>
                                                <Form.Item name="tagColor" label="标签颜色">
                                                    <Select
                                                        options={CHANNEL_MODEL_TAG_COLORS.map((color) => ({ value: color, label: color }))}
                                                    />
                                                </Form.Item>
                                            </div>
                                            <Form.Item name="description" label="描述" rules={[{ max: 500, message: "最多 500 字" }]}>
                                                <Input.TextArea rows={3} maxLength={500} showCount />
                                            </Form.Item>
                                        </section>
                                        <section className="admin-model-editor-section">
                                            <SectionHeading title="能力与协议" description="能力决定合同字段；协议决定上游调用方式。" />
                                            <div className="admin-model-protocol-grid">
                                                {protocolReleases.length > 0 ? (
                                                    <Form.Item
                                                        name="protocolRelease"
                                                        label="插件发行版本"
                                                        tooltip="留空表示使用当前发行版"
                                                        extra="保存后绑定所选版本；未选择时使用当前发行版。"
                                                    >
                                                        <Select allowClear placeholder="当前发行版" options={protocolReleaseOptions} />
                                                    </Form.Item>
                                                ) : null}
                                                <Form.Item className="admin-model-protocol-field" name="protocol" label="调用协议" rules={[{ required: true, message: "请选择协议" }]}>
                                                    <ProtocolBrowserField
                                                        capability={watchedCapability}
                                                        protocols={bindableProtocols}
                                                        requestProtocols={requestProtocols}
                                                        disabled={saving}
                                                        onAfterChange={(protocol) => {
                                                            form.setFieldValue("protocolRelease", undefined);
                                                            if (!protocol) return;
                                                            refreshCapabilityDefaults(protocol, String(form.getFieldValue("capability") || "text"), editing?.modelKey);
                                                        }}
                                                    />
                                                </Form.Item>
                                            </div>
                                        </section>
                                    </div>
                                ),
                            },
                            {
                                key: "capability",
                                label: "能力与参数",
                                forceRender: true,
                                children: (
                                    <div className="admin-model-editor-tab-content">
                                        <Form.Item shouldUpdate noStyle>
                                            {() => {
                                                const issues = priceSelectorIssueMessages({
                                                    capability: String(form.getFieldValue("capability") || ""),
                                                    capabilityConfig: parseCapabilityConfig(String(form.getFieldValue("capabilityConfigText") || "")),
                                                    tiers: form.getFieldValue("tiers") || [],
                                                });
                                                return issues.length ? <Alert type="error" showIcon title="价档条件存在问题" description={issues[0]} /> : null;
                                            }}
                                        </Form.Item>
                                        <Form.Item name="capabilityConfigText" hidden rules={[{ required: true, message: "必填" }]}>
                                            <Input.TextArea />
                                        </Form.Item>
                                        <Form.Item shouldUpdate={(prev, next) => prev.capabilityConfigText !== next.capabilityConfigText || prev.capability !== next.capability || prev.protocol !== next.protocol || prev.providerModelKey !== next.providerModelKey} noStyle>
                                            {() => {
                                                const capability = String(form.getFieldValue("capability") || "text");
                                                const protocol = String(form.getFieldValue("protocol") || "");
                                                if (capability === "audio" && !isWorkflowProviderProtocol(protocol)) {
                                                    return <Typography.Text type="secondary">音频模型不存能力合同；请配置调用协议与积分定价后启用。</Typography.Text>;
                                                }
                                                const providerModelKey = String(form.getFieldValue("providerModelKey") || "").trim();
                                                const channelId = String(form.getFieldValue("channelId") || editing?.channelId || "").trim();
                                                const bound = bindableProtocols.find((item) => item.providerId === protocol);
                                                return (
                                                    <>
                                                        <CapabilitySectionsBar
                                                            capability={capability}
                                                            view={capabilitySection}
                                                            onViewChange={setCapabilitySection}
                                                            protocolLabel={bound?.label}
                                                            protocolVersion={bound?.version}
                                                        />
                                                        <CapabilityConfigForm
                                                        section={capabilitySection}
                                                        capability={capability}
                                                        protocol={protocol}
                                                        modelKey={providerModelKey || editing?.modelKey}
                                                        token={token || ""}
                                                        valueText={form.getFieldValue("capabilityConfigText") || "{}"}
                                                        videoModes={bound?.videoModes}
                                                        videoOutputs={bound?.videoOutputs}
                                                        protocolImageParameters={manifestImageParametersFromProtocol(bound?.imageParameters)}
                                                        channelMediaTransport={channelById[channelId]?.mediaTransport}
                                                        onChangeText={(next) => form.setFieldValue("capabilityConfigText", next)}
                                                    />
                                                    </>
                                                );
                                            }}
                                        </Form.Item>
                                    </div>
                                ),
                            },
                            {
                                key: "pricing",
                                label: "积分定价",
                                forceRender: true,
                                children: (
                                    <div className="admin-model-editor-tab-content">
                                        {capabilityNeedsReview ? (
                                            <Alert
                                                type="warning"
                                                showIcon
                                                title="请核对定价"
                                                description="能力或协议已变更。请重新检查规格条件、计费方式和金额；不会自动转换价格单位。"
                                            />
                                        ) : null}
                                        <PricingTemplatePanel form={form} disabled={saving} />
                                        <section className="admin-model-editor-section">
                                            <SectionHeading title="用户积分价格" description="默认只需填写一个统一价格；需要区分规格时再添加价格档。" />
                                            <div className="admin-model-editor-field-grid">
                                                <Form.Item name="priceCurrency" label="计价货币" rules={[{ required: true }]}>
                                                    <Select options={currencyOptions} />
                                                </Form.Item>
                                                <Form.Item name="billingMode" label="默认计费" rules={[{ required: true }]}>
                                                    <Select options={billingModeOptions} />
                                                </Form.Item>
                                            </div>
                                            {watchedCapability === "video" ? (
                                                <Form.Item
                                                    name="referenceVideoBilling"
                                                    label="参考视频计费"
                                                    valuePropName="checked"
                                                    tooltip="开启后，按秒 / 视频 Token 档需另填带参考视频价格。"
                                                >
                                                    <Switch />
                                                </Form.Item>
                                            ) : null}
                                            <Form.List name="tiers">
                                                {(fields, { add, remove }) => (
                                                    <Space orientation="vertical" className="w-full" size="middle">
                                                        {fields.map((field) => (
                                                            <PriceTierFields
                                                                key={field.key}
                                                                field={field}
                                                                form={form}
                                                                capability={watchedCapability}
                                                                protocol={watchedProtocol}
                                                                referenceVideoBilling={watchedReferenceVideoBilling}
                                                                capabilityConfig={parseCapabilityConfig(watchedCapabilityConfigText)}
                                                                modelUpstream={String(watchedProviderModelKey || "").trim()}
                                                                onRemove={() => remove(field.name)}
                                                            />
                                                        ))}
                                                        <Button type="dashed" block onClick={() => add(emptyTier(form.getFieldValue("billingMode") || "fixed_request"))}>
                                                            添加价格档
                                                        </Button>
                                                    </Space>
                                                )}
                                            </Form.List>
                                            <TokenPriceRulesEditor form={form} capability={watchedCapability} />
                                        </section>
                                    </div>
                                ),
                            },
                        ]}
                    />
                </Form>
            </Modal>
        </main>
    );
}

function ProtocolBrowserField({
    value,
    onChange,
    onAfterChange,
    ...rest
}: {
    value?: string;
    onChange?: (value: string) => void;
    onAfterChange?: (value: string) => void;
    capability?: string;
    protocols: AdminChannelModelBindableProtocol[];
    requestProtocols?: RequestProtocol[];
    disabled?: boolean;
}) {
    return (
        <ModelProtocolBrowser
            {...rest}
            value={value}
            onChange={(next) => {
                onChange?.(next);
                onAfterChange?.(next);
            }}
        />
    );
}
