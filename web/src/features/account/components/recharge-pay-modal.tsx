import { useEffect, useRef, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { App, Button, Modal, QRCode } from "antd";

import { fetchCurrentUser } from "@/shared/api/auth";
import { formatCurrencyFen } from "@/shared/lib/currency";
import { fetchPaymentOrder, refreshPaymentOrderPay, type PaymentOrder } from "@/features/account/services/api/recharge";
import { useUserStore } from "@/shared/stores/use-user-store";

const POLL_MS = 2000;
export const DEFAULT_QR_SECONDS = 300;

export type PayModalState = {
    orderId: string;
    qrCode: string;
    checkoutMode: string;
    productName: string;
    amountFen: number;
    currency: string;
    deadlineMs: number;
};

const TERMINAL_FAILED_STATUSES = new Set(["closed", "failed", "create_failed"]);

function formatQrCountdown(seconds: number) {
    const minutes = Math.floor(seconds / 60);
    const rest = seconds % 60;
    return `${minutes}:${String(rest).padStart(2, "0")}`;
}

/** 严格校验收银台跳转地址仅允许 http:// 或 https:// 协议，阻断 javascript:/data: 等危险协议。 */
function isSafeRedirectCheckoutUrl(rawUrl: string): boolean {
    const trimmed = rawUrl.trim();
    if (!/^https?:\/\//i.test(trimmed)) return false;
    try {
        const parsed = new URL(trimmed);
        return parsed.protocol === "http:" || parsed.protocol === "https:";
    } catch {
        return false;
    }
}

/** 严格校验二维码图片地址仅允许 https:// 协议，阻断 http:/javascript:/data: 等不安全协议。 */
function isSafeQrImageUrl(rawUrl: string): boolean {
    const trimmed = rawUrl.trim();
    if (!/^https:\/\//i.test(trimmed)) return false;
    try {
        const parsed = new URL(trimmed);
        return parsed.protocol === "https:";
    } catch {
        return false;
    }
}

/** 识别指向二维码图片资源的 HTTPS URL（如虎皮椒 url_qrcode 或 .png/.jpg/.webp 图片地址），避免套娃二次编码。 */
function isQrImageUrl(rawUrl: string): boolean {
    if (!isSafeQrImageUrl(rawUrl)) return false;
    try {
        const pathname = new URL(rawUrl.trim()).pathname.toLowerCase();
        return /\.(?:png|jpe?g|webp|gif|svg)$/.test(pathname) || /(?:^|[/_-])qr[-_]?code(?:$|[./_-])/.test(pathname);
    } catch {
        return false;
    }
}

function parseDeadlineMs(order: PaymentOrder | undefined, fallbackMs: number): number {
    const raw = order?.checkoutExpiresAt || order?.expiresAt;
    if (!raw) return fallbackMs;
    const parsed = Date.parse(raw);
    return Number.isNaN(parsed) ? fallbackMs : parsed;
}

/** 基于单次递归 setTimeout 的剩余秒数倒计时，避免手写 setInterval 累积漂移。 */
function useCountdownSeconds(deadlineMs: number | null): number {
    const calc = (target: number | null) => (target == null ? 0 : Math.max(0, Math.floor((target - Date.now()) / 1000)));
    const [secondsLeft, setSecondsLeft] = useState(() => calc(deadlineMs));

    useEffect(() => {
        if (deadlineMs == null) {
            setSecondsLeft(0);
            return;
        }
        let timer: ReturnType<typeof setTimeout> | null = null;
        const tick = () => {
            const next = calc(deadlineMs);
            setSecondsLeft(next);
            if (next > 0) {
                timer = setTimeout(tick, 1000);
            }
        };
        tick();
        return () => {
            if (timer) clearTimeout(timer);
        };
    }, [deadlineMs]);

    return secondsLeft;
}

type RechargePayModalProps = {
    token: string;
    payModal: PayModalState | null;
    providerName?: string;
    fallbackCloseSeconds: number;
    onUpdateModal: (next: PayModalState) => void;
    onClose: () => void;
};

/**
 * 支付订单弹窗子面板：
 * - 使用 TanStack Query 条件 refetchInterval 自动轮询待支付订单，终态自动停轮询；
 * - 使用 useMutation + 同步锁保护刷新二维码/链接与手动查单，杜绝重复建单与计时器泄漏。
 */
export function RechargePayModal({
    token,
    payModal,
    providerName,
    fallbackCloseSeconds,
    onUpdateModal,
    onClose,
}: RechargePayModalProps) {
    const { message } = App.useApp();
    const queryClient = useQueryClient();
    const setSession = useUserStore((state) => state.setSession);

    const handledTerminalOrderRef = useRef<string | null>(null);
    const refreshLockRef = useRef(false);
    const manualCheckLockRef = useRef(false);

    const orderId = payModal?.orderId ?? "";
    const orderQuery = useQuery({
        queryKey: ["account", "recharge", "payment-order", token, orderId],
        queryFn: ({ signal }) => fetchPaymentOrder(orderId, signal),
        enabled: Boolean(token && orderId),
        staleTime: 0,
        refetchInterval: (query) => {
            if (!orderId) return false;
            const status = query.state.data?.status;
            if (status === "credited" || (status && TERMINAL_FAILED_STATUSES.has(status))) return false;
            return POLL_MS;
        },
        refetchIntervalInBackground: false,
    });

    const order = orderQuery.data;
    const closedReason =
        order?.status === "closed"
            ? "订单已关闭，请重新下单"
            : order?.status === "failed" || order?.status === "create_failed"
              ? "订单支付失败，请重新下单"
              : undefined;

    const effectiveDeadlineMs = payModal && !closedReason ? parseDeadlineMs(order, payModal.deadlineMs) : null;
    const secondsLeft = useCountdownSeconds(effectiveDeadlineMs);

    useEffect(() => {
        if (!orderId || !order) return;
        const terminalKey = `${orderId}:${order.status}`;
        if (handledTerminalOrderRef.current === terminalKey) return;

        if (order.status === "credited") {
            handledTerminalOrderRef.current = terminalKey;
            onClose();
            message.success("支付成功");
            void fetchCurrentUser()
                .then((me) => {
                    setSession(me);
                    void queryClient.invalidateQueries({ queryKey: ["account", "recharge"] });
                })
                .catch(() => undefined);
            return;
        }
        if (TERMINAL_FAILED_STATUSES.has(order.status)) {
            handledTerminalOrderRef.current = terminalKey;
            message.warning(order.status === "closed" ? "订单已关闭" : "订单支付失败");
        }
    }, [message, onClose, order, orderId, queryClient, setSession]);

    const refreshQrMutation = useMutation({
        mutationFn: (targetOrderId: string) => refreshPaymentOrderPay(targetOrderId),
        onSuccess: (res) => {
            if (!payModal) return;
            handledTerminalOrderRef.current = null;
            onUpdateModal({
                ...payModal,
                orderId: res.orderId,
                qrCode: res.qrCode,
                checkoutMode: res.checkoutMode || payModal.checkoutMode,
                deadlineMs: Date.now() + fallbackCloseSeconds * 1000,
            });
            void queryClient.invalidateQueries({ queryKey: ["account", "recharge", "payment-order", token, res.orderId] });
        },
        onError: (error) => {
            message.error(error instanceof Error ? error.message : "刷新失败");
        },
    });

    const checkStatusMutation = useMutation({
        mutationFn: async () => {
            const result = await orderQuery.refetch();
            if (result.error) throw result.error;
            return result.data;
        },
        onSuccess: (latest) => {
            if (!latest) return;
            if (latest.status !== "credited" && !TERMINAL_FAILED_STATUSES.has(latest.status)) {
                message.info("尚未检测到支付结果，请完成支付后稍候");
            }
        },
        onError: () => {
            message.error("查询订单状态失败，请稍后重试");
        },
    });

    const handleRefreshQr = () => {
        if (!token || !payModal || refreshLockRef.current || refreshQrMutation.isPending) return;
        refreshLockRef.current = true;
        void refreshQrMutation.mutateAsync(payModal.orderId).finally(() => {
            refreshLockRef.current = false;
        });
    };

    const handleManualCheck = () => {
        if (!token || !payModal || manualCheckLockRef.current || checkStatusMutation.isPending) return;
        manualCheckLockRef.current = true;
        void checkStatusMutation.mutateAsync().finally(() => {
            manualCheckLockRef.current = false;
        });
    };

    return (
        <Modal
            open={Boolean(payModal)}
            title={`${providerName || (payModal?.checkoutMode === "redirect" ? "收银台" : "扫码")}支付`}
            onCancel={onClose}
            footer={null}
            destroyOnHidden
        >
            {payModal ? (
                <div className="flex flex-col items-center gap-4 py-2">
                    <div className="text-center text-sm text-zinc-600 dark:text-zinc-300">
                        <div className="font-medium text-zinc-950 dark:text-zinc-100">{payModal.productName}</div>
                        <div className="mt-1 text-base font-semibold tabular-nums text-zinc-950 dark:text-zinc-100">
                            {formatCurrencyFen(payModal.amountFen, payModal.currency)}
                        </div>
                    </div>
                    {closedReason ? (
                        <p className="m-0 text-sm text-red-500">{closedReason}</p>
                    ) : payModal.checkoutMode === "redirect" ? (
                        <>
                            <p className="m-0 text-center text-sm text-zinc-500 dark:text-zinc-400">
                                {secondsLeft > 0
                                    ? `请点击下方按钮前往收银台完成支付（剩余 ${formatQrCountdown(secondsLeft)}）`
                                    : "支付链接已过期"}
                            </p>
                            <div className="flex flex-wrap items-center justify-center gap-2">
                                {secondsLeft > 0 ? (
                                    <>
                                        <Button
                                            type="primary"
                                            onClick={() => {
                                                const targetUrl = payModal.qrCode.trim();
                                                if (!isSafeRedirectCheckoutUrl(targetUrl)) {
                                                    message.error("支付跳转链接无效或不安全，请刷新重试");
                                                    return;
                                                }
                                                window.open(targetUrl, "_blank", "noopener,noreferrer");
                                            }}
                                        >
                                            前往收银台支付
                                        </Button>
                                        <Button loading={checkStatusMutation.isPending} onClick={handleManualCheck}>
                                            我已完成支付
                                        </Button>
                                    </>
                                ) : (
                                    <Button type="primary" loading={refreshQrMutation.isPending} onClick={handleRefreshQr}>
                                        重新获取支付链接
                                    </Button>
                                )}
                            </div>
                        </>
                    ) : payModal.checkoutMode === "qr_image" || isQrImageUrl(payModal.qrCode) ? (
                        isSafeQrImageUrl(payModal.qrCode) ? (
                            <>
                                <img
                                    src={payModal.qrCode.trim()}
                                    alt="支付二维码"
                                    className={`h-[200px] w-[200px] rounded border object-contain${secondsLeft === 0 ? " opacity-40" : ""}`}
                                />
                                <p className="m-0 text-sm text-zinc-500 dark:text-zinc-400">
                                    {secondsLeft > 0 ? `二维码 ${formatQrCountdown(secondsLeft)} 内有效，请扫码支付` : "二维码已过期"}
                                </p>
                                {secondsLeft === 0 ? (
                                    <Button type="primary" loading={refreshQrMutation.isPending} onClick={handleRefreshQr}>
                                        刷新二维码
                                    </Button>
                                ) : null}
                            </>
                        ) : (
                            <>
                                <p className="m-0 text-sm text-red-500">支付二维码地址无效或不安全，请刷新重试</p>
                                <Button type="primary" loading={refreshQrMutation.isPending} onClick={handleRefreshQr}>
                                    刷新二维码
                                </Button>
                            </>
                        )
                    ) : (
                        <>
                            <QRCode value={payModal.qrCode} size={200} status={secondsLeft > 0 ? "active" : "expired"} />
                            <p className="m-0 text-sm text-zinc-500 dark:text-zinc-400">
                                {secondsLeft > 0 ? `二维码 ${formatQrCountdown(secondsLeft)} 内有效，请扫码支付` : "二维码已过期"}
                            </p>
                            {secondsLeft === 0 ? (
                                <Button type="primary" loading={refreshQrMutation.isPending} onClick={handleRefreshQr}>
                                    刷新二维码
                                </Button>
                            ) : null}
                        </>
                    )}
                </div>
            ) : null}
        </Modal>
    );
}
