"use client";

import { useNavigate } from "react-router";
import { useEffect } from "react";

import { BillingView } from "@/app/(user)/account/billing/billing-view";
import { useUserStore } from "@/stores/use-user-store";

export default function AccountBillingPage() {
    const navigate = useNavigate();
    const token = useUserStore((state) => state.token);
    const isReady = useUserStore((state) => state.isReady);

    useEffect(() => {
        if (!isReady) return;
        if (!token) navigate("/login?redirect=/account/billing", { replace: true });
    }, [isReady, token, navigate]);

    if (!token) return null;

    return (
        <main>
            <BillingView />
        </main>
    );
}
