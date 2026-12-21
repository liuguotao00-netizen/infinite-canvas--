"use client";

import { CopyOutlined, ReloadOutlined, SaveOutlined, SettingOutlined } from "@ant-design/icons";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { App, Alert, Button, Card, Col, Drawer, Flex, Form, Input, InputNumber, Row, Space, Switch, Tag, Tooltip, Typography } from "antd";
import { useEffect, useState } from "react";

import { PaymentBrandIcon } from "@/features/admin/components/payment-brand-icons";
import {
    fetchAdminPaymentProviders,
    fetchAdminSettings,
    saveAdminPaymentSettings,
    updateAdminPaymentProviderConfig,
    type AdminPaymentProviderView,
    type AdminSettings,
} from "@/features/admin";
import { isAbortError } from "@/shared/api/client";
import { useUserStore } from "@/shared/stores/use-user-store";

type FormValues = {
    enabled: boolean;
    closeAfterMinutes: number;
    values: Record<string, string>;
};

type SettlementForm = {
    defaultCurrency: string;
    usdCnyRate: string;
};

export function PaymentSettingsPanel() {
    const token = useUserStore((state) => state.user?.id ?? "");
    const { message } = App.useApp();
    const queryClient = useQueryClient();
    const [editing, setEditing] = useState<AdminPaymentProviderView | null>(null);
    const [settingsSnapshot, setSettingsSnapshot] = useState<AdminSettings | null>(null);
    const [form] = Form.useForm<FormValues>();
    const [settlementForm] = Form.useForm<SettlementForm>();

    const providersQuery = useQuery({
        queryKey: ["admin", "payment-providers", token],
        queryFn: ({ signal }) => fetchAdminPaymentProviders(signal),
        enabled: Boolean(token),
        retry: false,
    });

    const settingsQuery = useQuery({
        queryKey: ["admin", "settings", token],
        queryFn: ({ signal }) => fetchAdminSettings(signal),
        enabled: Boolean(token),
        retry: false,
    });

    useEffect(() => {
        if (!providersQuery.data) return;
        setSettingsSnapshot(settingsQuery.data ?? null);
    }, [providersQuery.data, settingsQuery.data]);

    useEffect(() => {
        const settings = settingsQuery.data;
        if (!settings) return;
        setSettingsSnapshot(settings);
        settlementForm.setFieldsValue({
            defaultCurrency: settings.private?.payment?.defaultCurrency || "CNY",
            usdCnyRate: settings.private?.payment?.usdCnyRate || "",
        });
    }, [settlementForm, settingsQuery.data]);

    useEffect(() => {
        const error = providersQuery.error || settingsQuery.error;
        if (error && !isAbortError(error)) message.error(error instanceof Error ? error.message : "读取支付渠道失败");
    }, [message, providersQuery.error, settingsQuery.error]);

    const providers = providersQuery.data || [];
    const loading = providersQuery.isFetching || settingsQuery.isFetching;
    const load = async () => {
        await Promise.all([providersQuery.refetch(), settingsQuery.refetch()]);
    };

    const providerSaveMutation = useMutation({
        mutationFn: ({ providerId, body }: { providerId: string; body: FormValues }) =>
            updateAdminPaymentProviderConfig(providerId, {
                enabled: !!body.enabled,
                closeAfterMinutes: Number(body.closeAfterMinutes) || 30,
                values: body.values || {},
            }),
        onSuccess: (saved) => {
            message.success(`已保存 ${saved.name} 配置 v${saved.version}`);
            setEditing(null);
            void queryClient.invalidateQueries({ queryKey: ["admin", "payment-providers"] });
        },
        onError: (error) => message.error(error instanceof Error ? error.message : "保存失败"),
    });
    const saving = providerSaveMutation.isPending;

    const settlementMutation = useMutation({
        mutationFn: (next: AdminSettings) => saveAdminPaymentSettings(next),
        onSuccess: (saved) => {
            setSettingsSnapshot(saved);
            queryClient.setQueryData(["admin", "settings", token], saved);
            message.success("已保存结算汇率");
        },
        onError: (error) => message.error(error instanceof Error ? error.message : "保存结算汇率失败"),
    });
    const savingSettlement = settlementMutation.isPending;

    const openEdit = (provider: AdminPaymentProviderView) => {
        setEditing(provider);
        const values: Record<string, string> = { ...(provider.values || {}) };
        for (const field of provider.configFields || []) {
            if (field.secret) values[field.name] = "";
            else if (values[field.name] == null && field.default) values[field.name] = field.default;
        }
        form.setFieldsValue({
            enabled: provider.enabled,
            closeAfterMinutes: provider.closeAfterMinutes || 30,
            values,
        });
    };

    const onSave = async () => {
        if (!token || !editing) return;
        try {
            await form.validateFields();
        } catch {
            return;
        }
        const body = form.getFieldsValue(true) as FormValues;
        providerSaveMutation.mutate({
            providerId: editing.id,
            body: {
                ...body,
                // 需重新配置的渠道恢复前禁止切换启用状态；保存配置本身即恢复动作，保持原有启用状态。
                enabled: editing.requiresReconfigure ? editing.enabled : !!body.enabled,
            },
        });
    };

    const copy = async (value?: string) => {
        if (!value) return;
        try {
            await navigator.clipboard.writeText(value);
            message.success("已复制");
        } catch {
            message.error("复制失败");
        }
    };

    const onSaveSettlement = async () => {
        if (!token || !settingsSnapshot) return;
        try {
            await settlementForm.validateFields();
        } catch {
            return;
        }
        const values = settlementForm.getFieldsValue(true) as SettlementForm;
        const next: AdminSettings = {
            ...settingsSnapshot,
            private: {
                ...settingsSnapshot.private,
                payment: {
                    ...settingsSnapshot.private?.payment,
                    defaultCurrency: values.defaultCurrency || "CNY",
                    usdCnyRate: (values.usdCnyRate || "").trim(),
                },
            },
        };
        settlementMutation.mutate(next);
    };

    return (
        <Flex vertical gap={16}>
            <Flex justify="space-between" align="center" gap={12} wrap>
                <div>
                    <Typography.Title level={5} style={{ margin: 0 }}>
                        支付渠道
                    </Typography.Title>
                    <Typography.Text type="secondary">
                        启用支付宝/微信等渠道并保存密钥；每次保存生成不可变配置版本，订单钉住版本用于验签与查单。T+1 对账见「支付对账」。
                    </Typography.Text>
                </div>
                <Tooltip title="刷新">
                    <Button icon={<ReloadOutlined />} loading={loading} onClick={() => void load()} aria-label="刷新" />
                </Tooltip>
            </Flex>

            <Card variant="borderless" title="充值结算" size="small">
                <Form form={settlementForm} layout="inline" requiredMark={false}>
                    <Form.Item name="defaultCurrency" label="默认币种" rules={[{ required: true }]}>
                        <Input style={{ width: 100 }} placeholder="CNY" />
                    </Form.Item>
                    <Form.Item
                        name="usdCnyRate"
                        label="USD/CNY"
                        extra="跨币种商品换算用，如 7.25"
                    >
                        <Input style={{ width: 140 }} placeholder="7.25" />
                    </Form.Item>
                    <Form.Item>
                        <Button type="primary" loading={savingSettlement} onClick={() => void onSaveSettlement()}>
                            保存汇率
                        </Button>
                    </Form.Item>
                </Form>
            </Card>

            <Row gutter={[16, 16]}>
                {providers.map((provider) => {
                    const needsReconfigure = provider.requiresReconfigure === true;
                    return (
                        <Col key={provider.id} xs={24} md={12}>
                            <Card
                                loading={loading}
                                title={
                                    <Flex align="center" gap={10}>
                                        <PaymentBrandIcon icon={provider.icon} />
                                        <span>{provider.name}</span>
                                    </Flex>
                                }
                                extra={
                                    <Space>
                                        {needsReconfigure ? (
                                            <Tag color="warning">需重新配置</Tag>
                                        ) : (
                                            <Tag color={provider.enabled ? "success" : "default"}>{provider.enabled ? "已启用" : "未启用"}</Tag>
                                        )}
                                        <Tag>{provider.configured ? `v${provider.version}` : "未配置"}</Tag>
                                    </Space>
                                }
                                actions={[
                                    <Button
                                        key="edit"
                                        type={needsReconfigure ? "primary" : "link"}
                                        icon={<SettingOutlined />}
                                        onClick={() => openEdit(provider)}
                                    >
                                        {needsReconfigure ? "重新保存配置" : "配置"}
                                    </Button>,
                                ]}
                            >
                                <Flex vertical gap={8}>
                                    {needsReconfigure ? (
                                        <Alert
                                            type="warning"
                                            showIcon
                                            title="插件已升级，需要重新保存配置后启用"
                                            description="当前配置由旧版本插件保存，已禁止切换启用状态与直接下单；请重新保存配置以生成新版本。"
                                        />
                                    ) : null}
                                    <Typography.Text type="secondary">Provider：{provider.id}</Typography.Text>
                                    <Typography.Text type="secondary" style={{ fontFamily: "monospace", fontSize: 12 }}>
                                        插件：{provider.pluginId || "-"}
                                        {provider.configId ? ` · 配置 ${provider.configId}` : ""}
                                    </Typography.Text>
                                    <Typography.Text type="secondary">关单时限：{provider.closeAfterMinutes || 30} 分钟</Typography.Text>
                                    {provider.notifyUrl ? (
                                        <Flex gap={8} align="center">
                                            <Typography.Text style={{ fontSize: 12 }} ellipsis={{ tooltip: provider.notifyUrl }}>
                                                回调：{provider.notifyUrl}
                                            </Typography.Text>
                                            <Button size="small" type="text" icon={<CopyOutlined />} onClick={() => void copy(provider.notifyUrl)} />
                                        </Flex>
                                    ) : (
                                        <Typography.Text type="secondary">保存并启用后生成回调地址</Typography.Text>
                                    )}
                                </Flex>
                            </Card>
                        </Col>
                    );
                })}
            </Row>

            <Drawer
                title={editing ? `配置 ${editing.name}` : "配置"}
                open={!!editing}
                width={520}
                onClose={() => setEditing(null)}
                destroyOnHidden
                extra={
                    <Button type="primary" icon={<SaveOutlined />} loading={saving} onClick={() => void onSave()}>
                        保存新版本
                    </Button>
                }
            >
                {editing ? (
                    <Form form={form} layout="vertical" requiredMark={false}>
                        {editing.requiresReconfigure ? (
                            <Alert
                                type="warning"
                                showIcon
                                style={{ marginBottom: 16 }}
                                title="插件已升级，需要重新保存配置后启用"
                                description="保存新版本配置后将按当前插件版本生效，并恢复启用操作。"
                            />
                        ) : null}
                        <Form.Item
                            name="enabled"
                            label="启用渠道"
                            valuePropName="checked"
                            extra={editing.requiresReconfigure ? "重新保存配置前不可切换启用状态" : undefined}
                        >
                            <Switch disabled={editing.requiresReconfigure === true} />
                        </Form.Item>
                        <Form.Item
                            name="closeAfterMinutes"
                            label="未支付关单（分钟）"
                            rules={[{ required: true, message: "请填写关单时限" }]}
                            extra="允许范围 5–1440 分钟"
                        >
                            <InputNumber min={5} max={1440} style={{ width: "100%" }} />
                        </Form.Item>
                        {(editing.configFields || []).map((field) => {
                            const secretHint = field.secret && editing.secretConfigured?.[field.name] ? "已配置；留空则保留旧值" : undefined;
                            const rules = field.required && !field.secret ? [{ required: true, message: `请填写${field.label}` }] : undefined;
                            if (field.type === "bool") {
                                return (
                                    <Form.Item
                                        key={field.name}
                                        name={["values", field.name]}
                                        label={field.label}
                                        extra={field.description}
                                        getValueProps={(value) => ({ checked: value === "true" })}
                                        getValueFromEvent={(checked: boolean) => (checked ? "true" : "false")}
                                        valuePropName="checked"
                                    >
                                        <Switch />
                                    </Form.Item>
                                );
                            }
                            const InputComp = field.type === "textarea" ? Input.TextArea : Input;
                            return (
                                <Form.Item
                                    key={field.name}
                                    name={["values", field.name]}
                                    label={field.label}
                                    rules={rules}
                                    extra={secretHint || field.description}
                                >
                                    <InputComp
                                        rows={field.type === "textarea" ? 4 : undefined}
                                        placeholder={field.secret ? "••••••••" : undefined}
                                        autoComplete="off"
                                    />
                                </Form.Item>
                            );
                        })}
                    </Form>
                ) : null}
            </Drawer>
        </Flex>
    );
}
