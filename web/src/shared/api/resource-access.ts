import pRetry, { AbortError as PRetryAbortError } from "p-retry";
import { ApiError, apiPost } from "@/shared/api/client";
import {
    resourceIdFromStorageKey,
    type ResourceAccess,
    type ResourceAccessPurpose,
    type ResourceAccessRequestItem,
    type ResourceAccessResult,
    type ResourceAccessVariant,
} from "@/shared/api/resources";
import { currentAccountId } from "@/shared/auth/session-snapshot";

type CachedResourceAccess = { value: ResourceAccess; expiresAt: number };

type PendingResourceAccess = {
    key: string;
    scope: string;
    generation: number;
    payload: ResourceAccessRequestItem;
    resolve: (value: ResourceAccess) => void;
    reject: (reason?: unknown) => void;
};

const RESOURCE_ACCESS_BATCH_LIMIT = 100;
const RESOURCE_ACCESS_BATCH_DELAY_MS = 16;
/** 批量访问请求失败后的最大重试次数与退避基数；仅覆盖可恢复错误，不做无限重试。 */
const RESOURCE_ACCESS_MAX_RETRIES = 2;
const RESOURCE_ACCESS_RETRY_BASE_DELAY_MS = 150;

/**
 * 判断批量访问请求是否值得重试。
 * 账号切换（AbortError）、4xx 鉴权/参数错误以及后端已明确返回的单项错误都不重试；
 * 网络异常、5xx、408、429 等瞬时错误做有限退避重试。
 */
function isRetryableResourceAccessError(error: unknown) {
    if (error instanceof DOMException && error.name === "AbortError") return false;
    if (error instanceof ApiError) {
        return error.status === 408 || error.status === 429 || error.status >= 500;
    }
    return true;
}

type ResourceAccessTransport = (items: ResourceAccessRequestItem[]) => Promise<ResourceAccessResult[]>;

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

function resourceAccessAbortError() {
    return new DOMException("资源访问请求已因账号切换失效", "AbortError");
}

/**
 * 创建资源访问解析服务。
 *
 * 设计要点：
 * - 合批：16ms 时间窗内去重，按 100 条/批调用后端 `/api/v1/resources/access`；
 * - 缓存：仅内存缓存展示直链（浏览器自身按签名 URL 缓存），账号切换时整体清空；
 * - 竞态：每次 clear 递增 generation，并校验账号 scope，旧请求结果不会写入新会话缓存。
 * 通过依赖注入 transport/scope/now 便于单测，不依赖具体 store 或旧业务层。
 */
export function createResourceAccessService(
    options: {
        transport?: ResourceAccessTransport;
        scope?: () => string;
        now?: () => number;
        scheduleBatch?: (flush: () => void) => ReturnType<typeof setTimeout>;
        cancelBatch?: (timer: ReturnType<typeof setTimeout>) => void;
        batchLimit?: number;
        batchDelayMs?: number;
        maxRetries?: number;
        retryBaseDelayMs?: number;
    } = {},
) {
    const scope = options.scope ?? currentAccountId;
    const now = options.now ?? Date.now;
    const batchLimit = options.batchLimit ?? RESOURCE_ACCESS_BATCH_LIMIT;
    const batchDelayMs = options.batchDelayMs ?? RESOURCE_ACCESS_BATCH_DELAY_MS;
    const maxRetries = options.maxRetries ?? RESOURCE_ACCESS_MAX_RETRIES;
    const retryBaseDelayMs = options.retryBaseDelayMs ?? RESOURCE_ACCESS_RETRY_BASE_DELAY_MS;
    const scheduleBatch = options.scheduleBatch ?? ((flush) => setTimeout(flush, batchDelayMs));
    const cancelBatch = options.cancelBatch ?? ((timer) => clearTimeout(timer));
    const transport: ResourceAccessTransport =
        options.transport ??
        (async (items) => {
            const data = await apiPost<{ items: ResourceAccessResult[] }>("/api/v1/resources/access", items);
            return data?.items || [];
        });

    const cache = new Map<string, CachedResourceAccess>();
    const requests = new Map<string, { request: Promise<ResourceAccess> }>();
    const pending = new Map<string, PendingResourceAccess>();
    const inFlight = new Set<PendingResourceAccess>();
    const retryControllers = new Set<AbortController>();
    let timer: ReturnType<typeof setTimeout> | undefined;
    let generation = 0;

    function sessionScope() {
        return scope() || "guest";
    }

    /** 账号切换时调用：中止等待中与已发出未返回的请求，使迟到响应无法污染新账号缓存。 */
    function clear() {
        generation += 1;
        if (timer !== undefined) {
            cancelBatch(timer);
            timer = undefined;
        }
        const abortError = resourceAccessAbortError();
        for (const controller of retryControllers) controller.abort(abortError);
        retryControllers.clear();
        pending.forEach((entry) => entry.reject(abortError));
        for (const entry of inFlight) entry.reject(abortError);
        pending.clear();
        inFlight.clear();
        cache.clear();
        requests.clear();
    }

    function assertCurrent(entryGeneration: number, entryScope: string) {
        if (entryGeneration !== generation || entryScope !== sessionScope()) throw resourceAccessAbortError();
    }

    function scheduleFlush() {
        if (timer !== undefined) return;
        timer = scheduleBatch(() => {
            timer = undefined;
            void flush();
        });
    }

    function enqueue(entry: Omit<PendingResourceAccess, "resolve" | "reject">) {
        return new Promise<ResourceAccess>((resolve, reject) => {
            pending.set(entry.key, { ...entry, resolve, reject });
            scheduleFlush();
        });
    }

    async function completeEntry(entry: PendingResourceAccess, item: ResourceAccessResult | undefined) {
        assertCurrent(entry.generation, entry.scope);
        if (!item?.access?.url) {
            if (item?.error?.code) {
                throw new ApiError(item.error.msg || "后端未返回资源访问地址", item.error.code, item.error.reason || "");
            }
            throw new Error(item?.error?.msg || "后端未返回资源访问地址");
        }
        const value = item.access;
        const cachedEntry = { value, expiresAt: resourceAccessCacheExpiry(value, now()) } satisfies CachedResourceAccess;
        if (cachedEntry.expiresAt > now()) cache.set(entry.key, cachedEntry);
        assertCurrent(entry.generation, entry.scope);
        return value;
    }

    async function flush() {
        const currentScope = sessionScope();
        const currentGeneration = generation;
        const queuedEntries = Array.from(pending.values());
        pending.clear();
        const entries: PendingResourceAccess[] = [];
        for (const entry of queuedEntries) {
            if (entry.scope !== currentScope || entry.generation !== currentGeneration) entry.reject(resourceAccessAbortError());
            else if (entries.length < batchLimit) entries.push(entry);
            else pending.set(entry.key, entry);
        }
        if (!entries.length) {
            if (pending.size) scheduleFlush();
            return;
        }
        entries.forEach((entry) => inFlight.add(entry));
        try {
            const retryController = new AbortController();
            retryControllers.add(retryController);
            let data: ResourceAccessResult[] = [];
            try {
                data = await pRetry(
                    async () => {
                        const stale = entries.some((entry) => entry.generation !== generation || entry.scope !== sessionScope());
                        if (stale || retryController.signal.aborted) throw new PRetryAbortError(resourceAccessAbortError());
                        try {
                            return await transport(entries.map((entry) => entry.payload));
                        } catch (error) {
                            // 非瞬时错误/清空后的旧会话请求不重试。
                            if (!isRetryableResourceAccessError(error) || entries.length === 0) throw new PRetryAbortError(error instanceof Error ? error : new Error(String(error)));
                            throw error;
                        }
                    },
                    {
                        retries: maxRetries,
                        minTimeout: retryBaseDelayMs,
                        maxTimeout: retryBaseDelayMs * 2 ** Math.max(0, maxRetries),
                        factor: 2,
                        signal: retryController.signal,
                        shouldRetry: ({ error }) => {
                            if (error instanceof PRetryAbortError) return false;
                            return !entries.some((entry) => entry.generation !== generation || entry.scope !== sessionScope());
                        },
                    },
                );
            } catch (error) {
                if (retryController.signal.aborted || entries.some((entry) => entry.generation !== generation || entry.scope !== sessionScope())) {
                    throw resourceAccessAbortError();
                }
                throw error;
            } finally {
                retryControllers.delete(retryController);
            }
            await Promise.all(
                entries.map(async (entry, index) => {
                    try {
                        entry.resolve(await completeEntry(entry, data[index]));
                    } catch (error) {
                        entry.reject(error);
                    }
                }),
            );
        } catch (error) {
            entries.forEach((entry) => entry.reject(error));
        } finally {
            entries.forEach((entry) => inFlight.delete(entry));
            if (pending.size) scheduleFlush();
        }
    }

    async function getAccess(
        storageKey: string | undefined,
        purpose: ResourceAccessPurpose = "display",
        variant: ResourceAccessVariant = "original",
        downloadName = "",
        requestOptions: { forceRefresh?: boolean } = {},
    ): Promise<ResourceAccess> {
        const id = resourceIdFromStorageKey(storageKey);
        if (!id) throw new Error("当前媒体尚未上传到后端资源存储");
        const currentScope = sessionScope();
        const currentGeneration = generation;
        const cacheKey = `${currentScope}:${id}:${purpose}:${variant}:${downloadName}`;
        if (requestOptions.forceRefresh === true) {
            cache.delete(cacheKey);
            requests.delete(cacheKey);
        }
        const cached = cache.get(cacheKey);
        if (cached && cached.expiresAt > now()) return cached.value;
        const inFlight = requests.get(cacheKey);
        if (inFlight) return inFlight.request;
        let request!: Promise<ResourceAccess>;
        request = (async () => {
            try {
                return await enqueue({
                    key: cacheKey,
                    scope: currentScope,
                    generation: currentGeneration,
                    payload: { resourceId: id, purpose, variant, ...(downloadName ? { downloadName } : {}) },
                });
            } finally {
                if (requests.get(cacheKey)?.request === request) requests.delete(cacheKey);
            }
        })();
        requests.set(cacheKey, { request });
        return request;
    }

    return { getAccess, clear, flush };
}

let defaultService: ReturnType<typeof createResourceAccessService> | null = null;

function service() {
    if (!defaultService) {
        defaultService = createResourceAccessService({
            transport: async (items) => {
                // 未登录时不发出必 401 的批量请求，保持旧服务明确报错语义。
                if (!currentAccountId()) throw new ApiError("登录后获取资源直链", 401, "unauthorized");
                const data = await apiPost<{ items: ResourceAccessResult[] }>("/api/v1/resources/access", items);
                return data?.items || [];
            },
        });
    }
    return defaultService;
}

/** 获取资源的访问描述；展示用途优先命中内存缓存，账号切换后丢弃旧请求。 */
function getResourceAccess(
    storageKey: string | undefined,
    purpose: ResourceAccessPurpose = "display",
    variant: ResourceAccessVariant = "original",
    downloadName = "",
    options: { forceRefresh?: boolean } = {},
) {
    return service().getAccess(storageKey, purpose, variant, downloadName, options);
}

/** 账号切换或退出时清空资源直链缓存并中止未完成批次。 */
export function clearResourceAccessCache() {
    defaultService?.clear();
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
