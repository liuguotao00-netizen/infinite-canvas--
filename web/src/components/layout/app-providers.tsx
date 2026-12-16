import type { ReactNode } from "react";
import { useEffect } from "react";
import dynamic from "@/lib/rr-compat/dynamic";
import { QueryClientProvider } from "@tanstack/react-query";
import { App, ConfigProvider } from "antd";
import zhCN from "antd/locale/zh_CN";

import { ClientRootInit } from "@/components/layout/client-root-init";
import { getAntThemeConfig } from "@/lib/app-theme";
import { appQueryClient } from "@/lib/query-client";
import { useThemeStore } from "@/stores/use-theme-store";

/** Keep root shell free of Pro / notice UI until after first paint. */
const CreditInsufficientGuard = dynamic(
    () => import("@/components/layout/credit-insufficient-guard").then((mod) => mod.CreditInsufficientGuard),
    { ssr: false },
);
const StorageLimitNotice = dynamic(
    () => import("@/components/layout/storage-limit-notice").then((mod) => mod.StorageLimitNotice),
    { ssr: false },
);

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
                <CreditInsufficientGuard />
                <StorageLimitNotice />
                <QueryClientProvider client={appQueryClient}>
                    <ClientRootInit>{children}</ClientRootInit>
                </QueryClientProvider>
            </App>
        </ConfigProvider>
    );
}
