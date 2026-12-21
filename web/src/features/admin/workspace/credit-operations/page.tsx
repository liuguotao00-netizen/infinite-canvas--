"use client";

import { ApiError, queryErrorMessage } from "@/shared/api/client";

import { ReloadOutlined } from "@ant-design/icons";
import { App, Button, Drawer, Flex, Form, Input, InputNumber, Modal, Select, Space, Table, Tooltip, Typography, theme } from "antd";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useState } from "react";

import { BillingAutoRefundToggle } from "@/features/admin/components/admin/billing-auto-refund-toggle";

import {
    billingOrderReservedMicro,
    billingOrderUserLabel,
    renderBillingOrderUsage,
    renderBillingReviewReason,
} from "@/features/admin/lib/admin-billing-order";
import { adjustAdminUserPoolCredits, fetchAdminCreditPolicy, formatAdminCredits, microToCredits, saveAdminCreditPolicy, type AdminCreditPolicy } from "@/features/admin";
import {
    fetchAdminBillingOrders,
    reconcileAdminBillingOrder,
    refundAdminUncertainBillingOrder,
    restoreAdminRefundedBillingOrder,
    reviewAdminBillingOrders,
    settleAdminUncertainBillingOrder,
    type AdminBillingOrderReview,
} from "@/features/admin/services/finance";
import { useUserStore } from "@/shared/stores/use-user-store";
import { useCreditOperationsUsers } from "./use-credit-operations-users";


import { CreditPolicyForm } from "./credit-policy-form";
import { SCALE, adjustPoolLabel, adjustPoolOptions, allowedActions, canBatchAction, canReview, creditsToMicro, needsEvidence, openResolve, policyPayload, reservedTotal, resolveTitle, statusLabels, statusOptions, toForm, type AdjustForm, type EvidenceForm, type PolicyForm, type ResolveTarget } from "./credit-operations-helpers";

export default function CreditOperationsPage() {
    const { message } = App.useApp();
    const { token: antToken } = theme.useToken();
    const queryClient = useQueryClient();
    const token = useUserStore((state) => state.user?.id ?? "");
    const [policyForm] = Form.useForm<PolicyForm>();
    const [adjustForm] = Form.useForm<AdjustForm>();
    const [noteForm] = Form.useForm<EvidenceForm>();
    const [policy, setPolicy] = useState<AdminCreditPolicy | null>(null);
    const [operation, setOperation] = useState<"policy" | "adjustment" | null>(null);
    const [saving, setSaving] = useState(false);
    const [pendingPolicy, setPendingPolicy] = useState<PolicyForm | null>(null);
    const [pendingAdjust, setPendingAdjust] = useState<AdjustForm | null>(null);
    const [page, setPage] = useState(1);
    const [pageSize, setPageSize] = useState(20);
    const { users, setUserKeyword } = useCreditOperationsUsers({ token, active: operation === "adjustment" });
    const [status, setStatus] = useState("review");
    const [keyword, setKeyword] = useState("");
    const [selected, setSelected] = useState<string[]>([]);
    const [resolveTarget, setResolveTarget] = useState<ResolveTarget | null>(null);

    const policyQuery = useQuery({
        queryKey: ["admin", "credit-policy", token],
        queryFn: ({ signal }) => fetchAdminCreditPolicy(signal),
        enabled: Boolean(token),
        retry: false,
    });

    const ordersQuery = useQuery({
        queryKey: ["admin", "billing-orders", token, status, keyword, page, pageSize],
        queryFn: ({ signal }) => fetchAdminBillingOrders({ status, keyword, page, pageSize }, signal),
        enabled: Boolean(token),
        retry: false,
    });

    useEffect(() => {
        if (!policyQuery.data) return;
        setPolicy(policyQuery.data);
        policyForm.setFieldsValue(toForm(policyQuery.data));
    }, [policyForm, policyQuery.data]);

    useEffect(() => {
        const policyText = queryErrorMessage(policyQuery.error, "读取算力策略失败");
        if (policyText) message.error(policyText);
    }, [message, policyQuery.error, policyQuery.isError]);

    useEffect(() => {
        const ordersText = queryErrorMessage(ordersQuery.error, "读取待核对计费失败");
        if (ordersText) message.error(ordersText);
    }, [message, ordersQuery.error, ordersQuery.isError]);

    useEffect(() => {
        setSelected([]);
    }, [ordersQuery.data]);

    const orders = ordersQuery.data?.orders || [];
    const total = ordersQuery.data?.total || 0;
    const loadingOrders = ordersQuery.isFetching;
    const loadOrders = async () => {
        await Promise.all([
            ordersQuery.refetch(),
            queryClient.invalidateQueries({ queryKey: ["admin", "billing-orders"] }),
            queryClient.invalidateQueries({ queryKey: ["admin", "credit-logs"] }),
            queryClient.invalidateQueries({ queryKey: ["admin", "audit-events"] }),
            queryClient.invalidateQueries({ queryKey: ["admin", "api-log-detail"] }),
            queryClient.invalidateQueries({ queryKey: ["wallet"] }),
        ]);
    };


    const persistPolicy = async (values: PolicyForm) => {
        if (!token) return;
        setSaving(true);
        try {
            const saved = await saveAdminCreditPolicy( policyPayload(values));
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
            const saved = await saveAdminCreditPolicy( {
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
            await adjustAdminUserPoolCredits( pendingAdjust.userId, {
                pool: pendingAdjust.pool || "general",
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
            const orderById = new Map(resolveTarget.orders.map((order) => [order.id, order]));
            if (resolveTarget.ids.length === 1) {
                const order = orderById.get(resolveTarget.ids[0]);
                if (!order?.reviewVersion) throw new Error("缺少核对版本，请刷新后重试");
                const evidence = {
                    reviewVersion: order.reviewVersion,
                    note: values.note,
                    amountMicrocredits: creditsToMicro(values.amountCredits),
                    durationMs: values.durationMs,
                    inputTokens: values.inputTokens,
                    outputTokens: values.outputTokens,
                    cachedTokens: values.cachedTokens,
                    cacheWriteTokens: values.cacheWriteTokens,
                    providerRequestId: values.providerRequestId,
                };
                let result;
                if (resolveTarget.action === "reconcile") result = await reconcileAdminBillingOrder(order.id, { reviewVersion: order.reviewVersion, note: values.note });
                else if (resolveTarget.action === "settle") result = await settleAdminUncertainBillingOrder(order.id, evidence);
                else if (resolveTarget.action === "refund") result = await refundAdminUncertainBillingOrder(order.id, { reviewVersion: order.reviewVersion, note: values.note });
                else result = await restoreAdminRefundedBillingOrder(order.id, { ...evidence, action: resolveTarget.action === "restore_waive" ? "waive" : "charge" });
                if (result.stillRunning || result.outcome === "processing") message.info(result.msg || "任务仍在执行，已记录核查，未改账");
                else message.success(result.msg || "计费订单已处理");
            } else {
                if (resolveTarget.action === "restore_charge" || resolveTarget.action === "restore_waive") throw new Error("补扣或免除只能逐单处理");
                if (resolveTarget.ids.length > 100) throw new Error("单次最多处理 100 条计费订单");
                const result = await reviewAdminBillingOrders(
                    resolveTarget.ids.map((id) => {
                        const order = orderById.get(id);
                        return {
                            id,
                            action: resolveTarget.action as "reconcile" | "settle" | "refund",
                            reviewVersion: order?.reviewVersion || "",
                            note: values.note,
                            amountMicrocredits: creditsToMicro(values.amountCredits),
                            durationMs: values.durationMs,
                            inputTokens: values.inputTokens,
                            outputTokens: values.outputTokens,
                            cachedTokens: values.cachedTokens,
                            cacheWriteTokens: values.cacheWriteTokens,
                            providerRequestId: values.providerRequestId,
                        };
                    }),
                    values.note,
                );
                const failed = (result.items || []).filter((item) => item.outcome === "failed");
                const processing = result.processingCount || 0;
                if (failed.length > 0 || processing > 0) {
                    const detail = failed[0]?.msg ? `：${failed[0].msg}` : "";
                    message.warning(`成功 ${result.succeededCount} 条，核查中 ${processing} 条，失败 ${failed.length} 条${detail}`);
                    if (failed.length > 0) {
                        setResolveTarget({ ...resolveTarget, ids: failed.map((item) => item.id) });
                        await loadOrders();
                        return;
                    }
                } else {
                    message.success(`已处理 ${result.succeededCount} 条订单`);
                }
            }
            setResolveTarget(null);
            noteForm.resetFields();
            await loadOrders();
        } catch (error) {
            if (error instanceof ApiError && error.reason === "conflict") {
                message.error("账单状态或核对版本已变化，已刷新列表");
                await loadOrders();
            } else {
                message.error(error instanceof Error ? error.message : "处理计费订单失败");
            }
        } finally {
            setSaving(false);
        }
    };

    const signupOn = (policy?.signupBonusMicrocredits || 0) > 0;
    const checkinOn = (policy?.checkinBonusMicrocredits || 0) > 0;
    const giftsOn = signupOn || checkinOn;
    const selectedOrders = (orders as AdminBillingOrderReview[]).filter((order) => selected.includes(order.id) && canReview(order));
    const selectedFor = (action: ResolveTarget["action"]) => selectedOrders.filter((order) => canBatchAction(order, action));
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
                        <Button size="small" onClick={() => openResolve(selectedFor("reconcile"), "reconcile", setResolveTarget, noteForm)} disabled={selectedFor("reconcile").length === 0}>
                            批量核查
                        </Button>
                        <Button size="small" type="primary" onClick={() => openResolve(selectedFor("settle"), "settle", setResolveTarget, noteForm)} disabled={selectedFor("settle").length === 0}>
                            批量确认结算
                        </Button>
                        <Button size="small" danger onClick={() => openResolve(selectedFor("refund"), "refund", setResolveTarget, noteForm)} disabled={selectedFor("refund").length === 0}>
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
                    getCheckboxProps: (order) => ({ disabled: !canReview(order as AdminBillingOrderReview) }),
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
                        title: "任务",
                        width: 110,
                        render: (_, order) => (order as AdminBillingOrderReview).taskStatus || "—",
                    },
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
                        render: (_, row) => {
                            const order = row as AdminBillingOrderReview;
                            const actions = allowedActions(order);
                            if (actions.length === 0) {
                                return <Typography.Text type="secondary">{order.blockedReason || "处理完成"}</Typography.Text>;
                            }
                            return (
                                <Space wrap>
                                    {actions.includes("reconcile") ? <Button size="small" onClick={() => openResolve([order], "reconcile", setResolveTarget, noteForm)}>核查</Button> : null}
                                    {actions.includes("settle") ? <Button size="small" type="primary" onClick={() => openResolve([order], "settle", setResolveTarget, noteForm)}>确认结算</Button> : null}
                                    {actions.includes("refund") ? <Button size="small" danger onClick={() => openResolve([order], "refund", setResolveTarget, noteForm)}>退回预授权</Button> : null}
                                    {actions.includes("restore_charge") ? <Button size="small" type="primary" onClick={() => openResolve([order], "restore_charge", setResolveTarget, noteForm)}>补扣</Button> : null}
                                    {actions.includes("restore_waive") ? <Button size="small" onClick={() => openResolve([order], "restore_waive", setResolveTarget, noteForm)}>免除</Button> : null}
                                </Space>
                            );
                        },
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
                <CreditPolicyForm form={policyForm} onSubmit={(values) => { if ((Number(values.signupBonus) || 0) > 0 || (Number(values.checkinBonus) || 0) > 0) { setPendingPolicy(values); return; } void persistPolicy(values); }} />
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
                okText={resolveTarget?.action === "refund" ? "退回预授权" : resolveTarget?.action === "reconcile" ? "开始核查" : resolveTarget?.action === "restore_waive" ? "确认免除" : resolveTarget?.action === "restore_charge" ? "确认补扣" : "确认结算"}
                confirmLoading={saving}
                okButtonProps={{ danger: resolveTarget?.action === "refund" || resolveTarget?.action === "restore_charge" }}
                onCancel={() => setResolveTarget(null)}
                onOk={() => void confirmResolve()}
            >
                <Typography.Paragraph>
                    {resolveTarget?.action === "settle"
                        ? "结算会依据订单计费方式确认实际费用；已有可信证据由服务端核定，缺少用量时按计费方式补录。"
                        : resolveTarget?.action === "reconcile"
                          ? "核查只根据任务状态与已落库证据收敛账单。任务仍在执行时不会结算或退款。"
                          : resolveTarget?.action === "restore_charge"
                            ? "补扣会从可用算力再次扣除核定金额，必须单独确认。"
                            : resolveTarget?.action === "restore_waive"
                              ? "免除后账单保持已退款，不会补扣。"
                              : "退回操作只会释放待核对订单的预授权算力。"}
                </Typography.Paragraph>
                <Typography.Paragraph type="secondary">
                    订单数量 {resolveTarget?.ids.length || 0} 条 · 预授权总额 {formatAdminCredits(microToCredits(reservedTotal(resolveTarget)))} 算力
                </Typography.Paragraph>
                {resolveTarget?.orders[0]?.blockedReason ? <Typography.Paragraph type="warning">{resolveTarget.orders[0].blockedReason}</Typography.Paragraph> : null}
                <Form form={noteForm} layout="vertical">
                    <Form.Item name="note" label="核对依据" rules={[{ required: true, whitespace: true, message: "请填写供应商账单、任务状态或处理依据" }]}>
                        <Input.TextArea rows={4} maxLength={500} showCount />
                    </Form.Item>
                    {resolveTarget && resolveTarget.ids.length === 1 && needsEvidence(resolveTarget.orders[0], resolveTarget.action) ? (
                        <>
                            {resolveTarget.orders[0].billingUnit === "durationMs" ? (
                                <Form.Item name="durationMs" label="实测时长（毫秒）" rules={[{ required: true, message: "请填写实测时长" }]}>
                                    <InputNumber className="w-full" min={1} precision={0} />
                                </Form.Item>
                            ) : null}
                            {resolveTarget.orders[0].billingUnit === "token" ? (
                                <>
                                    <Form.Item name="inputTokens" label="输入 Token" rules={[{ required: true, message: "请填写输入 Token" }]}>
                                        <InputNumber className="w-full" min={0} precision={0} />
                                    </Form.Item>
                                    <Form.Item name="outputTokens" label="输出 Token" rules={[{ required: true, message: "请填写输出 Token" }]}>
                                        <InputNumber className="w-full" min={0} precision={0} />
                                    </Form.Item>
                                    <Form.Item name="cachedTokens" label="缓存读取 Token">
                                        <InputNumber className="w-full" min={0} precision={0} />
                                    </Form.Item>
                                    <Form.Item name="cacheWriteTokens" label="缓存写入 Token">
                                        <InputNumber className="w-full" min={0} precision={0} />
                                    </Form.Item>
                                </>
                            ) : null}
                            {resolveTarget.orders[0].billingUnit !== "durationMs" && resolveTarget.orders[0].billingUnit !== "token" ? (
                                <Form.Item name="amountCredits" label="核定金额（算力）" rules={[{ required: true, message: "请填写核定金额" }]}>
                                    <InputNumber className="w-full" min={0} precision={6} />
                                </Form.Item>
                            ) : null}
                            <Form.Item name="providerRequestId" label="供应商请求号">
                                <Input maxLength={190} />
                            </Form.Item>
                        </>
                    ) : null}
                </Form>
            </Modal>
        </main>
    );
}

