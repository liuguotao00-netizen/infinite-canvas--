"use client";

import { useCallback, useEffect, useState } from "react";

import { fetchUserStorageUsage } from "@/services/api/user-config";
import { useUserStore } from "@/stores/use-user-store";

export function useUserStorageUsage(enabled = true) {
    const token = useUserStore((state) => state.token);
    const [usage, setUsage] = useState<{ bytes: number; quotaBytes: number } | null>(null);
    const [loading, setLoading] = useState(false);

    const refresh = useCallback(async () => {
        if (!token) {
            setUsage(null);
            return;
        }
        setLoading(true);
        try {
            const payload = await fetchUserStorageUsage(token);
            setUsage({
                bytes: Number(payload.bytes) || 0,
                quotaBytes: Number(payload.quotaBytes) || 0,
            });
        } catch {
            setUsage({ bytes: 0, quotaBytes: 0 });
        } finally {
            setLoading(false);
        }
    }, [token]);

    useEffect(() => {
        if (!enabled || !token) {
            setUsage(null);
            return;
        }
        void refresh();
    }, [enabled, refresh, token]);

    return { usage, loading, refresh };
}