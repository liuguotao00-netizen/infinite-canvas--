"use client";

import { ProTable, type ProColumns } from "@ant-design/pro-components";
import { DatePicker, Flex, Select, Tabs, Tag, Typography } from "antd";
import dayjs from "dayjs";
import { useEffect, useState } from "react";

import { creditLogTypeLabels, creditLogTypeOptions, fetchMyCreditLogs, fetchMyPaymentOrders, type UserCreditLog } from "@/services/api/billing";
import { formatYuan, type PaymentOrder } from "@/services/api/recharge";
import { useUserStore } from "@/stores/use-user-store";

type BillingViewProps = {
    compact?: boolean;
};

export function BillingView({ compact = false }: BillingViewProps) {
    const token = useUserStore((state) => state.token);
    const [logDate, setLogDate] = useState<string>("");
    const [logType, setLogType] = useState<string>("");
    const [creditLogs, setCreditLogs] = useState<UserCreditLog[]>([]);
    const [creditTotal, setCreditTotal] = useState(0);
    const [orders, setOrders] = useState<PaymentOrder[]>([]);
    const [orderTotal, setOrderTotal] = useState(0);
    const [logPage, setLogPage] = useState(1);
    const [orderPage, setOrderPage] = useState(1);

    useEffect(() => {
        if (!token) return;
        void fetchMyCreditLogs(token, { page: logPage, pageSize: 20, date: logDate || undefined, type: logType || undefined }).then((res) => {
            setCreditLogs(res.items);
            setCreditTotal(res.total);
        });
    }, [token, logPage, logDate, logType]);

    useEffect(() => {
        if (!token) return;
        void fetchMyPaymentOrders(token, { page: orderPage, pageSize: 20 }).then((res) => {
            setOrders(res.items);
            setOrderTotal(res.total);
        });
    }, [token, orderPage]);

    const logColumns: ProColumns<UserCreditLog>[] = [
        { title: "时间", dataIndex: "createdAt", width: 170, render: (_, r) => dayjs(r.createdAt).format("YYYY-MM-DD HH:mm:ss") },
        { title: "类型", dataIndex: "type", width: 120, render: (_, r) => creditLogTypeLabels[r.type] || r.type },
        {
            title: "变动",
            dataIndex: "amount",
            width: 100,
            render: (_, r) => <Typography.Text type={r.amount >= 0 ? "success" : "danger"}>{r.amount}</Typography.Text>,
        },
        { title: "余额", dataIndex: "balance", width: 100 },
        { title: "备注", dataIndex: "remark", ellipsis: true },
    ];

    const orderColumns: ProColumns<PaymentOrder>[] = [
        { title: "下单时间", dataIndex: "createdAt", width: 170, render: (_, r) => dayjs(r.createdAt).format("YYYY-MM-DD HH:mm") },
        { title: "套餐", dataIndex: "packageName" },
        { title: "实付", dataIndex: "payPriceCents", width: 100, render: (_, r) => formatYuan(r.payPriceCents) },
        { title: "到账算力", width: 120, render: (_, r) => `${r.credits}${r.bonusCredits > 0 ? ` + ${r.bonusCredits}` : ""}` },
        { title: "有效期", dataIndex: "validDays", width: 100, render: (_, r) => (r.validDays > 0 ? `${r.validDays} 天` : "永久") },
        {
            title: "状态",
            dataIndex: "status",
            width: 100,
            render: (_, r) => <Tag color={r.status === "paid" ? "success" : "default"}>{r.status === "paid" ? "已支付" : r.status === "pending" ? "待支付" : r.status}</Tag>,
        },
        { title: "支付时间", dataIndex: "paidAt", width: 170, render: (_, r) => (r.paidAt ? dayjs(r.paidAt).format("YYYY-MM-DD HH:mm") : "-") },
    ];

    return (
        <div className={compact ? undefined : "mx-auto max-w-5xl p-4 md:p-8"}>
            {!compact ? (
                <div className="mb-5">
                    <h1 className="m-0 text-xl font-semibold tracking-tight text-stone-950 dark:text-stone-100">账单</h1>
                    <p className="mt-1 mb-0 text-sm text-stone-500 dark:text-stone-400">查看算力明细与充值订单</p>
                </div>
            ) : (
                <div className="mb-4">
                    <div className="text-base font-semibold text-stone-950 dark:text-stone-100">账单</div>
                    <div className="mt-1 text-xs text-stone-500">算力明细与充值订单</div>
                </div>
            )}
            <Tabs
                items={[
                    {
                        key: "logs",
                        label: "算力明细",
                        children: (
                            <Flex vertical gap={12}>
                                <Flex gap={8} wrap>
                                    <DatePicker onChange={(d) => setLogDate(d ? d.format("YYYY-MM-DD") : "")} />
                                    <Select
                                        allowClear
                                        placeholder="全部类型"
                                        style={{ width: 160 }}
                                        options={[{ value: "", label: "全部类型" }, ...creditLogTypeOptions]}
                                        onChange={(v) => setLogType(v || "")}
                                    />
                                </Flex>
                                <ProTable<UserCreditLog> rowKey="id" search={false} dataSource={creditLogs} columns={logColumns} pagination={{ current: logPage, total: creditTotal, pageSize: 20, onChange: setLogPage }} />
                            </Flex>
                        ),
                    },
                    {
                        key: "orders",
                        label: "充值记录",
                        children: <ProTable<PaymentOrder> rowKey="id" search={false} dataSource={orders} columns={orderColumns} pagination={{ current: orderPage, total: orderTotal, pageSize: 20, onChange: setOrderPage }} />,
                    },
                ]}
            />
        </div>
    );
}
