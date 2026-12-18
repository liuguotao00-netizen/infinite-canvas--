"use client";
import { readAccessToken } from "@/lib/auth-token";

/**
 * 资源访问地址解析服务：合批调用 `/api/v1/resources/access` 获取对象存储签名直链，
 * 维护内存与跨页面缓存、到期前刷新，并在账号切换时清空缓存。
 * API 层（`api/resources.ts`）只保留资源 URL 合同，不依赖 store。
 */

import localforage from "localforage";

import { createScopedLocalforageStore } from "@/lib/scoped-localforage";
import { getActiveUserScope } from "@/lib/user-scope";
import {
    resourceIdFromStorageKey,
    type ResourceAccess,
    type ResourceAccessPurpose,
    type ResourceAccessRequestItem,
    type ResourceAccessResult,
    type ResourceAccessVariant,
} from "@/services/api/resources";
import { ApiError, apiPost } from "@/services/api/request";

type CachedResourceAccess = { value: ResourceAccess; expiresAt: number };

type PendingResourceAccess = {
    key: string;
    scope: string;
    generation: number;
    payload: ResourceAccessRequestItem;
    resolve: (value: ResourceAccess) => void;
    reject: (reason?: unknown) => void;
};

const accessStore = createScopedLocalforageStore(localforage.createInstance({ name: "mfncanvas", storeName: "resource_access" }));
const accessCache = new Map<string, CachedResourceAccess>();
const accessRequests = new Map<string, Promise<ResourceAccess>>();
const pendingResourceAccess = new Map<string, PendingResourceAccess>();
let resourceAccessBatchTimer: ReturnType<typeof setTimeout> | undefined;
let accessGeneration = 0;

const RESOURCE_ACCESS_BATCH_LIMIT = 100;
const RESOURCE_ACCESS_BATCH_DELAY_MS = 16;

function persistedDisplayAccessKey(resourceId: string, variant: ResourceAccessVariant) {
    return `resource-access-v1:${resourceId}:${variant}`;
}

function shouldPersistDisplayAccess(value: ResourceAccess) {
    // 只跨页面缓存 OSS/CDN 直连地址；平台本地/代理地址只在内存中保留。
    return value.delivery === "origin";
}

function resourceAccessCacheExpiry(value: ResourceAccess, now = Date.now()) {
    const expiresAt = value.expiresAt ? new Date(value.expiresAt).getTime() : Number.NaN;
    if (Number.isFinite(expiresAt) && expiresAt <= now + 1000) return now;
    const refreshAt = value.refreshAt ? new Date(value.refreshAt).getTime() : Number.NaN;
    let expiry = now + 5 * 60_000;
    if (Number.isFinite(refreshAt) && refreshAt > now) expiry = refreshAt;
    else if (Number.isFinite(expiresAt) && expiresAt > now + 15_000) expiry = expiresAt - 15_000;
    if (Number.isFinite(expiresAt)) expiry = Math.min(expiry, Math.max(now, expiresAt - 1000));
    return expiry;
}

async function readPersistedDisplayAccess(resourceId: string, variant: ResourceAccessVariant, expectedRevision?: string): Promise<CachedResourceAccess | undefined> {
    // 资源内容 revision 变化后旧签名直链可能指向旧对象；没有可校验 revision 时不使用跨页面持久化缓存。
    if (!expectedRevision) return undefined;
    try {
        const raw = await accessStore.getItem<string>(persistedDisplayAccessKey(resourceId, variant));
        if (!raw) return undefined;
        const parsed = JSON.parse(raw) as Partial<CachedResourceAccess>;
        if (!parsed.value?.url || !shouldPersistDisplayAccess(parsed.value) || typeof parsed.expiresAt !== "number") return undefined;
        if (parsed.value.revision !== expectedRevision) {
            await accessStore.removeItem(persistedDisplayAccessKey(resourceId, variant));
            return undefined;
        }
        if (parsed.expiresAt <= Date.now()) return undefined;
        const actualExpiresAt = parsed.value.expiresAt ? new Date(parsed.value.expiresAt).getTime() : Number.NaN;
        if (Number.isFinite(actualExpiresAt) && actualExpiresAt <= Date.now() + 1000) {
            await accessStore.removeItem(persistedDisplayAccessKey(resourceId, variant));
            return undefined;
        }
        return parsed as CachedResourceAccess;
    } catch {
        return undefined;
    }
}

async function persistDisplayAccess(resourceId: string, variant: ResourceAccessVariant, entry: CachedResourceAccess) {
    if (!shouldPersistDisplayAccess(entry.value) || entry.expiresAt <= Date.now()) return;
    try {
        await accessStore.setItem(persistedDisplayAccessKey(resourceId, variant), JSON.stringify(entry));
    } catch {
        // 缓存失败不影响资源访问。
    }
}

/** 账号切换或退出时清空资源直链缓存（含当前 scope 的持久化签名地址）。 */
export function clearResourceAccessCache() {
    accessGeneration += 1;
    if (resourceAccessBatchTimer !== undefined) {
        clearTimeout(resourceAccessBatchTimer);
        resourceAccessBatchTimer = undefined;
    }
    const abortError = new DOMException("资源访问请求已因账号切换失效", "AbortError");
    pendingResourceAccess.forEach((entry) => entry.reject(abortError));
    pendingResourceAccess.clear();
    accessCache.clear();
    accessRequests.clear();
    void accessStore.clear().catch(() => undefined);
}

async function fetchResourceAccessBatch(items: ResourceAccessRequestItem[]) {
    const token = readAccessToken() || "";
    if (!token) throw new ApiError("登录后获取资源直链", 401, "unauthorized");
    const data = await apiPost<{ items: ResourceAccessResult[] }>("/api/v1/resources/access", items, token);
    return data?.items || [];
}

function assertResourceRequestCurrent(generation: number, scope: string) {
    if (generation !== accessGeneration || scope !== getActiveUserScope()) {
        throw new DOMException("资源访问请求已因账号切换失效", "AbortError");
    }
}

function resourceAccessAbortError() {
    return new DOMException("资源访问请求已因账号切换失效", "AbortError");
}

function scheduleResourceAccessBatch() {
    if (resourceAccessBatchTimer !== undefined) return;
    resourceAccessBatchTimer = setTimeout(() => {
        resourceAccessBatchTimer = undefined;
        void flushResourceAccessBatch();
    }, RESOURCE_ACCESS_BATCH_DELAY_MS);
}

function enqueueResourceAccess(entry: Omit<PendingResourceAccess, "resolve" | "reject">) {
    return new Promise<ResourceAccess>((resolve, reject) => {
        pendingResourceAccess.set(entry.key, { ...entry, resolve, reject });
        scheduleResourceAccessBatch();
    });
}

async function completeResourceAccessBatchEntry(entry: PendingResourceAccess, item: ResourceAccessResult | undefined) {
    if (entry.generation !== accessGeneration || entry.scope !== getActiveUserScope()) throw resourceAccessAbortError();
    if (!item?.access?.url) throw new Error(item?.error?.msg || "后端未返回资源访问地址");
    const value = item.access;
    const cachedEntry = { value, expiresAt: resourceAccessCacheExpiry(value) } satisfies CachedResourceAccess;
    if (cachedEntry.expiresAt > Date.now()) {
        accessCache.set(entry.key, cachedEntry);
        if (entry.payload.purpose === "display") await persistDisplayAccess(entry.payload.resourceId, entry.payload.variant ?? "original", cachedEntry);
    }
    if (entry.generation !== accessGeneration || entry.scope !== getActiveUserScope()) {
        accessCache.delete(entry.key);
        throw resourceAccessAbortError();
    }
    return value;
}

async function flushResourceAccessBatch() {
    const currentScope = getActiveUserScope();
    const currentGeneration = accessGeneration;
    const queuedEntries = Array.from(pendingResourceAccess.values());
    pendingResourceAccess.clear();
    const entries: PendingResourceAccess[] = [];
    for (const entry of queuedEntries) {
        if (entry.scope !== currentScope || entry.generation !== currentGeneration) entry.reject(resourceAccessAbortError());
        else if (entries.length < RESOURCE_ACCESS_BATCH_LIMIT) entries.push(entry);
        else pendingResourceAccess.set(entry.key, entry);
    }
    if (!entries.length) {
        if (pendingResourceAccess.size) scheduleResourceAccessBatch();
        return;
    }
    try {
        const data = await fetchResourceAccessBatch(entries.map((entry) => entry.payload));
        await Promise.all(
            entries.map(async (entry, index) => {
                try {
                    entry.resolve(await completeResourceAccessBatchEntry(entry, data[index]));
                } catch (error) {
                    entry.reject(error);
                }
            }),
        );
    } catch (error) {
        entries.forEach((entry) => entry.reject(error));
    } finally {
        if (pendingResourceAccess.size) scheduleResourceAccessBatch();
    }
}

/**
 * 获取资源的访问描述。展示用途优先命中内存/跨页面缓存；
 * 普通展示地址按 refreshAt 提前刷新，账号切换后丢弃旧请求。
 */
export async function getResourceAccess(
    storageKey: string | undefined,
    purpose: ResourceAccessPurpose = "display",
    variant: ResourceAccessVariant = "original",
    downloadName = "",
    options: { forceRefresh?: boolean; expectedRevision?: string } = {},
): Promise<ResourceAccess> {
    const id = resourceIdFromStorageKey(storageKey);
    if (!id) throw new Error("当前媒体尚未上传到后端资源存储");
    const scope = getActiveUserScope();
    const generation = accessGeneration;
    const cacheKey = `${scope}:${id}:${purpose}:${variant}:${downloadName}`;
    if (options.forceRefresh === true) {
        accessCache.delete(cacheKey);
        accessRequests.delete(cacheKey);
        if (purpose === "display") {
            try {
                await accessStore.removeItem(persistedDisplayAccessKey(id, variant));
            } catch {
                // 持久化缓存可选，失败不影响请求。
            }
        }
    }
    const cached = accessCache.get(cacheKey);
    if (cached && cached.expiresAt > Date.now()) return cached.value;
    const pending = accessRequests.get(cacheKey);
    if (pending) return pending;
    let request!: Promise<ResourceAccess>;
    request = (async () => {
        try {
            if (purpose === "display") {
                const persisted = await readPersistedDisplayAccess(id, variant, options.expectedRevision);
                assertResourceRequestCurrent(generation, scope);
                if (persisted) {
                    accessCache.set(cacheKey, persisted);
                    return persisted.value;
                }
            }
            return await enqueueResourceAccess({
                key: cacheKey,
                scope,
                generation,
                payload: { resourceId: id, purpose, variant, ...(downloadName ? { downloadName } : {}) },
            });
        } catch (error) {
            if (error instanceof ApiError) throw error;
            throw error;
        } finally {
            if (accessRequests.get(cacheKey) === request) accessRequests.delete(cacheKey);
        }
    })();
    accessRequests.set(cacheKey, request);
    return request;
}

export async function requestDisplayResourceAccess(storageKey: string | undefined, variant: ResourceAccessVariant = "original", purpose: ResourceAccessPurpose = "display") {
    try {
        return await getResourceAccess(storageKey, purpose, variant);
    } catch (error) {
        const aborted = error instanceof DOMException && error.name === "AbortError";
        if (aborted || variant === "original") throw error;
        return getResourceAccess(storageKey, purpose, "original");
    }
}

/** 命令式场景（如 contenteditable 芯片）解析展示地址，失败时回退同源地址。 */
export async function resolveResourceDisplayUrl(storageKey: string | undefined, fallback = "", variant: ResourceAccessVariant = "original") {
    if (!resourceIdFromStorageKey(storageKey)) return fallback;
    try {
        const access = await requestDisplayResourceAccess(storageKey, variant);
        return access.url || fallback;
    } catch {
        return fallback;
    }
}
