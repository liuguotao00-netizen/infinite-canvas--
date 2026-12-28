import { useEffect, useRef, useState } from "react";
import { X } from "lucide-react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { App, Modal, QRCode, Spin } from "antd";

import { fetchCurrentUser } from "@/shared/api/auth";
import { PaymentBrandIcon } from "@/shared/components/payment-brand-icon";
import { formatCurrencyFen } from "@/shared/lib/currency";
import { formatStorageBytes } from "@/shared/lib/storage-format";
import { cn } from "@/shared/lib/utils";
import type { PaymentOption } from "@/features/account/lib/payment-options";
import {
    fetchPaymentOrder,
    refreshPaymentOrderPay,
    type PaymentOrder,
} from "@/features/account/services/api/recharge";
import { useUserStore } from "@/shared/stores/use-user-store";
import { splitDisplayPrice } from "./recharge-parts";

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

export type PayModalProductSummary = {
    kind: "credits" | "storage" | "membership";
    name: string;
    contentText: string;
    durationLabel?: string;
    groupLabel?: string;
    ruleText?: string;
    currentCredits?: number;
    addedCredits?: number;
    currentQuotaBytes?: number;
    addedStorageBytes?: number;
    unlimitedStorage?: boolean;
};

const TERMINAL_FAILED_STATUSES = new Set(["closed", "failed", "create_failed"]);

function formatQrCountdown(seconds: number) {
    const minutes = Math.floor(seconds / 60);
    const rest = seconds % 60;
    return `${String(minutes).padStart(2, "0")}:${String(rest).padStart(2, "0")}`;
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
    const calc = (target: number | null) =>
        target == null ? 0 : Math.max(0, Math.floor((target - Date.now()) / 1000));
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

/** 余额推演平滑四次缓出数字滚动动画，测试或无 rAF 环境回退直出目标值。 */
function useRollingNumber(from: number, to: number, active: boolean): number {
    const [display, setDisplay] = useState(active ? from : to);

    useEffect(() => {
        if (!active || from === to || typeof requestAnimationFrame !== "function") {
            setDisplay(to);
            return;
        }
        let rafId = 0;
        const start = performance.now();
        const duration = 520;
        const step = (now: number) => {
            const progress = Math.min(1, (now - start) / duration);
            const eased = 1 - Math.pow(1 - progress, 4);
            setDisplay(Math.round(from + (to - from) * eased));
            if (progress < 1) {
                rafId = requestAnimationFrame(step);
            }
        };
        rafId = requestAnimationFrame(step);
        return () => cancelAnimationFrame(rafId);
    }, [active, from, to]);

    return display;
}

type RechargePayModalProps = {
    token: string;
    open?: boolean;
    payModal: PayModalState | null;
    providerName?: string;
    providerIcon?: string;
    providerPluginId?: string;
    fallbackCloseSeconds: number;
    productSummary?: PayModalProductSummary | null;
    payOptions?: PaymentOption[];
    selectedPayKey?: string;
    switchingChannel?: boolean;
    orderError?: string | null;
    onSelectPayOption?: (option: PaymentOption) => void;
    onUpdateModal: (next: PayModalState) => void;
    onClose: () => void;
};

/**
 * 浑然一体的双主题双栏收银盒（浅色瓷白 / 深色黑曜石自适应）：
 * - 左栏专注「账」：余额/空间实时滚动推演、方案明细、支付渠道切换与唯一醒目实付金额；
 * - 右栏专注「扫/跳转」：微光舞台托举悬浮瓷白码盘或收银台跳转操作；
 * - 完整保留 TanStack Query 条件轮询、安全协议白名单校验与同步防重入锁。
 */
export function RechargePayModal({
    token,
    open,
    payModal,
    providerName,
    providerIcon,
    providerPluginId,
    fallbackCloseSeconds,
    productSummary,
    payOptions = [],
    selectedPayKey,
    switchingChannel = false,
    orderError = null,
    onSelectPayOption,
    onUpdateModal,
    onClose,
}: RechargePayModalProps) {
    const { message } = App.useApp();
    const queryClient = useQueryClient();
    const setSession = useUserStore((state) => state.setSession);

    const handledTerminalOrderRef = useRef<string | null>(null);
    const refreshLockRef = useRef(false);
    const manualCheckLockRef = useRef(false);

    const isOpen = open ?? Boolean(payModal);
    const orderId = payModal?.orderId ?? "";
    const orderQuery = useQuery({
        queryKey: ["account", "recharge", "payment-order", token, orderId],
        queryFn: ({ signal }) => fetchPaymentOrder(orderId, signal),
        enabled: Boolean(token && orderId && isOpen),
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

    const currentCredits = productSummary?.currentCredits ?? 0;
    const targetCredits = currentCredits + (productSummary?.addedCredits ?? 0);
    const animatedCredits = useRollingNumber(
        currentCredits,
        targetCredits,
        Boolean(isOpen && productSummary && productSummary.kind !== "storage" && (productSummary.addedCredits ?? 0) > 0),
    );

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
            void queryClient.invalidateQueries({
                queryKey: ["account", "recharge", "payment-order", token, res.orderId],
            });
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

    const activeOption = payOptions.find((item) => item.key === selectedPayKey) || payOptions[0] || null;
    const channelName = providerName || activeOption?.name || (payModal?.checkoutMode === "redirect" ? "收银台" : "扫码支付");
    const channelIcon = providerIcon || activeOption?.icon;
    const channelPluginId = providerPluginId || activeOption?.providerId;
    const displayPrice = payModal ? splitDisplayPrice(payModal.amountFen, payModal.currency, false) : null;

    const detailRows: Array<{ label: string; value: string; strong?: boolean; muted?: boolean }> = [];
    if (productSummary) {
        detailRows.push({ label: "已选方案", value: productSummary.name, strong: true });
        detailRows.push({ label: "到账内容", value: productSummary.contentText });
        if (productSummary.durationLabel) detailRows.push({ label: "有效期", value: productSummary.durationLabel });
        if (productSummary.groupLabel) detailRows.push({ label: "归属等级", value: productSummary.groupLabel });
        if (productSummary.ruleText) detailRows.push({ label: "发售规则", value: productSummary.ruleText, muted: true });
    } else if (payModal) {
        detailRows.push({ label: "已选方案", value: payModal.productName, strong: true });
    }

    const isRedirectMode = payModal?.checkoutMode === "redirect";
    const isImageQrMode = Boolean(payModal && (payModal.checkoutMode === "qr_image" || isQrImageUrl(payModal.qrCode)));

    return (
        <Modal
            open={isOpen}
            onCancel={onClose}
            footer={null}
            closable={false}
            centered
            width={720}
            destroyOnHidden
            rootClassName="recharge-obsidian-modal"
            styles={{
                mask: { backgroundColor: "rgba(0, 0, 0, 0.55)", backdropFilter: "blur(6px)" },
            }}
        >
            <div className="recharge-modal-shell relative grid w-full grid-cols-1 overflow-hidden rounded-[24px] bg-white text-zinc-900 md:grid-cols-[1.08fr_0.92fr] dark:bg-[#0b0b0e] dark:text-white">
                {/* 顶部极细冷光发丝高光边 */}
                <div className="pointer-events-none absolute inset-x-10 top-0 z-20 h-px bg-gradient-to-r from-transparent via-zinc-900/15 to-transparent dark:via-white/30" />

                {/* 唯一极简关闭按钮 */}
                <button
                    type="button"
                    aria-label="关闭收银台"
                    onClick={onClose}
                    className="recharge-btn-tactile absolute right-4 top-4 z-30 grid size-8 cursor-pointer place-items-center rounded-full border border-zinc-200 !bg-white/90 !text-zinc-500 hover:border-zinc-300 hover:!bg-zinc-100 hover:!text-zinc-900 dark:border-white/10 dark:!bg-white/[0.04] dark:!text-zinc-400 dark:hover:border-white/25 dark:hover:!bg-white/10 dark:hover:!text-white"
                >
                    <X className="size-3.5" />
                </button>

                {/* 左栏：专注「账」—— 推演、明细、支付切换、唯一实付金额 */}
                <div className="recharge-panel-surface relative flex flex-col justify-between border-b border-zinc-200/80 p-7 md:border-r md:border-b-0 dark:border-white/[0.08]">
                    <div>
                        {productSummary ? (
                            productSummary.kind === "storage" ? (
                                <div>
                                    <div className="text-xs text-zinc-400 dark:text-zinc-400">云端存储容量</div>
                                    <div className="mt-3 flex flex-wrap items-baseline gap-2.5">
                                        <span className="font-mono text-2xl font-semibold tracking-tight tabular-nums text-zinc-950 dark:text-white">
                                            {productSummary.unlimitedStorage
                                                ? "不限"
                                                : formatStorageBytes(productSummary.currentQuotaBytes ?? 0)}
                                        </span>
                                        {!productSummary.unlimitedStorage && (productSummary.addedStorageBytes ?? 0) > 0 ? (
                                            <>
                                                <span className="text-zinc-400 dark:text-zinc-500">→</span>
                                                <span className="font-mono text-2xl font-semibold tracking-tight tabular-nums text-emerald-600 dark:text-emerald-400">
                                                    {formatStorageBytes(
                                                        (productSummary.currentQuotaBytes ?? 0) +
                                                            (productSummary.addedStorageBytes ?? 0),
                                                    )}
                                                </span>
                                            </>
                                        ) : null}
                                    </div>
                                    <p className="mt-2 mb-0 text-xs text-zinc-500 dark:text-zinc-400">
                                        付款后立即叠加账号文件空间配额
                                    </p>
                                </div>
                            ) : (productSummary.addedCredits ?? 0) > 0 ? (
                                <div>
                                    <div className="text-xs text-zinc-400 dark:text-zinc-400">
                                        {productSummary.kind === "membership" ? "会员到账算力" : "账户算力余额"}
                                    </div>
                                    <div className="mt-3 flex flex-wrap items-baseline gap-2.5">
                                        <span className="font-mono text-3xl font-semibold tracking-tight tabular-nums text-zinc-950 dark:text-white">
                                            {currentCredits.toLocaleString()}
                                        </span>
                                        <span className="text-zinc-400 dark:text-zinc-500">→</span>
                                        <span className="font-mono text-3xl font-semibold tracking-tight tabular-nums text-emerald-600 dark:text-emerald-400">
                                            {animatedCredits.toLocaleString()}
                                        </span>
                                        <span className="text-xs text-zinc-500 dark:text-zinc-400">算力</span>
                                    </div>
                                    <p className="mt-2 mb-0 text-xs text-zinc-500 dark:text-zinc-400">
                                        本次到账后实时叠加，立即可用于画布与工作台
                                    </p>
                                </div>
                            ) : (
                                <div>
                                    <div className="text-xs text-zinc-400">会员权益开通</div>
                                    <div className="mt-3 text-2xl font-semibold tracking-tight text-zinc-950 dark:text-white">
                                        {productSummary.name}
                                    </div>
                                    <p className="mt-2 mb-0 text-xs text-zinc-500 dark:text-zinc-400">
                                        付款后即时激活对应会员组权限
                                    </p>
                                </div>
                            )
                        ) : (
                            <div>
                                <div className="text-xs text-zinc-400">确认支付</div>
                                <div className="mt-2 text-lg font-semibold text-zinc-950 dark:text-white">
                                    {payModal?.productName}
                                </div>
                            </div>
                        )}

                        <div className="my-5 border-t border-zinc-200/80 dark:border-white/[0.08]" />

                        {/* 方案明细 */}
                        <div className="space-y-2.5 text-xs">
                            {detailRows.map((row) => (
                                <div key={row.label} className="flex items-center justify-between gap-4">
                                    <span className="shrink-0 text-zinc-400 dark:text-zinc-500">{row.label}</span>
                                    <span
                                        className={cn(
                                            "min-w-0 truncate text-right tabular-nums",
                                            row.strong
                                                ? "font-medium text-zinc-950 dark:text-zinc-100"
                                                : row.muted
                                                  ? "text-zinc-500 dark:text-zinc-400"
                                                  : "text-zinc-700 dark:text-zinc-200",
                                        )}
                                        title={row.value}
                                    >
                                        {row.value}
                                    </span>
                                </div>
                            ))}
                        </div>

                        {/* 支付方式切换 */}
                        {payOptions.length > 0 && onSelectPayOption ? (
                            <div className="mt-6">
                                <div className="mb-2.5 text-xs text-zinc-400 dark:text-zinc-500">支付方式</div>
                                <div className={cn("grid gap-2.5", payOptions.length === 1 ? "grid-cols-1" : "grid-cols-2")}>
                                    {payOptions.map((option) => {
                                        const active = (selectedPayKey || payOptions[0]?.key) === option.key;
                                        return (
                                            <button
                                                key={option.key}
                                                type="button"
                                                disabled={switchingChannel}
                                                onClick={() => onSelectPayOption(option)}
                                                className={cn(
                                                    "recharge-btn-tactile flex h-11 cursor-pointer items-center justify-center gap-2 rounded-xl border px-3 text-xs font-medium disabled:opacity-60",
                                                    active
                                                        ? "border-zinc-950 !bg-zinc-950 !text-white dark:border-white/50 dark:!bg-white/[0.11] dark:!text-white dark:shadow-[inset_0_1px_0_rgba(255,255,255,0.2)]"
                                                        : "border-zinc-200 !bg-white !text-zinc-600 hover:border-zinc-400 hover:!text-zinc-950 dark:border-white/10 dark:!bg-white/[0.025] dark:!text-zinc-400 dark:hover:border-white/25 dark:hover:!text-zinc-200",
                                                )}
                                            >
                                                <PaymentBrandIcon pluginId={option.providerId} icon={option.icon} bare />
                                                <span className="truncate">{option.name}</span>
                                            </button>
                                        );
                                    })}
                                </div>
                            </div>
                        ) : null}
                    </div>

                    {/* 左下方：唯一醒目实付金额 */}
                    <div className="mt-7 border-t border-zinc-200/80 pt-5 dark:border-white/[0.08]">
                        <div className="flex items-baseline justify-between gap-4">
                            <span className="text-xs text-zinc-500 dark:text-zinc-400">实付金额</span>
                            <div className="flex items-baseline gap-1">
                                {displayPrice ? (
                                    <>
                                        {displayPrice.symbol ? (
                                            <span className="text-sm text-zinc-400">{displayPrice.symbol}</span>
                                        ) : null}
                                        <span className="font-mono text-3xl font-semibold tracking-tight tabular-nums text-zinc-950 dark:text-white">
                                            {displayPrice.number}
                                        </span>
                                    </>
                                ) : (
                                    <span className="font-mono text-2xl font-semibold text-zinc-400 dark:text-zinc-500">--</span>
                                )}
                            </div>
                        </div>
                        <p className="mt-2.5 mb-0 text-[11px] text-zinc-400 dark:text-zinc-500">
                            {isRedirectMode ? "完成收银台支付后系统自动入账" : "付款后自动校验入账，无需手动确认"}
                        </p>
                    </div>
                </div>

                {/* 右栏：专注「扫/跳转」—— 微光舞台托举悬浮瓷白码盘 */}
                <div className="recharge-qr-stage flex min-h-[340px] flex-col items-center justify-center px-7 py-9">
                    <div className="inline-flex items-center gap-2 text-xs font-medium text-zinc-700 dark:text-zinc-200">
                        <PaymentBrandIcon pluginId={channelPluginId} icon={channelIcon} bare />
                        <span>{isRedirectMode ? `前往 ${channelName}` : `打开 ${channelName} 扫一扫`}</span>
                    </div>

                    {switchingChannel ? (
                        <div className="mt-6 flex h-[216px] w-[216px] flex-col items-center justify-center gap-3 rounded-[20px] border border-zinc-200/80 bg-white/80 dark:border-white/10 dark:bg-white/[0.03]">
                            <Spin />
                            <span className="text-xs text-zinc-500 dark:text-zinc-400">正在生成收银信息…</span>
                        </div>
                    ) : orderError ? (
                        <div className="mt-6 flex max-w-[240px] flex-col items-center gap-3 text-center">
                            <p className="m-0 text-xs leading-5 text-red-500 dark:text-red-400">{orderError}</p>
                            {activeOption && onSelectPayOption ? (
                                <button
                                    type="button"
                                    onClick={() => onSelectPayOption(activeOption)}
                                    className="recharge-btn-tactile h-9 cursor-pointer rounded-xl border-0 !bg-zinc-950 px-4 text-xs font-semibold !text-white hover:!bg-zinc-800 dark:!bg-white dark:!text-zinc-950 dark:hover:!bg-zinc-200"
                                >
                                    重试创建订单
                                </button>
                            ) : null}
                        </div>
                    ) : !payModal ? null : closedReason ? (
                        <div className="mt-6 flex flex-col items-center gap-3 text-center">
                            <p className="m-0 text-sm text-red-500 dark:text-red-400">{closedReason}</p>
                        </div>
                    ) : isRedirectMode ? (
                        <div className="mt-6 flex w-full max-w-[250px] flex-col items-center gap-4 text-center">
                            <div className="w-full rounded-2xl border border-zinc-200/80 bg-white px-5 py-6 shadow-xs dark:border-white/10 dark:bg-white/[0.03] dark:shadow-none">
                                <div className="text-xs text-zinc-400">实付金额</div>
                                <div className="mt-1 font-mono text-2xl font-semibold tabular-nums text-zinc-950 dark:text-white">
                                    {formatCurrencyFen(payModal.amountFen, payModal.currency)}
                                </div>
                                <div className="mt-4 flex items-center justify-center gap-2 text-xs text-zinc-500 dark:text-zinc-400">
                                    <span className="recharge-live-dot inline-block size-1.5 rounded-full bg-emerald-500 dark:bg-emerald-400" />
                                    <span>
                                        {secondsLeft > 0 ? (
                                            <>
                                                剩余{" "}
                                                <strong className="font-mono font-medium tabular-nums text-zinc-950 dark:text-white">
                                                    {formatQrCountdown(secondsLeft)}
                                                </strong>
                                            </>
                                        ) : (
                                            "支付链接已过期"
                                        )}
                                    </span>
                                </div>
                            </div>

                            {secondsLeft > 0 ? (
                                <div className="flex w-full flex-col gap-2">
                                    <button
                                        type="button"
                                        onClick={() => {
                                            const targetUrl = payModal.qrCode.trim();
                                            if (!isSafeRedirectCheckoutUrl(targetUrl)) {
                                                message.error("支付跳转链接无效或不安全，请刷新重试");
                                                return;
                                            }
                                            window.open(targetUrl, "_blank", "noopener,noreferrer");
                                        }}
                                        className="recharge-btn-tactile flex h-10 w-full cursor-pointer items-center justify-center rounded-xl border-0 !bg-zinc-950 text-xs font-semibold !text-white hover:!bg-zinc-800 dark:!bg-white dark:!text-zinc-950 dark:hover:!bg-zinc-200"
                                    >
                                        前往收银台支付
                                    </button>
                                    <button
                                        type="button"
                                        disabled={checkStatusMutation.isPending}
                                        onClick={handleManualCheck}
                                        className="recharge-btn-tactile flex h-9 w-full cursor-pointer items-center justify-center rounded-xl border border-zinc-200 !bg-white text-xs font-medium !text-zinc-700 hover:border-zinc-300 hover:!text-zinc-950 disabled:opacity-50 dark:border-white/12 dark:!bg-white/[0.03] dark:!text-zinc-300 dark:hover:border-white/25 dark:hover:!text-white"
                                    >
                                        {checkStatusMutation.isPending ? "查询中…" : "我已完成支付"}
                                    </button>
                                </div>
                            ) : (
                                <button
                                    type="button"
                                    disabled={refreshQrMutation.isPending}
                                    onClick={handleRefreshQr}
                                    className="recharge-btn-tactile flex h-10 w-full cursor-pointer items-center justify-center rounded-xl border-0 !bg-zinc-950 text-xs font-semibold !text-white hover:!bg-zinc-800 disabled:opacity-50 dark:!bg-white dark:!text-zinc-950 dark:hover:!bg-zinc-200"
                                >
                                    {refreshQrMutation.isPending ? "获取中…" : "重新获取支付链接"}
                                </button>
                            )}
                        </div>
                    ) : isImageQrMode ? (
                        isSafeQrImageUrl(payModal.qrCode) ? (
                            <>
                                <div key={payModal.orderId} className="recharge-jade-qr recharge-qr-swap mt-5 rounded-[20px] bg-white p-3.5">
                                    <img
                                        src={payModal.qrCode.trim()}
                                        alt="支付二维码"
                                        className={cn(
                                            "block h-[196px] w-[196px] rounded-lg object-contain",
                                            secondsLeft === 0 && "opacity-35",
                                        )}
                                    />
                                </div>
                                <div className="mt-6 flex items-center gap-2 text-xs text-zinc-600 dark:text-zinc-300">
                                    <span
                                        className={cn(
                                            "inline-block size-1.5 rounded-full",
                                            secondsLeft > 0 ? "recharge-live-dot bg-emerald-500 dark:bg-emerald-400" : "bg-zinc-400 dark:bg-zinc-500",
                                        )}
                                    />
                                    <span>
                                        {secondsLeft > 0 ? (
                                            <>
                                                请在{" "}
                                                <strong className="font-mono font-medium tabular-nums text-zinc-950 dark:text-white">
                                                    {formatQrCountdown(secondsLeft)}
                                                </strong>{" "}
                                                内完成扫码
                                            </>
                                        ) : (
                                            "二维码已过期"
                                        )}
                                    </span>
                                </div>
                                <div className="mt-3 flex items-center gap-3 text-[11px]">
                                    <button
                                        type="button"
                                        disabled={refreshQrMutation.isPending}
                                        onClick={handleRefreshQr}
                                        className="cursor-pointer border-0 !bg-transparent p-0 !text-zinc-500 transition-colors hover:!text-zinc-950 disabled:opacity-50 dark:!text-zinc-400 dark:hover:!text-white"
                                    >
                                        {refreshQrMutation.isPending ? "刷新中…" : "刷新二维码"}
                                    </button>
                                </div>
                            </>
                        ) : (
                            <div className="mt-6 flex flex-col items-center gap-3 text-center">
                                <p className="m-0 text-xs text-red-500 dark:text-red-400">支付二维码地址无效或不安全，请刷新重试</p>
                                <button
                                    type="button"
                                    disabled={refreshQrMutation.isPending}
                                    onClick={handleRefreshQr}
                                    className="recharge-btn-tactile h-9 cursor-pointer rounded-xl border-0 !bg-zinc-950 px-4 text-xs font-semibold !text-white hover:!bg-zinc-800 disabled:opacity-50 dark:!bg-white dark:!text-zinc-950 dark:hover:!bg-zinc-200"
                                >
                                    刷新二维码
                                </button>
                            </div>
                        )
                    ) : (
                        <>
                            <div key={payModal.orderId} className="recharge-jade-qr recharge-qr-swap mt-5 rounded-[20px] bg-white p-3">
                                <QRCode
                                    value={payModal.qrCode}
                                    size={196}
                                    bordered={false}
                                    status={secondsLeft > 0 ? "active" : "expired"}
                                    onRefresh={handleRefreshQr}
                                />
                            </div>
                            <div className="mt-6 flex items-center gap-2 text-xs text-zinc-600 dark:text-zinc-300">
                                <span
                                    className={cn(
                                        "inline-block size-1.5 rounded-full",
                                        secondsLeft > 0 ? "recharge-live-dot bg-emerald-500 dark:bg-emerald-400" : "bg-zinc-400 dark:bg-zinc-500",
                                    )}
                                />
                                <span>
                                    {secondsLeft > 0 ? (
                                        <>
                                            请在{" "}
                                            <strong className="font-mono font-medium tabular-nums text-zinc-950 dark:text-white">
                                                {formatQrCountdown(secondsLeft)}
                                            </strong>{" "}
                                            内完成扫码
                                        </>
                                    ) : (
                                        "二维码已过期"
                                    )}
                                </span>
                            </div>
                            <div className="mt-3 flex items-center gap-3 text-[11px]">
                                <button
                                    type="button"
                                    disabled={refreshQrMutation.isPending}
                                    onClick={handleRefreshQr}
                                    className="cursor-pointer border-0 !bg-transparent p-0 !text-zinc-500 transition-colors hover:!text-zinc-950 disabled:opacity-50 dark:!text-zinc-400 dark:hover:!text-white"
                                >
                                    {refreshQrMutation.isPending ? "刷新中…" : "刷新二维码"}
                                </button>
                            </div>
                        </>
                    )}
                </div>
            </div>
        </Modal>
    );
}
