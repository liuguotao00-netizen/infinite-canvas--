"use client";

import { useRouter } from "next/navigation";
import { useEffect } from "react";

import { RechargeView } from "@/app/(user)/recharge/recharge-view";
import { useUserStore } from "@/stores/use-user-store";

export default function RechargePage() {
    const router = useRouter();
    const token = useUserStore((state) => state.token);
    const isReady = useUserStore((state) => state.isReady);

    useEffect(() => {
        if (!isReady) return;
        if (!token) router.replace("/login?redirect=/recharge");
    }, [isReady, token, router]);

    if (!token) return null;

    return (
        <main>
            <RechargeView />
        </main>
    );
}
