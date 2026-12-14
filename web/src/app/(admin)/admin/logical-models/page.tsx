"use client";

import { Alert, App, Button, Collapse, Flex, Form, Input, InputNumber, Modal, Select, Space, Spin, Switch, Table, Tabs, Tag, Typography } from "antd";
import type { ColumnsType } from "antd/es/table";
import { useEffect, useMemo, useRef, useState } from "react";

import {
    deleteAdminLogicalModel,
    fetchAdminLogicalModel,
    fetchAdminLogicalModels,
    saveAdminLogicalModel,
    simulateAdminLogicalModel,
    syncAdminLogicalModels,
    type AdminLogicalModel,
    type CapabilitySpec,
    type RouteSimulationCandidate,
    type RouteSimulationResult,
} from "@/services/api/admin";
import { getAdminChannelModel, listAdminAllChannelModels, type AdminChannelModelListItem } from "@/services/api/channel-models";
import { capabilitySpecFromChannelCapabilityConfig, emptyCapabilitySpec, mergeCapabilitySpecs } from "@/lib/logical-model-capability-merge";
import { useUserStore } from "@/stores/use-user-store";
import { CapabilityScopeEditor, DefaultOptionsEditor, sanitizeDefaults, withImageParameters } from "./logical-capability-editor";

import "../models/model-editor-modal.css";

type RouteFormRow = {
    channelModelId: string;
    enabled: boolean;
    priority: number;
    weight: number;
};

type LogicalModelFormValues = {
    modelKey: string;
    displayName: string;
    capability: string;
    pricePolicy: string;
    billingMode: string;
    enabled: boolean;
    sortOrder: number;
    remark?: string;
    routes: RouteFormRow[];
    capabilitySpecJson?: string;
    defaultOptionsJson?: string;
};

const capabilityOptions = [
    { label: "文本", value: "text" },
    { label: "图片", value: "image" },
    { label: "视频", value: "video" },
    { label: "音频", value: "audio" },
    { label: "工作流", value: "workflow" },
];

const pricePolicyOptions = [
    { label: "跟随渠道", value: "channel" },
    { label: "统一定价", value: "unified" },
];

const billingModeOptions = [
    { label: "按次", value: "fixed_request" },
    { label: "按秒", value: "per_second" },
    { label: "按 Token", value: "token" },
    { label: "图片用量", value: "image_usage" },
];

function optionLabel(options: { label: string; value: string }[], value?: string) {
    return options.find((item) => item.value === value)?.label || value || "—";
}

function errorText(error: unknown, fallback: string) {
    return error instanceof Error ? error.message : fallback;
}

function fitsCapability(item: AdminChannelModelListItem, capability: string) {
    const got = (item.capability || "").toLowerCase();
    const want = (capability || "").toLowerCase();
    return !want || !got || got === "workflow" || want === "workflow" || got === want;
}

function channelModelLabel(item: AdminChannelModelListItem) {
    const name = item.displayName || item.modelKey;
    const title = `${item.channelName || item.channelId} / ${name}`;
    if (!item.channelEnabled) return `${title}（渠道已停用）`;
    if (!item.enabled) return `${title}（渠道模型已停用）`;
    return title;
}

function emptyForm(sortOrder: number): LogicalModelFormValues {
    return {
        modelKey: "",
        displayName: "",
        capability: "image",
        pricePolicy: "channel",
        billingMode: "fixed_request",
        enabled: true,
        sortOrder,
        remark: "",
        routes: [],
        capabilitySpecJson: JSON.stringify(emptyCapabilitySpec("image"), null, 2),
        defaultOptionsJson: "{}",
    };
}

function detailToForm(detail: AdminLogicalModel): LogicalModelFormValues {
    const capability = detail.capability || "image";
    return {
        modelKey: detail.modelKey,
        displayName: detail.displayName,
        capability,
        pricePolicy: detail.pricePolicy === "follow_channel" ? "channel" : detail.pricePolicy || "channel",
        billingMode: detail.billingMode || "fixed_request",
        enabled: detail.enabled,
        sortOrder: detail.sortOrder || 0,
        remark: detail.remark || "",
        routes: (detail.routes || []).map((route) => ({
            channelModelId: route.channelModelId,
            enabled: route.enabled,
            priority: route.priority || 0,
            weight: route.weight || 1,
        })),
        capabilitySpecJson: JSON.stringify(detail.capabilitySpec || emptyCapabilitySpec(capability), null, 2),
        defaultOptionsJson: JSON.stringify(detail.defaultOptions || {}, null, 2),
    };
}

function parseJsonObject(raw: string | undefined, label: string): Record<string, unknown> {
    const text = (raw || "").trim();
    if (!text) return {};
    let parsed: unknown;
    try {
        parsed = JSON.parse(text);
    } catch {
        throw new Error(`${label} 不是合法 JSON`);
    }
    if (!parsed || typeof parsed !== "object" || Array.isArray(parsed)) {
        throw new Error(`${label} 必须是 JSON 对象`);
    }
    return parsed as Record<string, unknown>;
}

export default function AdminLogicalModelsPage() {
    const { message, modal } = App.useApp();
    const token = useUserStore((state) => state.token);
    const [items, setItems] = useState<AdminLogicalModel[]>([]);
    const [channelModels, setChannelModels] = useState<AdminChannelModelListItem[]>([]);
    const [loading, setLoading] = useState(false);
    const [syncing, setSyncing] = useState(false);
    const [keyword, setKeyword] = useState("");
    const [open, setOpen] = useState(false);
    const [saving, setSaving] = useState(false);
    const [detailLoading, setDetailLoading] = useState(false);
    const [editing, setEditing] = useState<AdminLogicalModel | null>(null);
    const [editorTab, setEditorTab] = useState("identity");
    const [togglingId, setTogglingId] = useState("");
    const [simulatingModel, setSimulatingModel] = useState<AdminLogicalModel | null>(null);
    const [simCapability, setSimCapability] = useState("image");
    const [simOperation, setSimOperation] = useState("");
    const [simResolution, setSimResolution] = useState("");
    const [simSize, setSimSize] = useState("");
    const [simSeconds, setSimSeconds] = useState<number | null>(null);
    const [simResult, setSimResult] = useState<RouteSimulationResult>();
    const [simulating, setSimulating] = useState(false);
    const [createStamp, setCreateStamp] = useState(0);
    const [previewLoading, setPreviewLoading] = useState(false);
    const [sourceSpecs, setSourceSpecs] = useState<CapabilitySpec[]>([]);
    const pendingCreate = useRef<LogicalModelFormValues | null>(null);
    const [form] = Form.useForm<LogicalModelFormValues>();
    const watchedCapability = Form.useWatch("capability", form) || "image";
    const watchedRoutes = Form.useWatch("routes", form) || [];
    const watchedSpecJson = Form.useWatch("capabilitySpecJson", form) || "";
    const watchedDefaultsJson = Form.useWatch("defaultOptionsJson", form) || "{}";

    const load = async () => {
        if (!token) return;
        setLoading(true);
        try {
            const [models, channelResult] = await Promise.all([fetchAdminLogicalModels(token), listAdminAllChannelModels(token)]);
            setItems(Array.isArray(models) ? models : []);
            setChannelModels(channelResult.models || []);
        } catch (error) {
            message.error(errorText(error, "读取前台模型失败"));
        } finally {
            setLoading(false);
        }
    };

    useEffect(() => {
        void load();
    }, [token]);

    useEffect(() => {
        if (!createStamp || !pendingCreate.current) return;
        form.setFieldsValue(pendingCreate.current);
        pendingCreate.current = null;
    }, [createStamp, form]);

    const filtered = useMemo(() => {
        const query = keyword.trim().toLowerCase();
        if (!query) return items;
        return items.filter((item) => `${item.displayName} ${item.modelKey} ${item.capability}`.toLowerCase().includes(query));
    }, [items, keyword]);

    const channelById = useMemo(() => {
        const map = new Map<string, AdminChannelModelListItem>();
        for (const item of channelModels) map.set(item.id, item);
        return map;
    }, [channelModels]);

    const openCreate = () => {
        pendingCreate.current = emptyForm(items.length);
        setEditing(null);
        setEditorTab("identity");
        setOpen(true);
        setCreateStamp((value) => value + 1);
    };

    const openEdit = async (row: AdminLogicalModel) => {
        if (!token || !row.id) return;
        form.resetFields();
        setEditing(row);
        setEditorTab("identity");
        setOpen(true);
        setDetailLoading(true);
        try {
            const detail = await fetchAdminLogicalModel(token, row.id);
            setEditing(detail);
            form.setFieldsValue(detailToForm(detail));
        } catch (error) {
            message.error(errorText(error, "读取前台模型失败"));
            setOpen(false);
        } finally {
            setDetailLoading(false);
        }
    };

    const closeEditor = () => {
        if (saving) return;
        setOpen(false);
    };

    const persist = async () => {
        if (!token) return;
        let values: LogicalModelFormValues;
        try {
            values = await form.validateFields();
        } catch (error) {
            const fields = (error as { errorFields?: { name: (string | number)[] }[] }).errorFields || [];
            if (fields.some((field) => field.name[0] === "routes")) setEditorTab("routes");
            else if (fields.some((field) => String(field.name[0]).includes("capability") || String(field.name[0]).includes("defaultOptions"))) {
                setEditorTab("capabilities");
            } else setEditorTab("identity");
            return;
        }
        const routes = values.routes || [];
        const ids = routes.map((route) => route.channelModelId).filter(Boolean);
        if (new Set(ids).size !== ids.length) {
            setEditorTab("routes");
            message.error("同一渠道模型不能重复添加");
            return;
        }
        if (values.enabled && !routes.some((route) => route.enabled !== false && route.channelModelId)) {
            setEditorTab("routes");
            message.error("启用前请至少添加一条启用的供应线路");
            return;
        }
        let capabilitySpec: CapabilitySpec;
        let defaultOptions: Record<string, unknown>;
        try {
            capabilitySpec = parseJsonObject(values.capabilitySpecJson, "CapabilitySpec") as CapabilitySpec;
            if (!capabilitySpec.capability) capabilitySpec.capability = values.capability;
            if (!capabilitySpec.version) capabilitySpec.version = 1;
            defaultOptions = parseJsonObject(values.defaultOptionsJson, "defaultOptions");
        } catch (error) {
            setEditorTab("capabilities");
            message.error(errorText(error, "能力合同 JSON 无效"));
            return;
        }
        setSaving(true);
        try {
            await saveAdminLogicalModel(token, {
                id: editing?.id,
                modelKey: values.modelKey.trim(),
                displayName: values.displayName.trim() || values.modelKey.trim(),
                capability: values.capability,
                priceCurrency: editing?.priceCurrency || "credits",
                pricePolicy: values.pricePolicy,
                billingMode: values.billingMode,
                enabled: values.enabled,
                sortOrder: Number(values.sortOrder) || 0,
                remark: values.remark?.trim() || "",
                priceTiers: editing?.priceTiers,
                capabilitySpec,
                defaultOptions,
                routes: routes.map((route) => ({
                    channelModelId: route.channelModelId,
                    enabled: route.enabled !== false,
                    priority: Number(route.priority) || 0,
                    weight: Number(route.weight) || 1,
                })),
            });
            message.success(editing?.id ? "前台模型已更新" : "前台模型已创建");
            setOpen(false);
            await load();
        } catch (error) {
            message.error(errorText(error, "保存前台模型失败"));
        } finally {
            setSaving(false);
        }
    };

    const toggleEnabled = async (row: AdminLogicalModel, enabled: boolean) => {
        if (!token || !row.id) return;
        const rest: AdminLogicalModel = { ...row, enabled };
        delete rest.routes;
        setTogglingId(row.id);
        try {
            await saveAdminLogicalModel(token, rest);
            message.success(enabled ? "前台模型已启用" : "前台模型已停用");
            await load();
        } catch (error) {
            message.error(errorText(error, "更新启停失败"));
        } finally {
            setTogglingId("");
        }
    };

    const removeModel = (row: AdminLogicalModel) => {
        if (!token || !row.id) return;
        modal.confirm({
            title: `删除前台模型「${row.displayName || row.modelKey}」？`,
            content: "删除后创作端不再展示该模型。",
            okText: "删除",
            okButtonProps: { danger: true },
            cancelText: "取消",
            onOk: async () => {
                await deleteAdminLogicalModel(token, row.id || "");
                message.success("前台模型已删除");
                await load();
            },
        });
    };

    const refreshCatalogCache = async () => {
        if (!token) return;
        setSyncing(true);
        try {
            const result = await syncAdminLogicalModels(token);
            const repaired = Number(result?.created ?? 0);
            message.success(repaired > 0 ? `已同步供应线路并修复 ${repaired} 个能力合同修订` : "已刷新选路缓存（能力合同已与线路一致）");
            await load();
        } catch (error) {
            message.error(errorText(error, "刷新路由缓存失败"));
        } finally {
            setSyncing(false);
        }
    };

    const loadSourceSpecs = async () => {
        if (!token) return [] as CapabilitySpec[];
        const routes = (form.getFieldValue("routes") || []) as RouteFormRow[];
        const capability = String(form.getFieldValue("capability") || "image");
        const enabled = routes.filter((route) => route?.enabled !== false && route?.channelModelId);
        if (!enabled.length) {
            setSourceSpecs([]);
            return [] as CapabilitySpec[];
        }
        const details = await Promise.all(enabled.map((route) => getAdminChannelModel(route.channelModelId, token)));
        const specs = details.map((detail) => capabilitySpecFromChannelCapabilityConfig(capability, (detail.capabilityConfig || undefined) as Record<string, unknown> | undefined));
        setSourceSpecs(specs);
        return specs;
    };

    useEffect(() => {
        if (!open || !token) return;
        void loadSourceSpecs().catch(() => setSourceSpecs([]));
    }, [open, token, watchedCapability, JSON.stringify((watchedRoutes || []).map((route) => [route?.channelModelId, route?.enabled]))]);

    const parsedSpec = useMemo(() => {
        try {
            const parsed = parseJsonObject(watchedSpecJson, "CapabilitySpec") as CapabilitySpec;
            if (!parsed.capability) parsed.capability = watchedCapability;
            if (!parsed.version) parsed.version = 1;
            return parsed;
        } catch {
            return emptyCapabilitySpec(watchedCapability);
        }
    }, [watchedSpecJson, watchedCapability]);

    const parsedDefaults = useMemo(() => {
        try {
            return parseJsonObject(watchedDefaultsJson, "defaultOptions");
        } catch {
            return {};
        }
    }, [watchedDefaultsJson]);

    const previewCapabilityFromRoutes = async () => {
        if (!token) return;
        const routes = (form.getFieldValue("routes") || []) as RouteFormRow[];
        const capability = String(form.getFieldValue("capability") || "image");
        const enabled = routes.filter((route) => route?.enabled !== false && route?.channelModelId);
        if (!enabled.length) {
            message.warning("请先添加至少一条启用的供应线路");
            setEditorTab("routes");
            return;
        }
        setPreviewLoading(true);
        try {
            const routeSpecs = await loadSourceSpecs();
            const merged = withImageParameters(mergeCapabilitySpecs(capability, routeSpecs));
            form.setFieldsValue({
                capabilitySpecJson: JSON.stringify(merged, null, 2),
                defaultOptionsJson: JSON.stringify(sanitizeDefaults(merged, {}), null, 2),
            });
            message.success("已按影策规则合并供应线路能力合同；保存后后端会再次与线路对齐");
        } catch (error) {
            message.error(errorText(error, "预览能力合同失败"));
        } finally {
            setPreviewLoading(false);
        }
    };

    const openSimulation = (row: AdminLogicalModel) => {
        setSimulatingModel(row);
        setSimCapability(row.capability || "image");
        setSimOperation("");
        setSimResolution("");
        setSimSize("");
        setSimSeconds(null);
        setSimResult(undefined);
    };

    const runSimulation = async () => {
        if (!token || !simulatingModel?.id) return;
        const options: Record<string, unknown> = {};
        if (simResolution.trim()) options.resolution = simResolution.trim();
        if (simSize.trim()) options.size = simSize.trim();
        if (simCapability === "video" && simSeconds && simSeconds > 0) options.videoSeconds = simSeconds;
        setSimulating(true);
        try {
            setSimResult(
                await simulateAdminLogicalModel(token, simulatingModel.id, {
                    capability: simCapability,
                    operation: simOperation.trim() || undefined,
                    options: Object.keys(options).length ? options : undefined,
                }),
            );
        } catch (error) {
            message.error(errorText(error, "路由模拟失败"));
        } finally {
            setSimulating(false);
        }
    };

    const columns: ColumnsType<AdminLogicalModel> = [
        { title: "名称", dataIndex: "displayName", ellipsis: true, render: (_, row) => row.displayName || row.modelKey },
        { title: "模型键", dataIndex: "modelKey", width: 180, ellipsis: true },
        { title: "能力", dataIndex: "capability", width: 90, render: (value: string) => optionLabel(capabilityOptions, value) },
        { title: "价格策略", dataIndex: "pricePolicy", width: 110, render: (value: string) => optionLabel(pricePolicyOptions, value) },
        { title: "计费", dataIndex: "billingMode", width: 110, render: (value: string) => optionLabel(billingModeOptions, value) },
        {
            title: "供应线路",
            width: 110,
            render: (_, row) => {
                const routes = row.routes || [];
                const enabled = routes.filter((route) => route.enabled).length;
                return `${enabled} 条启用 / ${routes.length}`;
            },
        },
        {
            title: "启用",
            dataIndex: "enabled",
            width: 80,
            render: (enabled: boolean, row) => <Switch size="small" checked={enabled} loading={togglingId === row.id} disabled={!row.id || togglingId === row.id} onChange={(checked) => void toggleEnabled(row, checked)} />,
        },
        { title: "排序", dataIndex: "sortOrder", width: 70 },
        {
            title: "操作",
            width: 180,
            render: (_, row) => (
                <Space size={0}>
                    <Button type="link" onClick={() => void openEdit(row)}>
                        编辑
                    </Button>
                    <Button type="link" disabled={!row.id} onClick={() => openSimulation(row)}>
                        模拟
                    </Button>
                    <Button type="link" danger disabled={!row.id} onClick={() => removeModel(row)}>
                        删除
                    </Button>
                </Space>
            ),
        },
    ];

    return (
        <main className="p-3 md:p-6">
            <Flex vertical gap={12}>
                <Typography.Paragraph type="secondary" className="!mb-0">
                    前台模型由本页维护。创作端读 active revision 的 CapabilitySpec；保存或与供应线路同步时，后端会用 effectiveImageParameterSpec 把线路上的 imageParameters / 画幅预设合并进产品合同。「同步供应线路」会修复修订与缓存。
                </Typography.Paragraph>
                <Flex justify="space-between" gap={12} wrap="wrap">
                    <Input.Search allowClear className="max-w-xs" placeholder="搜索名称、模型键或能力" value={keyword} onChange={(event) => setKeyword(event.target.value)} />
                    <Space wrap>
                        <Button onClick={() => void load()}>刷新列表</Button>
                        <Button loading={syncing} onClick={() => void refreshCatalogCache()}>
                            同步供应线路
                        </Button>
                        <Button type="primary" onClick={openCreate}>
                            新增前台模型
                        </Button>
                    </Space>
                </Flex>
                <Table<AdminLogicalModel> rowKey={(row) => row.id || row.modelKey} loading={loading} dataSource={filtered} columns={columns} pagination={{ pageSize: 20, showTotal: (total) => `共 ${total} 条` }} scroll={{ x: 1100 }} />
            </Flex>

            <Modal
                title={
                    <div>
                        <div>{editing?.id ? "编辑前台模型" : "新增前台模型"}</div>
                        <Typography.Text type="secondary" className="text-sm font-normal">
                            {editing?.id ? editing.displayName || editing.modelKey || "配置前台展示与供应线路" : "配置前台展示与供应线路"}
                        </Typography.Text>
                    </div>
                }
                open={open}
                centered
                width={1120}
                destroyOnHidden
                rootClassName="admin-model-editor-modal"
                maskClosable={!saving}
                keyboard={!saving}
                closable={!saving}
                onCancel={closeEditor}
                styles={{
                    container: { padding: 0, overflow: "hidden" },
                    body: { padding: 0, minHeight: 0, flex: 1 },
                    header: { margin: 0 },
                    footer: { margin: 0 },
                }}
                footer={
                    <Flex justify="space-between" align="center" gap={12} wrap="wrap">
                        <Form form={form} component={false}>
                            <Form.Item className="!mb-0" name="enabled" label="启用" valuePropName="checked">
                                <Switch disabled={saving || detailLoading} />
                            </Form.Item>
                        </Form>
                        <Space>
                            <Button onClick={closeEditor} disabled={saving}>
                                取消
                            </Button>
                            <Button type="primary" loading={saving} onClick={() => void persist()}>
                                {editing?.id ? "保存修改" : "添加模型"}
                            </Button>
                        </Space>
                    </Flex>
                }
            >
                <Spin spinning={detailLoading}>
                    <Form className="admin-model-editor-form" form={form} layout="vertical" disabled={saving || detailLoading} initialValues={emptyForm(0)}>
                        <Tabs
                            activeKey={editorTab}
                            onChange={setEditorTab}
                            animated={false}
                            items={[
                                {
                                    key: "identity",
                                    label: "基本信息",
                                    forceRender: true,
                                    children: (
                                        <div className="admin-model-editor-tab-content">
                                            <div className="admin-model-identity-grid">
                                                <Form.Item name="modelKey" label="模型键" rules={[{ required: true, whitespace: true, message: "请填写模型键" }]}>
                                                    <Input placeholder="例如 seedance-video" />
                                                </Form.Item>
                                                <Form.Item name="displayName" label="显示名称" rules={[{ required: true, whitespace: true, message: "请填写显示名称" }]}>
                                                    <Input placeholder="创作端看到的名称" />
                                                </Form.Item>
                                                <Form.Item name="capability" label="能力" rules={[{ required: true, message: "请选择能力" }]}>
                                                    <Select options={capabilityOptions} />
                                                </Form.Item>
                                                <Form.Item name="sortOrder" label="排序">
                                                    <InputNumber className="w-full" precision={0} />
                                                </Form.Item>
                                                <Form.Item name="pricePolicy" label="价格策略" extra="统一定价沿用已有价格档；跟随渠道时售价以渠道模型为准。">
                                                    <Select options={pricePolicyOptions} />
                                                </Form.Item>
                                                <Form.Item name="billingMode" label="计费方式">
                                                    <Select options={billingModeOptions} />
                                                </Form.Item>
                                            </div>
                                            <Form.Item name="remark" label="备注">
                                                <Input.TextArea autoSize={{ minRows: 2, maxRows: 4 }} placeholder="只给管理端看，不描述供应渠道。" />
                                            </Form.Item>
                                        </div>
                                    ),
                                },
                                {
                                    key: "routes",
                                    label: "供应线路",
                                    forceRender: true,
                                    children: (
                                        <div className="admin-model-editor-tab-content">
                                            <RouteEditor capability={watchedCapability} routes={watchedRoutes} channelModels={channelModels} channelById={channelById} />
                                        </div>
                                    ),
                                },
                                {
                                    key: "capabilities",
                                    label: "能力合同",
                                    forceRender: true,
                                    children: (
                                        <div className="admin-model-editor-tab-content">
                                            <Flex vertical gap={12}>
                                                <Alert
                                                    type="info"
                                                    showIcon
                                                    message="前台能力范围会随保存写入 revision"
                                                    description="结构化编辑与供应线路投影对齐。JSON 仅作高级折叠；保存时后端会校验合同不超出供应线路能力。"
                                                />
                                                <Space wrap>
                                                    <Button loading={previewLoading} onClick={() => void previewCapabilityFromRoutes()}>
                                                        从供应线路填充
                                                    </Button>
                                                </Space>
                                                <CapabilityScopeEditor
                                                    capability={watchedCapability}
                                                    sourceSpecs={sourceSpecs}
                                                    value={parsedSpec}
                                                    onChange={(next) => form.setFieldsValue({ capabilitySpecJson: JSON.stringify(withImageParameters(next), null, 2) })}
                                                />
                                                <Typography.Text strong>默认参数</Typography.Text>
                                                <DefaultOptionsEditor
                                                    spec={parsedSpec}
                                                    value={parsedDefaults}
                                                    onChange={(next) => form.setFieldsValue({ defaultOptionsJson: JSON.stringify(sanitizeDefaults(parsedSpec, next), null, 2) })}
                                                />
                                                <Form.Item name="capabilitySpecJson" hidden rules={[{ required: true, whitespace: true, message: "请填写 CapabilitySpec JSON" }]}>
                                                    <Input.TextArea />
                                                </Form.Item>
                                                <Form.Item name="defaultOptionsJson" hidden rules={[{ required: true, message: "请填写 defaultOptions JSON" }]}>
                                                    <Input.TextArea />
                                                </Form.Item>
                                                <Collapse
                                                    items={[
                                                        {
                                                            key: "json",
                                                            label: "高级：直接编辑 JSON",
                                                            children: (
                                                                <Flex vertical gap={8}>
                                                                    <Input.TextArea
                                                                        autoSize={{ minRows: 8, maxRows: 16 }}
                                                                        className="font-mono text-xs"
                                                                        spellCheck={false}
                                                                        value={watchedSpecJson}
                                                                        onChange={(event) => form.setFieldValue("capabilitySpecJson", event.target.value)}
                                                                    />
                                                                    <Input.TextArea
                                                                        autoSize={{ minRows: 3, maxRows: 8 }}
                                                                        className="font-mono text-xs"
                                                                        spellCheck={false}
                                                                        value={watchedDefaultsJson}
                                                                        onChange={(event) => form.setFieldValue("defaultOptionsJson", event.target.value)}
                                                                    />
                                                                </Flex>
                                                            ),
                                                        },
                                                    ]}
                                                />
                                            </Flex>
                                        </div>
                                    ),
                                },
                            ]}
                        />
                    </Form>
                </Spin>
            </Modal>

            <Modal
                title={simulatingModel ? `供应线路匹配模拟 · ${simulatingModel.displayName || simulatingModel.modelKey}` : "供应线路匹配模拟"}
                open={Boolean(simulatingModel)}
                centered
                width={1120}
                destroyOnHidden
                onCancel={() => setSimulatingModel(null)}
                footer={[
                    <Button key="close" onClick={() => setSimulatingModel(null)}>
                        关闭
                    </Button>,
                    <Button key="run" type="primary" loading={simulating} onClick={() => void runSimulation()}>
                        模拟匹配
                    </Button>,
                ]}
            >
                <Flex vertical gap={12}>
                    <Flex gap={12} wrap="wrap">
                        <div className="min-w-[160px] flex-1">
                            <Typography.Text type="secondary">能力</Typography.Text>
                            <Select className="mt-1 w-full" value={simCapability} options={capabilityOptions} onChange={setSimCapability} />
                        </div>
                        <div className="min-w-[160px] flex-1">
                            <Typography.Text type="secondary">生成方式</Typography.Text>
                            <Input className="mt-1" value={simOperation} placeholder="可选，例如 generate" onChange={(event) => setSimOperation(event.target.value)} />
                        </div>
                    </Flex>
                    {simCapability === "video" ? (
                        <Flex gap={12} wrap="wrap">
                            <div className="min-w-[160px] flex-1">
                                <Typography.Text type="secondary">分辨率</Typography.Text>
                                <Input className="mt-1" value={simResolution} placeholder="例如 720p" onChange={(event) => setSimResolution(event.target.value)} />
                            </div>
                            <div className="min-w-[160px] flex-1">
                                <Typography.Text type="secondary">时长（秒）</Typography.Text>
                                <InputNumber className="mt-1 w-full" min={1} precision={0} value={simSeconds} onChange={(value) => setSimSeconds(typeof value === "number" ? value : null)} />
                            </div>
                        </Flex>
                    ) : null}
                    {simCapability === "image" ? (
                        <div>
                            <Typography.Text type="secondary">尺寸</Typography.Text>
                            <Input className="mt-1" value={simSize} placeholder="例如 1024x1024" onChange={(event) => setSimSize(event.target.value)} />
                        </div>
                    ) : null}
                    {simResult ? <SimulationResult result={simResult} /> : null}
                </Flex>
            </Modal>
        </main>
    );
}

function RouteEditor({ capability, routes, channelModels, channelById }: { capability: string; routes: RouteFormRow[]; channelModels: AdminChannelModelListItem[]; channelById: Map<string, AdminChannelModelListItem> }) {
    return (
        <Form.List name="routes">
            {(fields, { add, remove }) => {
                const selected = new Set((routes || []).map((route) => route?.channelModelId).filter(Boolean));
                const candidates = channelModels.filter((item) => fitsCapability(item, capability) || selected.has(item.id));
                const remaining = candidates.filter((item) => !selected.has(item.id)).length;
                return (
                    <Flex vertical gap={12}>
                        <Flex justify="space-between" align="center" gap={8} wrap="wrap">
                            <Typography.Text type="secondary">数字越大越优先；相同优先级按权重分配。停用的线路不参与选路。</Typography.Text>
                            <Button disabled={remaining === 0} onClick={() => add({ channelModelId: "", enabled: true, priority: 0, weight: 1 })}>
                                添加供应线路
                            </Button>
                        </Flex>
                        {candidates.length === 0 ? <Typography.Text type="secondary">当前能力下没有可选的渠道模型。</Typography.Text> : fields.length === 0 ? <Typography.Text type="secondary">尚未添加供应线路。</Typography.Text> : null}
                        {fields.map((field) => {
                            const currentId = routes?.[field.name]?.channelModelId;
                            const taken = new Set((routes || []).map((route, index) => (index === field.name ? "" : route?.channelModelId)).filter(Boolean));
                            const options = candidates.map((item) => ({
                                value: item.id,
                                label: channelModelLabel(item),
                                disabled: taken.has(item.id),
                            }));
                            if (currentId && !options.some((item) => item.value === currentId)) {
                                const known = channelById.get(currentId);
                                options.unshift({
                                    value: currentId,
                                    label: known ? channelModelLabel(known) : currentId,
                                    disabled: false,
                                });
                            }
                            return (
                                <Flex key={field.key} gap={8} align="flex-end" wrap="wrap">
                                    <Form.Item className="mb-0 min-w-[280px] flex-1" name={[field.name, "channelModelId"]} label="渠道模型" rules={[{ required: true, message: "请选择渠道模型" }]}>
                                        <Select showSearch optionFilterProp="label" placeholder="选择渠道模型" options={options} />
                                    </Form.Item>
                                    <Form.Item className="mb-0 w-28" name={[field.name, "priority"]} label="优先级">
                                        <InputNumber className="w-full" precision={0} />
                                    </Form.Item>
                                    <Form.Item className="mb-0 w-28" name={[field.name, "weight"]} label="权重">
                                        <InputNumber className="w-full" min={1} precision={0} />
                                    </Form.Item>
                                    <Form.Item className="mb-0" name={[field.name, "enabled"]} label="启用" valuePropName="checked">
                                        <Switch />
                                    </Form.Item>
                                    <Form.Item className="mb-0" label=" ">
                                        <Button type="link" danger onClick={() => remove(field.name)}>
                                            移除
                                        </Button>
                                    </Form.Item>
                                </Flex>
                            );
                        })}
                    </Flex>
                );
            }}
        </Form.List>
    );
}

function SimulationResult({ result }: { result: RouteSimulationResult }) {
    const columns: ColumnsType<RouteSimulationCandidate> = [
        {
            title: "供应线路",
            render: (_, row) => `${row.channelModelName || row.channelModelKey || row.channelModelId}（${row.channelModelKey || "—"}）`,
        },
        { title: "优先级", dataIndex: "priority", width: 80 },
        { title: "权重", dataIndex: "weight", width: 70 },
        {
            title: "结果",
            width: 120,
            render: (_, row) => <Tag color={row.inPool ? "success" : row.blocked ? "warning" : "default"}>{row.inPool ? "进入候选池" : row.blocked ? "不可用" : row.matched ? "低优先级" : "不匹配"}</Tag>,
        },
        { title: "原因", render: (_, row) => row.reasons?.join("；") || "—" },
    ];
    return (
        <div>
            <Flex justify="space-between" align="center" className="mb-2">
                <Typography.Text strong>匹配结果</Typography.Text>
                <Tag color={result.productMatch.matched ? "success" : "error"}>{result.productMatch.matched ? "请求能力通过" : "请求能力不匹配"}</Tag>
            </Flex>
            {result.productMatch.reasons?.length ? <Typography.Paragraph type={result.productMatch.matched ? "secondary" : "danger"}>{result.productMatch.reasons.join("；")}</Typography.Paragraph> : null}
            <Table<RouteSimulationCandidate> size="small" pagination={false} rowKey={(row) => row.routeId || row.channelModelId} dataSource={result.candidates} columns={columns} />
        </div>
    );
}
