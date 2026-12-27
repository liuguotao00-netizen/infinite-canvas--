import { RefreshCw } from "lucide-react";
import { App, Button, Flex, Form, Input, Select, Space, Tooltip, Typography } from "antd";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useCallback, useEffect, useRef, useState } from "react";

import { BillingAutoRefundToggle } from "@/features/admin/components/admin/billing-auto-refund-toggle";
import {
    adjustAdminUserPoolCredits,
    fetchAdminCreditPolicy,
    formatAdminCredits,
    saveAdminCreditPolicy,
    type AdminCreditPolicy,
} from "@/features/admin";
import {
    fetchAdminBillingOrders,
    reconcileAdminBillingOrder,
    refundAdminUncertainBillingOrder,
    restoreAdminRefundedBillingOrder,
    reviewAdminBillingOrders,
    settleAdminUncertainBillingOrder,
    type AdminBillingOrderReview,
    type AdminBillingReviewAction,
} from "@/features/admin/services/finance";
import { ApiError, queryErrorMessage } from "@/shared/api/client";
import { refreshCurrentUser } from "@/shared/auth/auth-session";
import { useUserStore } from "@/shared/stores/use-user-store";

import { BillingResolveModal } from "./billing-resolve-modal";
import { BillingReviewTable } from "./billing-review-table";
import { CreditPolicyDrawer } from "./credit-policy-drawer";
import {
    SCALE,
    creditsToMicro,
    openResolve,
    policyPayload,
    statusOptions,
    toForm,
    type AdjustForm,
    type EvidenceForm,
    type PolicyForm,
    type ResolveTarget,
} from "./credit-operations-helpers";
import { ManualAdjustDrawer } from "./manual-adjust-drawer";
import { useCreditOperationsUsers } from "./use-credit-operations-users";

export default function CreditOperationsPage() {
    const { message } = App.useApp();
    const queryClient = useQueryClient();
    const token = useUserStore((state) => state.user?.id ?? "");
    const [policyForm] = Form.useForm<PolicyForm>();
    const [adjustForm] = Form.useForm<AdjustForm>();
    const [noteForm] = Form.useForm<EvidenceForm>();
    const [operation, setOperation] = useState<"policy" | "adjustment" | null>(null);
    const [pendingPolicy, setPendingPolicy] = useState<PolicyForm | null>(null);
    const [pendingAdjust, setPendingAdjust] = useState<AdjustForm | null>(null);
    const [page, setPage] = useState(1);
    const [pageSize, setPageSize] = useState(20);
    const { users, setUserKeyword } = useCreditOperationsUsers({ token, active: operation === "adjustment" });
    const [status, setStatus] = useState("review");
    const [keyword, setKeyword] = useState("");
    const [selected, setSelected] = useState<string[]>([]);
    const [resolveTarget, setResolveTarget] = useState<ResolveTarget | null>(null);
    // 同步防双击锁：在 React 提交 pending 状态之前阻断同一资金操作的连点重入。
    const inFlightRef = useRef(false);

    const policyQuery = useQuery({
        queryKey: ["admin", "credit-policy", token],
        queryFn: ({ signal }) => fetchAdminCreditPolicy(signal),
        enabled: Boolean(token),
    });

    const ordersQuery = useQuery({
        queryKey: ["admin", "billing-orders", token, status, keyword, page, pageSize],
        queryFn: ({ signal }) => fetchAdminBillingOrders({ status, keyword, page, pageSize }, signal),
        enabled: Boolean(token),
    });

    const policy = policyQuery.data ?? null;

    useEffect(() => {
        if (!policy) return;
        policyForm.setFieldsValue(toForm(policy));
    }, [policy, policyForm]);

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

    const invalidateBillingRelated = useCallback(async () => {
        await Promise.all([
            queryClient.invalidateQueries({ queryKey: ["admin", "billing-orders"] }),
            queryClient.invalidateQueries({ queryKey: ["admin", "credit-logs"] }),
            queryClient.invalidateQueries({ queryKey: ["admin", "audit-events"] }),
            queryClient.invalidateQueries({ queryKey: ["admin", "api-log-detail"] }),
            queryClient.invalidateQueries({ queryKey: ["admin", "users"] }),
            refreshCurrentUser().catch(() => undefined),
        ]);
    }, [queryClient]);

    const policyMutation = useMutation({
        mutationFn: (payload: AdminCreditPolicy) => saveAdminCreditPolicy(payload),
        onSuccess: async (saved) => {
            queryClient.setQueryData(["admin", "credit-policy", token], saved);
            policyForm.setFieldsValue(toForm(saved));
            await Promise.all([
                queryClient.invalidateQueries({ queryKey: ["admin", "credit-policy"] }),
                queryClient.invalidateQueries({ queryKey: ["admin", "audit-events"] }),
            ]);
        },
    });

    const adjustMutation = useMutation({
        mutationFn: (values: AdjustForm) =>
            adjustAdminUserPoolCredits(values.userId, {
                pool: values.pool || "general",
                amountMicrocredits: Math.round(values.amount * SCALE),
                note: values.note,
            }),
        onSuccess: async () => {
            await Promise.all([
                queryClient.invalidateQueries({ queryKey: ["admin", "users"] }),
                queryClient.invalidateQueries({ queryKey: ["admin", "credit-logs"] }),
                queryClient.invalidateQueries({ queryKey: ["admin", "audit-events"] }),
                queryClient.invalidateQueries({ queryKey: ["admin", "billing-orders"] }),
                refreshCurrentUser().catch(() => undefined),
            ]);
        },
    });

    const resolveMutation = useMutation({
        mutationFn: async ({ target, values }: { target: ResolveTarget; values: EvidenceForm }) => {
            const orderById = new Map(target.orders.map((order) => [order.id, order]));
            if (target.ids.length === 1) {
                const order = orderById.get(target.ids[0]);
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
                if (target.action === "reconcile") {
                    return { mode: "single" as const, result: await reconcileAdminBillingOrder(order.id, { reviewVersion: order.reviewVersion, note: values.note }) };
                }
                if (target.action === "settle") {
                    return { mode: "single" as const, result: await settleAdminUncertainBillingOrder(order.id, evidence) };
                }
                if (target.action === "refund") {
                    return { mode: "single" as const, result: await refundAdminUncertainBillingOrder(order.id, { reviewVersion: order.reviewVersion, note: values.note }) };
                }
                return {
                    mode: "single" as const,
                    result: await restoreAdminRefundedBillingOrder(order.id, { ...evidence, action: target.action === "restore_waive" ? "waive" : "charge" }),
                };
            }
            if (target.action === "restore_charge" || target.action === "restore_waive") throw new Error("补扣或免除只能逐单处理");
            if (target.ids.length > 100) throw new Error("单次最多处理 100 条计费订单");
            const batchResult = await reviewAdminBillingOrders(
                target.ids.map((id) => {
                    const order = orderById.get(id);
                    return {
                        id,
                        action: target.action as "reconcile" | "settle" | "refund",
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
            return { mode: "batch" as const, result: batchResult };
        },
    });

    const persistPolicy = async (values: PolicyForm) => {
        if (!token || inFlightRef.current) return;
        inFlightRef.current = true;
        try {
            await policyMutation.mutateAsync(policyPayload(values));
            setPendingPolicy(null);
            setOperation(null);
            message.success("算力策略已保存；赠送额度只作用于后续注册和签到，不会追溯或收回历史算力");
        } catch (error) {
            message.error(error instanceof Error ? error.message : "保存算力策略失败");
        } finally {
            inFlightRef.current = false;
        }
    };

    const stopGifts = async () => {
        if (!token || !policy || inFlightRef.current) return;
        inFlightRef.current = true;
        try {
            await policyMutation.mutateAsync({
                ...policy,
                signupBonusMicrocredits: 0,
                checkinBonusMicrocredits: 0,
            });
            message.success("已停止后续注册和签到赠送；不会收回已发放的历史算力");
        } catch (error) {
            message.error(error instanceof Error ? error.message : "停止注册和签到赠送失败");
        } finally {
            inFlightRef.current = false;
        }
    };

    const applyAdjust = async () => {
        if (!token || !pendingAdjust || inFlightRef.current) return;
        inFlightRef.current = true;
        try {
            await adjustMutation.mutateAsync(pendingAdjust);
            setPendingAdjust(null);
            setOperation(null);
            adjustForm.resetFields();
            message.success("用户算力已调整");
        } catch (error) {
            message.error(error instanceof Error ? error.message : "调整算力失败");
        } finally {
            inFlightRef.current = false;
        }
    };

    const confirmResolve = async () => {
        if (!token || !resolveTarget || inFlightRef.current) return;
        let values: EvidenceForm;
        try {
            values = await noteForm.validateFields();
        } catch {
            return;
        }
        inFlightRef.current = true;
        try {
            const response = await resolveMutation.mutateAsync({ target: resolveTarget, values });
            if (response.mode === "single") {
                if (response.result.stillRunning || response.result.outcome === "processing") {
                    message.info(response.result.msg || "任务仍在执行，已记录核查，未改账");
                } else {
                    message.success(response.result.msg || "计费订单已处理");
                }
            } else {
                const failed = (response.result.items || []).filter((item) => item.outcome === "failed");
                const processing = response.result.processingCount || 0;
                if (failed.length > 0 || processing > 0) {
                    const detail = failed[0]?.msg ? `：${failed[0].msg}` : "";
                    message.warning(`成功 ${response.result.succeededCount} 条，核查中 ${processing} 条，失败 ${failed.length} 条${detail}`);
                    if (failed.length > 0) {
                        setResolveTarget({ ...resolveTarget, ids: failed.map((item) => item.id) });
                        await invalidateBillingRelated();
                        return;
                    }
                } else {
                    message.success(`已处理 ${response.result.succeededCount} 条订单`);
                }
            }
            setResolveTarget(null);
            noteForm.resetFields();
            await invalidateBillingRelated();
        } catch (error) {
            if (error instanceof ApiError && error.reason === "conflict") {
                message.error("账单状态或核对版本已变化，已刷新列表");
                await invalidateBillingRelated();
            } else {
                message.error(error instanceof Error ? error.message : "处理计费订单失败");
            }
        } finally {
            inFlightRef.current = false;
        }
    };

    const handleOpenResolve = useCallback(
        (rows: AdminBillingOrderReview[], action: AdminBillingReviewAction) => {
            openResolve(rows, action, setResolveTarget, noteForm);
        },
        [noteForm],
    );

    const handlePageChange = useCallback(
        (nextPage: number, nextSize: number) => {
            setPage(nextSize === pageSize ? nextPage : 1);
            setPageSize(nextSize);
        },
        [pageSize],
    );

    const orders = (ordersQuery.data?.orders || []) as AdminBillingOrderReview[];
    const total = ordersQuery.data?.total || 0;
    const loadingOrders = ordersQuery.isFetching;
    const signupOn = (policy?.signupBonusMicrocredits || 0) > 0;
    const checkinOn = (policy?.checkinBonusMicrocredits || 0) > 0;
    const giftsOn = signupOn || checkinOn;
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
                    <Button danger disabled={!giftsOn || policyMutation.isPending} loading={policyMutation.isPending} onClick={() => void stopGifts()}>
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
                    <Button icon={<RefreshCw size={14} />} loading={loadingOrders} onClick={() => void ordersQuery.refetch()} aria-label="刷新" />
                </Tooltip>
            </Flex>

            <BillingReviewTable
                orders={orders}
                total={total}
                page={page}
                pageSize={pageSize}
                loading={loadingOrders}
                hasFilters={hasFilters}
                selected={selected}
                onSelectChange={setSelected}
                onPageChange={handlePageChange}
                onOpenResolve={handleOpenResolve}
            />

            <CreditPolicyDrawer
                open={operation === "policy"}
                form={policyForm}
                saving={policyMutation.isPending}
                pendingPolicy={pendingPolicy}
                onClose={() => setOperation(null)}
                onRequestConfirm={setPendingPolicy}
                onCancelConfirm={() => setPendingPolicy(null)}
                onSubmitPolicy={(values) => void persistPolicy(values)}
            />

            <ManualAdjustDrawer
                open={operation === "adjustment"}
                form={adjustForm}
                saving={adjustMutation.isPending}
                users={users}
                onSearchUsers={setUserKeyword}
                pendingAdjust={pendingAdjust}
                onClose={() => setOperation(null)}
                onRequestConfirm={setPendingAdjust}
                onCancelConfirm={() => setPendingAdjust(null)}
                onConfirmAdjust={() => void applyAdjust()}
            />

            <BillingResolveModal
                target={resolveTarget}
                form={noteForm}
                saving={resolveMutation.isPending}
                onCancel={() => setResolveTarget(null)}
                onConfirm={() => void confirmResolve()}
            />
        </main>
    );
}
