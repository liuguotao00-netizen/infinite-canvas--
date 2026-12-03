"use client";

import { ProTable, type ProColumns } from "@ant-design/pro-components";
import { Tag, Typography } from "antd";
import { useEffect, useState } from "react";
import dayjs from "dayjs";

import { fetchAdminPaymentOrders, type AdminPaymentOrder } from "@/services/api/admin";
import { formatYuan } from "@/services/api/recharge";
import { useUserStore } from "@/stores/use-user-store";

const statusTag: Record<string, { color: string; label: string }> = {
    pending: { color: "default", label: "待支付" },
    paid: { color: "success", label: "已支付" },
    closed: { color: "default", label: "已关闭" },
    failed: { color: "error", label: "失败" },
};

export default function AdminPaymentOrdersPage() {
    const token = useUserStore((state) => state.token);
    const [items, setItems] = useState<AdminPaymentOrder[]>([]);
    const [total, setTotal] = useState(0);
    const [page, setPage] = useState(1);
    const [loading, setLoading] = useState(false);

    useEffect(() => {
        if (!token) return;
        setLoading(true);
        void fetchAdminPaymentOrders(token, { page, pageSize: 20 })
            .then((res) => {
                setItems(res.items);
                setTotal(res.total);
            })
            .finally(() => setLoading(false));
    }, [token, page]);

    const columns: ProColumns<AdminPaymentOrder>[] = [
        { title: "用户", dataIndex: "userDisplayName", width: 120, render: (_, r) => r.userDisplayName || r.userId },
        { title: "套餐", dataIndex: "packageName", ellipsis: true },
        { title: "实付", dataIndex: "payPriceCents", width: 100, render: (_, r) => formatYuan(r.payPriceCents) },
        { title: "算力", width: 120, render: (_, r) => `${r.credits}+${r.bonusCredits}` },
        {
            title: "状态",
            dataIndex: "status",
            width: 100,
            render: (_, r) => {
                const meta = statusTag[r.status] || { color: "default", label: r.status };
                return <Tag color={meta.color}>{meta.label}</Tag>;
            },
        },
        {
            title: "下单时间",
            dataIndex: "createdAt",
            width: 170,
            render: (_, r) => (r.createdAt ? dayjs(r.createdAt).format("YYYY-MM-DD HH:mm") : "-"),
        },
        {
            title: "商户单号",
            dataIndex: "outTradeNo",
            width: 200,
            render: (_, r) => <Typography.Text copyable={{ text: r.outTradeNo }}>{r.outTradeNo.slice(0, 16)}…</Typography.Text>,
        },
    ];

    return (
        <main className="p-3 md:p-6">
            <ProTable<AdminPaymentOrder>
                rowKey="id"
                loading={loading}
                dataSource={items}
                columns={columns}
                search={false}
                pagination={{ current: page, total, pageSize: 20, onChange: setPage }}
            />
        </main>
    );
}