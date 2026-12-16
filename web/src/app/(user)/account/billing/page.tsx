"use client";

import { useRouter } from "@/lib/rr-compat/navigation";
import { useEffect } from "react";

import { BillingView } from "@/app/(user)/account/billing/billing-view";
import { useUserStore } from "@/stores/use-user-store";

export default function AccountBillingPage() {
    const router = useRouter();
    const token = useUserStore((state) => state.token);
    const isReady = useUserStore((state) => state.isReady);

    useEffect(() => {
        if (!isReady) return;
        if (!token) router.replace("/login?redirect=/account/billing");
    }, [isReady, token, router]);

    if (!token) return null;

    return (
        <main>
            <BillingView />
        </main>
    );
}
