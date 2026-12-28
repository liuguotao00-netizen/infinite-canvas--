import { App, DatePicker, Pagination, Select, Spin } from "antd";
import dayjs from "dayjs";
import { ChevronDown } from "lucide-react";
import { useEffect, useState } from "react";
import { useSearchParams } from "react-router";

import { WalletHistoryRow } from "@/features/account/components/wallet-history-row";
import { type PaymentOrder } from "@/features/account/services/api/recharge";
import { getWallet, listMyPaymentOrders, type WalletHistoryEntry } from "@/features/account/services/api/wallet";
import { walletHistoryTypeOptions } from "@/shared/lib/credit-ledger";
import { formatCurrencyFen } from "@/shared/lib/currency";
import { cn } from "@/shared/lib/utils";
import { useUserStore } from "@/shared/stores/use-user-store";

type BillingTab = "history" | "income" | "orders";

const pageSize = 20;

const billingTabs: Array<{ key: BillingTab; label: string }> = [
    { key: "history", label: "算力消耗" },
    { key: "income", label: "充值记录" },
    { key: "orders", label: "支付订单" },
];

function billingTabFromQuery(value: string | null): BillingTab {
    if (value === "income" || value === "orders") return value;
    return "history";
}

const orderStatusMeta: Record<string, { label: string; dotClass: string; textClass: string }> = {
    created: { label: "待支付", dotClass: "bg-amber-500", textClass: "text-amber-700 dark:text-amber-400" },
    pending: { label: "待支付", dotClass: "bg-amber-500", textClass: "text-amber-700 dark:text-amber-400" },
    closing: { label: "关闭中", dotClass: "bg-zinc-400", textClass: "text-zinc-500 dark:text-zinc-400" },
    closed: { label: "已关闭", dotClass: "bg-zinc-300 dark:bg-zinc-600", textClass: "text-zinc-400 dark:text-zinc-500" },
    credited: { label: "已入账", dotClass: "bg-emerald-500", textClass: "text-emerald-700 dark:text-emerald-400" },
    create_failed: { label: "创建失败", dotClass: "bg-red-500", textClass: "text-red-600 dark:text-red-400" },
};

function PaymentOrderRow({ order }: { order: PaymentOrder }) {
    const charged = order.chargeAmountFen != null;
    const amountFen = (charged ? order.chargeAmountFen : order.amountFen) ?? 0;
    const currency = charged ? order.chargeCurrency ?? order.currency : order.currency;
    const status = orderStatusMeta[order.status] || {
        label: order.status,
        dotClass: "bg-zinc-400",
        textClass: "text-zinc-500",
    };

    return (
        <article className="flex flex-wrap items-center justify-between gap-3 px-4 py-3 transition-colors hover:bg-white/70 dark:hover:bg-zinc-900/70">
            <div className="min-w-0 flex-1">
                <div className="flex flex-wrap items-center gap-2">
                    <span className="text-[13.5px] font-medium text-zinc-900 dark:text-zinc-100">
                        {order.productName || "支付订单"}
                    </span>
                    <span className={cn("inline-flex items-center gap-1 text-xs", status.textClass)}>
                        <span className={cn("size-1.5 rounded-full", status.dotClass)} />
                        {status.label}
                    </span>
                </div>
                {order.merchantOrderNo ? (
                    <div className="mt-0.5 truncate font-mono text-xs text-zinc-400 dark:text-zinc-500">
                        {order.merchantOrderNo}
                    </div>
                ) : null}
            </div>
            <div className="flex shrink-0 items-center gap-5">
                <time className="w-[116px] text-right font-mono text-xs tabular-nums text-zinc-400 dark:text-zinc-500" dateTime={order.createdAt}>
                    {order.createdAt ? dayjs(order.createdAt).format("YYYY-MM-DD HH:mm") : ""}
                </time>
                <span className="min-w-[80px] text-right font-mono text-[13.5px] font-medium tabular-nums text-zinc-950 dark:text-zinc-100">
                    {formatCurrencyFen(amountFen, currency)}
                </span>
            </div>
        </article>
    );
}

export function BillingView() {
    const { message } = App.useApp();
    const [searchParams, setSearchParams] = useSearchParams();
    const token = useUserStore((state) => state.user?.id ?? "");
    const activeTab = billingTabFromQuery(searchParams.get("tab"));
    const setActiveTab = (next: BillingTab) => {
        const params = new URLSearchParams(searchParams);
        if (next === "history") params.delete("tab");
        else params.set("tab", next);
        setSearchParams(params, { replace: true });
    };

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
        void getWallet({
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
        void listMyPaymentOrders({ page: orderPage, pageSize })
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

    const currentTotal = activeTab === "history" ? creditTotal : activeTab === "income" ? incomeTotal : orderTotal;
    const currentPage = activeTab === "history" ? logPage : activeTab === "income" ? incomePage : orderPage;
    const onPageChange = activeTab === "history" ? setLogPage : activeTab === "income" ? setIncomePage : setOrderPage;
    const hasRows =
        activeTab === "history" ? creditLogs.length > 0 : activeTab === "income" ? incomeLogs.length > 0 : orders.length > 0;

    return (
        <div className="space-y-5">
            {/* 胶囊轻 Tab + 筛选栏 */}
            <div className="flex flex-wrap items-center justify-between gap-3">
                <div
                    role="tablist"
                    aria-label="账单分类"
                    className="inline-flex rounded-lg bg-zinc-100/90 p-0.5 dark:bg-zinc-900"
                >
                    {billingTabs.map((tab) => {
                        const active = activeTab === tab.key;
                        return (
                            <button
                                key={tab.key}
                                type="button"
                                role="tab"
                                aria-selected={active}
                                onClick={() => setActiveTab(tab.key)}
                                className={cn(
                                    "h-7 rounded-md px-3 text-xs font-medium transition-colors",
                                    active
                                        ? "!bg-white !text-zinc-950 shadow-[0_1px_2px_rgba(0,0,0,0.06)] dark:!bg-zinc-800 dark:!text-zinc-50"
                                        : "!bg-transparent !text-zinc-500 hover:!text-zinc-900 dark:!text-zinc-400 dark:hover:!text-zinc-100",
                                )}
                            >
                                {tab.label}
                            </button>
                        );
                    })}
                </div>

                <div className="flex flex-wrap items-center gap-2">
                    {activeTab === "history" ? (
                        <>
                            <DatePicker
                                size="small"
                                placeholder="按日期"
                                onChange={(d) => {
                                    setLogDate(d ? d.format("YYYY-MM-DD") : "");
                                    setLogPage(1);
                                }}
                            />
                            <Select
                                size="small"
                                suffixIcon={<ChevronDown className="size-3.5 text-zinc-400" />}
                                style={{ width: 136 }}
                                options={[...walletHistoryTypeOptions].filter(
                                    (o) => o.value === "expenses" || o.value === "consume" || o.value === "refund",
                                )}
                                value={logType}
                                onChange={(v) => {
                                    setLogType(v);
                                    setLogPage(1);
                                }}
                            />
                        </>
                    ) : activeTab === "income" ? (
                        <DatePicker
                            size="small"
                            placeholder="按日期"
                            onChange={(d) => {
                                setIncomeDate(d ? d.format("YYYY-MM-DD") : "");
                                setIncomePage(1);
                            }}
                        />
                    ) : null}
                    <span className="font-mono text-xs tabular-nums text-zinc-400 dark:text-zinc-500">
                        共 {currentTotal} 条
                    </span>
                </div>
            </div>

            {/* 统一浅灰分组容器 */}
            <section className="overflow-hidden rounded-xl border border-zinc-200/75 bg-zinc-50/55 dark:border-zinc-800/80 dark:bg-zinc-900/45">
                {hasRows ? (
                    <div className="flex items-center justify-between border-b border-zinc-200/60 px-4 py-2.5 text-[11px] font-medium text-zinc-400 dark:border-zinc-800/70 dark:text-zinc-500">
                        <span>{activeTab === "orders" ? "商品与订单号" : "类型与明细"}</span>
                        <div className="flex items-center gap-5">
                            <span className="w-[116px] text-right">时间</span>
                            <span className="min-w-[80px] text-right">{activeTab === "orders" ? "金额" : "算力变动"}</span>
                        </div>
                    </div>
                ) : null}

                <Spin spinning={loading}>
                    {activeTab === "history" ? (
                        creditLogs.length === 0 ? (
                            <div className="px-4 py-10 text-center">
                                <div className="text-[13.5px] font-medium text-zinc-900 dark:text-zinc-100">暂无算力消耗记录</div>
                                <div className="mt-1 text-xs text-zinc-500 dark:text-zinc-400">
                                    开始生图、视频生成或使用 Agent 创作后会在此展示明细
                                </div>
                            </div>
                        ) : (
                            <div className="divide-y divide-zinc-200/60 dark:divide-zinc-800/70">
                                {creditLogs.map((entry) => (
                                    <WalletHistoryRow key={`${entry.type}:${entry.id}`} entry={entry} />
                                ))}
                            </div>
                        )
                    ) : activeTab === "income" ? (
                        incomeLogs.length === 0 ? (
                            <div className="px-4 py-10 text-center">
                                <div className="text-[13.5px] font-medium text-zinc-900 dark:text-zinc-100">暂无充值入账记录</div>
                                <div className="mt-1 text-xs text-zinc-500 dark:text-zinc-400">
                                    充值到账、兑换码与奖励发放记录将展示在这里
                                </div>
                            </div>
                        ) : (
                            <div className="divide-y divide-zinc-200/60 dark:divide-zinc-800/70">
                                {incomeLogs.map((entry) => (
                                    <WalletHistoryRow key={`${entry.type}:${entry.id}`} entry={entry} />
                                ))}
                            </div>
                        )
                    ) : orders.length === 0 ? (
                        <div className="px-4 py-10 text-center">
                            <div className="text-[13.5px] font-medium text-zinc-900 dark:text-zinc-100">暂无支付订单</div>
                            <div className="mt-1 text-xs text-zinc-500 dark:text-zinc-400">
                                在充值中心创建的算力、存储与会员订单将记录在此
                            </div>
                        </div>
                    ) : (
                        <div className="divide-y divide-zinc-200/60 dark:divide-zinc-800/70">
                            {orders.map((order) => (
                                <PaymentOrderRow key={order.id} order={order} />
                            ))}
                        </div>
                    )}
                </Spin>

                {currentTotal > pageSize ? (
                    <div className="flex justify-end border-t border-zinc-200/60 px-4 py-3 dark:border-zinc-800/70">
                        <Pagination
                            size="small"
                            current={currentPage}
                            total={currentTotal}
                            pageSize={pageSize}
                            showSizeChanger={false}
                            onChange={onPageChange}
                        />
                    </div>
                ) : null}
            </section>
        </div>
    );
}
