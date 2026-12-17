"use client";

import { useNavigate, useSearchParams } from "react-router";
import { useEffect } from "react";

import { RechargeView, type RechargeTab } from "@/app/(user)/recharge/recharge-view";
import { useUserStore } from "@/stores/use-user-store";

function rechargeTabFromQuery(value: string | null): RechargeTab {
    if (value === "storage" || value === "membership") return value;
    return "credits";
}

export default function RechargePage() {
    const navigate = useNavigate();
    const [searchParams] = useSearchParams();
    const token = useUserStore((state) => state.token);
    const isReady = useUserStore((state) => state.isReady);
    const initialTab = rechargeTabFromQuery(searchParams.get("tab"));

    useEffect(() => {
        if (!isReady) return;
        if (!token) navigate("/login?redirect=/recharge", { replace: true });
    }, [isReady, token, navigate]);

    if (!token) return null;

    return (
        <main className="hover-scrollbar h-full overflow-y-auto">
            <RechargeView key={initialTab} initialTab={initialTab} />
        </main>
    );
}
