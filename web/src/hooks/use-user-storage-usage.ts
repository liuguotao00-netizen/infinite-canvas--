"use client";

import { useCallback, useEffect, useState } from "react";

import { STORAGE_USAGE_REFRESH_EVENT } from "@/components/layout/storage-limit-notice";
import { fetchUserStorageUsage, type UserStorageUsage } from "@/services/api/user-config";
import { useUserStore } from "@/stores/use-user-store";

export type NormalizedStorageUsage = {
    bytes: number;
    quotaBytes: number;
    grantedBytes: number;
    unlimited: boolean;
    overLimit: boolean;
    readOnly: boolean;
    readOnlyAt?: string;
    raw: UserStorageUsage | null;
};

export function useUserStorageUsage(enabled = true) {
    const token = useUserStore((state) => state.token);
    const [usage, setUsage] = useState<NormalizedStorageUsage | null>(null);
    const [loading, setLoading] = useState(false);

    const refresh = useCallback(async () => {
        if (!token) {
            setUsage(null);
            return;
        }
        setLoading(true);
        try {
            const payload = await fetchUserStorageUsage(token);
            const file = payload.file;
            setUsage({
                bytes: Number(file?.used) || 0,
                quotaBytes: file?.unlimited ? 0 : Number(file?.total) || 0,
                grantedBytes: Number(file?.granted) || 0,
                unlimited: Boolean(file?.unlimited),
                overLimit: Boolean(file?.overLimit),
                readOnly: Boolean(file?.readOnly),
                readOnlyAt: file?.readOnlyAt,
                raw: payload,
            });
        } catch {
            setUsage({
                bytes: 0,
                quotaBytes: 0,
                grantedBytes: 0,
                unlimited: true,
                overLimit: false,
                readOnly: false,
                raw: null,
            });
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

    useEffect(() => {
        if (!enabled) return;
        const onRefresh = () => void refresh();
        window.addEventListener(STORAGE_USAGE_REFRESH_EVENT, onRefresh);
        return () => window.removeEventListener(STORAGE_USAGE_REFRESH_EVENT, onRefresh);
    }, [enabled, refresh]);

    return { usage, loading, refresh };
}
