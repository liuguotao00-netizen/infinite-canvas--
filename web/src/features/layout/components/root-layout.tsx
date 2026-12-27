import { useEffect } from "react";
import { Outlet, useLocation } from "react-router";

import { AppProviders } from "./app-providers";
import { ErrorBoundary } from "@/shared/components/ui/error-boundary";
import { clearChunkReloadAttemptIfReady } from "@/shared/lib/chunk-error";

export function RootLayout() {
    const location = useLocation();
    const pathKey = location.pathname + location.search;

    useEffect(() => {
        // 严禁挂载首帧立刻删除当前路径的 chunk 重载标记：
        // 仅当用户切换到其他无错路径，或当前路由稳定度过 30 秒冷却窗后才清理，避免发版后无限刷新死循环。
        const remainingMs = clearChunkReloadAttemptIfReady(pathKey);
        if (remainingMs === null) return;
        const timer = window.setTimeout(() => {
            clearChunkReloadAttemptIfReady(pathKey);
        }, remainingMs);
        return () => window.clearTimeout(timer);
    }, [pathKey]);

    return (
        <AppProviders>
            <ErrorBoundary resetKey={pathKey}>
                <Outlet />
            </ErrorBoundary>
        </AppProviders>
    );
}
