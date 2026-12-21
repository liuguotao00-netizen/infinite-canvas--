import { useEffect } from "react";
import { Outlet } from "react-router";

import { AppTopNav } from "@/features/layout";
import { useLocation, useNavigate } from "react-router";
import { useUserStore } from "@/shared/stores/use-user-store";


const protectedPrefixes = ["/assets", "/asset-library", "/account", "/recharge", "/plugins"];

export default function UserLayout() {
    const pathname = useLocation().pathname;
    const navigate = useNavigate();
    const user = useUserStore((state) => state.user);
    const isReady = useUserStore((state) => state.isReady);
    const isProtectedPage = protectedPrefixes.some((prefix) => pathname === prefix || pathname.startsWith(`${prefix}/`));


    useEffect(() => {
        if (!isReady || !isProtectedPage || user) return;
        navigate(`/login?redirect=${encodeURIComponent(pathname)}`, { replace: true });
    }, [isProtectedPage, isReady, pathname, navigate, user]);

    return (
        <div className="flex h-dvh flex-col overflow-hidden bg-background text-foreground">
            <AppTopNav />
            <div className="min-h-0 flex-1 overflow-hidden">{isProtectedPage && (!isReady || !user) ? null : <Outlet />}</div>
        </div>
    );
}