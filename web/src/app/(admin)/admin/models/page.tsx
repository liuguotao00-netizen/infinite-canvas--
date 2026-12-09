"use client";

import { DeleteOutlined, EditOutlined, PlusOutlined, QuestionCircleOutlined } from "@ant-design/icons";
import { ProTable, type ProColumns } from "@ant-design/pro-components";
import { App, Button, Drawer, Flex, Form, Input, InputNumber, Select, Space, Switch, Tag, Tooltip, Typography } from "antd";
import { useEffect, useState } from "react";

import {
    ADMIN_CREDIT_SCALE,
    deleteAdminLogicalModel,
    fetchAdminCreditPolicy,
    fetchAdminLogicalModels,
    saveAdminCreditPolicy,
    saveAdminLogicalModel,
    type AdminCreditPolicy,
    type AdminLogicalModel,
    type AdminLogicalModelPriceTier,
} from "@/services/api/admin";
import { useUserStore } from "@/stores/use-user-store";

const BPS = 10_000;

const capabilityOptions = [
    { label: "文本", value: "text" },
    { label: "图片", value: "image" },
    { label: "视频", value: "video" },
    { label: "音频", value: "audio" },
    { label: "工作流", value: "workflow" },
];

const currencyOptions = [
    { label: "算力点", value: "credits" },
    { label: "USD", value: "USD" },
    { label: "CNY", value: "CNY" },
];

const billingModeOptions = [
    { label: "按次", value: "fixed_request" },
    { label: "按秒", value: "per_second" },
    { label: "按 Token", value: "token" },
    { label: "图片用量", value: "image_usage" },
];

type ImageTierForm = { maxPixels: number; unitPrice: number };

type TierForm = {
    id?: string;
    name: string;
    resolution?: string;
    billingMode: string;
    unitPrice: number;
    outputTokenPrice?: number;
    enabled: boolean;
    sortOrder: number;
    costConfigured?: boolean;
    costUnitPrice?: number;
    costOutputTokenPrice?: number;
    imageInputPrice?: number;
    imageFreeInputs?: number;
    imageOutputTiers?: ImageTierForm[];
};

type ModelForm = {
    id?: string;
    modelKey: string;
    displayName: string;
    capability: string;
    priceCurrency: string;
    billingMode: string;
    enabled: boolean;
    sortOrder: number;
    remark?: string;
    tiers: TierForm[];
};

type PolicyOverrideForm = { modelKey: string; multiplier: number };

function emptyImageTier(): ImageTierForm {
    return { maxPixels: 0, unitPrice: 0 };
}

function emptyTier(): TierForm {
    return {
        name: "默认",
        resolution: "",
        billingMode: "fixed_request",
        unitPrice: 0,
        outputTokenPrice: 0,
        enabled: true,
        sortOrder: 0,
        costConfigured: false,
        costUnitPrice: 0,
        costOutputTokenPrice: 0,
        imageInputPrice: 0,
        imageFreeInputs: 0,
        imageOutputTiers: [emptyImageTier()],
    };
}

function emptyModel(): ModelForm {
    return {
        modelKey: "",
        displayName: "",
        capability: "text",
        priceCurrency: "credits",
        billingMode: "fixed_request",
        enabled: true,
        sortOrder: 0,
        remark: "",
        tiers: [emptyTier()],
    };
}

function parseResolution(selectorJson?: string) {
    if (!selectorJson) return "";
    try {
        const raw = JSON.parse(selectorJson) as { resolution?: string };
        return raw.resolution || "";
    } catch {
        return "";
    }
}

function toForm(item: AdminLogicalModel): ModelForm {
    const tiers = (item.priceTiers || []).map((tier, index) => ({
        id: tier.id,
        name: tier.name || "默认",
        resolution: parseResolution(tier.selectorJson),
        billingMode: tier.billingMode || item.billingMode || "fixed_request",
        unitPrice: (tier.unitPriceMicrocredits || 0) / ADMIN_CREDIT_SCALE,
        outputTokenPrice: (tier.outputTokenPriceMicrocredits || 0) / ADMIN_CREDIT_SCALE,
        enabled: tier.enabled !== false,
        sortOrder: tier.sortOrder ?? index,
        costConfigured: tier.costPricing?.configured === true,
        costUnitPrice: (tier.costPricing?.unitPriceMicrocredits || 0) / ADMIN_CREDIT_SCALE,
        costOutputTokenPrice: (tier.costPricing?.outputTokenPriceMicrocredits || 0) / ADMIN_CREDIT_SCALE,
        imageInputPrice: (tier.imagePricing?.inputPriceMicrocredits || 0) / ADMIN_CREDIT_SCALE,
        imageFreeInputs: tier.imagePricing?.freeInputImages || 0,
        imageOutputTiers: (tier.imagePricing?.outputTiers || []).map((row) => ({
            maxPixels: row.maxPixels || 0,
            unitPrice: (row.unitPriceMicrocredits || 0) / ADMIN_CREDIT_SCALE,
        })),
    }));
    return {
        id: item.id,
        modelKey: item.modelKey,
        displayName: item.displayName || item.modelKey,
        capability: item.capability || "text",
        priceCurrency: item.priceCurrency || "credits",
        billingMode: item.billingMode || "fixed_request",
        enabled: item.enabled !== false,
        sortOrder: item.sortOrder || 0,
        remark: item.remark || "",
        tiers: tiers.length ? tiers : [emptyTier()],
    };
}

function toPayload(values: ModelForm): AdminLogicalModel {
    const priceTiers: AdminLogicalModelPriceTier[] = values.tiers.map((tier, index) => {
        const resolution = (tier.resolution || "").trim();
        const billingMode = tier.billingMode || values.billingMode;
        const payload: AdminLogicalModelPriceTier = {
            id: tier.id,
            name: (tier.name || resolution || "默认").trim(),
            selectorJson: resolution ? JSON.stringify({ resolution }) : "",
            billingMode,
            unitPriceMicrocredits: Math.round((Number(tier.unitPrice) || 0) * ADMIN_CREDIT_SCALE),
            outputTokenPriceMicrocredits: Math.round((Number(tier.outputTokenPrice) || 0) * ADMIN_CREDIT_SCALE),
            priceConfigured: true,
            enabled: tier.enabled !== false,
            sortOrder: tier.sortOrder ?? index,
            costPricing: {
                configured: tier.costConfigured === true,
                unitPriceMicrocredits: Math.round((Number(tier.costUnitPrice) || 0) * ADMIN_CREDIT_SCALE),
                outputTokenPriceMicrocredits: Math.round((Number(tier.costOutputTokenPrice) || 0) * ADMIN_CREDIT_SCALE),
            },
        };
        if (billingMode === "image_usage") {
            const rows = (tier.imageOutputTiers || []).filter((row) => Number(row.unitPrice) >= 0);
            payload.imagePricing = {
                inputPriceMicrocredits: Math.round((Number(tier.imageInputPrice) || 0) * ADMIN_CREDIT_SCALE),
                freeInputImages: Math.max(0, Math.floor(Number(tier.imageFreeInputs) || 0)),
                outputTiers: (rows.length ? rows : [emptyImageTier()]).map((row) => ({
                    maxPixels: Math.max(0, Math.floor(Number(row.maxPixels) || 0)),
                    unitPriceMicrocredits: Math.round((Number(row.unitPrice) || 0) * ADMIN_CREDIT_SCALE),
                })),
            };
        } else {
            payload.imagePricing = null;
        }
        return payload;
    });
    return {
        id: values.id,
        modelKey: values.modelKey.trim(),
        displayName: (values.displayName || values.modelKey).trim(),
        capability: values.capability,
        priceCurrency: values.priceCurrency,
        billingMode: values.billingMode,
        enabled: values.enabled !== false,
        sortOrder: values.sortOrder || 0,
        remark: values.remark || "",
        priceTiers,
    };
}

export default function AdminModelsPage() {
    const { message, modal } = App.useApp();
    const token = useUserStore((state) => state.token);
    const [items, setItems] = useState<AdminLogicalModel[]>([]);
    const [loading, setLoading] = useState(false);
    const [open, setOpen] = useState(false);
    const [saving, setSaving] = useState(false);
    const [form] = Form.useForm<ModelForm>();
    const [policy, setPolicy] = useState<AdminCreditPolicy | null>(null);
    const [policyOpen, setPolicyOpen] = useState(false);
    const [policyForm] = Form.useForm<{ defaultMultiplier: number; overrides: PolicyOverrideForm[] }>();
    const watchedTiers = Form.useWatch("tiers", form) || [];

    const load = async () => {
        if (!token) return;
        setLoading(true);
        try {
            const [models, creditPolicy] = await Promise.all([fetchAdminLogicalModels(token, true), fetchAdminCreditPolicy(token)]);
            setItems(models || []);
            setPolicy(creditPolicy);
        } catch (error) {
            message.error(error instanceof Error ? error.message : "加载失败");
        } finally {
            setLoading(false);
        }
    };

    useEffect(() => {
        void load();
    }, [token]);

    const openCreate = () => {
        form.setFieldsValue(emptyModel());
        setOpen(true);
    };

    const openEdit = (item: AdminLogicalModel) => {
        form.setFieldsValue(toForm(item));
        setOpen(true);
    };

    const onSave = async () => {
        if (!token) return;
        const values = await form.validateFields();
        if (!values.tiers?.length) {
            message.error("至少配置一个价格档");
            return;
        }
        setSaving(true);
        try {
            await saveAdminLogicalModel(token, toPayload(values));
            message.success("已保存");
            setOpen(false);
            await load();
        } catch (error) {
            message.error(error instanceof Error ? error.message : "保存失败");
        } finally {
            setSaving(false);
        }
    };

    const onDelete = (item: AdminLogicalModel) => {
        if (!token || !item.id) return;
        modal.confirm({
            title: `删除模型 ${item.modelKey}？`,
            content: "将同时删除该模型下全部价格档，且不可恢复。",
            okButtonProps: { danger: true },
            onOk: async () => {
                await deleteAdminLogicalModel(token, item.id!);
                message.success("已删除");
                await load();
            },
        });
    };

    const openPolicy = () => {
        const overrides = Object.entries(policy?.modelMultiplierBasisPoints || {}).map(([modelKey, bps]) => ({
            modelKey,
            multiplier: (bps || BPS) / BPS,
        }));
        policyForm.setFieldsValue({
            defaultMultiplier: (policy?.defaultMultiplierBasisPoints || BPS) / BPS,
            overrides,
        });
        setPolicyOpen(true);
    };

    const savePolicy = async () => {
        if (!token) return;
        const values = await policyForm.validateFields();
        const modelMultiplierBasisPoints: Record<string, number> = {};
        for (const row of values.overrides || []) {
            const key = (row.modelKey || "").trim();
            if (!key) continue;
            modelMultiplierBasisPoints[key] = Math.round((Number(row.multiplier) || 1) * BPS);
        }
        setSaving(true);
        try {
            const saved = await saveAdminCreditPolicy(token, {
                defaultMultiplierBasisPoints: Math.round((Number(values.defaultMultiplier) || 1) * BPS),
                modelMultiplierBasisPoints,
                signupBonusMicrocredits: policy?.signupBonusMicrocredits,
                checkinBonusMicrocredits: policy?.checkinBonusMicrocredits,
            });
            setPolicy(saved);
            message.success("倍率已保存");
            setPolicyOpen(false);
        } catch (error) {
            message.error(error instanceof Error ? error.message : "保存失败");
        } finally {
            setSaving(false);
        }
    };

    const columns: ProColumns<AdminLogicalModel>[] = [
        { title: "模型标识", dataIndex: "modelKey", copyable: true },
        { title: "显示名", dataIndex: "displayName" },
        {
            title: "能力",
            dataIndex: "capability",
            render: (_, row) => capabilityOptions.find((item) => item.value === row.capability)?.label || row.capability,
        },
        {
            title: "货币",
            dataIndex: "priceCurrency",
            width: 90,
            render: (_, row) => <Tag>{row.priceCurrency || "credits"}</Tag>,
        },
        {
            title: "计费",
            dataIndex: "billingMode",
            width: 110,
            render: (_, row) => billingModeOptions.find((item) => item.value === row.billingMode)?.label || row.billingMode,
        },
        {
            title: "价格档",
            width: 90,
            render: (_, row) => row.priceTiers?.length || 0,
        },
        {
            title: "状态",
            width: 90,
            render: (_, row) => (row.enabled ? <Tag color="success">启用</Tag> : <Tag>停用</Tag>),
        },
        {
            title: "操作",
            width: 140,
            valueType: "option",
            render: (_, row) => [
                <Button key="edit" type="link" icon={<EditOutlined />} onClick={() => openEdit(row)}>
                    编辑
                </Button>,
                <Button key="delete" type="link" danger icon={<DeleteOutlined />} onClick={() => onDelete(row)}>
                    删除
                </Button>,
            ],
        },
    ];

    return (
        <main className="p-3 md:p-6">
            <ProTable<AdminLogicalModel>
                rowKey={(row) => row.id || row.modelKey}
                loading={loading}
                search={false}
                options={false}
                pagination={{ pageSize: 20 }}
                dataSource={items}
                columns={columns}
                toolBarRender={() => [
                    <Button key="policy" onClick={openPolicy}>
                        全局/模型倍率
                    </Button>,
                    <Button key="create" type="primary" icon={<PlusOutlined />} onClick={openCreate}>
                        新建模型
                    </Button>,
                ]}
            />

            <Drawer title="模型价格" width={860} open={open} onClose={() => setOpen(false)} destroyOnClose extra={<Button type="primary" loading={saving} onClick={() => void onSave()}>保存</Button>}>
                <Form form={form} layout="vertical" initialValues={emptyModel()}>
                    <Form.Item name="id" hidden>
                        <Input />
                    </Form.Item>
                    <Flex gap={12}>
                        <Form.Item name="modelKey" label="模型标识" className="flex-1" rules={[{ required: true, message: "必填" }]}>
                            <Input placeholder="与渠道模型名一致，工作流用 workflow:…" />
                        </Form.Item>
                        <Form.Item name="displayName" label="显示名" className="flex-1">
                            <Input />
                        </Form.Item>
                    </Flex>
                    <Flex gap={12}>
                        <Form.Item name="capability" label="能力" className="flex-1" rules={[{ required: true }]}>
                            <Select options={capabilityOptions} />
                        </Form.Item>
                        <Form.Item name="priceCurrency" label="计价货币" className="flex-1" rules={[{ required: true }]}>
                            <Select options={currencyOptions} />
                        </Form.Item>
                        <Form.Item name="billingMode" label="默认计费" className="flex-1" rules={[{ required: true }]}>
                            <Select options={billingModeOptions} />
                        </Form.Item>
                    </Flex>
                    <Flex gap={12} align="center">
                        <Form.Item name="sortOrder" label="排序" className="w-32">
                            <InputNumber className="w-full" />
                        </Form.Item>
                        <Form.Item name="enabled" label="启用" valuePropName="checked">
                            <Switch />
                        </Form.Item>
                    </Flex>
                    <Form.Item name="remark" label="备注">
                        <Input.TextArea rows={2} />
                    </Form.Item>

                    <Typography.Title level={5}>价格档</Typography.Title>
                    <Form.List name="tiers">
                        {(fields, { add, remove }) => (
                            <Space direction="vertical" className="w-full" size="middle">
                                {fields.map((field) => {
                                    const billingMode = watchedTiers[field.name]?.billingMode || form.getFieldValue("billingMode");
                                    return (
                                        <div key={field.key} className="rounded border border-solid border-neutral-200 p-3">
                                            <Flex gap={8} wrap="wrap">
                                                <Form.Item {...field} name={[field.name, "id"]} hidden>
                                                    <Input />
                                                </Form.Item>
                                                <Form.Item {...field} name={[field.name, "name"]} label="档名" className="min-w-[120px] flex-1" rules={[{ required: true }]}>
                                                    <Input />
                                                </Form.Item>
                                                <Form.Item
                                                    {...field}
                                                    name={[field.name, "resolution"]}
                                                    label={
                                                        <span>
                                                            分辨率{" "}
                                                            <Tooltip title="写入 selector.resolution，视频档常用">
                                                                <QuestionCircleOutlined />
                                                            </Tooltip>
                                                        </span>
                                                    }
                                                    className="min-w-[120px] flex-1"
                                                >
                                                    <Input placeholder="如 720p" />
                                                </Form.Item>
                                                <Form.Item {...field} name={[field.name, "billingMode"]} label="计费" className="min-w-[140px]" rules={[{ required: true }]}>
                                                    <Select options={billingModeOptions} />
                                                </Form.Item>
                                                {billingMode !== "image_usage" ? (
                                                    <>
                                                        <Form.Item {...field} name={[field.name, "unitPrice"]} label="单价" className="min-w-[120px]" rules={[{ required: true }]}>
                                                            <InputNumber min={0} step={0.01} className="w-full" />
                                                        </Form.Item>
                                                        <Form.Item {...field} name={[field.name, "outputTokenPrice"]} label="输出 Token 单价" className="min-w-[140px]">
                                                            <InputNumber min={0} step={0.0001} className="w-full" />
                                                        </Form.Item>
                                                    </>
                                                ) : null}
                                                <Form.Item {...field} name={[field.name, "enabled"]} label="启用" valuePropName="checked">
                                                    <Switch />
                                                </Form.Item>
                                                <Button danger type="text" icon={<DeleteOutlined />} disabled={fields.length <= 1} onClick={() => remove(field.name)} />
                                            </Flex>

                                            {billingMode === "image_usage" ? (
                                                <div className="mt-3 rounded bg-neutral-50 p-3">
                                                    <Typography.Text strong>图片用量售价</Typography.Text>
                                                    <Flex gap={8} wrap="wrap" className="mt-2">
                                                        <Form.Item {...field} name={[field.name, "imageInputPrice"]} label="输入单价" className="min-w-[120px]" rules={[{ required: true }]}>
                                                            <InputNumber min={0} step={0.01} className="w-full" />
                                                        </Form.Item>
                                                        <Form.Item {...field} name={[field.name, "imageFreeInputs"]} label="免费输入张数" className="min-w-[120px]">
                                                            <InputNumber min={0} step={1} className="w-full" />
                                                        </Form.Item>
                                                    </Flex>
                                                    <Form.List name={[field.name, "imageOutputTiers"]}>
                                                        {(imageFields, imageOps) => (
                                                            <Space direction="vertical" className="w-full">
                                                                {imageFields.map((imageField) => (
                                                                    <Flex key={imageField.key} gap={8} wrap="wrap" align="end">
                                                                        <Form.Item {...imageField} name={[imageField.name, "maxPixels"]} label="像素上限(0=不限)" className="min-w-[140px]" rules={[{ required: true }]}>
                                                                            <InputNumber min={0} className="w-full" />
                                                                        </Form.Item>
                                                                        <Form.Item {...imageField} name={[imageField.name, "unitPrice"]} label="输出单价" className="min-w-[120px]" rules={[{ required: true }]}>
                                                                            <InputNumber min={0} step={0.01} className="w-full" />
                                                                        </Form.Item>
                                                                        <Button danger type="text" icon={<DeleteOutlined />} disabled={imageFields.length <= 1} onClick={() => imageOps.remove(imageField.name)} />
                                                                    </Flex>
                                                                ))}
                                                                <Button type="dashed" icon={<PlusOutlined />} onClick={() => imageOps.add(emptyImageTier())}>
                                                                    添加输出像素档
                                                                </Button>
                                                            </Space>
                                                        )}
                                                    </Form.List>
                                                </div>
                                            ) : null}

                                            <div className="mt-3 rounded bg-neutral-50 p-3">
                                                <Flex gap={12} align="center">
                                                    <Typography.Text strong>成本价（内部 KPI）</Typography.Text>
                                                    <Form.Item {...field} name={[field.name, "costConfigured"]} valuePropName="checked" className="mb-0">
                                                        <Switch checkedChildren="启用" unCheckedChildren="关闭" />
                                                    </Form.Item>
                                                </Flex>
                                                <Flex gap={8} wrap="wrap" className="mt-2">
                                                    <Form.Item {...field} name={[field.name, "costUnitPrice"]} label="成本单价" className="min-w-[120px]">
                                                        <InputNumber min={0} step={0.01} className="w-full" />
                                                    </Form.Item>
                                                    <Form.Item {...field} name={[field.name, "costOutputTokenPrice"]} label="成本输出 Token" className="min-w-[140px]">
                                                        <InputNumber min={0} step={0.0001} className="w-full" />
                                                    </Form.Item>
                                                </Flex>
                                            </div>
                                        </div>
                                    );
                                })}
                                <Button type="dashed" block icon={<PlusOutlined />} onClick={() => add(emptyTier())}>
                                    添加价格档
                                </Button>
                            </Space>
                        )}
                    </Form.List>
                </Form>
            </Drawer>

            <Drawer title="全局/模型倍率" width={520} open={policyOpen} onClose={() => setPolicyOpen(false)} extra={<Button type="primary" loading={saving} onClick={() => void savePolicy()}>保存</Button>}>
                <Form form={policyForm} layout="vertical" initialValues={{ defaultMultiplier: 1, overrides: [] }}>
                    <Form.Item name="defaultMultiplier" label="默认倍率" extra="1 = 不额外加价；会与用户组倍率叠加。" rules={[{ required: true }]}>
                        <InputNumber min={0.01} step={0.1} className="w-full" />
                    </Form.Item>
                    <Typography.Title level={5}>按模型覆盖</Typography.Title>
                    <Form.List name="overrides">
                        {(fields, { add, remove }) => (
                            <Space direction="vertical" className="w-full">
                                {fields.map((field) => (
                                    <Flex key={field.key} gap={8} wrap="wrap" align="end">
                                        <Form.Item {...field} name={[field.name, "modelKey"]} label="模型标识" className="min-w-[180px] flex-1" rules={[{ required: true }]}>
                                            <Input placeholder="model key" />
                                        </Form.Item>
                                        <Form.Item {...field} name={[field.name, "multiplier"]} label="倍率" className="min-w-[120px]" rules={[{ required: true }]}>
                                            <InputNumber min={0.01} step={0.1} className="w-full" />
                                        </Form.Item>
                                        <Button danger type="text" icon={<DeleteOutlined />} onClick={() => remove(field.name)} />
                                    </Flex>
                                ))}
                                <Button type="dashed" block icon={<PlusOutlined />} onClick={() => add({ modelKey: "", multiplier: 1 })}>
                                    添加模型倍率
                                </Button>
                            </Space>
                        )}
                    </Form.List>
                </Form>
            </Drawer>
        </main>
    );
}
