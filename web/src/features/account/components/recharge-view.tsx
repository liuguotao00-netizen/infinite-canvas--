import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import { useNavigate } from "react-router";
import { useMutation, useQuery } from "@tanstack/react-query";
import { App, Spin } from "antd";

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
    type TopupProduct,
} from "@/features/account/services/api/recharge";
import { useUserStore } from "@/shared/stores/use-user-store";
import {
    formatCreditUnitPrice,
    formatProductRuleSummary,
    PackageGrid,
    type RechargeCardItem,
} from "./recharge-parts";
import {
    DEFAULT_QR_SECONDS,
    RechargePayModal,
    type PayModalProductSummary,
    type PayModalState,
} from "./recharge-pay-modal";
import { RechargeRedeemModal } from "./recharge-redeem-bar";
import "./recharge-theater.css";

export type RechargeTab = "credits" | "storage" | "membership";

const MICRO = 1_000_000;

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

/** 挑选列表中的视觉主力位（当存在至少 2 个可购商品时高亮第 2 档作为主力推荐）。 */
function pickFeaturedProductId(list: TopupProduct[]): string | null {
    const purchasable = list.filter((item) => item.canPurchase !== false);
    if (purchasable.length < 2) return null;
    return purchasable[1]?.id ?? null;
}

/** 构造双栏收银弹窗左侧展示的商品摘要与余额/容量推演上下文。 */
function buildProductSummary(
    product: TopupProduct,
    currentCredits: number,
    storageUsage: ReturnType<typeof useUserStorageUsage>["usage"],
): PayModalProductSummary {
    const ruleText = formatProductRuleSummary(product);
    if (product.kind === "storage") {
        const durationLabel = product.storageDurationDays > 0 ? `${product.storageDurationDays} 天有效` : "永久有效";
        return {
            kind: "storage",
            name: product.name,
            contentText: `+${formatStorageBytes(product.storageBytes)}`,
            durationLabel,
            ruleText,
            currentQuotaBytes: storageUsage?.quotaBytes ?? 0,
            addedStorageBytes: product.storageBytes,
            unlimitedStorage: storageUsage?.unlimited === true,
        };
    }
    if (product.kind === "membership") {
        const days = product.membershipDays || 0;
        const addedCredits = product.creditsMicrocredits > 0 ? Math.round(product.creditsMicrocredits / MICRO) : 0;
        return {
            kind: "membership",
            name: product.name,
            contentText: days > 0 ? `${days} 天会员权益` : "会员权益",
            durationLabel: days > 0 ? `${days} 天` : undefined,
            groupLabel: product.membershipGroup || undefined,
            ruleText: addedCredits > 0 ? `含到账算力 ${formatMicroCredits(product.creditsMicrocredits)}` : ruleText,
            currentCredits,
            addedCredits,
        };
    }
    return {
        kind: "credits",
        name: product.name,
        contentText: `${formatMicroCredits(product.creditsMicrocredits)} 算力`,
        ruleText,
        currentCredits,
        addedCredits: Math.round(product.creditsMicrocredits / MICRO),
    };
}

/** 充值中心：浅深双主题自适应主画布（无套娃外框）+ 精密微点阵卡片 + 双栏收银盒 + 兑换码弹窗。 */
export function RechargeView({ compact = false, initialTab = "credits" }: RechargeViewProps) {
    const navigate = useNavigate();
    const { message } = App.useApp();
    const user = useUserStore((state) => state.user);
    const token = user?.id ?? "";
    const credits = user?.credits ?? 0;

    const [selectedTab, setSelectedTab] = useState<RechargeTab>(initialTab);
    const [selectedPayKey, setSelectedPayKey] = useState("");
    const [checkoutOpen, setCheckoutOpen] = useState(false);
    const [checkoutProduct, setCheckoutProduct] = useState<TopupProduct | null>(null);
    const [checkoutError, setCheckoutError] = useState<string | null>(null);
    const [payModal, setPayModal] = useState<PayModalState | null>(null);
    const [redeemOpen, setRedeemOpen] = useState(false);

    const buyLockRef = useRef(false);
    const idempotencyRef = useRef<{ fingerprint: string; key: string } | null>(null);
    const lastErrorRef = useRef<unknown>(null);

    const tabBarRef = useRef<HTMLDivElement | null>(null);
    const tabButtonRefs = useRef<Partial<Record<RechargeTab, HTMLButtonElement | null>>>({});
    const [sliderStyle, setSliderStyle] = useState<{ left: number; width: number }>({ left: 0, width: 0 });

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
        if (storageOpen) items.push({ key: "storage", label: "云端存储" });
        if (membershipOpen) items.push({ key: "membership", label: "会员" });
        return items;
    }, [storageOpen, membershipOpen]);

    const activeTab: RechargeTab = tabs.some((item) => item.key === selectedTab)
        ? selectedTab
        : tabs.some((item) => item.key === initialTab)
          ? initialTab
          : "credits";

    const { usage: storageUsage } = useUserStorageUsage(activeTab === "storage");

    // 弹性滑块 Tab 位置同步
    useLayoutEffect(() => {
        const updateSlider = () => {
            const btn = tabButtonRefs.current[activeTab];
            if (!btn) return;
            setSliderStyle({ left: btn.offsetLeft, width: btn.offsetWidth });
        };
        updateSlider();
        window.addEventListener("resize", updateSlider);
        return () => window.removeEventListener("resize", updateSlider);
    }, [activeTab, tabs]);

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
            const res = await createPaymentOrder(
                input.productId,
                input.providerId,
                idempotencyRef.current.key,
                input.method,
            );
            idempotencyRef.current = null;
            return { res, input };
        },
        onSuccess: ({ res, input }) => {
            setCheckoutError(null);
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
            const msg = error instanceof Error ? error.message : "创建订单失败";
            setCheckoutError(msg);
            message.error(msg);
        },
    });

    /** 发起订单创建并打开/刷新双栏收银盒。 */
    const startOrderForOption = useCallback(
        (product: TopupProduct, option: PaymentOption | null) => {
            if (!token || buyLockRef.current || buyMutation.isPending) return;
            if (!option) {
                message.error("暂无可用支付渠道，请先在后台启用支付宝或微信");
                return;
            }
            const estimated = chargeFor(product.amountFen, product.currency || "CNY", option);
            if (!estimated) {
                const msg = "当前支付方式无法换算该商品币种，请选择其他渠道或联系管理员配置汇率";
                setCheckoutError(msg);
                message.error(msg);
                return;
            }
            const fallbackSeconds =
                option.closeAfterMinutes && option.closeAfterMinutes > 0
                    ? option.closeAfterMinutes * 60
                    : DEFAULT_QR_SECONDS;

            setCheckoutProduct(product);
            setCheckoutError(null);
            setCheckoutOpen(true);
            setPayModal((prev) =>
                prev && prev.productName === product.name
                    ? {
                          ...prev,
                          amountFen: estimated.amountFen,
                          currency: estimated.currency,
                      }
                    : null,
            );

            buyLockRef.current = true;
            void buyMutation
                .mutateAsync({
                    productId: product.id,
                    name: product.name,
                    estimatedAmountFen: estimated.amountFen,
                    estimatedCurrency: estimated.currency,
                    providerId: option.providerId,
                    method: option.method,
                    checkoutMode: option.checkoutMode || "qr_code",
                    fallbackSeconds,
                })
                .finally(() => {
                    buyLockRef.current = false;
                });
        },
        [buyMutation, chargeFor, message, token],
    );

    const handleBuyProduct = (product: TopupProduct) => {
        const preferred =
            selectedPay && chargeFor(product.amountFen, product.currency || "CNY", selectedPay)
                ? selectedPay
                : payOptions.find((opt) => Boolean(chargeFor(product.amountFen, product.currency || "CNY", opt))) ||
                  selectedPay;
        if (preferred && preferred.key !== selectedPayKey) {
            setSelectedPayKey(preferred.key);
        }
        startOrderForOption(product, preferred);
    };

    const handleSwitchChannelInModal = (option: PaymentOption) => {
        if (!checkoutProduct) return;
        setSelectedPayKey(option.key);
        startOrderForOption(checkoutProduct, option);
    };

    const handleCloseCheckout = () => {
        setCheckoutOpen(false);
        setPayModal(null);
        setCheckoutError(null);
    };

    const buyingId = buyMutation.isPending ? buyMutation.variables?.productId ?? null : null;
    const fallbackCloseSeconds =
        selectedPay?.closeAfterMinutes && selectedPay.closeAfterMinutes > 0
            ? selectedPay.closeAfterMinutes * 60
            : DEFAULT_QR_SECONDS;

    const creditsFeaturedId = useMemo(() => pickFeaturedProductId(packages), [packages]);
    const storageFeaturedId = useMemo(() => pickFeaturedProductId(storagePackages), [storagePackages]);
    const membershipFeaturedId = useMemo(() => pickFeaturedProductId(membershipCards), [membershipCards]);

    const currentItems: RechargeCardItem[] = useMemo(() => {
        if (activeTab === "credits") {
            return packages.map((pkg) => ({
                id: pkg.id,
                product: pkg,
                name: pkg.name,
                amountFen: pkg.amountFen,
                currency: pkg.currency || "CNY",
                subline: formatCreditUnitPrice(pkg.amountFen, pkg.currency || "CNY", pkg.creditsMicrocredits),
                primaryValue: formatMicroCredits(pkg.creditsMicrocredits),
                primaryUnit: "算力",
                description: pkg.description,
                featured: pkg.id === creditsFeaturedId,
                disabled: pkg.canPurchase === false || (buyingId !== null && buyingId !== pkg.id),
                buying: buyingId === pkg.id,
                onBuy: () => handleBuyProduct(pkg),
            }));
        }
        if (activeTab === "storage") {
            return storagePackages.map((pkg) => {
                const durationLabel = pkg.storageDurationDays > 0 ? `${pkg.storageDurationDays} 天有效` : "永久有效";
                return {
                    id: pkg.id,
                    product: pkg,
                    name: pkg.name,
                    amountFen: pkg.amountFen,
                    currency: pkg.currency || "CNY",
                    subline: pkg.storageDurationDays > 0 ? `有效期 ${pkg.storageDurationDays} 天` : "一次扩容永久保有",
                    primaryValue: formatStorageBytes(pkg.storageBytes),
                    primaryUnit: durationLabel,
                    description: pkg.description,
                    featured: pkg.id === storageFeaturedId,
                    disabled: pkg.canPurchase === false || (buyingId !== null && buyingId !== pkg.id),
                    buying: buyingId === pkg.id,
                    onBuy: () => handleBuyProduct(pkg),
                };
            });
        }
        return membershipCards.map((pkg) => {
            const days = pkg.membershipDays || 0;
            const bonusCredits = pkg.creditsMicrocredits > 0 ? formatMicroCredits(pkg.creditsMicrocredits) : "";
            return {
                id: pkg.id,
                product: pkg,
                name: pkg.name,
                amountFen: pkg.amountFen,
                currency: pkg.currency || "CNY",
                subline: bonusCredits ? `含 ${bonusCredits} 到账算力` : "开通会员专属权益",
                primaryValue: days > 0 ? `${days} 天` : "会员",
                primaryUnit: pkg.membershipGroup || "会员权益",
                description: pkg.description,
                featured: pkg.id === membershipFeaturedId,
                disabled: pkg.canPurchase === false || (buyingId !== null && buyingId !== pkg.id),
                buying: buyingId === pkg.id,
                onBuy: () => handleBuyProduct(pkg),
            };
        });
    }, [
        activeTab,
        buyingId,
        creditsFeaturedId,
        membershipCards,
        membershipFeaturedId,
        packages,
        storageFeaturedId,
        storagePackages,
    ]);

    const emptyText =
        activeTab === "storage"
            ? "暂无存储套餐"
            : activeTab === "membership"
              ? membership && !membership.salesEnabled
                  ? "会员销售未开放"
                  : "暂无可用会员卡"
              : "暂无可用算力套餐";

    const checkoutSummary = useMemo(
        () => (checkoutProduct ? buildProductSummary(checkoutProduct, credits, storageUsage) : null),
        [checkoutProduct, credits, storageUsage],
    );

    return (
        <div
            className={cn(
                "recharge-stage",
                compact ? "space-y-6" : "mx-auto w-full max-w-7xl space-y-8 px-4 py-7 sm:px-6 sm:py-10",
            )}
        >
            {/* 极纯净顶栏（直接铺在主画布，去掉套娃大黑框） */}
            <header className="flex flex-wrap items-center justify-between gap-4">
                <div
                    ref={tabBarRef}
                    className="relative inline-flex items-center rounded-full border border-zinc-200/90 bg-zinc-100/90 p-1 dark:border-white/10 dark:bg-white/[0.04]"
                >
                    {sliderStyle.width > 0 ? (
                        <div
                            aria-hidden
                            className="recharge-tab-slider pointer-events-none absolute top-1 bottom-1 left-0 rounded-full bg-white dark:bg-white"
                            style={{
                                width: `${sliderStyle.width}px`,
                                transform: `translateX(${sliderStyle.left}px)`,
                            }}
                        />
                    ) : null}
                    {tabs.map((item) => {
                        const active = activeTab === item.key;
                        return (
                            <button
                                key={item.key}
                                ref={(el) => {
                                    tabButtonRefs.current[item.key] = el;
                                }}
                                type="button"
                                className={cn(
                                    "relative z-10 cursor-pointer rounded-full border-0 !bg-transparent px-4 py-1.5 text-xs font-medium transition-colors duration-200",
                                    active
                                        ? "!text-zinc-950"
                                        : "!text-zinc-500 hover:!text-zinc-950 dark:!text-zinc-400 dark:hover:!text-white",
                                )}
                                onClick={() => setSelectedTab(item.key)}
                            >
                                {item.label}
                            </button>
                        );
                    })}
                </div>

                <div className="flex items-center gap-4 text-xs text-zinc-500 dark:text-zinc-400">
                    <button
                        type="button"
                        onClick={() => setRedeemOpen(true)}
                        className="cursor-pointer border-0 !bg-transparent p-0 text-xs !text-zinc-500 transition-colors hover:!text-zinc-950 dark:!text-zinc-400 dark:hover:!text-white"
                    >
                        兑换码
                    </button>
                    <span className="text-zinc-300 dark:text-white/15">·</span>
                    <button
                        type="button"
                        onClick={() => navigate("/account/billing")}
                        className="cursor-pointer border-0 !bg-transparent p-0 text-xs !text-zinc-500 transition-colors hover:!text-zinc-950 dark:!text-zinc-400 dark:hover:!text-white"
                    >
                        账单明细
                    </button>
                </div>
            </header>

            {unavailableProviders.length > 0 ? (
                <div
                    role="status"
                    className="border-l-2 border-amber-500 pl-3 text-xs text-amber-700 dark:border-amber-400/80 dark:text-amber-300/90"
                >
                    支付渠道升级中，暂不可用：{unavailableProviders.map((provider) => provider.name).join("、")}
                </div>
            ) : null}

            {/* 精密点阵聚光灯套餐矩阵 */}
            <Spin spinning={packagesLoading}>
                <PackageGrid
                    key={activeTab}
                    compact={compact}
                    empty={!packagesLoading && currentItems.length === 0}
                    emptyText={emptyText}
                    items={currentItems}
                />
            </Spin>

            {/* 浑然一体的双主题双栏收银盒 */}
            <RechargePayModal
                token={token}
                open={checkoutOpen}
                payModal={payModal}
                providerName={selectedPay?.name}
                providerIcon={selectedPay?.icon}
                providerPluginId={selectedPay?.providerId}
                fallbackCloseSeconds={fallbackCloseSeconds}
                productSummary={checkoutSummary}
                payOptions={payOptions}
                selectedPayKey={selectedPay?.key}
                switchingChannel={buyMutation.isPending}
                orderError={checkoutError}
                onSelectPayOption={handleSwitchChannelInModal}
                onUpdateModal={setPayModal}
                onClose={handleCloseCheckout}
            />

            {/* 双主题微点阵兑换码弹窗 */}
            <RechargeRedeemModal token={token} open={redeemOpen} onClose={() => setRedeemOpen(false)} />
        </div>
    );
}
