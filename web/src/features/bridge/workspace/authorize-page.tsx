import { useQuery } from "@tanstack/react-query";
import { App, Button, Spin } from "antd";
import {
    Check,
    CheckCircle2,
    ChevronDown,
    ChevronRight,
    Copy,
    ExternalLink,
    Laptop,
    Lock,
    ShieldAlert,
    ShieldCheck,
    X,
    XCircle,
} from "lucide-react";
import { useMemo, useState } from "react";
import { Link, useSearchParams } from "react-router";

import { getAuthUserDisplayName } from "@/shared/api/auth";
import { cn } from "@/shared/lib/utils";
import { useConfigStore } from "@/shared/stores/use-config-store";
import { useUserStore } from "@/shared/stores/use-user-store";
import { bridgeChipClass, formatShortFingerprint, getBridgeOsLabel, getBridgePairStatusMeta } from "../lib/labels";
import { decideBridgePairing, previewBridgePairing } from "../services/bridge-api";

/**
 * 前端二次防开放重定向校验：仅允许跳转到纯 IP Loopback（http://127.0.0.1:<1024-65535>/callback 或 [::1]）。
 */
export function isSafeLoopbackRedirectUrl(raw?: string): boolean {
    if (!raw) return false;
    try {
        const parsed = new URL(raw);
        if (parsed.protocol !== "http:") return false;
        if (parsed.username || parsed.password || parsed.hash) return false;
        if (parsed.pathname !== "/callback") return false;
        const host = parsed.hostname;
        if (host !== "127.0.0.1" && host !== "[::1]" && host !== "::1") return false;
        const port = Number(parsed.port);
        return Number.isInteger(port) && port >= 1024 && port <= 65535;
    } catch {
        return false;
    }
}

/**
 * `/bridge/authorize?token=mfaz_...` 独立 OAuth 风格设备授权确认页。
 * 彻底移除手动输入 8 位配对码流程；仅接受客户端或终端生成的单次高熵授权链接，
 * 批准后优先毫秒级回调至本机 `127.0.0.1:<port>/callback`，无头远程终端则直接展示完成态。
 */
export default function BridgeAuthorizePage() {
    const { message } = App.useApp();
    const [searchParams] = useSearchParams();
    const user = useUserStore((state) => state.user);
    const publicSettings = useConfigStore((state) => state.publicSettings);
    const featureExplicitlyDisabled = publicSettings !== null && publicSettings.features?.localBridgeEnabled !== true;

    const rawToken = (searchParams.get("token") || "").trim();
    const hasTokenFormat = /^mfaz_[A-Za-z0-9_-]{24,96}$/.test(rawToken);

    const [showSecurity, setShowSecurity] = useState(false);
    const [submitting, setSubmitting] = useState<"approve" | "deny" | null>(null);
    const [doneState, setDoneState] = useState<"approved" | "denied" | null>(null);
    const [redirectUrl, setRedirectUrl] = useState<string>("");

    const preview = useQuery({
        queryKey: ["bridge", "authorize-preview", rawToken],
        queryFn: ({ signal }) => previewBridgePairing(rawToken, signal),
        enabled: !featureExplicitlyDisabled && hasTokenFormat,
        retry: false,
    });

    const origin = typeof window === "undefined" ? "" : window.location.origin;
    const hostLabel = useMemo(() => {
        try {
            return new URL(origin).host;
        } catch {
            return origin;
        }
    }, [origin]);

    const userDisplay = user ? getAuthUserDisplayName(user) : "当前账号";
    const userInitial = userDisplay.trim().slice(0, 1).toUpperCase() || "创";
    const osMeta = preview.data ? getBridgeOsLabel(preview.data.platform, preview.data.arch) : null;
    const statusMeta = preview.data ? getBridgePairStatusMeta(preview.data.status) : null;
    const finalDeviceName = preview.data?.deviceName || "这台电脑";

    const handleCopyFingerprint = () => {
        if (!preview.data?.keyThumbprint) return;
        void navigator.clipboard
            ?.writeText(preview.data.keyThumbprint)
            .then(() => message.success("已复制完整 Ed25519 安全指纹"))
            .catch(() => message.warning("复制失败，请手动选中复制"));
    };

    const handleDecide = async (decision: "approve" | "deny") => {
        if (!preview.data || !hasTokenFormat) return;
        setSubmitting(decision);
        try {
            const res = await decideBridgePairing({
                token: rawToken,
                decision,
            });
            setDoneState(decision === "approve" ? "approved" : "denied");
            if (isSafeLoopbackRedirectUrl(res.callbackRedirectUrl)) {
                const target = res.callbackRedirectUrl!;
                setRedirectUrl(target);
                window.location.assign(target);
                return;
            }
            if (decision === "approve") {
                message.success("授权已完成，设备正在自动上线");
            } else {
                message.success("已拒绝本次设备授权请求");
            }
        } catch (error) {
            message.error(error instanceof Error ? error.message : "操作失败，请重试");
        } finally {
            setSubmitting(null);
        }
    };

    if (featureExplicitlyDisabled) {
        return (
            <main className="flex h-full items-center justify-center bg-[#f7f7f8] p-5 dark:bg-[#09090b]">
                <section className="w-full max-w-[440px] rounded-2xl bg-white p-7 text-center shadow-[0_1px_2px_rgba(9,9,11,0.04),0_0_0_1px_rgba(9,9,11,0.085)] dark:bg-[#111114] dark:shadow-[0_0_0_1px_rgba(255,255,255,0.08)]">
                    <div className="mx-auto mb-3.5 flex size-12 items-center justify-center rounded-2xl bg-zinc-100 text-zinc-600 dark:bg-white/[0.06] dark:text-zinc-300">
                        <Laptop className="size-5" strokeWidth={1.6} />
                    </div>
                    <h1 className="m-0 text-base font-semibold text-zinc-950 dark:text-zinc-100">本地连接暂未开启</h1>
                    <p className="mt-2 mb-5 text-xs leading-5 text-zinc-500 dark:text-zinc-400">
                        当前站点尚未开启「本地连接（mfn-bridge）」功能开关，请联系管理员在管理后台「功能开放」中开启后再授权客户端。
                    </p>
                    <Link to="/bridge">
                        <Button type="primary">前往 AI 接入与本地连接</Button>
                    </Link>
                </section>
            </main>
        );
    }

    if (!hasTokenFormat) {
        return (
            <main className="flex h-full items-center justify-center bg-[#f7f7f8] p-5 dark:bg-[#09090b]">
                <section className="w-full max-w-[440px] rounded-2xl bg-white p-7 text-center shadow-[0_1px_2px_rgba(9,9,11,0.04),0_0_0_1px_rgba(9,9,11,0.085)] dark:bg-[#111114] dark:shadow-[0_0_0_1px_rgba(255,255,255,0.08)]">
                    <div className="mx-auto mb-3.5 flex size-12 items-center justify-center rounded-2xl bg-amber-500/12 text-amber-600 dark:text-amber-400">
                        <ShieldAlert className="size-5" strokeWidth={1.7} />
                    </div>
                    <h1 className="m-0 text-base font-semibold text-zinc-950 dark:text-zinc-100">授权链接无效或缺少凭证</h1>
                    <p className="mt-2 mb-5 text-xs leading-5 text-zinc-500 dark:text-zinc-400">
                        请从桌面客户端点击「绑定没烦恼账号」，或在终端执行 <code className="font-mono">mfn login --server {origin || "https://你的站点域名"}</code> 自动打开有效授权页面。
                    </p>
                    <div className="flex items-center justify-center gap-2">
                        <Link to="/bridge">
                            <Button type="primary">前往本地连接中心</Button>
                        </Link>
                    </div>
                </section>
            </main>
        );
    }

    return (
        <main className="flex h-full items-center justify-center overflow-y-auto bg-[#f7f7f8] px-4 py-8 text-zinc-950 dark:bg-[#09090b] dark:text-zinc-100">
            <section
                className="w-full max-w-[460px] overflow-hidden rounded-2xl bg-white shadow-[0_4px_24px_-8px_rgba(9,9,11,0.08),0_0_0_1px_rgba(9,9,11,0.085)] dark:bg-[#111114] dark:shadow-[0_0_0_1px_rgba(255,255,255,0.09)]"
                aria-label="设备授权确认"
            >
                <header className="flex items-center gap-3 border-b border-zinc-200/80 px-6 py-4 dark:border-zinc-800">
                    <span
                        className={cn(
                            "flex size-10 shrink-0 items-center justify-center rounded-xl",
                            doneState === "approved"
                                ? "bg-emerald-500/15 text-emerald-600 dark:text-emerald-400"
                                : doneState === "denied"
                                  ? "bg-zinc-200/80 text-zinc-500 dark:bg-zinc-800 dark:text-zinc-400"
                                  : "bg-zinc-950 text-white dark:bg-zinc-100 dark:text-zinc-950",
                        )}
                        aria-hidden="true"
                    >
                        {doneState === "approved" ? (
                            <CheckCircle2 className="size-5" />
                        ) : doneState === "denied" ? (
                            <XCircle className="size-5" />
                        ) : (
                            <Laptop className="size-5" strokeWidth={1.7} />
                        )}
                    </span>
                    <div className="min-w-0">
                        <h1 className="m-0 text-base font-semibold tracking-tight">
                            {doneState === "approved"
                                ? "设备授权已完成"
                                : doneState === "denied"
                                  ? "已拒绝本次授权"
                                  : "授权本地设备连接你的账号"}
                        </h1>
                        <p className="mt-0.5 mb-0 text-xs text-zinc-500 dark:text-zinc-400">
                            {doneState
                                ? "你可以随时在「本地连接」管理或吊销已绑定的电脑。"
                                : "请确认这台电脑是你本人正在发起的绑定请求"}
                        </p>
                    </div>
                </header>

                <div className="space-y-4 px-6 py-5">
                    {preview.isLoading ? (
                        <div className="flex flex-col items-center justify-center gap-2.5 py-10 text-xs text-zinc-500 dark:text-zinc-400">
                            <Spin />
                            <span>正在校验授权请求与 Ed25519 公钥指纹…</span>
                        </div>
                    ) : preview.isError || !preview.data ? (
                        <div className="space-y-4 py-4 text-center">
                            <div className="mx-auto flex size-11 items-center justify-center rounded-full bg-red-500/12 text-red-600 dark:text-red-400">
                                <XCircle className="size-5" />
                            </div>
                            <div className="space-y-1">
                                <div className="text-sm font-semibold">无法加载该授权请求</div>
                                <p className="m-0 text-xs leading-5 text-zinc-500 dark:text-zinc-400">
                                    {preview.error instanceof Error
                                        ? preview.error.message
                                        : "授权链接不存在或已过期，请在客户端重新发起绑定。"}
                                </p>
                            </div>
                            <Link to="/bridge">
                                <Button type="primary">返回本地连接中心</Button>
                            </Link>
                        </div>
                    ) : doneState ? (
                        <div className="space-y-3 py-4 text-center">
                            <div
                                className={cn(
                                    "mx-auto flex size-12 items-center justify-center rounded-full",
                                    doneState === "approved"
                                        ? "bg-emerald-500/15 text-emerald-600 dark:text-emerald-400"
                                        : "bg-zinc-200/80 text-zinc-500 dark:bg-zinc-800 dark:text-zinc-400",
                                )}
                                aria-hidden="true"
                            >
                                {doneState === "approved" ? (
                                    <Check className="size-6" strokeWidth={2.5} />
                                ) : (
                                    <X className="size-6" strokeWidth={2.2} />
                                )}
                            </div>
                            <div className="text-sm font-semibold">
                                {doneState === "approved"
                                    ? redirectUrl
                                        ? `「${finalDeviceName}」授权已通过，正在返回客户端…`
                                        : `「${finalDeviceName}」已授权绑定，现在可以关闭此标签页`
                                    : "已拦截本次连接请求"}
                            </div>
                            <p className="mx-auto mb-0 max-w-sm text-xs leading-5 text-zinc-500 dark:text-zinc-400">
                                {doneState === "approved"
                                    ? redirectUrl
                                        ? "正在将一次性授权凭证安全回传到本机客户端。如果浏览器未自动跳转，可点击下方按钮手动完成返回。"
                                        : "远程客户端将在数秒内自动完成 Ed25519 密钥交换并上线，你可以直接返回终端查看结果。"
                                    : "此授权链接已失效。若误点拒绝，请在客户端重新发起授权。"}
                            </p>
                            <div className="flex flex-wrap items-center justify-center gap-2 pt-2">
                                {redirectUrl ? (
                                    <Button type="primary" icon={<ExternalLink className="size-3.5" />} href={redirectUrl}>
                                        返回本机客户端
                                    </Button>
                                ) : null}
                                <Link to="/bridge">
                                    <Button type={redirectUrl ? "default" : "primary"}>前往本地连接管理</Button>
                                </Link>
                            </div>
                        </div>
                    ) : (
                        <>
                            {/* 设备 ↔ 账号连接摘要卡 */}
                            <div className="flex items-center justify-between gap-2 rounded-xl border border-zinc-200/90 bg-zinc-50/70 p-3.5 dark:border-zinc-800 dark:bg-zinc-900/60">
                                <div className="flex min-w-0 items-center gap-2.5">
                                    <span className="flex size-8 shrink-0 items-center justify-center rounded-lg bg-zinc-900/8 text-zinc-900 dark:bg-white/[0.08] dark:text-zinc-100">
                                        <Laptop className="size-4" />
                                    </span>
                                    <div className="min-w-0">
                                        <div className="truncate text-xs font-semibold" title={finalDeviceName}>
                                            {finalDeviceName}
                                        </div>
                                        <div className="truncate text-[11px] text-zinc-500 dark:text-zinc-400">
                                            {osMeta?.full || `${preview.data.platform} · ${preview.data.arch}`}
                                        </div>
                                    </div>
                                </div>

                                <div className="flex shrink-0 items-center gap-1 text-emerald-600 dark:text-emerald-400" aria-hidden="true">
                                    <span className="h-px w-4 bg-zinc-300 dark:bg-zinc-700" />
                                    <span className="flex size-6 items-center justify-center rounded-full border border-emerald-500/30 bg-emerald-500/10">
                                        <Lock className="size-3" />
                                    </span>
                                    <span className="h-px w-4 bg-zinc-300 dark:bg-zinc-700" />
                                </div>

                                <div className="flex min-w-0 items-center gap-2.5">
                                    <span className="flex size-8 shrink-0 items-center justify-center rounded-full bg-zinc-900 text-xs font-semibold text-white dark:bg-zinc-100 dark:text-zinc-950">
                                        {userInitial}
                                    </span>
                                    <div className="min-w-0">
                                        <div className="truncate text-xs font-semibold" title={userDisplay}>
                                            {userDisplay}
                                        </div>
                                        <div className="truncate text-[11px] text-zinc-500 dark:text-zinc-400">{hostLabel}</div>
                                    </div>
                                </div>
                            </div>

                            <div className="flex flex-wrap items-center justify-between gap-2 text-xs">
                                <div className="flex flex-wrap items-center gap-2">
                                    {statusMeta ? <span className={bridgeChipClass(statusMeta.tone)}>{statusMeta.label}</span> : null}
                                    <span className="text-zinc-500 dark:text-zinc-400">客户端 v{preview.data.clientVersion}</span>
                                </div>
                                <span className="text-[11px] text-zinc-500 dark:text-zinc-400">
                                    {preview.data.hasCallback ? "本机自动回传" : "远程终端授权"}
                                </span>
                            </div>

                            <div className="space-y-2 rounded-xl border border-zinc-200/80 bg-zinc-50/50 p-3 text-xs text-zinc-600 dark:border-zinc-800 dark:bg-zinc-900/40 dark:text-zinc-300">
                                <div className="flex items-start gap-2">
                                    <Check className="mt-0.5 size-3.5 shrink-0 text-emerald-600 dark:text-emerald-400" strokeWidth={2.5} />
                                    <span>建立 Ed25519 双向验签加密连接，并同步脱敏硬件摘要与创作软件状态</span>
                                </div>
                                <div className="flex items-start gap-2">
                                    <ShieldCheck className="mt-0.5 size-3.5 shrink-0 text-zinc-700 dark:text-zinc-300" />
                                    <span>零远程 Shell 执行权限，仅开放 5 大确定性本地创作能力并支持随时一键暂停或吊销</span>
                                </div>
                            </div>

                            <div className="rounded-xl border border-zinc-200/80 dark:border-zinc-800">
                                <button
                                    type="button"
                                    className="flex w-full cursor-pointer items-center justify-between gap-2 px-3.5 py-2.5 text-left text-xs font-medium text-zinc-700 dark:text-zinc-300"
                                    aria-expanded={showSecurity}
                                    onClick={() => setShowSecurity((v) => !v)}
                                >
                                    <span className="inline-flex items-center gap-1.5">
                                        {showSecurity ? <ChevronDown className="size-3.5" /> : <ChevronRight className="size-3.5" />}
                                        <span>安全校验信息（防钓鱼）</span>
                                    </span>
                                    {!showSecurity ? (
                                        <span className="font-mono text-[11px] text-zinc-500">
                                            {formatShortFingerprint(preview.data.keyThumbprint)}
                                        </span>
                                    ) : null}
                                </button>
                                {showSecurity ? (
                                    <div className="grid grid-cols-[96px_1fr] gap-x-3 gap-y-2 border-t border-zinc-200/80 px-3.5 py-3 text-xs dark:border-zinc-800">
                                        <span className="text-zinc-500">当前服务地址</span>
                                        <span className="break-all font-mono">{origin}</span>
                                        <span className="text-zinc-500">绑定账号</span>
                                        <span>{user ? `${userDisplay} (@${user.username})` : "未登录"}</span>
                                        <span className="text-zinc-500">公钥安全指纹</span>
                                        <span className="flex items-center gap-1.5">
                                            <span className="break-all font-mono text-[11px]">{preview.data.keyThumbprint}</span>
                                            <button
                                                type="button"
                                                className="inline-flex size-6 shrink-0 cursor-pointer items-center justify-center rounded hover:bg-zinc-100 dark:hover:bg-zinc-800"
                                                onClick={handleCopyFingerprint}
                                                aria-label="复制设备安全指纹"
                                            >
                                                <Copy className="size-3.5" />
                                            </button>
                                        </span>
                                    </div>
                                ) : null}
                            </div>
                        </>
                    )}
                </div>

                {preview.data && !doneState ? (
                    <footer className="flex items-center justify-between gap-2.5 border-t border-zinc-200/80 px-6 py-4 dark:border-zinc-800">
                        <Button
                            disabled={preview.data.status !== "pending" || submitting !== null}
                            loading={submitting === "deny"}
                            onClick={() => void handleDecide("deny")}
                        >
                            拒绝授权
                        </Button>
                        <Button
                            type="primary"
                            className="flex-1"
                            disabled={preview.data.status !== "pending" || submitting !== null}
                            loading={submitting === "approve"}
                            onClick={() => void handleDecide("approve")}
                        >
                            {preview.data.status === "pending"
                                ? "允许授权"
                                : `当前状态：${statusMeta?.label || "不可用"}`}
                        </Button>
                    </footer>
                ) : null}
            </section>
        </main>
    );
}
