"use client";

import { useEffect, useState, useSyncExternalStore } from "react";
import { requestDisplayResourceAccess } from "@/shared/api/resource-access";
import {
    resourceIdFromStorageKey,
    resourceStorageKey,
    type ResourceAccessPurpose,
    type ResourceAccessVariant,
} from "@/shared/api/resources";
import { currentAccountId, subscribeAuthUserSnapshot } from "@/shared/auth/session-snapshot";

type UseResourceAccessUrlOptions = {
    variant?: ResourceAccessVariant;
    purpose?: ResourceAccessPurpose;
    /** 为 false 时不发起解析，直接返回 fallbackSrc（用于懒加载）。 */
    enabled?: boolean;
    /** 解析完成前是否先返回 fallbackSrc；设为 false 时返回空字符串（用于展示加载态）。 */
    fallbackWhileLoading?: boolean;
};

/** 失败重试采用有限指数退避，避免断网/权限问题时无限轮询。 */
const MAX_RETRY_ATTEMPTS = 4;
const RETRY_BASE_DELAY_MS = 1_000;
const RETRY_MAX_DELAY_MS = 30_000;
const REFRESH_MIN_DELAY_MS = 30_000;

function retryDelayMs(attempt: number) {
    return Math.min(RETRY_BASE_DELAY_MS * 2 ** Math.max(0, attempt), RETRY_MAX_DELAY_MS);
}

/**
 * 为 `resource:` 资源解析可直接放入 `<img>` / `<video>` / `<audio>` src 的地址：
 * 已登录时优先取对象存储预签名直链并在到期前刷新；指定变体失败时尝试原件；
 * 未登录、未启用、失败重试耗尽时回退 fallbackSrc（通常是同源 API 地址，浏览器自动携带 Cookie）。
 * 账号 ID 来自 shared 会话快照，避免 shared hook 依赖旧 stores 层。
 */
export function useResourceAccessUrl(storageKey: string | undefined | null, fallbackSrc = "", options: UseResourceAccessUrlOptions = {}) {
    const normalizedKey = storageKey?.trim() || "";
    const resourceId = resourceIdFromStorageKey(normalizedKey);
    const variant = options.variant || "original";
    const purpose = options.purpose || "display";
    const enabled = options.enabled !== false;
    const fallbackWhileLoading = options.fallbackWhileLoading !== false;
    const [resolved, setResolved] = useState<{ key: string; url: string } | null>(null);
    const accountId = useSyncExternalStore(subscribeAuthUserSnapshot, currentAccountId, () => "");

    useEffect(() => {
        if (!resourceId || !enabled) return;
        let cancelled = false;
        let timer: ReturnType<typeof setTimeout> | undefined;
        const key = `${resourceStorageKey(resourceId)}:${purpose}:${variant}`;
        const fallback = () => {
            if (cancelled) return;
            setResolved((prev) => (prev?.key === key && prev.url === fallbackSrc ? prev : { key, url: fallbackSrc }));
        };
        const schedule = (delay: number, task: () => void) => {
            if (cancelled || delay <= 0) return;
            timer = setTimeout(task, delay);
        };
        const load = async (attempt: number) => {
            if (!accountId) {
                fallback();
                return;
            }
            try {
                const access = await requestDisplayResourceAccess(resourceStorageKey(resourceId), variant, purpose);
                if (cancelled) return;
                const url = access.url || fallbackSrc;
                setResolved((prev) => (prev?.key === key && prev.url === url ? prev : { key, url }));
                const refreshAt = new Date(access.refreshAt).getTime();
                const delay = Number.isFinite(refreshAt) && refreshAt > Date.now() ? Math.max(REFRESH_MIN_DELAY_MS, refreshAt - Date.now()) : 0;
                schedule(delay, () => void load(0));
            } catch (error) {
                if (cancelled) return;
                if (error instanceof DOMException && error.name === "AbortError") return;
                fallback();
                if (attempt >= MAX_RETRY_ATTEMPTS) return;
                schedule(retryDelayMs(attempt), () => void load(attempt + 1));
            }
        };
        void load(0);
        return () => {
            cancelled = true;
            if (timer) clearTimeout(timer);
        };
    }, [accountId, enabled, fallbackSrc, purpose, resourceId, variant]);

    if (!resourceId) return fallbackSrc;
    if (!enabled) return fallbackWhileLoading ? fallbackSrc : "";
    const key = `${resourceStorageKey(resourceId)}:${purpose}:${variant}`;
    if (resolved?.key === key) return resolved.url;
    return fallbackWhileLoading ? fallbackSrc : "";
}

/** 命令式解析展示地址；实现迁移到 shared 后保留原调用体验。 */
