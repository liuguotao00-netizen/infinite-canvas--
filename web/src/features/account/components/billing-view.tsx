import { App, DatePicker, Empty, Flex, Pagination, Select, Spin, Tabs, Typography } from "antd";
import dayjs from "dayjs";
import { useEffect, useState } from "react";

import { WalletHistoryRow } from "@/features/account/components/wallet-history-row";
import { walletHistoryTypeOptions } from "@/shared/lib/credit-ledger";
import { type PaymentOrder } from "@/features/account/services/api/recharge";
import { formatCurrencyFen } from "@/shared/lib/currency";
import { getWallet, listMyPaymentOrders, type WalletHistoryEntry } from "@/features/account/services/api/wallet";
import { useUserStore } from "@/shared/stores/use-user-store";

type BillingViewProps = {
    compact?: boolean;
};

type BillingTab = "history" | "income" | "orders";

const pageSize = 20;

const orderStatusLabels: Record<string, string> = {
    created: "待支付",
    pending: "待支付",
    closing: "关闭中",
    closed: "已关闭",
    credited: "已入账",
    create_failed: "创建失败",
};

function PaymentOrderRow({ order }: { order: PaymentOrder }) {
    // 实付金额与其币种成对取值（chargeAmountFen ↔ chargeCurrency），缺失时回落商品标价。
    const charged = order.chargeAmountFen != null;
    const amountFen = (charged ? order.chargeAmountFen : order.amountFen) ?? 0;
    const currency = charged ? order.chargeCurrency ?? order.currency : order.currency;
    return (
        <article className="flex flex-wrap items-start justify-between gap-2 border-b border-zinc-200 py-3 dark:border-zinc-800">
            <div className="min-w-0 flex-1">
                <Typography.Text strong>{order.productName || "支付订单"}</Typography.Text>
                <div className="mt-0.5 text-xs text-zinc-500 dark:text-zinc-400">
                    {[orderStatusLabels[order.status] || order.status, order.merchantOrderNo].filter(Boolean).join(" · ")}
                </div>
            </div>
            <time className="shrink-0 text-xs text-zinc-500" dateTime={order.createdAt}>
                {order.createdAt ? dayjs(order.createdAt).format("YYYY-MM-DD HH:mm:ss") : ""}
            </time>
            <Typography.Text className="shrink-0 tabular-nums">{formatCurrencyFen(amountFen, currency)}</Typography.Text>
        </article>
    );
}

export function BillingView({ compact = false }: BillingViewProps) {
    const { message } = App.useApp();
    const token = useUserStore((state) => state.user?.id ?? "");
    const [activeTab, setActiveTab] = useState<BillingTab>("history");
    const [logDate, setLogDate] = useState<string>("");
    const [logType, setLogType] = useState<string>("expenses");
    const [incomeDate, setIncomeDate] = useState<string>("");
    const [creditLogs, setCreditLogs] = useState<WalletHistoryEntry[]>([]);
    const [creditTotal, setCreditTotal] = useState(0);
    const [incomeLogs, setIncomeLogs] = useState<WalletHistoryEntry[]>([]);
    const [incomeTotal, setIncomeTotal] = useState(0);
    const [orders, setOrders] = useState<PaymentOrder[]>([]);
    const [orderTotal, setOrderTotal] = useState(0);
    const [logPage, setLogPage] = useState(1);
    const [incomePage, setIncomePage] = useState(1);
    const [orderPage, setOrderPage] = useState(1);
    const [loading, setLoading] = useState(false);

    useEffect(() => {
        if (!token || activeTab === "orders") return;
        let cancelled = false;
        setLoading(true);
        const income = activeTab === "income";
        void getWallet( {
            page: income ? incomePage : logPage,
            pageSize,
            date: (income ? incomeDate : logDate) || undefined,
            type: income ? "income" : logType || "expenses",
        })
            .then((res) => {
                if (cancelled) return;
                const entries = res.entries || [];
                if (income) {
                    setIncomeLogs(entries);
                    setIncomeTotal(res.total || 0);
                } else {
                    setCreditLogs(entries);
                    setCreditTotal(res.total || 0);
                }
            })
            .catch((error: unknown) => {
                if (!cancelled) message.error(error instanceof Error ? error.message : "读取账单失败");
            })
            .finally(() => {
                if (!cancelled) setLoading(false);
            });
        return () => {
            cancelled = true;
        };
    }, [token, activeTab, logPage, logDate, logType, incomePage, incomeDate, message]);

    useEffect(() => {
        if (!token || activeTab !== "orders") return;
        let cancelled = false;
        setLoading(true);
        void listMyPaymentOrders( { page: orderPage, pageSize })
            .then((res) => {
                if (cancelled) return;
                setOrders(res.items || []);
                setOrderTotal(res.total || 0);
            })
            .catch((error: unknown) => {
                if (!cancelled) message.error(error instanceof Error ? error.message : "读取支付订单失败");
            })
            .finally(() => {
                if (!cancelled) setLoading(false);
            });
        return () => {
            cancelled = true;
        };
    }, [token, activeTab, orderPage, message]);

    return (
        <div className={compact ? undefined : "mx-auto max-w-5xl p-4 md:p-8"}>
            {!compact ? (
                <div className="mb-5">
                    <h1 className="m-0 text-xl font-semibold tracking-tight text-zinc-950 dark:text-zinc-100">账单</h1>
                    <p className="mt-1 mb-0 text-sm text-zinc-500 dark:text-zinc-400">按订单展示实际消耗，预留、释放与补扣见明细。</p>
                </div>
            ) : (
                <div className="mb-4">
                    <div className="text-base font-semibold text-zinc-950 dark:text-zinc-100">账单</div>
                    <div className="mt-1 text-xs text-zinc-500">算力明细与充值到账记录</div>
                </div>
            )}
            <Tabs
                activeKey={activeTab}
                onChange={(key) => setActiveTab(key as BillingTab)}
                items={[
                    {
                        key: "history",
                        label: "算力消耗历史",
                        children: (
                            <Flex vertical gap={12}>
                                <Flex gap={8} wrap>
                                    <DatePicker
                                        onChange={(d) => {
                                            setLogDate(d ? d.format("YYYY-MM-DD") : "");
                                            setLogPage(1);
                                        }}
                                    />
                                    <Select
                                        style={{ width: 180 }}
                                        options={[...walletHistoryTypeOptions].filter((o) => o.value === "expenses" || o.value === "consume" || o.value === "refund")}
                                        value={logType}
                                        onChange={(v) => {
                                            setLogType(v);
                                            setLogPage(1);
                                        }}
                                    />
                                </Flex>
                                <Spin spinning={loading && activeTab === "history"}>
                                    {creditLogs.length === 0 ? (
                                        <Empty description="还没有算力记录" />
                                    ) : (
                                        creditLogs.map((entry) => <WalletHistoryRow key={`${entry.type}:${entry.id}`} entry={entry} />)
                                    )}
                                </Spin>
                                <Pagination current={logPage} total={creditTotal} pageSize={pageSize} showSizeChanger={false} onChange={setLogPage} />
                            </Flex>
                        ),
                    },
                    {
                        key: "income",
                        label: "充值记录",
                        children: (
                            <Flex vertical gap={12}>
                                <p className="m-0 text-sm text-zinc-500">查看已入账的充值、兑换码、后台调整与奖励来源。</p>
                                <DatePicker
                                    onChange={(d) => {
                                        setIncomeDate(d ? d.format("YYYY-MM-DD") : "");
                                        setIncomePage(1);
                                    }}
                                />
                                <Spin spinning={loading && activeTab === "income"}>
                                    {incomeLogs.length === 0 ? (
                                        <Empty description="还没有充值记录" />
                                    ) : (
                                        incomeLogs.map((entry) => <WalletHistoryRow key={`${entry.type}:${entry.id}`} entry={entry} />)
                                    )}
                                </Spin>
                                <Pagination current={incomePage} total={incomeTotal} pageSize={pageSize} showSizeChanger={false} onChange={setIncomePage} />
                            </Flex>
                        ),
                    },
                    {
                        key: "orders",
                        label: "支付订单",
                        children: (
                            <Flex vertical gap={12}>
                                <p className="m-0 text-sm text-zinc-500">查看本账号的充值与会员支付订单。</p>
                                <Spin spinning={loading && activeTab === "orders"}>
                                    {orders.length === 0 ? (
                                        <Empty description="还没有支付订单" />
                                    ) : (
                                        orders.map((order) => <PaymentOrderRow key={order.id} order={order} />)
                                    )}
                                </Spin>
                                <Pagination current={orderPage} total={orderTotal} pageSize={pageSize} showSizeChanger={false} onChange={setOrderPage} />
                            </Flex>
                        ),
                    },
                ]}
            />
        </div>
    );
}
