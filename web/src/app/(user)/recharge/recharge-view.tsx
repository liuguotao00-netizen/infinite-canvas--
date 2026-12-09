"use client";

import { App, Button, Modal, QRCode, Spin } from "antd";
import { useCallback, useEffect, useRef, useState } from "react";

import { CreditSymbol } from "@/constant/credits";
import { cn } from "@/lib/utils";
import { fetchCurrentUser } from "@/services/api/auth";
import {
    createPaymentOrder,
    fetchCreditPackages,
    fetchCreditsSummary,
    fetchPaymentOrder,
    formatYuan,
    refreshPaymentOrderPay,
    type CreditPackage,
    type CreditsSummary,
} from "@/services/api/recharge";
import { useUserStore } from "@/stores/use-user-store";

const POLL_MS = 2000;
const QR_SECONDS = 300;

type PayModalState = {
    orderId: string;
    qrCode: string;
    packageName: string;
    payPriceCents: number;
};

function formatQrCountdown(seconds: number) {
    const m = Math.floor(seconds / 60);
    const s = seconds % 60;
    return `${m}:${String(s).padStart(2, "0")}`;
}

type RechargeViewProps = {
    compact?: boolean;
};

export function RechargeView({ compact = false }: RechargeViewProps) {
    const { message } = App.useApp();
    const token = useUserStore((state) => state.token);
    const user = useUserStore((state) => state.user);
    const refreshToken = useUserStore((state) => state.refreshToken);
    const setSession = useUserStore((state) => state.setSession);

    const [packages, setPackages] = useState<CreditPackage[]>([]);
    const [packagesLoading, setPackagesLoading] = useState(false);
    const [summary, setSummary] = useState<CreditsSummary | null>(null);
    const [buyingId, setBuyingId] = useState<string | null>(null);
    const [payModal, setPayModal] = useState<PayModalState | null>(null);
    const [secondsLeft, setSecondsLeft] = useState(QR_SECONDS);
    const [refreshingQr, setRefreshingQr] = useState(false);

    const timerRef = useRef<ReturnType<typeof setInterval> | null>(null);
    const pollRef = useRef<ReturnType<typeof setInterval> | null>(null);

    const loadSummary = useCallback(async (authToken: string) => {
        try {
            const next = await fetchCreditsSummary(authToken);
            setSummary(next);
        } catch {
            setSummary(null);
        }
    }, []);

    useEffect(() => {
        if (!token) return;
        setPackagesLoading(true);
        void fetchCreditPackages(token)
            .then(setPackages)
            .catch((e) => message.error(e instanceof Error ? e.message : "套餐加载失败"))
            .finally(() => setPackagesLoading(false));
        void loadSummary(token);
    }, [token, loadSummary, message]);

    const stopTimers = useCallback(() => {
        if (timerRef.current) clearInterval(timerRef.current);
        if (pollRef.current) clearInterval(pollRef.current);
        timerRef.current = null;
        pollRef.current = null;
    }, []);

    const onPaid = useCallback(async () => {
        stopTimers();
        setPayModal(null);
        message.success("支付成功，算力已到账");
        if (token) {
            const me = await fetchCurrentUser(token);
            setSession(token, refreshToken, me);
            await loadSummary(token);
        }
    }, [loadSummary, message, refreshToken, setSession, stopTimers, token]);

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
                    if (order.status === "paid") void onPaid();
                });
            }, POLL_MS);
        },
        [onPaid, stopTimers, token],
    );

    const buy = async (pkg: CreditPackage) => {
        if (!token) return;
        setBuyingId(pkg.id);
        try {
            const res = await createPaymentOrder(token, pkg.id);
            startPayFlow({
                orderId: res.orderId,
                qrCode: res.qrCode,
                packageName: pkg.name,
                payPriceCents: pkg.payPriceCents,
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

    useEffect(() => () => stopTimers(), [stopTimers]);

    const displayCredits = summary?.credits ?? user?.credits ?? 0;
    const expiringWithin7Days = summary?.expiringWithin7Days ?? 0;

    return (
        <div className={compact ? undefined : "mx-auto max-w-7xl p-4 md:p-8"}>
            {!compact ? (
                <div className="mb-5">
                    <h1 className="m-0 text-xl font-semibold tracking-tight text-stone-950 dark:text-stone-100">算力充值</h1>
                    <p className="mt-1 mb-0 text-sm text-stone-500 dark:text-stone-400">选择套餐后使用支付宝扫码支付，算力即时到账</p>
                </div>
            ) : (
                <div className="mb-4">
                    <div className="text-base font-semibold text-stone-950 dark:text-stone-100">算力充值</div>
                    <div className="mt-1 text-xs text-stone-500">选择套餐后支付宝扫码支付</div>
                </div>
            )}

            <div className="mb-5 flex flex-wrap items-baseline gap-x-6 gap-y-1 rounded-xl border border-stone-200 bg-white px-5 py-4 text-sm dark:border-stone-800 dark:bg-stone-950">
                <div className="flex items-center gap-1.5 text-stone-950 dark:text-stone-100">
                    <span className="text-stone-500 dark:text-stone-400">当前算力</span>
                    <CreditSymbol className="text-base" />
                    <span className="text-base font-semibold tabular-nums">{displayCredits.toLocaleString()}</span>
                </div>
                <div className="text-stone-500 dark:text-stone-400">
                    7 日内即将过期{" "}
                    <span className={cn("font-medium tabular-nums", expiringWithin7Days > 0 ? "text-amber-700 dark:text-amber-400" : "text-stone-950 dark:text-stone-100")}>
                        {expiringWithin7Days.toLocaleString()}
                    </span>
                </div>
            </div>

            <Spin spinning={packagesLoading}>
                {!packagesLoading && packages.length === 0 ? (
                    <div className="rounded-xl border border-stone-200 bg-white px-5 py-10 text-center text-sm text-stone-500 dark:border-stone-800 dark:bg-stone-950 dark:text-stone-400">
                        暂无可用套餐
                    </div>
                ) : (
                    <div className={cn("grid grid-cols-1 gap-4 sm:grid-cols-2", compact ? "lg:grid-cols-2" : "lg:grid-cols-4")}>
                        {packages.map((pkg) => {
                            const hasDiscount = pkg.originalPriceCents > pkg.payPriceCents;
                            return (
                                <article
                                    key={pkg.id}
                                    className="relative flex h-full flex-col rounded-xl border border-stone-200 bg-white p-5 dark:border-stone-800 dark:bg-stone-950"
                                >
                                    {pkg.badgeText ? (
                                        <span className="absolute right-3 top-3 rounded border border-stone-300 bg-stone-50 px-1.5 py-0.5 text-[11px] font-medium text-stone-600 dark:border-stone-600 dark:bg-stone-900 dark:text-stone-300">
                                            {pkg.badgeText}
                                        </span>
                                    ) : null}
                                    <h2 className={cn("m-0 pr-16 text-base font-semibold text-stone-950 dark:text-stone-100", !pkg.badgeText && "pr-0")}>
                                        {pkg.name}
                                    </h2>
                                    <div className="mt-4 flex items-baseline gap-2">
                                        <span className="text-2xl font-semibold tabular-nums tracking-tight text-stone-950 dark:text-stone-100">
                                            {formatYuan(pkg.payPriceCents)}
                                        </span>
                                        {hasDiscount ? (
                                            <span className="text-sm tabular-nums text-stone-400 line-through dark:text-stone-500">
                                                {formatYuan(pkg.originalPriceCents)}
                                            </span>
                                        ) : null}
                                    </div>
                                    <div className="mt-3 flex flex-wrap items-center gap-x-3 gap-y-1 text-sm text-stone-700 dark:text-stone-300">
                                        <span className="inline-flex items-center gap-1 font-medium tabular-nums">
                                            <CreditSymbol className="text-sm" />
                                            {pkg.credits.toLocaleString()} 算力
                                        </span>
                                        {pkg.bonusCredits > 0 ? (
                                            <span className="tabular-nums text-stone-500 dark:text-stone-400">
                                                赠送 {pkg.bonusCredits.toLocaleString()}
                                            </span>
                                        ) : null}
                                    </div>
                                    {pkg.marketingText ? (
                                        <p className="mt-3 mb-0 flex-1 whitespace-pre-wrap text-xs leading-5 text-stone-500 dark:text-stone-400">
                                            {pkg.marketingText}
                                        </p>
                                    ) : (
                                        <div className="flex-1" />
                                    )}
                                    <p className="mt-3 mb-0 text-xs text-stone-400 dark:text-stone-500">
                                        {pkg.validDays > 0 ? `购买后 ${pkg.validDays} 天内有效` : "永久有效"}
                                    </p>
                                    <Button
                                        type="primary"
                                        block
                                        className="mt-4"
                                        loading={buyingId === pkg.id}
                                        disabled={buyingId !== null && buyingId !== pkg.id}
                                        onClick={() => void buy(pkg)}
                                    >
                                        购买
                                    </Button>
                                </article>
                            );
                        })}
                    </div>
                )}
            </Spin>

            <Modal
                open={!!payModal}
                title="支付宝扫码支付"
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
                            <div className="font-medium text-stone-950 dark:text-stone-100">{payModal.packageName}</div>
                            <div className="mt-1 text-base font-semibold tabular-nums text-stone-950 dark:text-stone-100">{formatYuan(payModal.payPriceCents)}</div>
                        </div>
                        <QRCode value={payModal.qrCode} size={200} status={secondsLeft > 0 ? "active" : "expired"} />
                        <p className="m-0 text-sm text-stone-500 dark:text-stone-400">
                            {secondsLeft > 0 ? `二维码 ${formatQrCountdown(secondsLeft)} 内有效，请使用支付宝扫码` : "二维码已过期"}
                        </p>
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
