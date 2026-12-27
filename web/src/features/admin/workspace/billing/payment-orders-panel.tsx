import { queryErrorMessage } from "@/shared/api/client";

import { adminProTableOptions } from "@/features/admin/lib/protable-config";
import { CircleX, Eye, RefreshCw } from "lucide-react";
import { ProTable, type ProColumns } from "@ant-design/pro-components";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { App, Button, Descriptions, Drawer, Flex, Select, Space, Tag, Tooltip, Typography } from "antd";
import dayjs from "dayjs";
import { useEffect, useState } from "react";

import {
    closeAdminPaymentOrder,
    fetchAdminPaymentOrders,
    syncAdminPaymentOrder,
    syncAdminPendingPaymentOrders,
    type AdminPaymentOrder,
} from "@/features/admin";
import { formatCurrencyFen } from "@/shared/lib/currency";
import { useUserStore } from "@/shared/stores/use-user-store";

const statusTag: Record<string, { color: string; label: string }> = {
    pending: { color: "processing", label: "待支付" },
    credited: { color: "success", label: "已入账" },
    closed: { color: "default", label: "已关闭" },
    create_failed: { color: "error", label: "创建失败" },
};

const kindLabel: Record<string, string> = {
    credits: "算力",
    storage: "存储",
    membership: "会员",
};

const providerLabel: Record<string, string> = {
    "alipay-page-pay": "支付宝电脑网站支付",
    "wechat-native": "微信支付 Native",
};

function grantLabel(r: AdminPaymentOrder) {
    const kind = r.productKind;
    if (kind === "storage") {
        const bytes = Number(r.storageBytes) || 0;
        const days = Number(r.storageDurationDays) || 0;
        const size = bytes >= 1 << 30 ? `${(bytes / (1 << 30)).toFixed(bytes % (1 << 30) === 0 ? 0 : 1)} GiB` : `${Math.round(bytes / (1 << 20))} MiB`;
        return `${size}${days > 0 ? ` · ${days} 天` : " · 永久"}`;
    }
    if (kind === "membership") {
        const days = Number(r.membershipDays) || 0;
        return days > 0 ? `会员 ${days} 天` : "会员";
    }
    if (kind === "credits") {
        return `${(Number(r.creditsMicrocredits) || 0) / 1_000_000} 算力`;
    }
    return "-";
}

function shortTradeNo(value?: string) {
    const text = String(value || "");
    if (!text) return "-";
    if (text.length <= 20) return text;
    return `${text.slice(0, 10)}…${text.slice(-6)}`;
}

export function PaymentOrdersPanel() {
    const token = useUserStore((state) => state.user?.id ?? "");
    const { message, modal } = App.useApp();
    const queryClient = useQueryClient();
    const [page, setPage] = useState(1);
    const [status, setStatus] = useState<string>("");
    const [selected, setSelected] = useState<AdminPaymentOrder | null>(null);
    const queryKey = ["admin", "payment-orders", token, page, status] as const;

    const query = useQuery({
        queryKey,
        queryFn: ({ signal }) => fetchAdminPaymentOrders({ page, pageSize: 20, status: status || undefined }, signal),
        enabled: Boolean(token),
    });

    useEffect(() => {
        const text = queryErrorMessage(query.error, "读取支付订单失败");
        if (text) message.error(text);
    }, [message, query.error, query.isError]);

    const items = query.data?.items || [];
    const total = query.data?.total || 0;
    const loading = query.isFetching;

    const updateOrder = (next: AdminPaymentOrder) => {
        queryClient.setQueriesData<{ items?: AdminPaymentOrder[]; total?: number }>(
            { queryKey: ["admin", "payment-orders"] },
            (previous) => (previous ? { ...previous, items: (previous.items || []).map((item) => (item.id === next.id ? { ...item, ...next } : item)) } : previous),
        );
        setSelected((prev) => (prev?.id === next.id ? { ...prev, ...next } : prev));
    };

    const syncOrderMutation = useMutation({
        mutationFn: (id: string) => syncAdminPaymentOrder(id),
        onSuccess: (next) => {
            message.success("已同步订单状态");
            updateOrder(next);
        },
        onError: (error) => message.error(error instanceof Error ? error.message : "同步失败"),
    });

    const syncPendingMutation = useMutation({
        mutationFn: () => syncAdminPendingPaymentOrders(),
        onSuccess: (result) => {
            const failed = result.failedCount || 0;
            if (failed > 0) message.warning(`扫描 ${result.scanned}，履约 ${result.paid}，关闭 ${result.closed}，失败 ${failed}`);
            else message.success(`扫描 ${result.scanned}，履约 ${result.paid}，关闭 ${result.closed}`);
            void queryClient.invalidateQueries({ queryKey: ["admin", "payment-orders"] });
        },
        onError: (error) => message.error(error instanceof Error ? error.message : "扫描待支付失败"),
    });

    const closeOrderMutation = useMutation({
        mutationFn: (id: string) => closeAdminPaymentOrder(id),
        onSuccess: (next) => {
            message.success("订单已关闭");
            updateOrder(next);
        },
        onError: (error) => message.error(error instanceof Error ? error.message : "关单失败"),
    });

    const actionId = syncOrderMutation.isPending ? (syncOrderMutation.variables ?? null) : closeOrderMutation.isPending ? (closeOrderMutation.variables ?? null) : null;
    const syncing = syncPendingMutation.isPending;

    const syncOrder = (order: AdminPaymentOrder) => {
        if (!token) return;
        syncOrderMutation.mutate(order.id);
    };

    const syncPending = () => {
        if (!token) return;
        syncPendingMutation.mutate();
    };

    const closeOrder = (order: AdminPaymentOrder) => {
        if (!token) return;
        modal.confirm({
            title: "关闭未支付订单？",
            content: "将向支付渠道发起关单，并关闭本地待支付订单。",
            okText: "关闭订单",
            okButtonProps: { danger: true },
            cancelText: "取消",
            onOk: () => closeOrderMutation.mutateAsync(order.id).catch((error) => { throw error; }),
        });
    };

    const columns: ProColumns<AdminPaymentOrder>[] = [
        {
            title: "创建时间",
            dataIndex: "createdAt",
            width: 160,
            render: (_, r) => (r.createdAt ? dayjs(r.createdAt).format("YYYY-MM-DD HH:mm") : "-"),
        },
        {
            title: "商品 / 订单号",
            key: "product",
            width: 220,
            render: (_, r) => (
                <div>
                    <Button type="link" style={{ padding: 0, height: "auto" }} onClick={() => setSelected(r)}>
                        {r.productName || "-"}
                    </Button>
                    <div>
                        <Typography.Text type="secondary" copyable={{ text: r.merchantOrderNo }} style={{ fontSize: 12, fontFamily: "monospace" }}>
                            {shortTradeNo(r.merchantOrderNo)}
                        </Typography.Text>
                    </div>
                </div>
            ),
        },
        {
            title: "用户",
            key: "user",
            width: 140,
            render: (_, r) => (
                <div>
                    <div>{r.userDisplayName || "-"}</div>
                    <Typography.Text type="secondary" style={{ fontSize: 12 }} copyable={r.userId ? { text: r.userId } : false}>
                        {r.userId ? `${r.userId.slice(0, 8)}…` : "-"}
                    </Typography.Text>
                </div>
            ),
        },
        {
            title: "渠道 / 插件",
            key: "channel",
            width: 140,
            render: (_, r) => (
                <div>
                    <div>{providerLabel[r.providerId || ""] || r.providerId || "-"}</div>
                    <Typography.Text type="secondary" style={{ fontSize: 12 }}>
                        {r.pluginId || "-"}
                    </Typography.Text>
                </div>
            ),
        },
        {
            title: "金额 / 权益",
            key: "amount",
            width: 160,
            align: "right",
            render: (_, r) => (
                <div>
                    <div style={{ fontVariantNumeric: "tabular-nums", fontWeight: 500 }}>
                        {formatCurrencyFen(r.chargeAmountFen ?? r.amountFen ?? 0, r.chargeCurrency || r.currency)}
                    </div>
                    <Typography.Text type="secondary" style={{ fontSize: 12 }}>
                        {grantLabel(r)}
                    </Typography.Text>
                </div>
            ),
        },
        {
            title: "状态",
            dataIndex: "status",
            width: 100,
            align: "center",
            render: (_, r) => {
                const meta = statusTag[r.status] || { color: "default", label: r.status };
                return <Tag color={meta.color}>{meta.label}</Tag>;
            },
        },
        {
            title: "操作",
            key: "actions",
            width: 220,
            fixed: "right",
            align: "center",
            render: (_, r) => {
                const busy = actionId === r.id;
                const canSync = !["credited", "closed"].includes(r.status);
                const canClose = r.status === "pending" || r.status === "create_failed";
                return (
                    <Space size={4}>
                        <Button size="small" icon={<Eye size={14} />} onClick={() => setSelected(r)}>
                            详情
                        </Button>
                        {canSync ? (
                            <Button size="small" icon={<RefreshCw size={14} />} loading={busy} onClick={() => void syncOrder(r)}>
                                同步
                            </Button>
                        ) : null}
                        {canClose ? (
                            <Button size="small" danger icon={<CircleX size={14} />} loading={busy} onClick={() => closeOrder(r)}>
                                关闭
                            </Button>
                        ) : null}
                    </Space>
                );
            },
        },
    ];

    return (
        <>
            <Flex gap={8} wrap style={{ marginBottom: 12 }}>
                <Select
                    style={{ width: 160 }}
                    value={status || "all"}
                    options={[
                        { value: "all", label: "全部状态" },
                        { value: "pending", label: "待支付" },
                        { value: "credited", label: "已入账" },
                        { value: "closed", label: "已关闭" },
                        { value: "create_failed", label: "创建失败" },
                    ]}
                    onChange={(value) => {
                        setStatus(value === "all" ? "" : value);
                        setPage(1);
                    }}
                />
                <Tooltip title="刷新">
                    <Button icon={<RefreshCw size={14} />} loading={loading} onClick={() => void query.refetch()} aria-label="刷新" />
                </Tooltip>
                <Button type="primary" loading={syncing} onClick={() => syncPending()}>
                    扫描待支付
                </Button>
            </Flex>
            <ProTable<AdminPaymentOrder>
                rowKey="id"
                loading={loading}
                dataSource={items}
                columns={columns}
                search={false}
                scroll={{ x: 1100 }}
                cardProps={{ variant: "borderless" }}
                pagination={{ current: page, total, pageSize: 20, onChange: setPage }}
                toolBarRender={false}
                options={adminProTableOptions()}
            />
            <Drawer title="订单详情" open={Boolean(selected)} onClose={() => setSelected(null)} size={480} destroyOnHidden>
                {selected ? (
                    <Descriptions column={1} size="small" bordered>
                        <Descriptions.Item label="商品">{selected.productName}</Descriptions.Item>
                        <Descriptions.Item label="类型">{kindLabel[selected.productKind || ""] || selected.productKind || "-"}</Descriptions.Item>
                        <Descriptions.Item label="用户">{selected.userDisplayName || selected.userId}</Descriptions.Item>
                        <Descriptions.Item label="渠道">{providerLabel[selected.providerId || ""] || selected.providerId || "-"}</Descriptions.Item>
                        <Descriptions.Item label="插件">{selected.pluginId || "-"}{selected.pluginVersion ? ` · ${selected.pluginVersion}` : ""}</Descriptions.Item>
                        <Descriptions.Item label="配置版本">{selected.configVersion || "-"}</Descriptions.Item>
                        <Descriptions.Item label="金额">
                            {formatCurrencyFen(selected.chargeAmountFen ?? selected.amountFen ?? 0, selected.chargeCurrency || selected.currency)}
                        </Descriptions.Item>
                        <Descriptions.Item label="权益">{grantLabel(selected)}</Descriptions.Item>
                        <Descriptions.Item label="状态">{(statusTag[selected.status] || { label: selected.status }).label}</Descriptions.Item>
                        <Descriptions.Item label="商户订单号">
                            <Typography.Text copyable>{selected.merchantOrderNo}</Typography.Text>
                        </Descriptions.Item>
                        <Descriptions.Item label="渠道交易号">{selected.providerTradeNo || "-"}</Descriptions.Item>
                        <Descriptions.Item label="创建时间">{selected.createdAt ? dayjs(selected.createdAt).format("YYYY-MM-DD HH:mm:ss") : "-"}</Descriptions.Item>
                        <Descriptions.Item label="支付时间">{selected.paidAt ? dayjs(selected.paidAt).format("YYYY-MM-DD HH:mm:ss") : "-"}</Descriptions.Item>
                    </Descriptions>
                ) : null}
            </Drawer>
        </>
    );
}
