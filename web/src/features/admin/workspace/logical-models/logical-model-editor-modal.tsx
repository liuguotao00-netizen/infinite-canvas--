import { App, Button, Form, Input, InputNumber, Modal, Select, Switch, Table, Tabs, Tag, Typography } from "antd";
import { useMutation, useQuery } from "@tanstack/react-query";
import { useEffect, useMemo, useState } from "react";

import {
    CapabilityScopeEditor,
    clampCapabilityScopeToUnion,
    emptyCapabilitySpec,
    useLogicalCapabilityPreview,
    type CapabilityKind,
} from "@/features/admin/workspace/logical-models/capability-scope-editor";
import { listAdminAllChannelModels } from "@/features/admin/services/channel-models";
import { previewAdminLogicalModelCapability } from "@/features/admin";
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
import {
    logicalModelBillingModeOptions,
    logicalModelPriceFormError,
    logicalModelPricePayload,
    logicalModelPriceToForm,
    type LogicalModelPriceFormValues,
    type LogicalModelPricePolicy,
} from "@/features/admin/workspace/logical-models/logical-model-pricing";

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
    });

    const channelModelOptions = useMemo(
        () =>
            (channelModelsQuery.data?.models || []).map((item) => ({
                value: item.id,
                label: `${item.channelName} · ${item.displayName || item.modelKey}`,
                capability: item.capability,
            })),
        [channelModelsQuery.data],
    );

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
            ...logicalModelPriceToForm(model),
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
    const pricePolicy = (Form.useWatch("pricePolicy", form) as LogicalModelPricePolicy | undefined) || "unified";
    const billingMode = (Form.useWatch("billingMode", form) as string | undefined) || "fixed_request";
    const referenceVideoBilling = Form.useWatch("referenceVideoBilling", form) === true;
    const billingModeOptions = useMemo(() => logicalModelBillingModeOptions(capability), [capability]);

    useEffect(() => {
        if (!open || !capability) return;
        const allowed = logicalModelBillingModeOptions(capability).map((item) => item.value);
        if (!allowed.includes(billingMode)) {
            form.setFieldValue("billingMode", "fixed_request");
        }
    }, [billingMode, capability, form, open]);

    const activeCapability = (capability || "image") as CapabilityKind;
    const {
        preview: capabilityPreview,
        loading: capabilityPreviewLoading,
        error: capabilityPreviewError,
        requestFingerprint: capabilityRequestFingerprint,
        resolvedFingerprint: capabilityResolvedFingerprint,
    } = useLogicalCapabilityPreview({
        enabled: open,
        capability: activeCapability,
        pricePolicy,
        billingMode,
        routes,
    });

    const routePreviewByModelId = useMemo(
        () => new Map((capabilityPreview?.routeSpecs || []).map((item) => [item.channelModelId, item])),
        [capabilityPreview?.routeSpecs],
    );

    useEffect(() => {
        if (!open) return;
        const hasValidRoute = routes.some((row) => Boolean(row.channelModelId?.trim()));
        if (!hasValidRoute) {
            setProductSpec(emptyCapabilitySpec(activeCapability));
            return;
        }
        if (capabilityPreview?.union && capabilityPreview.capability === activeCapability) {
            setProductSpec((current) => clampCapabilityScopeToUnion(current, capabilityPreview.union));
        }
    }, [activeCapability, capabilityPreview, open, routes]);

    const routeColumns = useMemo(
        () => [
            {
                title: "渠道模型",
                dataIndex: "channelModelId",
                render: (_: unknown, row: RouteRow, index: number) => {
                    const routeMeta = row.channelModelId ? routePreviewByModelId.get(row.channelModelId) : undefined;
                    return (
                        <div className="space-y-1">
                            <Select
                                className="w-full min-w-[14rem]"
                                status={routeMeta?.broken ? "error" : undefined}
                                showSearch
                                optionFilterProp="label"
                                value={row.channelModelId || undefined}
                                options={channelModelOptions.filter((item) => !capability || item.capability === capability)}
                                onChange={(value) =>
                                    setRoutes((current) => current.map((item, i) => (i === index ? { ...item, channelModelId: value } : item)))
                                }
                            />
                            {routeMeta?.broken ? (
                                <div className="flex items-center gap-1.5 text-xs text-red-600 dark:text-red-400">
                                    <Tag color="error" className="!m-0">
                                        失效
                                    </Tag>
                                    <span>{routeMeta.brokenReason || "该线路不可用"}</span>
                                </div>
                            ) : null}
                        </div>
                    );
                },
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
        [capability, channelModelOptions, routePreviewByModelId],
    );

    async function buildMutation(values: Record<string, unknown>): Promise<LogicalModelMutation> {
        const cap = (values.capability || "image") as CapabilityKind;
        const effectivePricePolicy = (values.pricePolicy as LogicalModelPricePolicy) || "unified";
        const effectiveBillingMode = String(values.billingMode || "fixed_request");
        const validRoutes = routes
            .filter((row) => Boolean(row.channelModelId?.trim()))
            .map((row) => ({
                channelModelId: row.channelModelId.trim(),
                enabled: row.enabled !== false,
                priority: Number(row.priority) || 0,
                weight: Math.max(0, Number(row.weight) || 0),
            }));
        const previewStale =
            !capabilityPreview ||
            capabilityPreview.capability !== cap ||
            capabilityResolvedFingerprint !== capabilityRequestFingerprint;
        let unionSpec = !previewStale ? capabilityPreview.union : undefined;
        if (previewStale && validRoutes.length > 0) {
            const latestPreview = await previewAdminLogicalModelCapability({
                capability: cap,
                pricePolicy: effectivePricePolicy,
                billingMode: effectiveBillingMode,
                routes: validRoutes,
            });
            unionSpec = latestPreview.union;
        }
        const capabilitySpec = unionSpec
            ? clampCapabilityScopeToUnion(productSpec, unionSpec)
            : productSpec && productSpec.capability === cap
              ? productSpec
              : emptyCapabilitySpec(cap);
        setProductSpec(capabilitySpec);
        const filteredDefaults: Record<string, unknown> = {};
        for (const [key, val] of Object.entries(defaultOptions || {})) {
            if (capabilitySpec.options?.[key]) filteredDefaults[key] = val;
        }
        const pricing = logicalModelPricePayload(
            {
                pricePolicy: (values.pricePolicy as LogicalModelPricePolicy) || "unified",
                billingMode: String(values.billingMode || "fixed_request"),
                unitPrice: Number(values.unitPrice) || 0,
                inputTokenPrice: Number(values.inputTokenPrice) || 0,
                outputTokenPrice: Number(values.outputTokenPrice) || 0,
                cachedTokenPrice: Number(values.cachedTokenPrice) || 0,
                cacheWriteTokenPrice: Number(values.cacheWriteTokenPrice) || 0,
                referenceVideoBilling: values.referenceVideoBilling === true,
                referenceVideoUnitPrice: Number(values.referenceVideoUnitPrice) || 0,
                referenceVideoOutputTokenPrice: Number(values.referenceVideoOutputTokenPrice) || 0,
                imageInputPrice: Number(values.imageInputPrice) || 0,
                imageFreeInputs: Number(values.imageFreeInputs) || 0,
                imageOutputTiers: Array.isArray(values.imageOutputTiers)
                    ? (values.imageOutputTiers as Array<{ maxPixels?: number; unitPrice?: number }>).map((tier) => ({
                          maxPixels: Number(tier?.maxPixels) || 0,
                          unitPrice: Number(tier?.unitPrice) || 0,
                      }))
                    : [],
            },
            cap,
        );
        return {
            code: String(values.code || "").trim(),
            name: String(values.name || "").trim(),
            icon: String(values.icon || "").trim(),
            description: String(values.description || "").trim(),
            capability: cap,
            enabled: values.enabled !== false,
            sortOrder: Number(values.sortOrder) || 0,
            ...pricing,
            capabilitySpec,
            defaultOptions: filteredDefaults,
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
            const cap = (values.capability || "image") as CapabilityKind;
            const priceError = logicalModelPriceFormError(
                {
                    pricePolicy: (values.pricePolicy as LogicalModelPricePolicy) || "unified",
                    billingMode: String(values.billingMode || "fixed_request"),
                    unitPrice: Number(values.unitPrice) || 0,
                    inputTokenPrice: Number(values.inputTokenPrice) || 0,
                    outputTokenPrice: Number(values.outputTokenPrice) || 0,
                    cachedTokenPrice: Number(values.cachedTokenPrice) || 0,
                    cacheWriteTokenPrice: Number(values.cacheWriteTokenPrice) || 0,
                    referenceVideoBilling: values.referenceVideoBilling === true,
                    referenceVideoUnitPrice: Number(values.referenceVideoUnitPrice) || 0,
                    referenceVideoOutputTokenPrice: Number(values.referenceVideoOutputTokenPrice) || 0,
                    imageInputPrice: Number(values.imageInputPrice) || 0,
                    imageFreeInputs: Number(values.imageFreeInputs) || 0,
                    imageOutputTiers: Array.isArray(values.imageOutputTiers)
                        ? (values.imageOutputTiers as Array<{ maxPixels?: number; unitPrice?: number }>).map((tier) => ({
                              maxPixels: Number(tier?.maxPixels) || 0,
                              unitPrice: Number(tier?.unitPrice) || 0,
                          }))
                        : [],
                } satisfies LogicalModelPriceFormValues,
                cap,
            );
            if (priceError) {
                message.warning(priceError);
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
                                    <Form.Item name="enabled" label="启用" valuePropName="checked">
                                        <Switch />
                                    </Form.Item>
                                </div>
                                <Form.Item name="description" label="描述">
                                    <Input.TextArea rows={2} />
                                </Form.Item>
                                <div className="mb-3 rounded border border-dashed border-neutral-300 p-3 dark:border-white/15">
                                    <Typography.Text strong>计价策略</Typography.Text>
                                    <Form.Item name="pricePolicy" label="价格策略" className="mt-2" rules={[{ required: true }]}>
                                        <Select
                                            options={[
                                                { value: "unified", label: "统一价（逻辑模型独立定价）" },
                                                { value: "channel", label: "渠道价（跟随实际供应线路价档）" },
                                            ]}
                                        />
                                    </Form.Item>
                                    {pricePolicy === "channel" ? (
                                        <Typography.Paragraph type="secondary" className="!mb-0 text-xs">
                                            用户售价跟随实际供应线路的有效销售价档；供应商成本仍按实际线路独立记录，线路切换时重新核价。
                                        </Typography.Paragraph>
                                    ) : (
                                        <div className="space-y-3">
                                            <Form.Item name="billingMode" label="计费方式" rules={[{ required: true }]} className="max-w-sm">
                                                <Select options={billingModeOptions} />
                                            </Form.Item>
                                            {billingMode === "token" ? (
                                                capability === "video" ? (
                                                    <Form.Item name="outputTokenPrice" label="视频 Token 售价（积分/百万 Token）" className="max-w-sm">
                                                        <InputNumber min={0} step={0.000001} className="w-full" />
                                                    </Form.Item>
                                                ) : (
                                                    <div className="grid grid-cols-1 gap-3 md:grid-cols-2">
                                                        <Form.Item name="inputTokenPrice" label="输入 Token 售价（积分/百万）">
                                                            <InputNumber min={0} step={0.000001} className="w-full" />
                                                        </Form.Item>
                                                        <Form.Item name="outputTokenPrice" label="输出 Token 售价（积分/百万）">
                                                            <InputNumber min={0} step={0.000001} className="w-full" />
                                                        </Form.Item>
                                                        <Form.Item name="cachedTokenPrice" label="缓存读 Token 售价（积分/百万）">
                                                            <InputNumber min={0} step={0.000001} className="w-full" />
                                                        </Form.Item>
                                                        <Form.Item name="cacheWriteTokenPrice" label="缓存写 Token 售价（积分/百万）">
                                                            <InputNumber min={0} step={0.000001} className="w-full" />
                                                        </Form.Item>
                                                    </div>
                                                )
                                            ) : null}
                                            {billingMode === "fixed_request" || billingMode === "per_second" ? (
                                                <Form.Item
                                                    name="unitPrice"
                                                    label={billingMode === "per_second" ? "每秒售价（积分）" : "每次售价（积分）"}
                                                    className="max-w-sm"
                                                >
                                                    <InputNumber min={0} step={0.000001} className="w-full" />
                                                </Form.Item>
                                            ) : null}
                                            {billingMode === "image_usage" ? (
                                                <div className="space-y-2">
                                                    <div className="grid grid-cols-1 gap-3 md:grid-cols-2">
                                                        <Form.Item name="imageInputPrice" label="图片输入售价（积分/张）">
                                                            <InputNumber min={0} step={0.000001} className="w-full" />
                                                        </Form.Item>
                                                        <Form.Item name="imageFreeInputs" label="免费输入张数">
                                                            <InputNumber min={0} step={1} className="w-full" />
                                                        </Form.Item>
                                                    </div>
                                                    <Form.List name="imageOutputTiers">
                                                        {(fields, { add, remove }) => (
                                                            <div className="space-y-2">
                                                                <div className="flex items-center justify-between">
                                                                    <Typography.Text type="secondary" className="text-xs">
                                                                        输出像素价格档（像素上限递增，0 仅用于最后一个不限像素档）
                                                                    </Typography.Text>
                                                                    <Button
                                                                        size="small"
                                                                        onClick={() => add({ maxPixels: 1024 * 1024, unitPrice: 0 })}
                                                                    >
                                                                        添加档位
                                                                    </Button>
                                                                </div>
                                                                {fields.map((field) => (
                                                                    <div key={field.key} className="flex flex-wrap items-end gap-2">
                                                                        <Form.Item name={[field.name, "maxPixels"]} label="像素上限" className="mb-0 min-w-[140px]">
                                                                            <InputNumber min={0} step={1} className="w-full" />
                                                                        </Form.Item>
                                                                        <Form.Item name={[field.name, "unitPrice"]} label="输出售价（积分/张）" className="mb-0 min-w-[140px]">
                                                                            <InputNumber min={0} step={0.000001} className="w-full" />
                                                                        </Form.Item>
                                                                        <Button danger type="text" disabled={fields.length <= 1} onClick={() => remove(field.name)}>
                                                                            删除
                                                                        </Button>
                                                                    </div>
                                                                ))}
                                                            </div>
                                                        )}
                                                    </Form.List>
                                                </div>
                                            ) : null}
                                            {capability === "video" && (billingMode === "per_second" || billingMode === "token") ? (
                                                <div className="space-y-2">
                                                    <Form.Item name="referenceVideoBilling" label="开启参考视频计费" valuePropName="checked" className="mb-0">
                                                        <Switch />
                                                    </Form.Item>
                                                    {referenceVideoBilling ? (
                                                        <Form.Item
                                                            name={billingMode === "token" ? "referenceVideoOutputTokenPrice" : "referenceVideoUnitPrice"}
                                                            label={
                                                                billingMode === "token"
                                                                    ? "带参考视频视频 Token 售价（积分/百万视频 Token）"
                                                                    : "带参考视频每秒售价（积分/秒）"
                                                            }
                                                            className="max-w-sm"
                                                        >
                                                            <InputNumber min={0} step={0.000001} className="w-full" />
                                                        </Form.Item>
                                                    ) : null}
                                                </div>
                                            ) : null}
                                            <Typography.Paragraph type="secondary" className="!mb-0 text-xs">
                                                统一价只按逻辑模型规则计算用户售价；供应商成本按实际执行线路的成本价档独立快照，不向用户展示。
                                            </Typography.Paragraph>
                                        </div>
                                    )}
                                </div>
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
                        key: "capability-scope",
                        label: "能力范围",
                        children: (
                            <CapabilityScopeEditor
                                capability={activeCapability}
                                preview={capabilityPreview}
                                loading={capabilityPreviewLoading}
                                error={capabilityPreviewError}
                                value={productSpec}
                                onChange={(nextSpec) => {
                                    setProductSpec(nextSpec);
                                    setDefaultOptions((prev) => {
                                        const cleaned: Record<string, unknown> = {};
                                        for (const [key, val] of Object.entries(prev || {})) {
                                            if (nextSpec.options?.[key]) cleaned[key] = val;
                                        }
                                        return cleaned;
                                    });
                                }}
                            />
                        ),
                    },
                    {
                        key: "defaults",
                        label: "创作端默认",
                        children: (
                            <div className="space-y-3">
                                <Typography.Paragraph type="secondary" className="!mb-0 text-xs">
                                    此处仅提供在「能力范围」内已开放的参数默认值，选模后自动覆盖创作端参数。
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

