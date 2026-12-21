import { useEffect } from "react";
import { Outlet, useLocation } from "react-router";

import { AppProviders } from "./app-providers";
import { ErrorBoundary } from "@/shared/ui/error-boundary";

export function RootLayout() {
    const location = useLocation();
    useEffect(() => {
        // 页面成功挂载后清理 chunk 失败恢复标记，允许后续版本更新时再次自动重载。
        try {
            window.sessionStorage.removeItem("mfncanvas:chunk-reload-path");
        } catch {
            // 忽略隐私模式下的存储异常。
        }
    }, []);
    return (
        <AppProviders>
            <ErrorBoundary resetKey={location.pathname + location.search}>
                <Outlet />
            </ErrorBoundary>
        </AppProviders>
    );
}
