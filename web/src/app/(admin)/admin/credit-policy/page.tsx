"use client";

import { ReloadOutlined, SaveOutlined } from "@ant-design/icons";
import { App, Button, Card, Flex, Form, InputNumber, Space, Table, Typography } from "antd";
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

type ModelMultiplierRow = {
    modelKey: string;
    label: string;
    multiplier: number;
};

export default function AdminCreditPolicyPage() {
    const token = useUserStore((state) => state.token);
    const { message } = App.useApp();
    const [loading, setLoading] = useState(false);
    const [saving, setSaving] = useState(false);
    const [policy, setPolicy] = useState<AdminCreditPolicy | null>(null);
    const [rows, setRows] = useState<ModelMultiplierRow[]>([]);
    const [form] = Form.useForm<{
        defaultMultiplier: number;
        signupBonus: number;
        checkinBonus: number;
    }>();

    const load = async () => {
        if (!token) return;
        setLoading(true);
        try {
            const [saved, settings, catalog] = await Promise.all([
                fetchAdminCreditPolicy(token),
                fetchAdminSettings(token),
                fetchAdminOpenCatalog(token, { type: "models", page: 1, pageSize: 1000 }).catch(() => ({
                    items: [] as Array<{ key: string; label: string; enabled: boolean }>,
                    matchedKeys: [] as string[],
                })),
            ]);
            setPolicy(saved);
            form.setFieldsValue({
                defaultMultiplier: (saved.defaultMultiplierBasisPoints || BPS) / BPS,
                signupBonus: (saved.signupBonusMicrocredits || 0) / 1_000_000,
                checkinBonus: (saved.checkinBonusMicrocredits || 0) / 1_000_000,
            });

            const openKeys = new Set<string>();
            const labels = new Map<string, string>();
            for (const key of settings.public?.modelChannel?.availableModels || []) {
                const trimmed = key?.trim();
                if (!trimmed) continue;
                openKeys.add(trimmed);
                labels.set(trimmed, trimmed);
            }
            for (const item of catalog.items || []) {
                const key = item.key?.trim();
                if (!key || !item.enabled) continue;
                openKeys.add(key);
                labels.set(key, item.label?.trim() || key);
            }

            const overrides = saved.modelMultiplierBasisPoints || {};
            const nextRows = [...openKeys]
                .sort((a, b) => a.localeCompare(b))
                .map((modelKey) => ({
                    modelKey,
                    label: labels.get(modelKey) || modelKey,
                    multiplier: (overrides[modelKey] || BPS) / BPS,
                }));
            setRows(nextRows);
        } catch (error) {
            message.error(error instanceof Error ? error.message : "读取算力设置失败");
        } finally {
            setLoading(false);
        }
    };

    useEffect(() => {
        void load();
    }, [token]);

    const defaultMultiplier = Form.useWatch("defaultMultiplier", form) ?? 1;

    const columns = useMemo(
        () => [
            {
                title: "模型标识",
                dataIndex: "modelKey",
                render: (_: unknown, row: ModelMultiplierRow) => (
                    <div>
                        <div className="font-medium">{row.modelKey}</div>
                        {row.label && row.label !== row.modelKey ? (
                            <div className="text-xs text-stone-500">{row.label}</div>
                        ) : null}
                    </div>
                ),
            },
            {
                title: "独立倍率",
                dataIndex: "multiplier",
                width: 180,
                render: (_: unknown, row: ModelMultiplierRow, index: number) => (
                    <InputNumber
                        className="!w-full"
                        min={0.0001}
                        max={100}
                        step={0.05}
                        precision={4}
                        value={row.multiplier}
                        aria-label={`${row.modelKey} 倍率`}
                        onChange={(value) => {
                            const next = Number(value);
                            setRows((prev) =>
                                prev.map((item, i) => (i === index ? { ...item, multiplier: Number.isFinite(next) && next > 0 ? next : 1 } : item)),
                            );
                        }}
                    />
                ),
            },
        ],
        [],
    );

    const save = async () => {
        if (!token) return;
        const values = await form.validateFields();
        const defaultBps = Math.round((Number(values.defaultMultiplier) || 1) * BPS);
        const modelMultiplierBasisPoints: Record<string, number> = {};
        for (const row of rows) {
            const bps = Math.round((Number(row.multiplier) || 1) * BPS);
            // 与默认相同的不写入覆盖表，避免整表刷爆
            if (bps === defaultBps) continue;
            modelMultiplierBasisPoints[row.modelKey] = bps;
        }
        setSaving(true);
        try {
            const saved = await saveAdminCreditPolicy(token, {
                defaultMultiplierBasisPoints: defaultBps,
                modelMultiplierBasisPoints,
                signupBonusMicrocredits: Math.round((Number(values.signupBonus) || 0) * 1_000_000),
                checkinBonusMicrocredits: Math.round((Number(values.checkinBonus) || 0) * 1_000_000),
            });
            setPolicy(saved);
            message.success("算力设置已保存");
            await load();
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
                                注册/签到赠送与全局计费倍率；下方列出全部已开放模型，可直接改独立倍率。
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
                    <Form form={form} layout="vertical" initialValues={{ defaultMultiplier: 1, signupBonus: 0, checkinBonus: 0 }}>
                        <div className="grid gap-3 md:grid-cols-3">
                            <Form.Item name="signupBonus" label="注册赠送算力" rules={[{ required: true, type: "number", min: 0, max: 1_000_000 }]}>
                                <InputNumber className="!w-full" min={0} max={1_000_000} step={0.1} precision={6} />
                            </Form.Item>
                            <Form.Item name="checkinBonus" label="每日签到算力" rules={[{ required: true, type: "number", min: 0, max: 100_000 }]}>
                                <InputNumber className="!w-full" min={0} max={100_000} step={0.1} precision={6} />
                            </Form.Item>
                            <Form.Item name="defaultMultiplier" label="默认计费倍率" rules={[{ required: true, type: "number", min: 0.0001, max: 100 }]}>
                                <InputNumber className="!w-full" min={0.0001} max={100} step={0.05} precision={4} />
                            </Form.Item>
                        </div>
                    </Form>
                </Card>

                <Card
                    variant="borderless"
                    title="已开放模型倍率"
                    extra={
                        <Typography.Text type="secondary">
                            共 {rows.length} 个 · 等于默认倍率（{defaultMultiplier}）的不会单独落库
                        </Typography.Text>
                    }
                >
                    <Table<ModelMultiplierRow>
                        rowKey="modelKey"
                        loading={loading}
                        pagination={{ pageSize: 20, showSizeChanger: true }}
                        dataSource={rows}
                        columns={columns}
                        locale={{ emptyText: "暂无已开放模型。请先在「模型开放」启用模型。" }}
                    />
                    {policy ? (
                        <Typography.Paragraph type="secondary" className="!mb-0 !mt-4 text-xs">
                            当前默认倍率基点：{policy.defaultMultiplierBasisPoints} · 已覆盖{" "}
                            {Object.keys(policy.modelMultiplierBasisPoints || {}).length} 个模型
                        </Typography.Paragraph>
                    ) : null}
                </Card>
            </Flex>
        </main>
    );
}
