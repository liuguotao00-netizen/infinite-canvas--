"use client";

import { App, Button, Input, Modal, QRCode, Spin } from "antd";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";

import { formatStorageBytes } from "@/components/admin-settings/settings-normalize";
import { StorageCapacityBar } from "@/components/storage/storage-capacity-bar";
import { useUserStorageUsage } from "@/hooks/use-user-storage-usage";
import { CreditSymbol } from "@/constant/credits";
import { cn } from "@/lib/utils";
import { fetchCurrentUser } from "@/services/api/auth";
import { estimatePaymentCharge, paymentOptionsFromProviders, type PaymentOption } from "@/lib/payment-options";
import {
    createPaymentOrder,
    fetchMembershipStatus,
    fetchPaymentOrder,
    fetchPaymentProviders,
    fetchPublicPaymentSettings,
    fetchTopupProducts,
    formatYuan,
    redeemCode,
    refreshPaymentOrderPay,
    type MembershipStatus,
    type PaymentProviderOption,
    type TopupProduct,
} from "@/services/api/recharge";
import { fetchUserStorageGrants, storageGrantActive, storageGrantSourceLabel, type UserStorageGrant } from "@/services/api/storage";
import { useUserStore } from "@/stores/use-user-store";

const POLL_MS = 2000;
const QR_SECONDS = 300;

type PayModalState = {
    orderId: string;
    qrCode: string;
    productName: string;
    amountFen: number;
};

export type RechargeTab = "credits" | "storage" | "membership";

const MICRO = 1_000_000;
const SALE_STATUS_TEXT: Record<string, string> = {
    upcoming: "尚未开售",
    ended: "已结束",
    sold_out: "已售罄",
    disabled: "已停售",
};

function formatCredits(micro: number) {
    return (micro / MICRO).toLocaleString("zh-CN", { maximumFractionDigits: 6 });
}

function formatMembershipEndsAt(value: string) {
    const date = new Date(value);
    if (Number.isNaN(date.getTime())) return value;
    return date.toLocaleString("zh-CN", { hour12: false });
}

function formatQrCountdown(seconds: number) {
    const m = Math.floor(seconds / 60);
    const s = seconds % 60;
    return `${m}:${String(s).padStart(2, "0")}`;
}

type RechargeViewProps = {
    compact?: boolean;
    initialTab?: RechargeTab;
};

export function RechargeView({ compact = false, initialTab = "credits" }: RechargeViewProps) {
    const { message } = App.useApp();
    const token = useUserStore((state) => state.token);
    const refreshToken = useUserStore((state) => state.refreshToken);
    const setSession = useUserStore((state) => state.setSession);

    const [tab, setTab] = useState<RechargeTab>(initialTab === "credits" ? "credits" : initialTab);
    const [packages, setPackages] = useState<TopupProduct[]>([]);
    const [storagePackages, setStoragePackages] = useState<TopupProduct[]>([]);
    const [membershipProducts, setMembershipProducts] = useState<TopupProduct[]>([]);
    const [membership, setMembership] = useState<MembershipStatus | null>(null);
    const [packagesLoading, setPackagesLoading] = useState(false);
    const [buyingId, setBuyingId] = useState<string | null>(null);
    const [payModal, setPayModal] = useState<PayModalState | null>(null);
    const [secondsLeft, setSecondsLeft] = useState(QR_SECONDS);
    const [refreshingQr, setRefreshingQr] = useState(false);
    const [redeemValue, setRedeemValue] = useState("");
    const [redeeming, setRedeeming] = useState(false);
    const [providers, setProviders] = useState<PaymentProviderOption[]>([]);
    const [usdCnyRate, setUsdCnyRate] = useState("");
    const [selectedPayKey, setSelectedPayKey] = useState<string>("");
    const [storageGrants, setStorageGrants] = useState<UserStorageGrant[]>([]);

    const timerRef = useRef<ReturnType<typeof setInterval> | null>(null);
    const pollRef = useRef<ReturnType<typeof setInterval> | null>(null);

    const payOptions = useMemo(() => paymentOptionsFromProviders(providers), [providers]);
    const selectedPay = useMemo(
        () => payOptions.find((item) => item.key === selectedPayKey) || payOptions[0] || null,
        [payOptions, selectedPayKey],
    );

    useEffect(() => {
        if (!token) return;
        setPackagesLoading(true);
        void Promise.all([
            fetchTopupProducts(token, "credits").then(setPackages),
            fetchTopupProducts(token, "storage")
                .then(setStoragePackages)
                .catch(() => setStoragePackages([])),
            fetchTopupProducts(token, "membership")
                .then(setMembershipProducts)
                .catch(() => setMembershipProducts([])),
            fetchMembershipStatus(token)
                .then(setMembership)
                .catch(() => setMembership(null)),
            fetchPaymentProviders(token)
                .then(setProviders)
                .catch(() => setProviders([])),
            fetchPublicPaymentSettings(token)
                .then((settings) => setUsdCnyRate(settings.usdCnyRate || ""))
                .catch(() => setUsdCnyRate("")),
        ])
            .catch((e) => message.error(e instanceof Error ? e.message : "商品加载失败"))
            .finally(() => setPackagesLoading(false));
    }, [token, message]);

    useEffect(() => {
        if (!payOptions.length) {
            setSelectedPayKey("");
            return;
        }
        if (!payOptions.some((item) => item.key === selectedPayKey)) {
            setSelectedPayKey(payOptions[0].key);
        }
    }, [payOptions, selectedPayKey]);

    const stopTimers = useCallback(() => {
        if (timerRef.current) clearInterval(timerRef.current);
        if (pollRef.current) clearInterval(pollRef.current);
        timerRef.current = null;
        pollRef.current = null;
    }, []);

    const onPaid = useCallback(async () => {
        stopTimers();
        setPayModal(null);
        message.success("支付成功");
        if (token) {
            const me = await fetchCurrentUser(token);
            setSession(token, refreshToken, me);
        }
    }, [message, refreshToken, setSession, stopTimers, token]);

    const startPayFlow = useCallback(
        (state: PayModalState) => {
            stopTimers();
            setPayModal(state);
            setSecondsLeft(QR_SECONDS);
            timerRef.current = setInterval(() => {
                setSecondsLeft((s) => {
                    if (s <= 1) {
                        if (timerRef.current) clearInterval(timerRef.current);
                        return 0;
                    }
                    return s - 1;
                });
            }, 1000);
            pollRef.current = setInterval(() => {
                if (!token) return;
                void fetchPaymentOrder(token, state.orderId).then((order) => {
                    if (order.status === "credited") void onPaid();
                });
            }, POLL_MS);
        },
        [onPaid, stopTimers, token],
    );

    const chargeFor = useCallback(
        (amountFen: number, currency: string, option: PaymentOption | null) => {
            if (!option) return null;
            return estimatePaymentCharge(amountFen, currency || "CNY", option.settlementCurrency, usdCnyRate);
        },
        [usdCnyRate],
    );

    const buy = async (productId: string, name: string, amountFen: number, currency = "CNY") => {
        if (!token) return;
        if (!selectedPay) {
            message.error("暂无可用支付渠道，请先在后台启用支付宝或微信");
            return;
        }
        const estimated = chargeFor(amountFen, currency, selectedPay);
        if (!estimated) {
            message.error("当前支付方式无法换算该商品币种，请选择其他渠道或联系管理员配置汇率");
            return;
        }
        setBuyingId(productId);
        try {
            const idempotencyKey =
                typeof crypto !== "undefined" && "randomUUID" in crypto
                    ? crypto.randomUUID()
                    : `pay-${Date.now()}-${Math.random().toString(36).slice(2)}`;
            const res = await createPaymentOrder(
                token,
                productId,
                selectedPay.providerId,
                idempotencyKey,
                selectedPay.method,
            );
            startPayFlow({
                orderId: res.orderId,
                qrCode: res.qrCode,
                productName: name,
                amountFen: estimated.amountFen,
            });
        } catch (e) {
            message.error(e instanceof Error ? e.message : "创建订单失败");
        } finally {
            setBuyingId(null);
        }
    };

    const refreshQr = async () => {
        if (!token || !payModal) return;
        setRefreshingQr(true);
        try {
            const res = await refreshPaymentOrderPay(token, payModal.orderId);
            startPayFlow({ ...payModal, orderId: res.orderId, qrCode: res.qrCode });
        } catch (e) {
            message.error(e instanceof Error ? e.message : "刷新失败");
        } finally {
            setRefreshingQr(false);
        }
    };

    const onRedeem = async () => {
        if (!token || !redeemValue.trim()) return;
        setRedeeming(true);
        try {
            const result = await redeemCode(token, redeemValue.trim());
            message.success(`兑换成功，到账 ${result.amountCredits} 算力`);
            setRedeemValue("");
            const me = await fetchCurrentUser(token);
            setSession(token, refreshToken, me);
        } catch (e) {
            message.error(e instanceof Error ? e.message : "兑换失败");
        } finally {
            setRedeeming(false);
        }
    };

    useEffect(() => () => stopTimers(), [stopTimers]);

    const membershipCards = membershipProducts;
    const forceStorageTab = initialTab === "storage";
    const storageOpen = forceStorageTab || membership?.storageSalesEnabled === true;
    const { usage: storageUsage, loading: storageUsageLoading } = useUserStorageUsage(tab === "storage");
    const membershipOpen = membership?.salesEnabled === true;
    const tabs = useMemo(() => {
        const items: { key: RechargeTab; label: string }[] = [{ key: "credits", label: "算力" }];
        if (storageOpen) items.push({ key: "storage", label: "存储" });
        if (membershipOpen) items.push({ key: "membership", label: "会员" });
        return items;
    }, [storageOpen, membershipOpen]);

    useEffect(() => {
        if (tabs.some((item) => item.key === initialTab)) setTab(initialTab);
    }, [initialTab, tabs]);

    useEffect(() => {
        if (!tabs.some((item) => item.key === tab)) setTab("credits");
    }, [tabs, tab]);

    useEffect(() => {
        if (!token || tab !== "storage") return;
        let cancelled = false;
        void fetchUserStorageGrants(token)
            .then((items) => {
                if (!cancelled) setStorageGrants(items);
            })
            .catch(() => {
                if (!cancelled) setStorageGrants([]);
            });
        return () => {
            cancelled = true;
        };
    }, [token, tab]);

    return (
        <div className={compact ? undefined : "mx-auto max-w-7xl p-4 md:p-8"}>
            {!compact ? (
                <div className="mb-5 flex flex-wrap items-start justify-between gap-3">
                    <div className="min-w-0">
                        <h1 className="m-0 text-xl font-semibold tracking-tight text-stone-950 dark:text-stone-100">充值中心</h1>
                        <p className="mt-1 mb-0 text-sm text-stone-500 dark:text-stone-400">算力、存储扩容与会员，扫码支付即时到账</p>
                    </div>
                    {tab === "credits" ? (
                        <div className="flex min-w-[240px] gap-2">
                            <Input placeholder="输入兑换码" value={redeemValue} onChange={(e) => setRedeemValue(e.target.value)} onPressEnter={() => void onRedeem()} />
                            <Button loading={redeeming} onClick={() => void onRedeem()}>
                                兑换
                            </Button>
                        </div>
                    ) : null}
                </div>
            ) : (
                <div className="mb-4 flex flex-wrap items-start justify-between gap-3">
                    <div className="min-w-0">
                        <div className="text-base font-semibold text-stone-950 dark:text-stone-100">充值中心</div>
                        <div className="mt-1 text-xs text-stone-500">选择支付方式后扫码支付</div>
                    </div>
                    {tab === "credits" ? (
                        <div className="flex min-w-[240px] gap-2">
                            <Input placeholder="输入兑换码" value={redeemValue} onChange={(e) => setRedeemValue(e.target.value)} onPressEnter={() => void onRedeem()} />
                            <Button loading={redeeming} onClick={() => void onRedeem()}>
                                兑换
                            </Button>
                        </div>
                    ) : null}
                </div>
            )}

            {tabs.length > 1 ? (
                <div className="mb-4 flex gap-1 rounded-lg border border-stone-200 bg-stone-50 p-1 dark:border-stone-800 dark:bg-stone-900">
                    {tabs.map((item) => (
                        <button
                            key={item.key}
                            type="button"
                            className={cn(
                                "flex-1 rounded-md px-3 py-2 text-sm font-medium transition",
                                tab === item.key ? "bg-white text-stone-950 shadow-sm dark:bg-stone-950 dark:text-stone-100" : "text-stone-500 hover:text-stone-800 dark:hover:text-stone-200",
                            )}
                            onClick={() => setTab(item.key)}
                        >
                            {item.label}
                        </button>
                    ))}
                </div>
            ) : null}

            {payOptions.length > 0 ? (
                <div className="mb-4 flex flex-wrap gap-2">
                    {payOptions.map((option) => (
                        <button
                            key={option.key}
                            type="button"
                            className={cn(
                                "rounded-lg border px-3 py-2 text-sm transition",
                                selectedPay?.key === option.key
                                    ? "border-stone-900 bg-stone-900 text-white dark:border-stone-100 dark:bg-stone-100 dark:text-stone-950"
                                    : "border-stone-200 bg-white text-stone-700 hover:border-stone-400 dark:border-stone-800 dark:bg-stone-950 dark:text-stone-300",
                            )}
                            onClick={() => setSelectedPayKey(option.key)}
                        >
                            {option.name}
                        </button>
                    ))}
                </div>
            ) : null}

            {tab === "membership" && membershipOpen ? (
                <div className="mb-5 flex flex-wrap items-baseline gap-x-6 gap-y-1 rounded-xl border border-stone-200 bg-white px-5 py-4 text-sm dark:border-stone-800 dark:bg-stone-950">
                    {membership?.endsAt ? (
                        <div className="text-stone-950 dark:text-stone-100">
                            当前会员
                            <span className="text-stone-500 dark:text-stone-400">，至 {formatMembershipEndsAt(membership.endsAt)}</span>
                        </div>
                    ) : (
                        <div className="text-stone-500 dark:text-stone-400">尚未开通会员</div>
                    )}
                </div>
            ) : null}

            <Spin spinning={packagesLoading}>
                {tab === "credits" ? (
                    <PackageGrid
                        compact={compact}
                        empty={!packagesLoading && packages.length === 0}
                        buyingId={buyingId}
                        items={packages.map((pkg) => ({
                            id: pkg.id,
                            name: pkg.name,
                            amountFen: pkg.amountFen,
                            marketingText: pkg.description,
                            canPurchase: pkg.canPurchase !== false,
                            detail: (
                                <span className="inline-flex items-center gap-1 font-medium tabular-nums">
                                    <CreditSymbol className="text-sm" />
                                    {formatCredits(pkg.creditsMicrocredits)} 算力
                                </span>
                            ),
                            footer: pkg.canPurchase === false ? SALE_STATUS_TEXT[pkg.saleStatus || ""] || "当前不可购买" : "购买后立即到账",
                            onBuy: () => void buy(pkg.id, pkg.name, pkg.amountFen, pkg.currency),
                            buyDisabled: !selectedPay || !chargeFor(pkg.amountFen, pkg.currency, selectedPay),
                        }))}
                    />
                ) : null}

                {tab === "storage" ? (
                    <div className="space-y-4">
                        <StorageGrantSummary usage={storageUsage} loading={storageUsageLoading} grants={storageGrants} />
                    <PackageGrid
                        compact={compact}
                        empty={!packagesLoading && storagePackages.length === 0}
                        emptyText="暂无存储套餐"
                        buyingId={buyingId}
                        items={storagePackages.map((pkg) => ({
                            id: pkg.id,
                            name: pkg.name,
                            amountFen: pkg.amountFen,
                            marketingText: pkg.description,
                            canPurchase: pkg.canPurchase !== false,
                            detail: (
                                <>
                                    <span className="font-medium tabular-nums">{formatStorageBytes(pkg.storageBytes)}</span>
                                    <span className="text-stone-500">{pkg.storageDurationDays > 0 ? `${pkg.storageDurationDays} 天` : "永久"}</span>
                                </>
                            ),
                            footer: pkg.canPurchase === false ? SALE_STATUS_TEXT[pkg.saleStatus || ""] || "当前不可购买" : "购买后立即扩容账号文件容量",
                            onBuy: () => void buy(pkg.id, pkg.name, pkg.amountFen, pkg.currency),
                            buyDisabled: !selectedPay || !chargeFor(pkg.amountFen, pkg.currency, selectedPay),
                        }))}
                    />
                    </div>
                ) : null}

                {tab === "membership" ? (
                    <PackageGrid
                        compact={compact}
                        empty={!packagesLoading && membershipCards.length === 0}
                        emptyText={membership && !membership.salesEnabled ? "会员销售未开放" : "暂无可用会员卡"}
                        buyingId={buyingId}
                        items={membershipCards.map((pkg) => {
                            const days = pkg.membershipDays || 0;
                            const credits = pkg.creditsMicrocredits > 0 ? formatCredits(pkg.creditsMicrocredits) : "";
                            return {
                                id: pkg.id,
                                name: pkg.name,
                                amountFen: pkg.amountFen,
                                marketingText: pkg.description,
                                canPurchase: pkg.canPurchase !== false,
                                detail: (
                                    <>
                                        <span className="font-medium">{days > 0 ? `${days} 天` : "会员"}</span>
                                        {pkg.membershipGroup ? <span className="text-stone-500">{pkg.membershipGroup}</span> : null}
                                    </>
                                ),
                                footer:
                                    pkg.canPurchase === false
                                        ? SALE_STATUS_TEXT[pkg.saleStatus || ""] || "当前不可购买"
                                        : credits
                                          ? `含到账算力 ${credits}`
                                          : "开通会员权益",
                                onBuy: () => void buy(pkg.id, pkg.name, pkg.amountFen, pkg.currency),
                                buyDisabled: !selectedPay || !chargeFor(pkg.amountFen, pkg.currency, selectedPay),
                            };
                        })}
                    />
                ) : null}
            </Spin>

            <Modal
                open={!!payModal}
                title={`${selectedPay?.name || "扫码"}支付`}
                onCancel={() => {
                    stopTimers();
                    setPayModal(null);
                }}
                footer={null}
                destroyOnHidden
            >
                {payModal ? (
                    <div className="flex flex-col items-center gap-4 py-2">
                        <div className="text-center text-sm text-stone-600 dark:text-stone-300">
                            <div className="font-medium text-stone-950 dark:text-stone-100">{payModal.productName}</div>
                            <div className="mt-1 text-base font-semibold tabular-nums text-stone-950 dark:text-stone-100">{formatYuan(payModal.amountFen)}</div>
                        </div>
                        <QRCode value={payModal.qrCode} size={200} status={secondsLeft > 0 ? "active" : "expired"} />
                        <p className="m-0 text-sm text-stone-500 dark:text-stone-400">{secondsLeft > 0 ? `二维码 ${formatQrCountdown(secondsLeft)} 内有效，请扫码支付` : "二维码已过期"}</p>
                        {secondsLeft === 0 ? (
                            <Button type="primary" loading={refreshingQr} onClick={() => void refreshQr()}>
                                刷新二维码
                            </Button>
                        ) : null}
                    </div>
                ) : null}
            </Modal>
        </div>
    );
}

function StorageGrantSummary({ usage, loading, grants }: { usage: ReturnType<typeof useUserStorageUsage>["usage"]; loading: boolean; grants: UserStorageGrant[] }) {
    const active = grants.filter((grant) => storageGrantActive(grant));
    const shown = active.slice(0, 4);
    return (
        <div className="rounded-xl border border-stone-200 bg-white px-5 py-4 dark:border-stone-800 dark:bg-stone-950">
            <StorageCapacityBar
                loading={loading}
                usedBytes={usage?.bytes ?? 0}
                quotaBytes={usage?.quotaBytes ?? 0}
                grantedBytes={usage?.grantedBytes ?? 0}
                unlimited={usage?.unlimited}
                overLimit={usage?.overLimit}
                readOnly={usage?.readOnly}
                readOnlyAt={usage?.readOnlyAt}
            />
            {shown.length ? (
                <ul className="mt-3 mb-0 space-y-1 text-xs text-stone-600 dark:text-stone-300" aria-label="生效中的扩容">
                    {shown.map((grant) => (
                        <li key={grant.id}>
                            +{formatStorageBytes(grant.bytes)} · {grant.expiresAt ? `${formatGrantDate(grant.expiresAt)} 到期` : "永久"} · {storageGrantSourceLabel(grant)}
                        </li>
                    ))}
                    {active.length > 4 ? <li>另有 {active.length - 4} 条生效扩容</li> : null}
                </ul>
            ) : (
                <p className="mt-3 mb-0 text-xs text-stone-400">暂无生效中的扩容</p>
            )}
        </div>
    );
}

function formatGrantDate(value: string) {
    const date = new Date(value);
    if (Number.isNaN(date.getTime())) return value;
    return date.toLocaleString("zh-CN", { hour12: false });
}

type GridItem = {
    id: string;
    name: string;
    amountFen: number;
    marketingText?: string;
    canPurchase?: boolean;
    buyDisabled?: boolean;
    detail: React.ReactNode;
    footer: string;
    onBuy: () => void;
};

function PackageGrid({ compact, empty, emptyText = "暂无可用商品", buyingId, items }: { compact: boolean; empty: boolean; emptyText?: string; buyingId: string | null; items: GridItem[] }) {
    if (empty) {
        return <div className="rounded-xl border border-stone-200 bg-white px-5 py-10 text-center text-sm text-stone-500 dark:border-stone-800 dark:bg-stone-950 dark:text-stone-400">{emptyText}</div>;
    }
    return (
        <div className={cn("grid grid-cols-1 gap-4 sm:grid-cols-2", compact ? "lg:grid-cols-2" : "lg:grid-cols-4")}>
            {items.map((pkg) => {
                return (
                    <article key={pkg.id} className="relative flex h-full flex-col rounded-xl border border-stone-200 bg-white p-5 dark:border-stone-800 dark:bg-stone-950">
                        <h2 className="m-0 text-base font-semibold text-stone-950 dark:text-stone-100">{pkg.name}</h2>
                        <div className="mt-4 flex items-baseline gap-2">
                            <span className="text-2xl font-semibold tabular-nums tracking-tight text-stone-950 dark:text-stone-100">{formatYuan(pkg.amountFen)}</span>
                        </div>
                        <div className="mt-3 flex flex-wrap items-center gap-x-3 gap-y-1 text-sm text-stone-700 dark:text-stone-300">{pkg.detail}</div>
                        {pkg.marketingText ? <p className="mt-3 mb-0 flex-1 whitespace-pre-wrap text-xs leading-5 text-stone-500 dark:text-stone-400">{pkg.marketingText}</p> : <div className="flex-1" />}
                        <p className="mt-3 mb-0 text-xs text-stone-400 dark:text-stone-500">{pkg.footer}</p>
                        <Button
                            type="primary"
                            block
                            className="mt-4"
                            loading={buyingId === pkg.id}
                            disabled={pkg.canPurchase === false || !!pkg.buyDisabled || (buyingId !== null && buyingId !== pkg.id)}
                            onClick={pkg.onBuy}
                        >
                            {pkg.canPurchase === false ? "不可购买" : pkg.buyDisabled ? "不可用该支付方式" : "购买"}
                        </Button>
                    </article>
                );
            })}
        </div>
    );
}
