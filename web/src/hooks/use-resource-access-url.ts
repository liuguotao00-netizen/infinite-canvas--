"use client";

import { useEffect, useState } from "react";

import { whenAuthReady } from "@/lib/auth-session";
import { onAuthTokensChanged, readAccessToken } from "@/lib/auth-token";
import { requestDisplayResourceAccess } from "@/services/resource-access";
import { resourceIdFromStorageKey, resourceStorageKey, type ResourceAccessPurpose, type ResourceAccessVariant } from "@/services/api/resources";

type UseResourceAccessUrlOptions = {
    variant?: ResourceAccessVariant;
    purpose?: ResourceAccessPurpose;
    /** 为 false 时不发起解析，直接返回 fallbackSrc（用于懒加载）。 */
    enabled?: boolean;
    /** 解析完成前是否先返回 fallbackSrc；设为 false 时返回空字符串（用于展示加载态）。 */
    fallbackWhileLoading?: boolean;
};

/**
 * 为 `resource:` 资源解析可直接放入 `<img>` / `<video>` / `<audio>` src 的地址：
 * 登录后优先取对象存储预签名直链并在到期前自动刷新；指定变体失败时尝试原件；
 * 未登录、未启用或解析失败时回退 fallbackSrc（通常是同源 API 地址）。
 */
export function useResourceAccessUrl(storageKey: string | undefined | null, fallbackSrc = "", options: UseResourceAccessUrlOptions = {}) {
    const normalizedKey = storageKey?.trim() || "";
    const resourceId = resourceIdFromStorageKey(normalizedKey);
    const variant = options.variant || "original";
    const purpose = options.purpose || "display";
    const enabled = options.enabled !== false;
    const fallbackWhileLoading = options.fallbackWhileLoading !== false;
    const [resolved, setResolved] = useState<{ key: string; url: string } | null>(null);
    const [authVersion, setAuthVersion] = useState(0);

    useEffect(() => onAuthTokensChanged(() => setAuthVersion((value) => value + 1)), []);

    useEffect(() => {
        if (!resourceId || !enabled) return;
        let cancelled = false;
        const key = `${resourceStorageKey(resourceId)}:${purpose}:${variant}`;
        const start = async () => {
            await whenAuthReady();
            if (cancelled) return;
            const token = readAccessToken();
            if (!token) {
                setResolved({ key, url: fallbackSrc });
                return;
            }
            await load(token);
        };
        let timer: ReturnType<typeof setTimeout> | undefined;
        const schedule = (delay: number, token: string) => {
            if (delay <= 0) return;
            timer = setTimeout(() => {
                if (!cancelled) void load(token);
            }, delay);
        };
        const load = async (_token: string) => {
            try {
                const access = await requestDisplayResourceAccess(resourceStorageKey(resourceId), variant, purpose);
                if (cancelled) return;
                const url = access.url || fallbackSrc;
                setResolved((prev) => (prev?.key === key && prev.url === url ? prev : { key, url }));
                const refreshAt = new Date(access.refreshAt).getTime();
                const delay = Number.isFinite(refreshAt) && refreshAt > Date.now() ? Math.max(30_000, refreshAt - Date.now()) : 0;
                if (delay > 0) schedule(delay, _token);
            } catch {
                if (cancelled) return;
                setResolved((prev) => (prev?.key === key ? prev : { key, url: fallbackSrc }));
                schedule(30_000, _token);
            }
        };
        void start();
        return () => {
            cancelled = true;
            if (timer) clearTimeout(timer);
        };
    }, [authVersion, enabled, fallbackSrc, purpose, resourceId, variant]);

    if (!resourceId) return fallbackSrc;
    if (!enabled) return fallbackWhileLoading ? fallbackSrc : "";
    const key = `${resourceStorageKey(resourceId)}:${purpose}:${variant}`;
    if (resolved?.key === key) return resolved.url;
    return fallbackWhileLoading ? fallbackSrc : "";
}
