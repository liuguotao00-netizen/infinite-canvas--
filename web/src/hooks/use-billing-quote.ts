"use client";

import { useEffect, useState } from "react";

import { quoteBilling } from "@/services/api/billing";
import { useUserStore } from "@/stores/use-user-store";

export type UseBillingQuoteInput = {
    channelMode: string;
    model: string;
    resolution?: string;
    count?: string | number;
    seconds?: string | number;
};

function resolveQuantity(input: UseBillingQuoteInput) {
    const seconds = Number(input.seconds);
    if (input.seconds !== undefined && seconds === -1) return 15;
    return Math.max(1, Math.floor(Math.abs(Number(input.seconds ?? input.count)) || 1));
}

/** 与后端 QuoteModelPrice 同源估价；非云端渠道返回 0。 */
export function useBillingQuote(input: UseBillingQuoteInput) {
    const token = useUserStore((state) => state.token);
    const [credits, setCredits] = useState(0);
    const quantity = resolveQuantity(input);
    const enabled = input.channelMode === "remote" && Boolean(input.model.trim()) && Boolean(token);

    useEffect(() => {
        if (!enabled || !token) {
            setCredits(0);
            return;
        }
        let cancelled = false;
        const timer = window.setTimeout(() => {
            quoteBilling(token, {
                modelKey: input.model.trim(),
                quantity,
                resolution: input.resolution || "",
                imageOutputs: quantity,
            })
                .then((quote) => {
                    if (!cancelled) setCredits(Number(quote.credits) || 0);
                })
                .catch(() => {
                    if (!cancelled) setCredits(0);
                });
        }, 180);
        return () => {
            cancelled = true;
            window.clearTimeout(timer);
        };
    }, [enabled, token, input.model, input.resolution, quantity]);

    return credits;
}
