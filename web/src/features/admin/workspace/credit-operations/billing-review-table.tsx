import { Button, Flex, Space, Table, Typography, theme, type TableColumnsType } from "antd";
import { useMemo } from "react";

import {
    billingOrderReservedMicro,
    billingOrderUserLabel,
    renderBillingOrderUsage,
    renderBillingReviewReason,
} from "@/features/admin/lib/admin-billing-order";
import { formatAdminCredits, microToCredits } from "@/features/admin";
import type { AdminBillingOrderReview, AdminBillingReviewAction } from "@/features/admin/services/finance";

import { allowedActions, canBatchAction, canReview, statusLabels } from "./credit-operations-helpers";

type BillingReviewTableProps = {
    orders: AdminBillingOrderReview[];
    total: number;
    page: number;
    pageSize: number;
    loading: boolean;
    hasFilters: boolean;
    selected: string[];
    onSelectChange: (ids: string[]) => void;
    onPageChange: (nextPage: number, nextSize: number) => void;
    onOpenResolve: (rows: AdminBillingOrderReview[], action: AdminBillingReviewAction) => void;
};

/** 异常计费订单核对表格与批量操作条；columns 通过 useMemo 保持引用稳定。 */
export function BillingReviewTable({
    orders,
    total,
    page,
    pageSize,
    loading,
    hasFilters,
    selected,
    onSelectChange,
    onPageChange,
    onOpenResolve,
}: BillingReviewTableProps) {
    const { token: antToken } = theme.useToken();

    const selectedOrders = useMemo(
        () => orders.filter((order) => selected.includes(order.id) && canReview(order)),
        [orders, selected],
    );

    const reconcileBatch = useMemo(() => selectedOrders.filter((order) => canBatchAction(order, "reconcile")), [selectedOrders]);
    const settleBatch = useMemo(() => selectedOrders.filter((order) => canBatchAction(order, "settle")), [selectedOrders]);
    const refundBatch = useMemo(() => selectedOrders.filter((order) => canBatchAction(order, "refund")), [selectedOrders]);

    const columns: TableColumnsType<AdminBillingOrderReview> = useMemo(
        () => [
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
                render: (_, order) => order.taskStatus || "—",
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
                render: (_, order) => {
                    const actions = allowedActions(order);
                    if (actions.length === 0) {
                        return <Typography.Text type="secondary">{order.blockedReason || "处理完成"}</Typography.Text>;
                    }
                    return (
                        <Space wrap>
                            {actions.includes("reconcile") ? <Button size="small" onClick={() => onOpenResolve([order], "reconcile")}>核查</Button> : null}
                            {actions.includes("settle") ? <Button size="small" type="primary" onClick={() => onOpenResolve([order], "settle")}>确认结算</Button> : null}
                            {actions.includes("refund") ? <Button size="small" danger onClick={() => onOpenResolve([order], "refund")}>退回预授权</Button> : null}
                            {actions.includes("restore_charge") ? <Button size="small" type="primary" onClick={() => onOpenResolve([order], "restore_charge")}>补扣</Button> : null}
                            {actions.includes("restore_waive") ? <Button size="small" onClick={() => onOpenResolve([order], "restore_waive")}>免除</Button> : null}
                        </Space>
                    );
                },
            },
        ],
        [onOpenResolve],
    );

    return (
        <>
            {selectedOrders.length > 0 ? (
                <Flex
                    justify="space-between"
                    align="center"
                    gap={12}
                    wrap
                    className="sticky top-0 z-20 rounded px-3 py-2"
                    style={{
                        minHeight: 44,
                        border: `1px solid ${antToken.colorBorderSecondary}`,
                        background: antToken.colorBgElevated,
                        boxShadow: antToken.boxShadowSecondary,
                    }}
                >
                    <Typography.Text strong>已选择 {selectedOrders.length} 项</Typography.Text>
                    <Space wrap>
                        <Button size="small" onClick={() => onOpenResolve(reconcileBatch, "reconcile")} disabled={reconcileBatch.length === 0}>
                            批量核查
                        </Button>
                        <Button size="small" type="primary" onClick={() => onOpenResolve(settleBatch, "settle")} disabled={settleBatch.length === 0}>
                            批量确认结算
                        </Button>
                        <Button size="small" danger onClick={() => onOpenResolve(refundBatch, "refund")} disabled={refundBatch.length === 0}>
                            批量退回预授权
                        </Button>
                        <Button size="small" type="text" onClick={() => onSelectChange([])}>
                            取消选择
                        </Button>
                    </Space>
                </Flex>
            ) : null}

            <Table<AdminBillingOrderReview>
                rowKey="id"
                size="small"
                loading={loading}
                dataSource={orders}
                scroll={{ x: 1480 }}
                locale={
                    !hasFilters && !loading && orders.length === 0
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
                    onChange: (keys) => onSelectChange(keys.map(String)),
                    getCheckboxProps: (order) => ({ disabled: !canReview(order) }),
                }}
                pagination={{
                    current: page,
                    pageSize,
                    total,
                    showSizeChanger: true,
                    onChange: onPageChange,
                }}
                columns={columns}
            />
        </>
    );
}
