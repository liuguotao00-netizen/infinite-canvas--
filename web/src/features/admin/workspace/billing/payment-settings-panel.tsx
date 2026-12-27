import { Copy, RefreshCw, Save, Settings } from "lucide-react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { App, Alert, Button, Card, Col, Drawer, Flex, Form, Input, InputNumber, Row, Select, Space, Switch, Tag, Tooltip, Typography } from "antd";
import { useEffect, useState } from "react";

import { PaymentBrandIcon } from "@/features/admin/components/payment-brand-icons";
import {
    adminSettingsQueryKeys,
    fetchAdminPaymentProviders,
    fetchAdminPaymentSettings,
    saveAdminPaymentSettings,
    updateAdminPaymentProviderConfig,
    type AdminPaymentProviderView,
    type AdminPrivatePaymentSettings,
} from "@/features/admin";
import { isAbortError } from "@/shared/api/client";
import { useUserStore } from "@/shared/stores/use-user-store";

type FormValues = {
    enabled: boolean;
    closeAfterMinutes: number;
    values: Record<string, string | string[]>;
};

const DEFAULT_MIN_CLOSE_MINUTES = 5;
const DEFAULT_MAX_CLOSE_MINUTES = 1440;
const DEFAULT_CLOSE_MINUTES = 30;

function resolveExpiryBounds(provider: AdminPaymentProviderView | null) {
    const policy = provider?.expiryPolicy;
    const minMinutes =
        typeof policy?.minMinutes === "number" && Number.isFinite(policy.minMinutes) && policy.minMinutes > 0
            ? Math.floor(policy.minMinutes)
            : DEFAULT_MIN_CLOSE_MINUTES;
    const maxMinutes =
        typeof policy?.maxMinutes === "number" && Number.isFinite(policy.maxMinutes) && policy.maxMinutes >= minMinutes
            ? Math.floor(policy.maxMinutes)
            : Math.max(DEFAULT_MAX_CLOSE_MINUTES, minMinutes);
    const defaultMinutes =
        typeof policy?.defaultMinutes === "number" &&
        Number.isFinite(policy.defaultMinutes) &&
        policy.defaultMinutes >= minMinutes &&
        policy.defaultMinutes <= maxMinutes
            ? Math.floor(policy.defaultMinutes)
            : Math.min(Math.max(DEFAULT_CLOSE_MINUTES, minMinutes), maxMinutes);
    return { minMinutes, maxMinutes, defaultMinutes };
}

/** 将多选配置值（逗号分隔字符串或数组）统一解析为去重后的非空字符串数组。 */
function parseMultiselectValues(raw: unknown): string[] {
    const list = Array.isArray(raw)
        ? raw.map((item) => String(item ?? "").trim())
        : typeof raw === "string"
          ? raw.split(",").map((item) => item.trim())
          : [];
    return Array.from(new Set(list.filter(Boolean)));
}

/** 将多选组件选中的字符串数组或字符串规范为后端存储所需的逗号分隔字符串。 */
function serializeMultiselectValues(raw: unknown): string {
    return parseMultiselectValues(raw).join(",");
}

type SettlementForm = {
    defaultCurrency: string;
    usdCnyRate: string;
};

export function PaymentSettingsPanel() {
    const token = useUserStore((state) => state.user?.id ?? "");
    const { message } = App.useApp();
    const queryClient = useQueryClient();
    const [editing, setEditing] = useState<AdminPaymentProviderView | null>(null);
    const [form] = Form.useForm<FormValues>();
    const [settlementForm] = Form.useForm<SettlementForm>();

    const providersQuery = useQuery({
        queryKey: ["admin", "payment-providers", token],
        queryFn: ({ signal }) => fetchAdminPaymentProviders(signal),
        enabled: Boolean(token),
    });

    const paymentSettingsQuery = useQuery({
        queryKey: adminSettingsQueryKeys.payment(token),
        queryFn: ({ signal }) => fetchAdminPaymentSettings(signal),
        enabled: Boolean(token),
    });

    useEffect(() => {
        const payment = paymentSettingsQuery.data;
        if (!payment) return;
        settlementForm.setFieldsValue({
            defaultCurrency: payment.defaultCurrency || "CNY",
            usdCnyRate: payment.usdCnyRate || "",
        });
    }, [settlementForm, paymentSettingsQuery.data]);

    useEffect(() => {
        const error = providersQuery.error || paymentSettingsQuery.error;
        if (error && !isAbortError(error)) message.error(error instanceof Error ? error.message : "读取支付渠道失败");
    }, [message, providersQuery.error, paymentSettingsQuery.error]);

    const providers = providersQuery.data || [];
    const loading = providersQuery.isFetching || paymentSettingsQuery.isFetching;
    const load = async () => {
        await Promise.all([providersQuery.refetch(), paymentSettingsQuery.refetch()]);
    };

    const providerSaveMutation = useMutation({
        mutationFn: ({ providerId, body }: { providerId: string; body: { enabled: boolean; closeAfterMinutes: number; values: Record<string, string> } }) =>
            updateAdminPaymentProviderConfig(providerId, {
                enabled: !!body.enabled,
                closeAfterMinutes: Number(body.closeAfterMinutes) || DEFAULT_CLOSE_MINUTES,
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
        mutationFn: (next: AdminPrivatePaymentSettings) => saveAdminPaymentSettings(next),
        onSuccess: (saved) => {
            queryClient.setQueryData<AdminPrivatePaymentSettings>(adminSettingsQueryKeys.payment(token), saved);
            void queryClient.invalidateQueries({ queryKey: adminSettingsQueryKeys.payment(token) });
            settlementForm.setFieldsValue({
                defaultCurrency: saved.defaultCurrency || "CNY",
                usdCnyRate: saved.usdCnyRate || "",
            });
            message.success("已保存结算汇率");
        },
        onError: (error) => message.error(error instanceof Error ? error.message : "保存结算汇率失败"),
    });
    const savingSettlement = settlementMutation.isPending;

    const openEdit = (provider: AdminPaymentProviderView) => {
        setEditing(provider);
        const { defaultMinutes } = resolveExpiryBounds(provider);
        const values: Record<string, string> = {};
        for (const [key, val] of Object.entries(provider.values || {})) {
            values[key] = Array.isArray(val) ? serializeMultiselectValues(val) : val;
        }
        for (const field of provider.configFields || []) {
            if (field.secret) values[field.name] = "";
            else if (values[field.name] == null && field.default) values[field.name] = field.default;
            if (field.type === "multiselect") {
                values[field.name] = serializeMultiselectValues(values[field.name]);
            }
        }
        form.setFieldsValue({
            enabled: provider.enabled,
            closeAfterMinutes: provider.closeAfterMinutes || defaultMinutes,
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
        const { defaultMinutes } = resolveExpiryBounds(editing);
        const multiselectNames = new Set((editing.configFields || []).filter((f) => f.type === "multiselect").map((f) => f.name));
        const normalizedValues: Record<string, string> = {};
        for (const [key, val] of Object.entries(body.values || {})) {
            if (multiselectNames.has(key) || Array.isArray(val)) {
                normalizedValues[key] = serializeMultiselectValues(val);
            } else if (val != null) {
                normalizedValues[key] = String(val);
            }
        }
        providerSaveMutation.mutate({
            providerId: editing.id,
            body: {
                // 需重新配置的渠道恢复前禁止切换启用状态；保存配置本身即恢复动作，保持原有启用状态。
                enabled: editing.requiresReconfigure ? editing.enabled : !!body.enabled,
                closeAfterMinutes: Number(body.closeAfterMinutes) || defaultMinutes,
                values: normalizedValues,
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
        const currentPayment = paymentSettingsQuery.data;
        if (!token || !currentPayment) return;
        try {
            await settlementForm.validateFields();
        } catch {
            return;
        }
        const values = settlementForm.getFieldsValue(true) as SettlementForm;
        const payload: AdminPrivatePaymentSettings = {
            ...currentPayment,
            defaultCurrency: values.defaultCurrency || "CNY",
            usdCnyRate: (values.usdCnyRate || "").trim(),
        };
        settlementMutation.mutate(payload);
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
                    <Button icon={<RefreshCw size={14} />} loading={loading} onClick={() => void load()} aria-label="刷新" />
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
                                        <PaymentBrandIcon pluginId={provider.pluginId || provider.id} icon={provider.icon} />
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
                                        icon={<Settings size={14} />}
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
                                            <Button size="small" type="text" icon={<Copy size={14} />} onClick={() => void copy(provider.notifyUrl)} />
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
                size={520}
                onClose={() => setEditing(null)}
                destroyOnHidden
                extra={
                    <Button type="primary" icon={<Save size={14} />} loading={saving} onClick={() => void onSave()}>
                        保存新版本
                    </Button>
                }
            >
                {editing ? (() => {
                    const { minMinutes, maxMinutes } = resolveExpiryBounds(editing);
                    return (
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
                            extra={`允许范围 ${minMinutes}–${maxMinutes} 分钟`}
                        >
                            <InputNumber min={minMinutes} max={maxMinutes} style={{ width: "100%" }} />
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
                            if (field.type === "password") {
                                return (
                                    <Form.Item
                                        key={field.name}
                                        name={["values", field.name]}
                                        label={field.label}
                                        rules={rules}
                                        extra={secretHint || field.description}
                                    >
                                        <Input.Password
                                            placeholder={field.secret ? "••••••••" : undefined}
                                            autoComplete="new-password"
                                        />
                                    </Form.Item>
                                );
                            }
                            if (field.type === "multiselect") {
                                const currentValues = parseMultiselectValues(editing.values?.[field.name]);
                                const optionValues = Array.from(new Set([...(field.values || []), ...currentValues]));
                                return (
                                    <Form.Item
                                        key={field.name}
                                        name={["values", field.name]}
                                        label={field.label}
                                        rules={rules}
                                        extra={field.description}
                                        getValueProps={(value) => ({ value: parseMultiselectValues(value) })}
                                        getValueFromEvent={(next: string[]) => serializeMultiselectValues(next)}
                                    >
                                        <Select
                                            mode="multiple"
                                            allowClear={!field.required}
                                            options={optionValues.map((value) => ({ label: value, value }))}
                                            placeholder={`请选择${field.label}`}
                                        />
                                    </Form.Item>
                                );
                            }
                            if (field.type === "select" || (Array.isArray(field.values) && field.values.length > 0)) {
                                const currentValue = editing.values?.[field.name];
                                const optionValues = Array.from(
                                    new Set([...(field.values || []), ...(currentValue ? [currentValue] : [])]),
                                );
                                return (
                                    <Form.Item
                                        key={field.name}
                                        name={["values", field.name]}
                                        label={field.label}
                                        rules={rules}
                                        extra={field.description}
                                    >
                                        <Select
                                            allowClear={!field.required}
                                            options={optionValues.map((value) => ({ label: value, value }))}
                                            placeholder={`请选择${field.label}`}
                                        />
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
                    );
                })() : null}
            </Drawer>
        </Flex>
    );
}
