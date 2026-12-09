"use client";

import { DeleteOutlined, PlusOutlined, ReloadOutlined, SaveOutlined } from "@ant-design/icons";
import { App, Button, Card, Flex, Form, Input, InputNumber, Space, Typography } from "antd";
import { useEffect, useState } from "react";

import { fetchAdminCreditPolicy, saveAdminCreditPolicy, type AdminCreditPolicy } from "@/services/api/admin";
import { useUserStore } from "@/stores/use-user-store";

const BPS = 10000;

type PolicyOverrideForm = { modelKey: string; multiplier: number };

export default function AdminCreditPolicyPage() {
    const token = useUserStore((state) => state.token);
    const { message } = App.useApp();
    const [loading, setLoading] = useState(false);
    const [saving, setSaving] = useState(false);
    const [policy, setPolicy] = useState<AdminCreditPolicy | null>(null);
    const [form] = Form.useForm<{
        defaultMultiplier: number;
        signupBonus: number;
        checkinBonus: number;
        overrides: PolicyOverrideForm[];
    }>();

    const load = async () => {
        if (!token) return;
        setLoading(true);
        try {
            const saved = await fetchAdminCreditPolicy(token);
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

    const save = async () => {
        if (!token) return;
        const values = await form.validateFields();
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
                                全局与按模型倍率、注册/签到赠送。模型售价档在「模型管理」分支配置。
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

                <Card variant="borderless">
                    <Form form={form} layout="vertical" initialValues={{ defaultMultiplier: 1, signupBonus: 0, checkinBonus: 0, overrides: [] }}>
                        <Form.Item name="defaultMultiplier" label="默认倍率" extra="1 = 不额外加价；会与用户组倍率叠加。" rules={[{ required: true }]}>
                            <InputNumber min={0.01} step={0.1} className="!w-full" />
                        </Form.Item>
                        <Form.Item name="signupBonus" label="注册赠送（算力点）">
                            <InputNumber min={0} step={1} className="!w-full" />
                        </Form.Item>
                        <Form.Item name="checkinBonus" label="签到赠送（算力点）">
                            <InputNumber min={0} step={1} className="!w-full" />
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
                                                <InputNumber min={0.01} step={0.1} className="!w-full" />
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
                    {policy ? (
                        <Typography.Paragraph type="secondary" className="!mt-4 !mb-0 text-xs">
                            当前默认倍率基点：{policy.defaultMultiplierBasisPoints}
                        </Typography.Paragraph>
                    ) : null}
                </Card>
            </Flex>
        </main>
    );
}
