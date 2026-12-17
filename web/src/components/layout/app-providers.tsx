import type { ReactNode } from "react";
import { lazy, Suspense, useEffect } from "react";
import { QueryClientProvider } from "@tanstack/react-query";
import { App, ConfigProvider } from "antd";
import zhCN from "antd/locale/zh_CN";

import { ClientRootInit } from "@/components/layout/client-root-init";
import { CanvasLiquidGlassFilter } from "@/components/ui/canvas-liquid-glass-filter";
import { getAntThemeConfig } from "@/lib/app-theme";
import { appQueryClient } from "@/lib/query-client";
import { useThemeStore } from "@/stores/use-theme-store";

/** Keep root shell free of Pro / notice UI until after first paint. */
const CreditInsufficientGuard = lazy(() => import("@/components/layout/credit-insufficient-guard").then((mod) => ({ default: mod.CreditInsufficientGuard })));
const StorageLimitNotice = lazy(() => import("@/components/layout/storage-limit-notice").then((mod) => ({ default: mod.StorageLimitNotice })));

export function AppProviders({ children }: { children: ReactNode }) {
    const theme = useThemeStore((state) => state.theme);
    const dark = theme === "dark";

    useEffect(() => {
        document.documentElement.classList.toggle("dark", dark);
        document.documentElement.style.colorScheme = theme;
    }, [dark, theme]);

    return (
        <ConfigProvider locale={zhCN} theme={getAntThemeConfig(dark)}>
            <App>
                <Suspense fallback={null}>
                    <CreditInsufficientGuard />
                </Suspense>
                <Suspense fallback={null}>
                    <StorageLimitNotice />
                </Suspense>
                <QueryClientProvider client={appQueryClient}>
                    <CanvasLiquidGlassFilter />
                    <ClientRootInit>{children}</ClientRootInit>
                </QueryClientProvider>
            </App>
        </ConfigProvider>
    );
}
