"use client";

import { DeleteOutlined, PlusOutlined, ReloadOutlined, SaveOutlined } from "@ant-design/icons";
import { App, Button, Card, Flex, Form, InputNumber, Select, Space, Typography } from "antd";
import { useEffect, useMemo, useState } from "react";

import {
    fetchAdminCreditPolicy,
    fetchAdminOpenCatalog,
    fetchAdminSettings,
    saveAdminCreditPolicy,
    type AdminCreditPolicy,
} from "@/services/api/admin";
import { useUserStore } from "@/stores/use-user-store";

const BPS = 10_000;

type PolicyOverrideForm = { modelKey: string; multiplier: number };

export default function AdminCreditPolicyPage() {
    const token = useUserStore((state) => state.token);
    const { message } = App.useApp();
    const [loading, setLoading] = useState(false);
    const [saving, setSaving] = useState(false);
    const [policy, setPolicy] = useState<AdminCreditPolicy | null>(null);
    const [modelOptions, setModelOptions] = useState<Array<{ label: string; value: string }>>([]);
    const [form] = Form.useForm<{
        defaultMultiplier: number;
        signupBonus: number;
        checkinBonus: number;
        overrides: PolicyOverrideForm[];
    }>();

    const loadModelOptions = async (accessToken: string) => {
        const [settings, catalog] = await Promise.all([
            fetchAdminSettings(accessToken),
            fetchAdminOpenCatalog(accessToken, { type: "models", page: 1, pageSize: 500 }).catch(() => ({ items: [] as Array<{ key?: string; name?: string }> })),
        ]);
        const keys = new Set<string>();
        for (const key of settings.public?.modelChannel?.availableModels || []) {
            if (key?.trim()) keys.add(key.trim());
        }
        for (const item of catalog.items || []) {
            const key = (item as { key?: string }).key?.trim();
            if (key) keys.add(key);
        }
        setModelOptions([...keys].sort().map((value) => ({ label: value, value })));
    };

    const load = async () => {
        if (!token) return;
        setLoading(true);
        try {
            const [saved] = await Promise.all([fetchAdminCreditPolicy(token), loadModelOptions(token)]);
            setPolicy(saved);
            form.setFieldsValue({
                defaultMultiplier: (saved.defaultMultiplierBasisPoints || BPS) / BPS,
                signupBonus: (saved.signupBonusMicrocredits || 0) / 1_000_000,
                checkinBonus: (saved.checkinBonusMicrocredits || 0) / 1_000_000,
                overrides: Object.entries(saved.modelMultiplierBasisPoints || {}).map(([modelKey, bps]) => ({
                    modelKey,
                    multiplier: (bps || BPS) / BPS,
                })),
            });
        } catch (error) {
            message.error(error instanceof Error ? error.message : "读取算力设置失败");
        } finally {
            setLoading(false);
        }
    };

    useEffect(() => {
        void load();
    }, [token]);

    const overrideSelectOptions = useMemo(() => modelOptions, [modelOptions]);

    const save = async () => {
        if (!token) return;
        const values = await form.validateFields();
        const modelMultiplierBasisPoints: Record<string, number> = {};
        for (const row of values.overrides || []) {
            const key = (row.modelKey || "").trim();
            if (!key) continue;
            if (key in modelMultiplierBasisPoints) {
                message.error(`模型 ${key} 重复配置`);
                return;
            }
            modelMultiplierBasisPoints[key] = Math.round((Number(row.multiplier) || 1) * BPS);
        }
        setSaving(true);
        try {
            const saved = await saveAdminCreditPolicy(token, {
                defaultMultiplierBasisPoints: Math.round((Number(values.defaultMultiplier) || 1) * BPS),
                modelMultiplierBasisPoints,
                signupBonusMicrocredits: Math.round((Number(values.signupBonus) || 0) * 1_000_000),
                checkinBonusMicrocredits: Math.round((Number(values.checkinBonus) || 0) * 1_000_000),
            });
            setPolicy(saved);
            message.success("算力设置已保存");
        } catch (error) {
            message.error(error instanceof Error ? error.message : "保存失败");
        } finally {
            setSaving(false);
        }
    };

    return (
        <main className="p-3 md:p-6">
            <Flex vertical gap={16}>
                <Card variant="borderless">
                    <Flex justify="space-between" align="center" gap={16} wrap>
                        <div>
                            <Typography.Title level={5} className="!mb-0">
                                算力设置
                            </Typography.Title>
                            <Typography.Paragraph type="secondary" className="!mb-0">
                                注册/签到赠送与全局计费倍率。按模型覆盖仅改倍率，不改售价档。
                            </Typography.Paragraph>
                        </div>
                        <Space wrap>
                            <Button icon={<ReloadOutlined />} loading={loading} onClick={() => void load()}>
                                刷新
                            </Button>
                            <Button type="primary" icon={<SaveOutlined />} loading={saving} onClick={() => void save()}>
                                保存
                            </Button>
                        </Space>
                    </Flex>
                </Card>

                <Card variant="borderless" title="基础规则">
                    <Typography.Paragraph type="secondary" className="!mt-0">
                        算力支持最多 6 位小数，倍率支持最多 4 位小数。1 = 不额外加价，会与用户组倍率叠加。
                    </Typography.Paragraph>
                    <Form form={form} layout="vertical" initialValues={{ defaultMultiplier: 1, signupBonus: 0, checkinBonus: 0, overrides: [] }}>
                        <div className="grid gap-3 md:grid-cols-3">
                            <Form.Item
                                name="signupBonus"
                                label="注册赠送算力"
                                rules={[{ required: true, type: "number", min: 0, max: 1_000_000, message: "0–1,000,000" }]}
                            >
                                <InputNumber className="!w-full" min={0} max={1_000_000} step={0.1} precision={6} />
                            </Form.Item>
                            <Form.Item
                                name="checkinBonus"
                                label="每日签到算力"
                                rules={[{ required: true, type: "number", min: 0, max: 100_000, message: "0–100,000" }]}
                            >
                                <InputNumber className="!w-full" min={0} max={100_000} step={0.1} precision={6} />
                            </Form.Item>
                            <Form.Item
                                name="defaultMultiplier"
                                label="默认计费倍率"
                                rules={[{ required: true, type: "number", min: 0.0001, max: 100, message: "0.0001–100" }]}
                            >
                                <InputNumber className="!w-full" min={0.0001} max={100} step={0.05} precision={4} />
                            </Form.Item>
                        </div>

                        <Flex align="center" justify="space-between" className="mb-3 mt-2" wrap gap={8}>
                            <div>
                                <Typography.Title level={5} className="!mb-0">
                                    模型独立倍率
                                </Typography.Title>
                                <Typography.Paragraph type="secondary" className="!mb-0">
                                    仅为需要覆盖默认倍率的模型添加规则；从已开放/可用模型中选择。
                                </Typography.Paragraph>
                            </div>
                        </Flex>

                        <Form.List name="overrides">
                            {(fields, { add, remove }) => (
                                <Space direction="vertical" className="w-full" size="middle">
                                    {fields.length > 0 ? (
                                        <div className="grid grid-cols-[minmax(0,1.6fr)_minmax(120px,0.6fr)_auto] gap-2 px-1 text-xs text-stone-500">
                                            <span>模型标识</span>
                                            <span>倍率</span>
                                            <span>操作</span>
                                        </div>
                                    ) : null}
                                    {fields.map((field, index) => (
                                        <div key={field.key} className="grid grid-cols-[minmax(0,1.6fr)_minmax(120px,0.6fr)_auto] items-start gap-2">
                                            <Form.Item
                                                {...field}
                                                name={[field.name, "modelKey"]}
                                                className="!mb-0"
                                                rules={[{ required: true, whitespace: true, message: "请选择模型" }]}
                                            >
                                                <Select
                                                    showSearch
                                                    allowClear
                                                    options={overrideSelectOptions}
                                                    placeholder="选择模型标识"
                                                    aria-label={`第 ${index + 1} 行模型标识`}
                                                    optionFilterProp="label"
                                                />
                                            </Form.Item>
                                            <Form.Item
                                                {...field}
                                                name={[field.name, "multiplier"]}
                                                className="!mb-0"
                                                rules={[
                                                    { required: true, message: "请填写倍率" },
                                                    { type: "number", min: 0.0001, max: 100, message: "0.0001–100" },
                                                ]}
                                            >
                                                <InputNumber className="!w-full" min={0.0001} max={100} step={0.05} precision={4} aria-label={`第 ${index + 1} 行倍率`} />
                                            </Form.Item>
                                            <Button danger type="text" icon={<DeleteOutlined />} aria-label={`删除第 ${index + 1} 条`} onClick={() => remove(field.name)} />
                                        </div>
                                    ))}
                                    <Button type="dashed" icon={<PlusOutlined />} onClick={() => add({ modelKey: "", multiplier: 1 })}>
                                        添加模型
                                    </Button>
                                </Space>
                            )}
                        </Form.List>
                    </Form>
                    {policy ? (
                        <Typography.Paragraph type="secondary" className="!mb-0 !mt-4 text-xs">
                            当前默认倍率基点：{policy.defaultMultiplierBasisPoints}
                        </Typography.Paragraph>
                    ) : null}
                </Card>
            </Flex>
        </main>
    );
}
