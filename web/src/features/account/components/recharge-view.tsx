import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { useMutation, useQuery } from "@tanstack/react-query";
import { App, Spin } from "antd";

import { CreditSymbol } from "@/shared/constant/credits";
import { useUserStorageUsage } from "@/shared/hooks/use-user-storage-usage";
import { formatMicroCredits } from "@/shared/lib/credit-ledger";
import { formatStorageBytes } from "@/shared/lib/storage-format";
import { cn } from "@/shared/lib/utils";
import {
    estimatePaymentCharge,
    paymentOptionsFromProviders,
    unavailablePaymentProviders,
    type PaymentOption,
} from "@/features/account/lib/payment-options";
import {
    createPaymentOrder,
    fetchMembershipStatus,
    fetchPaymentProviders,
    fetchPublicPaymentSettings,
    fetchTopupProducts,
} from "@/features/account/services/api/recharge";
import { fetchUserStorageGrants } from "@/features/account/services/api/storage";
import { useUserStore } from "@/shared/stores/use-user-store";
import { PackageGrid, StorageGrantSummary } from "./recharge-parts";
import { DEFAULT_QR_SECONDS, RechargePayModal, type PayModalState } from "./recharge-pay-modal";
import { RechargeRedeemBar } from "./recharge-redeem-bar";

export type RechargeTab = "credits" | "storage" | "membership";

const SALE_STATUS_TEXT: Record<string, string> = {
    upcoming: "尚未开售",
    ended: "已结束",
    sold_out: "已售罄",
    disabled: "已停售",
};

function formatMembershipEndsAt(value: string) {
    const date = new Date(value);
    if (Number.isNaN(date.getTime())) return value;
    return date.toLocaleString("zh-CN", { hour12: false });
}

type RechargeViewProps = {
    compact?: boolean;
    initialTab?: RechargeTab;
};

type BuyOrderVariables = {
    productId: string;
    name: string;
    estimatedAmountFen: number;
    estimatedCurrency: string;
    providerId: string;
    method?: string;
    checkoutMode: string;
    fallbackSeconds: number;
};

export function RechargeView({ compact = false, initialTab = "credits" }: RechargeViewProps) {
    const { message } = App.useApp();
    const token = useUserStore((state) => state.user?.id ?? "");

    const [selectedTab, setSelectedTab] = useState<RechargeTab>(initialTab);
    const [selectedPayKey, setSelectedPayKey] = useState("");
    const [payModal, setPayModal] = useState<PayModalState | null>(null);

    const buyLockRef = useRef(false);
    const idempotencyRef = useRef<{ fingerprint: string; key: string } | null>(null);
    const lastErrorRef = useRef<unknown>(null);

    const creditsProductsQuery = useQuery({
        queryKey: ["account", "recharge", "products", "credits", token],
        queryFn: ({ signal }) => fetchTopupProducts("credits", signal),
        enabled: Boolean(token),
    });
    const storageProductsQuery = useQuery({
        queryKey: ["account", "recharge", "products", "storage", token],
        queryFn: ({ signal }) => fetchTopupProducts("storage", signal),
        enabled: Boolean(token),
    });
    const membershipProductsQuery = useQuery({
        queryKey: ["account", "recharge", "products", "membership", token],
        queryFn: ({ signal }) => fetchTopupProducts("membership", signal),
        enabled: Boolean(token),
    });
    const membershipQuery = useQuery({
        queryKey: ["account", "recharge", "membership", token],
        queryFn: ({ signal }) => fetchMembershipStatus(signal),
        enabled: Boolean(token),
    });
    const providersQuery = useQuery({
        queryKey: ["account", "recharge", "providers", token],
        queryFn: ({ signal }) => fetchPaymentProviders(signal),
        enabled: Boolean(token),
    });
    const paymentSettingsQuery = useQuery({
        queryKey: ["account", "recharge", "payment-settings", token],
        queryFn: ({ signal }) => fetchPublicPaymentSettings(signal),
        enabled: Boolean(token),
    });

    useEffect(() => {
        if (!creditsProductsQuery.error || creditsProductsQuery.error === lastErrorRef.current) return;
        lastErrorRef.current = creditsProductsQuery.error;
        message.error(creditsProductsQuery.error instanceof Error ? creditsProductsQuery.error.message : "商品加载失败");
    }, [creditsProductsQuery.error, message]);

    const packages = creditsProductsQuery.data ?? [];
    const storagePackages = storageProductsQuery.data ?? [];
    const membershipCards = membershipProductsQuery.data ?? [];
    const membership = membershipQuery.data ?? null;
    const providers = providersQuery.data ?? [];
    const usdCnyRate = paymentSettingsQuery.data?.usdCnyRate ?? "";
    const packagesLoading = Boolean(token) && (creditsProductsQuery.isPending || providersQuery.isPending);

    const payOptions = useMemo(() => paymentOptionsFromProviders(providers), [providers]);
    const unavailableProviders = useMemo(() => unavailablePaymentProviders(providers), [providers]);
    const selectedPay = useMemo(
        () => payOptions.find((item) => item.key === selectedPayKey) || payOptions[0] || null,
        [payOptions, selectedPayKey],
    );

    const forceStorageTab = initialTab === "storage";
    const storageOpen = forceStorageTab || membership?.storageSalesEnabled === true;
    const membershipOpen = membership?.salesEnabled === true;
    const tabs = useMemo(() => {
        const items: { key: RechargeTab; label: string }[] = [{ key: "credits", label: "算力" }];
        if (storageOpen) items.push({ key: "storage", label: "存储" });
        if (membershipOpen) items.push({ key: "membership", label: "会员" });
        return items;
    }, [storageOpen, membershipOpen]);

    const activeTab: RechargeTab = tabs.some((item) => item.key === selectedTab)
        ? selectedTab
        : tabs.some((item) => item.key === initialTab)
          ? initialTab
          : "credits";

    const { usage: storageUsage, loading: storageUsageLoading } = useUserStorageUsage(activeTab === "storage");
    const storageGrantsQuery = useQuery({
        queryKey: ["account", "recharge", "storage-grants", token],
        queryFn: ({ signal }) => fetchUserStorageGrants(signal),
        enabled: Boolean(token && activeTab === "storage"),
    });
    const storageGrants = storageGrantsQuery.data ?? [];

    const chargeFor = useCallback(
        (amountFen: number, currency: string, option: PaymentOption | null) => {
            if (!option) return null;
            return estimatePaymentCharge(amountFen, currency || "CNY", option.settlementCurrency, usdCnyRate);
        },
        [usdCnyRate],
    );

    const buyMutation = useMutation({
        mutationFn: async (input: BuyOrderVariables) => {
            // 同一商品/渠道/方式在未成功拉起收银台前复用幂等键，重试（超时、网络抖动）不会重复建单。
            const fingerprint = `${input.productId}|${input.providerId}|${input.method ?? ""}`;
            if (idempotencyRef.current?.fingerprint !== fingerprint) {
                idempotencyRef.current = {
                    fingerprint,
                    key:
                        typeof crypto !== "undefined" && "randomUUID" in crypto
                            ? crypto.randomUUID()
                            : `pay-${Date.now()}-${Math.random().toString(36).slice(2)}`,
                };
            }
            const res = await createPaymentOrder(input.productId, input.providerId, idempotencyRef.current.key, input.method);
            idempotencyRef.current = null;
            return { res, input };
        },
        onSuccess: ({ res, input }) => {
            setPayModal({
                orderId: res.orderId,
                qrCode: res.qrCode,
                checkoutMode: res.checkoutMode || input.checkoutMode,
                productName: input.name,
                amountFen: input.estimatedAmountFen,
                currency: input.estimatedCurrency,
                deadlineMs: Date.now() + input.fallbackSeconds * 1000,
            });
        },
        onError: (error) => {
            message.error(error instanceof Error ? error.message : "创建订单失败");
        },
    });

    const buy = (productId: string, name: string, amountFen: number, currency = "CNY") => {
        if (!token || buyLockRef.current || buyMutation.isPending) return;
        if (!selectedPay) {
            message.error("暂无可用支付渠道，请先在后台启用支付宝或微信");
            return;
        }
        const estimated = chargeFor(amountFen, currency, selectedPay);
        if (!estimated) {
            message.error("当前支付方式无法换算该商品币种，请选择其他渠道或联系管理员配置汇率");
            return;
        }
        const fallbackSeconds =
            selectedPay.closeAfterMinutes && selectedPay.closeAfterMinutes > 0
                ? selectedPay.closeAfterMinutes * 60
                : DEFAULT_QR_SECONDS;
        buyLockRef.current = true;
        void buyMutation
            .mutateAsync({
                productId,
                name,
                estimatedAmountFen: estimated.amountFen,
                estimatedCurrency: estimated.currency,
                providerId: selectedPay.providerId,
                method: selectedPay.method,
                checkoutMode: selectedPay.checkoutMode || "qr_code",
                fallbackSeconds,
            })
            .finally(() => {
                buyLockRef.current = false;
            });
    };

    const buyingId = buyMutation.isPending ? buyMutation.variables?.productId ?? null : null;
    const fallbackCloseSeconds =
        selectedPay?.closeAfterMinutes && selectedPay.closeAfterMinutes > 0
            ? selectedPay.closeAfterMinutes * 60
            : DEFAULT_QR_SECONDS;

    return (
        <div className={compact ? undefined : "mx-auto max-w-7xl p-4 md:p-8"}>
            <div className={cn("flex flex-wrap items-start justify-between gap-3", compact ? "mb-4" : "mb-5")}>
                <div className="min-w-0">
                    {compact ? (
                        <>
                            <div className="text-base font-semibold text-zinc-950 dark:text-zinc-100">充值中心</div>
                            <div className="mt-1 text-xs text-zinc-500">选择支付方式后扫码支付</div>
                        </>
                    ) : (
                        <>
                            <h1 className="m-0 text-xl font-semibold tracking-tight text-zinc-950 dark:text-zinc-100">充值中心</h1>
                            <p className="mt-1 mb-0 text-sm text-zinc-500 dark:text-zinc-400">算力、存储扩容与会员，扫码支付即时到账</p>
                        </>
                    )}
                </div>
                {activeTab === "credits" ? <RechargeRedeemBar token={token} /> : null}
            </div>

            {tabs.length > 1 ? (
                <div className="mb-4 flex gap-1 rounded-lg border border-zinc-200 bg-zinc-50 p-1 dark:border-zinc-800 dark:bg-zinc-900">
                    {tabs.map((item) => (
                        <button
                            key={item.key}
                            type="button"
                            className={cn(
                                "flex-1 rounded-md px-3 py-2 text-sm font-medium transition",
                                activeTab === item.key
                                    ? "bg-white text-zinc-950 shadow-sm dark:bg-zinc-950 dark:text-zinc-100"
                                    : "text-zinc-500 hover:text-zinc-800 dark:hover:text-zinc-200",
                            )}
                            onClick={() => setSelectedTab(item.key)}
                        >
                            {item.label}
                        </button>
                    ))}
                </div>
            ) : null}

            {unavailableProviders.length > 0 ? (
                <div
                    role="status"
                    className="mb-4 rounded-lg border border-amber-200 bg-amber-50 px-3 py-2 text-xs text-amber-800 dark:border-amber-900 dark:bg-amber-950/40 dark:text-amber-200"
                >
                    支付渠道升级中，暂不可用：{unavailableProviders.map((provider) => provider.name).join("、")}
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
                                    ? "border-zinc-900 bg-zinc-900 text-white dark:border-zinc-100 dark:bg-zinc-100 dark:text-zinc-950"
                                    : "border-zinc-200 bg-white text-zinc-700 hover:border-zinc-400 dark:border-zinc-800 dark:bg-zinc-950 dark:text-zinc-300",
                            )}
                            onClick={() => setSelectedPayKey(option.key)}
                        >
                            {option.name}
                        </button>
                    ))}
                </div>
            ) : null}

            {activeTab === "membership" && membershipOpen ? (
                <div className="mb-5 flex flex-wrap items-baseline gap-x-6 gap-y-1 rounded-xl border border-zinc-200 bg-white px-5 py-4 text-sm dark:border-zinc-800 dark:bg-zinc-950">
                    {membership?.endsAt ? (
                        <div className="text-zinc-950 dark:text-zinc-100">
                            当前会员
                            <span className="text-zinc-500 dark:text-zinc-400">，至 {formatMembershipEndsAt(membership.endsAt)}</span>
                        </div>
                    ) : (
                        <div className="text-zinc-500 dark:text-zinc-400">尚未开通会员</div>
                    )}
                </div>
            ) : null}

            <Spin spinning={packagesLoading}>
                {activeTab === "credits" ? (
                    <PackageGrid
                        compact={compact}
                        empty={!packagesLoading && packages.length === 0}
                        buyingId={buyingId}
                        items={packages.map((pkg) => ({
                            id: pkg.id,
                            name: pkg.name,
                            amountFen: pkg.amountFen,
                            currency: pkg.currency,
                            marketingText: pkg.description,
                            canPurchase: pkg.canPurchase !== false,
                            detail: (
                                <span className="inline-flex items-center gap-1 font-medium tabular-nums">
                                    <CreditSymbol className="text-sm" />
                                    {formatMicroCredits(pkg.creditsMicrocredits)} 算力
                                </span>
                            ),
                            footer: pkg.canPurchase === false ? SALE_STATUS_TEXT[pkg.saleStatus || ""] || "当前不可购买" : "购买后立即到账",
                            onBuy: () => buy(pkg.id, pkg.name, pkg.amountFen, pkg.currency),
                            buyDisabled: !selectedPay || !chargeFor(pkg.amountFen, pkg.currency, selectedPay),
                        }))}
                    />
                ) : null}

                {activeTab === "storage" ? (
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
                                currency: pkg.currency,
                                marketingText: pkg.description,
                                canPurchase: pkg.canPurchase !== false,
                                detail: (
                                    <>
                                        <span className="font-medium tabular-nums">{formatStorageBytes(pkg.storageBytes)}</span>
                                        <span className="text-zinc-500">{pkg.storageDurationDays > 0 ? `${pkg.storageDurationDays} 天` : "永久"}</span>
                                    </>
                                ),
                                footer: pkg.canPurchase === false ? SALE_STATUS_TEXT[pkg.saleStatus || ""] || "当前不可购买" : "购买后立即扩容账号文件容量",
                                onBuy: () => buy(pkg.id, pkg.name, pkg.amountFen, pkg.currency),
                                buyDisabled: !selectedPay || !chargeFor(pkg.amountFen, pkg.currency, selectedPay),
                            }))}
                        />
                    </div>
                ) : null}

                {activeTab === "membership" ? (
                    <PackageGrid
                        compact={compact}
                        empty={!packagesLoading && membershipCards.length === 0}
                        emptyText={membership && !membership.salesEnabled ? "会员销售未开放" : "暂无可用会员卡"}
                        buyingId={buyingId}
                        items={membershipCards.map((pkg) => {
                            const days = pkg.membershipDays || 0;
                            const credits = pkg.creditsMicrocredits > 0 ? formatMicroCredits(pkg.creditsMicrocredits) : "";
                            return {
                                id: pkg.id,
                                name: pkg.name,
                                amountFen: pkg.amountFen,
                                currency: pkg.currency,
                                marketingText: pkg.description,
                                canPurchase: pkg.canPurchase !== false,
                                detail: (
                                    <>
                                        <span className="font-medium">{days > 0 ? `${days} 天` : "会员"}</span>
                                        {pkg.membershipGroup ? <span className="text-zinc-500">{pkg.membershipGroup}</span> : null}
                                    </>
                                ),
                                footer:
                                    pkg.canPurchase === false
                                        ? SALE_STATUS_TEXT[pkg.saleStatus || ""] || "当前不可购买"
                                        : credits
                                          ? `含到账算力 ${credits}`
                                          : "开通会员权益",
                                onBuy: () => buy(pkg.id, pkg.name, pkg.amountFen, pkg.currency),
                                buyDisabled: !selectedPay || !chargeFor(pkg.amountFen, pkg.currency, selectedPay),
                            };
                        })}
                    />
                ) : null}
            </Spin>

            <RechargePayModal
                token={token}
                payModal={payModal}
                providerName={selectedPay?.name}
                fallbackCloseSeconds={fallbackCloseSeconds}
                onUpdateModal={setPayModal}
                onClose={() => setPayModal(null)}
            />
        </div>
    );
}
