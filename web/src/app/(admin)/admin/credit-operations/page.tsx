"use client";

import { ReloadOutlined } from "@ant-design/icons";
import { App, Button, Drawer, Flex, Form, Input, InputNumber, Modal, Select, Space, Table, Tooltip, Typography, theme } from "antd";
import { useCallback, useEffect, useState } from "react";

import { BillingAutoRefundToggle } from "@/components/admin/billing-auto-refund-toggle";
import { adminBillingStatusLabels } from "@/lib/credit-ledger";
import {
    billingOrderReservedMicro,
    billingOrderUserLabel,
    renderBillingOrderUsage,
    renderBillingReviewReason,
} from "@/lib/admin-billing-order";
import {
    adjustAdminUserPoolCredits,
    fetchAdminCreditPolicy,
    fetchAdminUsers,
    formatAdminCredits,
    microToCredits,
    saveAdminCreditPolicy,
    type AdminCreditPolicy,
    type AdminCreditPool,
    type AdminUser,
} from "@/services/api/admin";
import { fetchAdminBillingOrders, resolveAdminBillingOrder, resolveAdminBillingOrders, type AdminBillingOrder } from "@/services/api/wallet";
import { useUserStore } from "@/stores/use-user-store";

const SCALE = 1_000_000;

type PolicyForm = {
    signupBonus: number;
    checkinBonus: number;
    defaultMultiplier: number;
    overrides: { modelKey: string; multiplier: number }[];
};

type AdjustForm = { userId: string; pool: AdminCreditPool; amount: number; note: string };

const adjustPoolOptions: { label: string; value: AdminCreditPool }[] = [
    { label: "通用可用算力", value: "general" },
    { label: "仅限图片算力", value: "image" },
    { label: "仅限视频算力", value: "video" },
];

function adjustPoolLabel(pool?: AdminCreditPool) {
    return adjustPoolOptions.find((item) => item.value === pool)?.label || "通用可用算力";
}

type ResolveTarget = { ids: string[]; action: "settle" | "refund"; orders: AdminBillingOrder[] };

const statusOptions = [
    { label: "待核对队列", value: "review" },
    { label: "全部历史", value: "all" },
    { label: "费用待核对", value: "uncertain" },
    { label: "运行中", value: "running" },
    { label: "已预授权", value: "reserved" },
    { label: "已结算", value: "settled" },
    { label: "已退款", value: "refunded" },
];

const statusLabels = adminBillingStatusLabels;

export default function CreditOperationsPage() {
    const { message } = App.useApp();
    const { token: antToken } = theme.useToken();
    const token = useUserStore((state) => state.token);
    const [policyForm] = Form.useForm<PolicyForm>();
    const [adjustForm] = Form.useForm<AdjustForm>();
    const [noteForm] = Form.useForm<{ note: string }>();
    const [policy, setPolicy] = useState<AdminCreditPolicy | null>(null);
    const [operation, setOperation] = useState<"policy" | "adjustment" | null>(null);
    const [saving, setSaving] = useState(false);
    const [pendingPolicy, setPendingPolicy] = useState<PolicyForm | null>(null);
    const [pendingAdjust, setPendingAdjust] = useState<AdjustForm | null>(null);
    const [orders, setOrders] = useState<AdminBillingOrder[]>([]);
    const [total, setTotal] = useState(0);
    const [page, setPage] = useState(1);
    const [pageSize, setPageSize] = useState(20);
    const [status, setStatus] = useState("review");
    const [keyword, setKeyword] = useState("");
    const [loadingOrders, setLoadingOrders] = useState(false);
    const [selected, setSelected] = useState<string[]>([]);
    const [resolveTarget, setResolveTarget] = useState<ResolveTarget | null>(null);
    const [users, setUsers] = useState<AdminUser[]>([]);
    const [userKeyword, setUserKeyword] = useState("");

    const loadPolicy = useCallback(async () => {
        if (!token) return;
        const next = await fetchAdminCreditPolicy(token);
        setPolicy(next);
        policyForm.setFieldsValue(toForm(next));
    }, [policyForm, token]);

    const loadOrders = useCallback(async () => {
        if (!token) return;
        setLoadingOrders(true);
        try {
            const result = await fetchAdminBillingOrders(token, { status, keyword, page, pageSize });
            setOrders(result.orders || []);
            setTotal(result.total || 0);
            setSelected([]);
        } catch (error) {
            message.error(error instanceof Error ? error.message : "读取待核对计费失败");
        } finally {
            setLoadingOrders(false);
        }
    }, [keyword, message, page, pageSize, status, token]);

    useEffect(() => {
        void loadPolicy().catch((error) => message.error(error instanceof Error ? error.message : "读取算力策略失败"));
    }, [loadPolicy, message]);

    useEffect(() => {
        void loadOrders();
    }, [loadOrders]);

    useEffect(() => {
        if (operation !== "adjustment" || !token) return;
        const handle = window.setTimeout(() => {
            void fetchAdminUsers(token, { keyword: userKeyword, page: 1, pageSize: 20 })
                .then((result) => setUsers(result.items || []))
                .catch((error) => message.error(error instanceof Error ? error.message : "搜索用户失败"));
        }, 250);
        return () => window.clearTimeout(handle);
    }, [message, operation, token, userKeyword]);

    const persistPolicy = async (values: PolicyForm) => {
        if (!token) return;
        setSaving(true);
        try {
            const saved = await saveAdminCreditPolicy(token, policyPayload(values));
            setPolicy(saved);
            policyForm.setFieldsValue(toForm(saved));
            setPendingPolicy(null);
            setOperation(null);
            message.success("算力策略已保存；赠送额度只作用于后续注册和签到，不会追溯或收回历史算力");
        } catch (error) {
            message.error(error instanceof Error ? error.message : "保存算力策略失败");
        } finally {
            setSaving(false);
        }
    };

    const stopGifts = async () => {
        if (!token || !policy) return;
        setSaving(true);
        try {
            const saved = await saveAdminCreditPolicy(token, {
                ...policy,
                signupBonusMicrocredits: 0,
                checkinBonusMicrocredits: 0,
            });
            setPolicy(saved);
            policyForm.setFieldsValue(toForm(saved));
            message.success("已停止后续注册和签到赠送；不会收回已发放的历史算力");
        } catch (error) {
            message.error(error instanceof Error ? error.message : "停止注册和签到赠送失败");
        } finally {
            setSaving(false);
        }
    };

    const applyAdjust = async () => {
        if (!token || !pendingAdjust) return;
        setSaving(true);
        try {
            await adjustAdminUserPoolCredits(token, pendingAdjust.userId, {
                pool: pendingAdjust.pool || "general",
                deltaCredits: pendingAdjust.amount,
                amountMicrocredits: Math.round(pendingAdjust.amount * SCALE),
                note: pendingAdjust.note,
            });
            setPendingAdjust(null);
            setOperation(null);
            adjustForm.resetFields();
            message.success("用户算力已调整");
        } catch (error) {
            message.error(error instanceof Error ? error.message : "调整算力失败");
        } finally {
            setSaving(false);
        }
    };

    const confirmResolve = async () => {
        if (!token || !resolveTarget) return;
        const values = await noteForm.validateFields();
        setSaving(true);
        try {
            if (resolveTarget.ids.length === 1) {
                await resolveAdminBillingOrder(token, resolveTarget.ids[0], resolveTarget.action, values.note);
                message.success(resolveTarget.action === "settle" ? "计费订单已结算" : "预授权算力已退回");
            } else {
                const result = await resolveAdminBillingOrders(token, resolveTarget.ids, resolveTarget.action, values.note);
                const failed = result.failed || [];
                if (failed.length > 0) {
                    const detail = failed[0]?.message ? `：${failed[0].message}` : "";
                    if (result.resolvedCount > 0) message.warning(`已处理 ${result.resolvedCount} 条，仍有 ${failed.length} 条失败${detail}`);
                    else message.error(`所选 ${failed.length} 条订单均处理失败${detail}`);
                    setResolveTarget({ ...resolveTarget, ids: failed.map((item) => item.id) });
                    await loadOrders();
                    return;
                }
                message.success(resolveTarget.action === "settle" ? `已结算 ${result.resolvedCount} 条订单` : `已退回 ${result.resolvedCount} 条订单的预授权算力`);
            }
            setResolveTarget(null);
            noteForm.resetFields();
            await loadOrders();
        } catch (error) {
            message.error(error instanceof Error ? error.message : "处理计费订单失败");
        } finally {
            setSaving(false);
        }
    };

    const signupOn = (policy?.signupBonusMicrocredits || 0) > 0;
    const checkinOn = (policy?.checkinBonusMicrocredits || 0) > 0;
    const giftsOn = signupOn || checkinOn;
    const selectedOrders = orders.filter((order) => selected.includes(order.id) && canResolve(order));
    const hasFilters = Boolean(keyword) || status !== "review";

    return (
        <main className="p-3 md:p-6" style={{ display: "flex", flexDirection: "column", gap: 16 }}>
            <Flex justify="space-between" align="center" gap={12} wrap>
                <div>
                    <Typography.Title level={4} style={{ margin: 0 }}>算力运营</Typography.Title>
                    <Typography.Text type="secondary">异常计费核对、注册与签到赠送管理及人工调账</Typography.Text>
                </div>
                <Space wrap>
                    <BillingAutoRefundToggle />
                    <Button onClick={() => setOperation("policy")}>算力策略</Button>
                    <Button type="primary" onClick={() => setOperation("adjustment")}>人工调账</Button>
                </Space>
            </Flex>

            <section className="rounded border border-amber-500/40 bg-amber-500/10 p-3">
                <Flex justify="space-between" align="flex-start" gap={12} wrap>
                    <div className="min-w-0 flex-1">
                        <Typography.Text strong>注册与签到赠送</Typography.Text>
                        {policy ? (
                            <>
                                <Typography.Paragraph className="mb-0 mt-1" style={{ marginBottom: 0 }}>
                                    注册赠送 <Typography.Text strong>{formatAdminCredits((policy.signupBonusMicrocredits || 0) / SCALE)} 算力 / 新用户</Typography.Text>
                                    <Typography.Text type="secondary"> · </Typography.Text>
                                    每日签到 <Typography.Text strong>{formatAdminCredits((policy.checkinBonusMicrocredits || 0) / SCALE)} 算力 / 用户每日</Typography.Text>
                                </Typography.Paragraph>
                                <Typography.Paragraph type="secondary" className="mb-0 text-xs">
                                    {giftsOn
                                        ? "当前赠送会随新注册人数与签到天数持续累积；设为 0 可关闭对应赠送，只影响后续发放，不会收回历史算力。"
                                        : "当前注册与签到赠送均已关闭；设为 0 关闭对应赠送，只影响后续发放，不会收回历史算力。"}
                                </Typography.Paragraph>
                            </>
                        ) : null}
                    </div>
                    <Button danger disabled={!giftsOn} loading={saving} onClick={() => void stopGifts()}>
                        {giftsOn ? "停止注册和签到赠送" : "注册和签到赠送已停止"}
                    </Button>
                </Flex>
            </section>

            <Flex gap={8} wrap>
                <Input.Search
                    allowClear
                    placeholder="搜索用户、模型、场景或请求号"
                    style={{ width: 280 }}
                    onSearch={(value) => {
                        setKeyword(value);
                        setPage(1);
                    }}
                />
                <Select
                    style={{ width: 160 }}
                    value={status}
                    options={statusOptions}
                    onChange={(value) => {
                        setStatus(value);
                        setPage(1);
                    }}
                />
                <Tooltip title="刷新">
                    <Button icon={<ReloadOutlined />} loading={loadingOrders} onClick={() => void loadOrders()} aria-label="刷新" />
                </Tooltip>
            </Flex>

            {selectedOrders.length > 0 ? (
                <Flex
                    justify="space-between"
                    align="center"
                    gap={12}
                    wrap
                    className="sticky top-0 z-20 rounded px-3 py-2"
                    style={{ minHeight: 44, border: `1px solid ${antToken.colorBorderSecondary}`, background: antToken.colorBgElevated, boxShadow: antToken.boxShadowSecondary }}
                >
                    <Typography.Text strong>已选择 {selectedOrders.length} 项</Typography.Text>
                    <Space wrap>
                        <Button size="small" type="primary" onClick={() => openResolve(selectedOrders, "settle", setResolveTarget, noteForm)}>
                            批量确认结算
                        </Button>
                        <Button size="small" danger onClick={() => openResolve(selectedOrders, "refund", setResolveTarget, noteForm)}>
                            批量退回预授权
                        </Button>
                        <Button size="small" type="text" onClick={() => setSelected([])}>
                            取消选择
                        </Button>
                    </Space>
                </Flex>
            ) : null}

            <Table
                rowKey="id"
                size="small"
                loading={loadingOrders}
                dataSource={orders}
                scroll={{ x: 1480 }}
                locale={
                    !hasFilters && !loadingOrders && orders.length === 0
                        ? {
                              emptyText: (
                                  <Flex vertical gap={4} className="py-6">
                                      <Typography.Text strong>当前没有待核对订单</Typography.Text>
                                      <Typography.Text type="secondary">新的异常计费订单会自动出现在这里。</Typography.Text>
                                  </Flex>
                              ),
                          }
                        : undefined
                }
                rowSelection={{
                    selectedRowKeys: selected,
                    onChange: (keys) => setSelected(keys.map(String)),
                    getCheckboxProps: (order) => ({ disabled: !canResolve(order) }),
                }}
                pagination={{
                    current: page,
                    pageSize,
                    total,
                    showSizeChanger: true,
                    onChange: (nextPage, nextSize) => {
                        setPage(nextSize === pageSize ? nextPage : 1);
                        setPageSize(nextSize);
                    },
                }}
                columns={[
                    { title: "创建时间", dataIndex: "createdAt", width: 125 },
                    {
                        title: "用户",
                        width: 150,
                        render: (_, order) => (
                            <div>
                                <div>{billingOrderUserLabel(order) || "未知用户"}</div>
                                <Typography.Text type="secondary" className="text-xs">
                                    {order.userAccount ? `@${order.userAccount}` : order.userId}
                                </Typography.Text>
                            </div>
                        ),
                    },
                    {
                        title: "模型 / 场景",
                        width: 200,
                        render: (_, order) => (
                            <div>
                                <div>{order.model || order.modelKey}</div>
                                <Typography.Text type="secondary" className="text-xs">
                                    {order.scene || order.capability || "—"}
                                </Typography.Text>
                            </div>
                        ),
                    },
                    {
                        title: "预授权算力",
                        width: 110,
                        align: "right",
                        render: (_, order) => (
                            <span className="font-medium tabular-nums">{formatAdminCredits(microToCredits(billingOrderReservedMicro(order)))}</span>
                        ),
                    },
                    {
                        title: "实际结算 / 用量",
                        width: 200,
                        align: "right",
                        render: (_, order) => renderBillingOrderUsage(order),
                    },
                    { title: "状态", dataIndex: "status", width: 100, render: (value: string) => statusLabels[value] || value },
                    {
                        title: "上游请求",
                        dataIndex: "providerRequestId",
                        width: 160,
                        ellipsis: true,
                        render: (value: string) => value || "未获取",
                    },
                    {
                        title: "核对原因",
                        width: 200,
                        ellipsis: true,
                        render: (_, order) => renderBillingReviewReason(order),
                    },
                    {
                        title: "操作",
                        width: 180,
                        fixed: "right",
                        align: "center",
                        render: (_, row) =>
                            canResolve(row) ? (
                                <Space>
                                    <Button size="small" type="primary" onClick={() => openResolve([row], "settle", setResolveTarget, noteForm)}>确认结算</Button>
                                    <Button size="small" danger onClick={() => openResolve([row], "refund", setResolveTarget, noteForm)}>退回预授权</Button>
                                </Space>
                            ) : (
                                <Typography.Text type="secondary">处理完成</Typography.Text>
                            ),
                    },
                ]}
            />

            <Drawer
                title="算力策略"
                open={operation === "policy"}
                width={720}
                onClose={() => setOperation(null)}
                extra={<Button type="primary" loading={saving} onClick={() => policyForm.submit()}>保存策略</Button>}
            >
                <Typography.Paragraph type="secondary">
                    <Typography.Text strong>注册与签到赠送、算力计费倍率</Typography.Text>
                    <br />
                    赠送值只影响后续注册与签到发放，倍率只影响后续计费；不会调整或收回任何历史算力或订单。
                </Typography.Paragraph>
                <Form
                    form={policyForm}
                    layout="vertical"
                    initialValues={{ signupBonus: 0, checkinBonus: 0, defaultMultiplier: 1, overrides: [] }}
                    onFinish={(values) => {
                        if ((Number(values.signupBonus) || 0) > 0 || (Number(values.checkinBonus) || 0) > 0) {
                            setPendingPolicy(values);
                            return;
                        }
                        void persistPolicy(values);
                    }}
                >
                    <div className="grid grid-cols-1 gap-3 md:grid-cols-3">
                        <Form.Item name="signupBonus" label="注册赠送算力" rules={[{ required: true, type: "number", min: 0, max: 1_000_000 }]}>
                            <InputNumber className="w-full" min={0} max={1_000_000} precision={6} />
                        </Form.Item>
                        <Form.Item name="checkinBonus" label="每日签到算力" rules={[{ required: true, type: "number", min: 0, max: 100_000 }]}>
                            <InputNumber className="w-full" min={0} max={100_000} precision={6} />
                        </Form.Item>
                        <Form.Item name="defaultMultiplier" label="默认计费倍率" rules={[{ required: true, type: "number", min: 0.0001, max: 100 }]}>
                            <InputNumber className="w-full" min={0.0001} max={100} precision={4} />
                        </Form.Item>
                    </div>
                    <Form.List name="overrides">
                        {(fields, { add, remove }) => (
                            <div className="space-y-2">
                                <Flex justify="space-between" align="center">
                                    <Typography.Text strong>模型独立倍率</Typography.Text>
                                    <Button onClick={() => add({ modelKey: "", multiplier: 1 })}>添加模型</Button>
                                </Flex>
                                {fields.length > 0 ? (
                                    <div className="grid grid-cols-[minmax(0,1fr)_160px_72px] gap-2 text-xs text-neutral-500">
                                        <span>模型</span>
                                        <span>倍率</span>
                                        <span className="text-center">操作</span>
                                    </div>
                                ) : (
                                    <Typography.Text type="secondary">暂无模型独立倍率，所有模型使用默认倍率。</Typography.Text>
                                )}
                                {fields.map((field, index) => (
                                    <div key={field.key} className="grid grid-cols-[minmax(0,1fr)_160px_72px] items-start gap-2">
                                        <Form.Item name={[field.name, "modelKey"]} rules={[{ required: true, whitespace: true, message: "请填写模型" }]}>
                                            <Input aria-label={`第 ${index + 1} 行模型`} placeholder="model key" />
                                        </Form.Item>
                                        <Form.Item name={[field.name, "multiplier"]} rules={[{ required: true, type: "number", min: 0.0001, max: 100 }]}>
                                            <InputNumber className="w-full" min={0.0001} max={100} precision={4} />
                                        </Form.Item>
                                        <Button className="w-full" onClick={() => remove(field.name)}>删除</Button>
                                    </div>
                                ))}
                            </div>
                        )}
                    </Form.List>
                </Form>
            </Drawer>

            <Drawer
                title="人工调账"
                open={operation === "adjustment"}
                width={520}
                onClose={() => setOperation(null)}
                extra={<Button type="primary" onClick={() => adjustForm.submit()}>核对并继续</Button>}
            >
                <Form
                    form={adjustForm}
                    layout="vertical"
                    initialValues={{ pool: "general" }}
                    onFinish={(values) => {
                        if (!values.amount) {
                            message.error("算力变化不能为 0");
                            return;
                        }
                        setPendingAdjust({ ...values, pool: values.pool || "general", note: values.note.trim() });
                    }}
                >
                    <Form.Item name="userId" label="目标用户" rules={[{ required: true, message: "请选择用户" }]}>
                        <Select
                            showSearch
                            filterOption={false}
                            onSearch={setUserKeyword}
                            placeholder="搜索用户名"
                            options={users.map((user) => ({ value: user.id, label: user.username }))}
                        />
                    </Form.Item>
                    <Form.Item name="pool" label="算力池" rules={[{ required: true, message: "请选择算力池" }]}>
                        <Select options={adjustPoolOptions} />
                    </Form.Item>
                    <Form.Item name="amount" label="算力变化" extra="正数增加，负数扣减；扣减只能使用所选池的可用算力。" rules={[{ required: true, message: "请填写算力变化" }]}>
                        <InputNumber className="w-full" precision={6} />
                    </Form.Item>
                    <Form.Item name="note" label="调整原因" rules={[{ required: true, whitespace: true, message: "请填写处理依据" }]}>
                        <Input.TextArea rows={4} maxLength={500} showCount />
                    </Form.Item>
                </Form>
            </Drawer>

            <Modal
                title="确认注册与签到赠送额度"
                open={Boolean(pendingPolicy)}
                confirmLoading={saving}
                okText="确认并保存赠送策略"
                onCancel={() => setPendingPolicy(null)}
                onOk={() => pendingPolicy && void persistPolicy(pendingPolicy)}
            >
                {pendingPolicy ? (
                    <div className="space-y-2 text-sm">
                        <p>本次保存包含正数赠送，以下按 1000 个新注册账号与 1000 次签到展示对应发放量；实际发放会随注册和签到持续累积。</p>
                        <p>1000 个新账号：{formatAdminCredits((Number(pendingPolicy.signupBonus) || 0) * 1000)} 算力</p>
                        <p>1000 次签到：{formatAdminCredits((Number(pendingPolicy.checkinBonus) || 0) * 1000)} 算力</p>
                    </div>
                ) : null}
            </Modal>

            <Modal
                title={pendingAdjust && pendingAdjust.amount < 0 ? "确认扣减用户算力" : "确认增加用户算力"}
                open={Boolean(pendingAdjust)}
                confirmLoading={saving}
                okButtonProps={{ danger: Boolean(pendingAdjust && pendingAdjust.amount < 0) }}
                onCancel={() => setPendingAdjust(null)}
                onOk={() => void applyAdjust()}
            >
                {pendingAdjust ? (
                    <div className="space-y-1 text-sm">
                        <p>用户：{users.find((user) => user.id === pendingAdjust.userId)?.username || pendingAdjust.userId}</p>
                        <p>算力池：{adjustPoolLabel(pendingAdjust.pool)}</p>
                        <p>变化：{pendingAdjust.amount}</p>
                        <p>依据：{pendingAdjust.note}</p>
                    </div>
                ) : null}
            </Modal>

            <Modal
                title={resolveTitle(resolveTarget)}
                open={Boolean(resolveTarget)}
                okText={resolveTarget?.action === "refund" ? "退回预授权" : "确认结算"}
                confirmLoading={saving}
                okButtonProps={{ danger: resolveTarget?.action === "refund" }}
                onCancel={() => setResolveTarget(null)}
                onOk={() => void confirmResolve()}
            >
                <Typography.Paragraph>
                    {resolveTarget?.action === "settle"
                        ? "结算会依据订单计费方式确认实际费用；Token 订单可能退回差额，也可能补扣可用算力。"
                        : "退回操作只会释放尚未结算订单的预授权算力。"}
                </Typography.Paragraph>
                <Typography.Paragraph type="secondary">
                    订单数量 {resolveTarget?.ids.length || 0} 条 · 预授权总额 {formatAdminCredits(microToCredits(reservedTotal(resolveTarget)))} 算力
                </Typography.Paragraph>
                <Form form={noteForm} layout="vertical">
                    <Form.Item name="note" label="核对依据" rules={[{ required: true, whitespace: true, message: "请填写供应商账单、任务状态或处理依据" }]}>
                        <Input.TextArea rows={4} maxLength={500} showCount />
                    </Form.Item>
                </Form>
            </Modal>
        </main>
    );
}

function resolveTitle(target: ResolveTarget | null) {
    if (!target) return "";
    const batch = target.ids.length > 1;
    if (target.action === "refund") return batch ? "批量退回预授权算力" : "确认退回预授权算力";
    return batch ? "批量确认结算" : "确认结算计费订单";
}

function reservedTotal(target: ResolveTarget | null) {
    if (!target) return 0;
    const ids = new Set(target.ids);
    return target.orders.filter((order) => ids.has(order.id)).reduce((sum, order) => sum + (order.reservedAmountMicrocredits || 0), 0);
}

function canResolve(order: AdminBillingOrder) {
    return order.status === "uncertain" || order.status === "running" || order.status === "reserved";
}

function openResolve(
    rows: AdminBillingOrder[],
    action: "settle" | "refund",
    setTarget: (target: ResolveTarget) => void,
    noteForm: { resetFields: () => void },
) {
    if (rows.length === 0) return;
    noteForm.resetFields();
    setTarget({ ids: rows.map((row) => row.id), action, orders: rows });
}

function policyPayload(values: PolicyForm): AdminCreditPolicy {
    const modelMultiplierBasisPoints: Record<string, number> = {};
    for (const row of values.overrides || []) {
        const key = (row.modelKey || "").trim();
        if (!key) continue;
        modelMultiplierBasisPoints[key] = Math.round((Number(row.multiplier) || 1) * 10000);
    }
    return {
        defaultMultiplierBasisPoints: Math.round((Number(values.defaultMultiplier) || 1) * 10000),
        modelMultiplierBasisPoints,
        signupBonusMicrocredits: Math.round((Number(values.signupBonus) || 0) * SCALE),
        checkinBonusMicrocredits: Math.round((Number(values.checkinBonus) || 0) * SCALE),
    };
}

function toForm(policy: AdminCreditPolicy): PolicyForm {
    return {
        signupBonus: (policy.signupBonusMicrocredits || 0) / SCALE,
        checkinBonus: (policy.checkinBonusMicrocredits || 0) / SCALE,
        defaultMultiplier: (policy.defaultMultiplierBasisPoints || 10000) / 10000,
        overrides: Object.entries(policy.modelMultiplierBasisPoints || {}).map(([modelKey, bps]) => ({
            modelKey,
            multiplier: (bps || 10000) / 10000,
        })),
    };
}
