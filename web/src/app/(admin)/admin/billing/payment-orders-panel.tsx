"use client";

import { EyeOutlined, CloseCircleOutlined, ReloadOutlined } from "@ant-design/icons";
import { ProTable, type ProColumns } from "@ant-design/pro-components";
import { App, Button, Descriptions, Drawer, Flex, Select, Space, Tag, Tooltip, Typography } from "antd";
import dayjs from "dayjs";
import { useCallback, useEffect, useState } from "react";

import {
    closeAdminPaymentOrder,
    fetchAdminPaymentOrders,
    syncAdminPaymentOrder,
    syncAdminPendingPaymentOrders,
    type AdminPaymentOrder,
} from "@/services/api/admin";
import { formatYuan } from "@/services/api/recharge";
import { useUserStore } from "@/stores/use-user-store";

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
    const kind = r.productKind || "credits";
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
    return `${Number(r.credits) || 0} 算力`;
}

function shortTradeNo(value?: string) {
    const text = String(value || "");
    if (!text) return "-";
    if (text.length <= 20) return text;
    return `${text.slice(0, 10)}…${text.slice(-6)}`;
}

export function PaymentOrdersPanel() {
    const token = useUserStore((state) => state.token);
    const { message, modal } = App.useApp();
    const [items, setItems] = useState<AdminPaymentOrder[]>([]);
    const [total, setTotal] = useState(0);
    const [page, setPage] = useState(1);
    const [status, setStatus] = useState<string>("");
    const [loading, setLoading] = useState(false);
    const [syncing, setSyncing] = useState(false);
    const [actionId, setActionId] = useState<string | null>(null);
    const [selected, setSelected] = useState<AdminPaymentOrder | null>(null);

    const load = useCallback(async () => {
        if (!token) return;
        setLoading(true);
        try {
            const res = await fetchAdminPaymentOrders(token, { page, pageSize: 20, status: status || undefined });
            setItems(res.items || []);
            setTotal(res.total || 0);
        } catch (error) {
            message.error(error instanceof Error ? error.message : "读取支付订单失败");
        } finally {
            setLoading(false);
        }
    }, [token, page, status, message]);

    useEffect(() => {
        void load();
    }, [load]);

    const syncOrder = async (order: AdminPaymentOrder) => {
        if (!token) return;
        setActionId(order.id);
        try {
            const next = await syncAdminPaymentOrder(token, order.id);
            message.success("已同步订单状态");
            setItems((prev) => prev.map((item) => (item.id === next.id ? { ...item, ...next } : item)));
            setSelected((prev) => (prev?.id === next.id ? { ...prev, ...next } : prev));
        } catch (error) {
            message.error(error instanceof Error ? error.message : "同步失败");
        } finally {
            setActionId(null);
        }
    };

    const syncPending = async () => {
        if (!token) return;
        setSyncing(true);
        try {
            const result = await syncAdminPendingPaymentOrders(token);
            const failed = result.failedCount || 0;
            if (failed > 0) message.warning(`扫描 ${result.scanned}，履约 ${result.paid}，关闭 ${result.closed}，失败 ${failed}`);
            else message.success(`扫描 ${result.scanned}，履约 ${result.paid}，关闭 ${result.closed}`);
            await load();
        } catch (error) {
            message.error(error instanceof Error ? error.message : "扫描待支付失败");
        } finally {
            setSyncing(false);
        }
    };

    const closeOrder = (order: AdminPaymentOrder) => {
        if (!token) return;
        modal.confirm({
            title: "关闭未支付订单？",
            content: "将向支付渠道发起关单，并关闭本地待支付订单。",
            okText: "关闭订单",
            okButtonProps: { danger: true },
            cancelText: "取消",
            onOk: async () => {
                setActionId(order.id);
                try {
                    const next = await closeAdminPaymentOrder(token, order.id);
                    message.success("订单已关闭");
                    setItems((prev) => prev.map((item) => (item.id === next.id ? { ...item, ...next } : item)));
                    setSelected((prev) => (prev?.id === next.id ? { ...prev, ...next } : prev));
                } catch (error) {
                    message.error(error instanceof Error ? error.message : "关单失败");
                    throw error;
                } finally {
                    setActionId(null);
                }
            },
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
                    <div style={{ fontVariantNumeric: "tabular-nums", fontWeight: 500 }}>{formatYuan((r.chargeAmountFen ?? r.amountFen ?? 0))}</div>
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
                        <Button size="small" icon={<EyeOutlined />} onClick={() => setSelected(r)}>
                            详情
                        </Button>
                        {canSync ? (
                            <Button size="small" icon={<ReloadOutlined />} loading={busy} onClick={() => void syncOrder(r)}>
                                同步
                            </Button>
                        ) : null}
                        {canClose ? (
                            <Button size="small" danger icon={<CloseCircleOutlined />} loading={busy} onClick={() => closeOrder(r)}>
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
                    <Button icon={<ReloadOutlined />} loading={loading} onClick={() => void load()} aria-label="刷新" />
                </Tooltip>
                <Button type="primary" loading={syncing} onClick={() => void syncPending()}>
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
                options={false}
            />
            <Drawer title="订单详情" open={Boolean(selected)} onClose={() => setSelected(null)} size={480} destroyOnHidden>
                {selected ? (
                    <Descriptions column={1} size="small" bordered>
                        <Descriptions.Item label="商品">{selected.productName}</Descriptions.Item>
                        <Descriptions.Item label="类型">{kindLabel[selected.productKind || "credits"] || selected.productKind}</Descriptions.Item>
                        <Descriptions.Item label="用户">{selected.userDisplayName || selected.userId}</Descriptions.Item>
                        <Descriptions.Item label="渠道">{providerLabel[selected.providerId || ""] || selected.providerId || "-"}</Descriptions.Item>
                        <Descriptions.Item label="插件">{selected.pluginId || "-"}{selected.pluginVersion ? ` · ${selected.pluginVersion}` : ""}</Descriptions.Item>
                        <Descriptions.Item label="配置版本">{selected.configVersion || "-"}</Descriptions.Item>
                        <Descriptions.Item label="金额">{formatYuan((selected.chargeAmountFen ?? selected.amountFen ?? 0))}</Descriptions.Item>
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
