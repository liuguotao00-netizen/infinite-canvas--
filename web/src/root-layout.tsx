import { Outlet } from "react-router";

import { AppProviders } from "@/components/layout/app-providers";

export function RootLayout() {
    return (
        <AppProviders>
            <Outlet />
        </AppProviders>
    );
}
