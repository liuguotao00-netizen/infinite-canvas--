import { useCallback, useEffect, useState } from "react";
import { Button } from "antd";
import { RefreshCw, WifiOff } from "lucide-react";
import { Outlet, useLocation, useNavigate } from "react-router";

import { AppTopNav } from "@/features/layout";
import { retryBootstrapAuthSession } from "@/shared/auth/auth-session";
import { useConfigStore } from "@/shared/stores/use-config-store";
import { useUserStore } from "@/shared/stores/use-user-store";

const protectedPrefixes = ["/assets", "/account", "/recharge", "/plugins", "/bridge"];

export default function UserLayout() {
    const location = useLocation();
    const pathname = location.pathname;
    const fullPath = `${location.pathname}${location.search}${location.hash}`;
    const navigate = useNavigate();
    const user = useUserStore((state) => state.user);
    const status = useUserStore((state) => state.status);
    const isReady = useUserStore((state) => state.isReady);
    const [retrying, setRetrying] = useState(false);
    const isProtectedPage = protectedPrefixes.some((prefix) => pathname === prefix || pathname.startsWith(`${prefix}/`));
    const isOfflineError = status === "offlineError";

    useEffect(() => {
        // 仅在明确确认未登录（status === "guest"）时重定向到登录页，并完整保留路径与 query；
        // 遇 offlineError（断网/后端 5xx）时严禁踢回 /login，避免丢失当前路径与未保存状态。
        if (!isReady || !isProtectedPage || user || status !== "guest") return;
        navigate(`/login?redirect=${encodeURIComponent(fullPath)}`, { replace: true });
    }, [fullPath, isProtectedPage, isReady, navigate, status, user]);

    const handleRetryConnect = useCallback(async () => {
        if (retrying) return;
        setRetrying(true);
        try {
            await retryBootstrapAuthSession();
            if (useUserStore.getState().status !== "offlineError") {
                await useConfigStore.getState().loadPublicSettings();
            }
        } finally {
            setRetrying(false);
        }
    }, [retrying]);

    const showOfflineBlockingView = isProtectedPage && isOfflineError && !user;
    const showOfflineBanner = isOfflineError && !showOfflineBlockingView;

    return (
        <div className="flex h-dvh flex-col overflow-hidden bg-background text-foreground">
            <AppTopNav />
            {showOfflineBanner ? (
                <div
                    role="status"
                    className="flex shrink-0 flex-wrap items-center justify-between gap-2 border-b border-amber-500/30 bg-amber-500/10 px-4 py-2 text-xs text-amber-800 dark:text-amber-200"
                >
                    <span className="inline-flex items-center gap-2">
                        <WifiOff className="size-3.5 shrink-0" />
                        网络连接异常，暂时无法连接服务端，当前已保留本地内容与访问路径。
                    </span>
                    <Button size="small" icon={<RefreshCw className="size-3.5" />} loading={retrying} onClick={() => void handleRetryConnect()}>
                        重试连接
                    </Button>
                </div>
            ) : null}
            <div className="min-h-0 flex-1 overflow-hidden">
                {showOfflineBlockingView ? (
                    <div role="alert" className="flex h-full flex-col items-center justify-center gap-3 p-6 text-center">
                        <div className="flex size-12 items-center justify-center rounded-full border border-border bg-muted/50 text-muted-foreground">
                            <WifiOff className="size-5" />
                        </div>
                        <h1 className="m-0 text-base font-semibold text-foreground">网络连接异常</h1>
                        <p className="m-0 max-w-md text-sm text-muted-foreground">
                            暂时无法验证登录状态，已为您保留当前页面路径，请检查网络或服务状态后重试。
                        </p>
                        <Button type="primary" icon={<RefreshCw className="size-4" />} loading={retrying} onClick={() => void handleRetryConnect()}>
                            重试连接
                        </Button>
                    </div>
                ) : isProtectedPage && (!isReady || !user) ? null : (
                    <Outlet />
                )}
            </div>
        </div>
    );
}