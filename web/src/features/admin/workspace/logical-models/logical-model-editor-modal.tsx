"use client";

import { App, Button, Form, Input, InputNumber, Modal, Select, Switch, Table, Tabs, Typography } from "antd";
import { useMutation, useQuery } from "@tanstack/react-query";
import { useEffect, useMemo, useState } from "react";

import {
    capabilitySpecFromChannelModel,
    emptyCapabilitySpec,
    mergeCapabilitySpecs,
    type CapabilityKind,
} from "@/features/admin/lib/logical-model-capability-helpers";
import { getAdminChannelModel, listAdminAllChannelModels } from "@/shared/api/channel-models";
import {
    createAdminLogicalModel,
    simulateAdminLogicalModel,
    updateAdminLogicalModel,
    type AdminLogicalModel,
    type CapabilitySpec,
    type LogicalModelMutation,
    type ModelRequestIntent,
    type RouteSimulationResult,
} from "@/shared/api/logical-models";
import { LogicalModelDefaultOptionsEditor, LogicalModelDefaultOptionsFallback } from "@/features/admin/workspace/logical-models/logical-model-default-options";

type RouteRow = { channelModelId: string; enabled: boolean; priority: number; weight: number };

type Props = {
    open: boolean;
    model?: AdminLogicalModel;
    token: string;
    onClose: () => void;
    onSaved: () => void;
};

export function LogicalModelEditorModal({ open, model, token, onClose, onSaved }: Props) {
    const { message } = App.useApp();
    const [form] = Form.useForm();
    const [routes, setRoutes] = useState<RouteRow[]>([]);
    const [channelModelOptions, setChannelModelOptions] = useState<Array<{ label: string; value: string; capability: string }>>([]);
    const [defaultOptions, setDefaultOptions] = useState<Record<string, unknown>>({});
    const [productSpec, setProductSpec] = useState<CapabilitySpec | undefined>();
    const [simulateOpen, setSimulateOpen] = useState(false);
    const [simulateIntent, setSimulateIntent] = useState<ModelRequestIntent>({ capability: "image", operation: "text_to_image", inputs: {}, options: {} });
    const [simulateResult, setSimulateResult] = useState<RouteSimulationResult | null>(null);

    const editing = Boolean(model?.id);
    const saveMutation = useMutation({
        mutationFn: async (payload: LogicalModelMutation) => {
            if (editing && model?.id) await updateAdminLogicalModel(model.id, payload);
            else await createAdminLogicalModel(payload);
        },
    });
    const simulateMutation = useMutation({
        mutationFn: (intent: ModelRequestIntent) => simulateAdminLogicalModel(model!.id, intent),
    });
    const saving = saveMutation.isPending;
    const simulating = simulateMutation.isPending;
    const channelModelsQuery = useQuery({
        queryKey: ["admin", "channel-models", "enabled", token],
        queryFn: ({ signal }) => listAdminAllChannelModels({ enabled: "1" }, signal),
        enabled: Boolean(open && token),
        retry: false,
    });

    useEffect(() => {
        if (!open) return;
        setChannelModelOptions(
            (channelModelsQuery.data?.models || []).map((item) => ({
                value: item.id,
                label: `${item.channelName} · ${item.displayName || item.modelKey}`,
                capability: item.capability,
            })),
        );
    }, [channelModelsQuery.data, open]);

    useEffect(() => {
        if (!open) return;
        const capability = (model?.capability || "image") as CapabilityKind;
        form.setFieldsValue({
            code: model?.code || "",
            name: model?.name || "",
            icon: model?.icon || "",
            description: model?.description || "",
            capability,
            enabled: model?.enabled !== false,
            sortOrder: model?.sortOrder ?? 0,
            pricePolicy: model?.pricePolicy || "channel",
            billingMode: model?.billingMode || "fixed_request",
            unitPriceMicrocredits: model?.unitPriceMicrocredits ?? 0,
            inputPriceMicrocredits: model?.inputPriceMicrocredits ?? 0,
            outputPriceMicrocredits: model?.outputPriceMicrocredits ?? 0,
            cachedPriceMicrocredits: model?.cachedPriceMicrocredits ?? 0,
        });
        setRoutes(
            (model?.routes || []).map((route) => ({
                channelModelId: route.channelModelId,
                enabled: route.enabled !== false,
                priority: route.priority ?? 0,
                weight: route.weight ?? 1,
            })),
        );
        setDefaultOptions(model?.defaultOptions && typeof model.defaultOptions === "object" ? { ...model.defaultOptions } : {});
        setProductSpec(model?.capabilitySpec);
        setSimulateIntent({ capability: capability, operation: capability === "image" ? "text_to_image" : capability === "video" ? "text_to_video" : "text_generation", inputs: {}, options: {} });
    }, [form, model, open]);

    const capability = Form.useWatch("capability", form) as CapabilityKind | undefined;

    const routeIds = routes.map((row) => row.channelModelId).filter(Boolean).join(",");
    const routeSpecsQuery = useQuery({
        queryKey: ["admin", "logical-model-route-specs", routeIds, capability],
        queryFn: async ({ signal }) => {
            const cap = (capability || "image") as CapabilityKind;
            const ids = routeIds ? routeIds.split(",") : [];
            const specs = await Promise.all(
                ids.map(async (id) => {
                    try {
                        const detail = await getAdminChannelModel(id, signal);
                        return capabilitySpecFromChannelModel(detail) || emptyCapabilitySpec(cap);
                    } catch {
                        return emptyCapabilitySpec(cap);
                    }
                }),
            );
            return mergeCapabilitySpecs(cap, specs);
        },
        enabled: Boolean(open) && Boolean(routeIds),
        retry: false,
    });

    useEffect(() => {
        if (!open) return;
        const cap = (capability || "image") as CapabilityKind;
        if (!routeIds) {
            setProductSpec(emptyCapabilitySpec(cap));
            return;
        }
        if (routeSpecsQuery.data) setProductSpec(routeSpecsQuery.data);
    }, [capability, open, routeIds, routeSpecsQuery.data]);

    const routeColumns = useMemo(
        () => [
            {
                title: "渠道模型",
                dataIndex: "channelModelId",
                render: (_: unknown, row: RouteRow, index: number) => (
                    <Select
                        className="w-full min-w-[14rem]"
                        showSearch
                        optionFilterProp="label"
                        value={row.channelModelId || undefined}
                        options={channelModelOptions.filter((item) => !capability || item.capability === capability)}
                        onChange={(value) =>
                            setRoutes((current) => current.map((item, i) => (i === index ? { ...item, channelModelId: value } : item)))
                        }
                    />
                ),
            },
            {
                title: "启用",
                width: 72,
                render: (_: unknown, row: RouteRow, index: number) => (
                    <Switch checked={row.enabled} onChange={(checked) => setRoutes((current) => current.map((item, i) => (i === index ? { ...item, enabled: checked } : item)))} />
                ),
            },
            {
                title: "优先级",
                width: 96,
                render: (_: unknown, row: RouteRow, index: number) => (
                    <InputNumber value={row.priority} onChange={(value) => setRoutes((current) => current.map((item, i) => (i === index ? { ...item, priority: Number(value) || 0 } : item)))} />
                ),
            },
            {
                title: "权重",
                width: 88,
                render: (_: unknown, row: RouteRow, index: number) => (
                    <InputNumber min={1} value={row.weight} onChange={(value) => setRoutes((current) => current.map((item, i) => (i === index ? { ...item, weight: Math.max(1, Number(value) || 1) } : item)))} />
                ),
            },
            {
                title: "",
                width: 64,
                render: (_: unknown, __: RouteRow, index: number) => (
                    <Button type="link" danger onClick={() => setRoutes((current) => current.filter((_, i) => i !== index))}>
                        删除
                    </Button>
                ),
            },
        ],
        [capability, channelModelOptions],
    );

    async function buildMutation(values: Record<string, unknown>): Promise<LogicalModelMutation> {
        const cap = (values.capability || "image") as CapabilityKind;
        const routeIds = routes.map((row) => row.channelModelId).filter(Boolean);
        const specs = await Promise.all(
            routeIds.map(async (id) => {
                try {
                    const detail = await getAdminChannelModel(id);
                    return capabilitySpecFromChannelModel(detail) || emptyCapabilitySpec(cap);
                } catch {
                    return emptyCapabilitySpec(cap);
                }
            }),
        );
        const capabilitySpec = mergeCapabilitySpecs(cap, specs);
        setProductSpec(capabilitySpec);
        return {
            code: String(values.code || "").trim(),
            name: String(values.name || "").trim(),
            icon: String(values.icon || "").trim(),
            description: String(values.description || "").trim(),
            capability: cap,
            enabled: values.enabled !== false,
            sortOrder: Number(values.sortOrder) || 0,
            pricePolicy: (values.pricePolicy as LogicalModelMutation["pricePolicy"]) || "channel",
            billingMode: String(values.billingMode || "fixed_request") as LogicalModelMutation["billingMode"],
            unitPriceMicrocredits: Number(values.unitPriceMicrocredits) || 0,
            inputPriceMicrocredits: Number(values.inputPriceMicrocredits) || 0,
            outputPriceMicrocredits: Number(values.outputPriceMicrocredits) || 0,
            cachedPriceMicrocredits: Number(values.cachedPriceMicrocredits) || 0,
            capabilitySpec,
            defaultOptions,
            routes: routes.filter((row) => row.channelModelId),
        };
    }

    async function runSimulate() {
        if (!editing || !model?.id) return;
        setSimulateResult(null);
        try {
            const payload = await simulateMutation.mutateAsync(simulateIntent);
            setSimulateResult(payload);
        } catch (error) {
            message.error(error instanceof Error ? error.message : "模拟失败");
        }
    }

    async function handleSubmit() {
        try {
            const values = await form.validateFields();
            if (!routes.some((row) => row.channelModelId && row.enabled)) {
                message.warning("请至少启用一条供应线路");
                return;
            }
            const payload = await buildMutation(values);
            await saveMutation.mutateAsync(payload);
            message.success(editing ? "已保存前台模型" : "已创建前台模型");
            onSaved();
            onClose();
        } catch (error) {
            if (error && typeof error === "object" && "errorFields" in error) return;
            message.error(error instanceof Error ? error.message : "保存失败");
        }
    }

    return (
        <Modal
            open={open}
            title={editing ? "编辑前台模型" : "新建前台模型"}
            width={920}
            onCancel={onClose}
            destroyOnHidden
            footer={[
                editing ? (
                    <Button key="simulate" onClick={() => setSimulateOpen(true)}>
                        路由模拟
                    </Button>
                ) : null,
                <Button key="cancel" onClick={onClose}>
                    取消
                </Button>,
                <Button key="save" type="primary" loading={saving} onClick={() => void handleSubmit()}>
                    保存
                </Button>,
            ]}
        >
            <Tabs
                items={[
                    {
                        key: "identity",
                        label: "身份",
                        children: (
                            <Form form={form} layout="vertical">
                                <div className="grid grid-cols-1 gap-3 md:grid-cols-2">
                                    <Form.Item name="code" label="代码" rules={[{ required: true, message: "请输入代码" }]}>
                                        <Input disabled={editing} placeholder="例：gemini-flash-image" />
                                    </Form.Item>
                                    <Form.Item name="name" label="展示名" rules={[{ required: true, message: "请输入展示名" }]}>
                                        <Input placeholder="用户可见名称" />
                                    </Form.Item>
                                    <Form.Item name="icon" label="图标">
                                        <Input placeholder="可选 URL 或内置标识" />
                                    </Form.Item>
                                    <Form.Item name="capability" label="能力" rules={[{ required: true }]}>
                                        <Select
                                            options={[
                                                { value: "image", label: "图片" },
                                                { value: "video", label: "视频" },
                                                { value: "text", label: "文本" },
                                                { value: "audio", label: "音频" },
                                            ]}
                                        />
                                    </Form.Item>
                                    <Form.Item name="sortOrder" label="排序">
                                        <InputNumber className="w-full" />
                                    </Form.Item>
                                    <Form.Item name="pricePolicy" label="价格策略">
                                        <Select
                                            options={[
                                                { value: "channel", label: "跟随线路渠道价" },
                                                { value: "unified", label: "统一价（微积分字段）" },
                                            ]}
                                        />
                                    </Form.Item>
                                    <Form.Item name="billingMode" label="计费模式">
                                        <Select
                                            options={[
                                                { value: "fixed_request", label: "按次" },
                                                { value: "per_second", label: "按秒" },
                                                { value: "token", label: "Token" },
                                                { value: "image_usage", label: "图片用量" },
                                            ]}
                                        />
                                    </Form.Item>
                                    <Form.Item name="enabled" label="启用" valuePropName="checked">
                                        <Switch />
                                    </Form.Item>
                                </div>
                                <Form.Item name="description" label="描述">
                                    <Input.TextArea rows={2} />
                                </Form.Item>
                            </Form>
                        ),
                    },
                    {
                        key: "routes",
                        label: "供应线路",
                        children: (
                            <>
                                <div className="mb-2 flex items-center justify-between">
                                    <span className="text-sm font-medium">路由到系统渠道模型</span>
                                    <Button size="small" onClick={() => setRoutes((current) => [...current, { channelModelId: "", enabled: true, priority: 0, weight: 1 }])}>
                                        添加线路
                                    </Button>
                                </div>
                                <Table size="small" rowKey={(_, index) => String(index)} pagination={false} dataSource={routes} columns={routeColumns} />
                            </>
                        ),
                    },
                    {
                        key: "defaults",
                        label: "创作端默认",
                        children: (
                            <div className="space-y-3">
                                <Typography.Paragraph type="secondary" className="!mb-0 text-xs">
                                    保存时能力合同由启用线路合并生成；此处配置选模后覆盖到用户创作参数的默认值。
                                </Typography.Paragraph>
                                {productSpec?.options && Object.keys(productSpec.options).length ? (
                                    <LogicalModelDefaultOptionsEditor spec={productSpec} value={defaultOptions} onChange={setDefaultOptions} />
                                ) : (
                                    <LogicalModelDefaultOptionsFallback value={defaultOptions} onChange={setDefaultOptions} />
                                )}
                            </div>
                        ),
                    },
                ]}
            />
            <Modal title="路由模拟" open={simulateOpen} onCancel={() => setSimulateOpen(false)} onOk={() => void runSimulate()} confirmLoading={simulating} width={760}>
                <Form layout="vertical">
                    <Form.Item label="能力">
                        <Input value={String(simulateIntent.capability)} disabled />
                    </Form.Item>
                    <Form.Item label="operation">
                        <Input value={simulateIntent.operation || ""} onChange={(event) => setSimulateIntent((current) => ({ ...current, operation: event.target.value }))} />
                    </Form.Item>
                </Form>
                {simulateResult ? (
                    <Table
                        size="small"
                        pagination={false}
                        rowKey="routeId"
                        dataSource={simulateResult.candidates || []}
                        columns={[
                            { title: "渠道模型", dataIndex: "channelModelName" },
                            { title: "命中", width: 72, render: (_, row) => (row.matched ? "是" : "否") },
                            { title: "入池", width: 72, render: (_, row) => (row.inPool ? "是" : "否") },
                            { title: "阻断", width: 72, render: (_, row) => (row.blocked ? "是" : "否") },
                        ]}
                    />
                ) : null}
            </Modal>
        </Modal>
    );
}

