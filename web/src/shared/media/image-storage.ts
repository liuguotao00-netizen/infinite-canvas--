import { getProtectedMediaKeys } from "@/shared/media/media-key-protection";
import { currentAccountId, getAuthUserSnapshot } from "@/shared/auth/session-snapshot";

import { saveAs } from "file-saver";

import { nanoid } from "nanoid";
import { createImageThumbnail } from "@/shared/lib/image-thumbnail";
import { detectedImageMime, imageExtension, imageMime, readImageMeta } from "@/shared/lib/image-utils";
import { getActiveUserScope } from "@/shared/lib/user-scope";
import { clearPublicStorageConfigCache, fetchPublicStorageConfig, type PublicStorageConfig } from "@/shared/api/storage-config";
import { createAbortError, requestBlob, requestResponse } from "@/shared/api/client";
import { uploadBlobViaServer } from "@/shared/media/chunk-upload";
import { resourceIdFromStorageKey } from "@/shared/api/resources";
import { blobToDataUrl, collectImageStorageKeys, getProxyUrl, isComfyImageSource, isLocalImageSource } from "@/shared/media/image-storage-utils";
export { collectImageStorageKeys, getProxyUrl } from "@/shared/media/image-storage-utils";

type StorageConfig = PublicStorageConfig;
import { assertLocalMediaSession, clearLocalMediaObjectUrls, localMediaSession, peekLocalMediaObjectUrl, releaseLocalMediaObjectUrls, storeLocalMediaObjectUrl } from "@/shared/media/local-media-object-urls";
import { getCachedResourceBlob, primeResourceBlobCache } from "@/shared/media/resource-blob-cache";

export type UploadedImage = {
    url: string;
    storageKey: string;
    width: number;
    height: number;
    bytes: number;
    mimeType: string;
    pendingRemoteUpload?: boolean;
    remoteUploadError?: string;
    remoteUploadStatus?: number;
};

export type AutoSyncToCloudResult<T extends { storageKey: string }> = {
    value: T | null;
    error?: unknown;
};

type UploadImageOptions = {
    localOnly?: boolean;
    onProgress?: (progress: number) => void;
};

import { imageBlobStore, imagePreviewStore, isPermanentUploadError } from "@/shared/media/media-store";

const store = imageBlobStore;
const previewStore = imagePreviewStore;
const previewUrls = new Map<string, { source: string; url: string }>();
const previewSources = new Map<string, string>();
const previewRequests = new Map<string, { source: string; promise: Promise<string | undefined> }>();
const previewDeletes = new Map<string, { removal: Promise<void> }>();
const previewEpochs = new Map<string, number>();
const previewListeners = new Set<() => void>();
const previewQueue: Array<() => void> = [];
const IMAGE_PREVIEW_VERSION = 1;
const IMAGE_PREVIEW_CONCURRENCY = 2;
const MAX_IMAGE_PREVIEW_URLS = 200;
let previewRevision = 0;
let previewActive = 0;
export const STORAGE_SYNC_FAILED_EVENT = "mfncanvas:storage-sync-failed";
const autoSyncRequests = new Map<string | Blob, { request: Promise<AutoSyncToCloudResult<{ storageKey: string }>> }>();
let autoSyncOwner = "";

type StoredImagePreview = {
    version: number;
    source: string;
    blob?: Blob;
};

export function previewUrlFor(key: string, source?: string) {
    const cached = previewUrls.get(key);
    if (!cached || (source && cached.source !== source)) return undefined;
    // 命中预览缓存时刷新 LRU 顺序，避免高频可见节点被淘汰。
    previewUrls.delete(key);
    previewUrls.set(key, cached);
    return cached.url;
}

export function subscribeImagePreviews(listener: () => void) {
    previewListeners.add(listener);
    return () => {
        previewListeners.delete(listener);
    };
}

export function getImagePreviewRevision() {
    return previewRevision;
}

export async function ensureImagePreview(key: string, url?: string, storageKey?: string, source = storageKey || url || "", cachedOnly = false): Promise<string | undefined> {
    if (!key || !source) return undefined;
    if (isLocalImageSource(url) || isComfyImageSource(storageKey) || isComfyImageSource(url)) {
        await deleteImagePreviews([key]);
        return undefined;
    }

    if (previewSources.get(key) !== source) {
        previewEpochs.set(key, (previewEpochs.get(key) || 0) + 1);
        previewRequests.delete(key);
    }
    previewSources.set(key, source);
    const cached = previewUrls.get(key);
    if (cached?.source === source) return cached.url;
    if (cached) removeCachedPreview(key);

    const running = previewRequests.get(key);
    if (running?.source === source) return running.promise;

    const epoch = previewEpochs.get(key) || 0;
    const promise = loadImagePreview(key, source, epoch, url, storageKey, cachedOnly).catch(() => undefined);
    previewRequests.set(key, { source, promise });
    try {
        return await promise;
    } finally {
        if (previewRequests.get(key)?.promise === promise) previewRequests.delete(key);
    }
}

export async function deleteImagePreviews(keys: Iterable<string>) {
    const uniqueKeys = Array.from(new Set(keys));
    let changed = false;
    uniqueKeys.forEach((key) => {
        previewEpochs.set(key, (previewEpochs.get(key) || 0) + 1);
        previewRequests.delete(key);
        previewSources.delete(key);
        changed = removeCachedPreview(key, false) || changed;
    });
    await Promise.all(
        uniqueKeys.map((key) => {
            const removal = (previewDeletes.get(key)?.removal || Promise.resolve())
                .then(() => previewStore.removeItem(key))
                .catch(() => undefined);
            const entry = { removal };
            previewDeletes.set(key, entry);
            return removal.finally(() => {
                if (previewDeletes.get(key) === entry) previewDeletes.delete(key);
            });
        }),
    );
    if (changed) notifyPreviewChange();
}

export async function deleteUnusedImagePreviews(prefix: string, usedKeys: ReadonlySet<string>) {
    const keys = await previewStore.keys().catch(() => []);
    await deleteImagePreviews(keys.filter((key) => key.startsWith(prefix) && !usedKeys.has(key)));
}

async function loadImagePreview(key: string, source: string, epoch: number, url?: string, storageKey?: string, cachedOnly = false) {
    const isCurrent = () => previewSources.get(key) === source && previewEpochs.get(key) === epoch;
    await previewDeletes.get(key)?.removal;
    if (!isCurrent()) return undefined;

    const stored = await previewStore.getItem<StoredImagePreview>(key).catch(() => null);
    if (!isCurrent()) return undefined;

    if (stored?.version === IMAGE_PREVIEW_VERSION && stored.source === source) {
        return stored.blob ? cacheImagePreview(key, source, stored.blob) : undefined;
    }
    if (stored) await previewStore.removeItem(key).catch(() => undefined);
    if (cachedOnly) return undefined;

    return queueImagePreview(async () => {
        if (!isCurrent()) return undefined;

        const resolvedUrl = url || (storageKey ? await resolveImageUrl(storageKey, "") : "");
        if (!resolvedUrl || isLocalImageSource(resolvedUrl) || isComfyImageSource(resolvedUrl) || !isCurrent()) return undefined;

        const response = await requestResponse(getProxyUrl(resolvedUrl));
        if (!response.ok || !isCurrent()) return undefined;
        const blob = await response.blob();
        const preview = await createImageThumbnail(blob);
        if (!isCurrent()) return undefined;

        await previewStore.setItem<StoredImagePreview>(key, {
            version: IMAGE_PREVIEW_VERSION,
            source,
            blob: preview,
        });
        if (!isCurrent()) return undefined;
        return preview ? cacheImagePreview(key, source, preview) : undefined;
    });
}

function queueImagePreview<T>(task: () => Promise<T>) {
    return new Promise<T>((resolve, reject) => {
        const run = () => {
            previewActive += 1;
            void task()
                .then(resolve, reject)
                .finally(() => {
                    previewActive -= 1;
                    previewQueue.shift()?.();
                });
        };
        if (previewActive < IMAGE_PREVIEW_CONCURRENCY) run();
        else previewQueue.push(run);
    });
}

function cacheImagePreview(key: string, source: string, blob: Blob) {
    if (previewSources.get(key) !== source) return undefined;
    const cached = previewUrls.get(key);
    if (cached?.source === source) {
        previewUrls.delete(key);
        previewUrls.set(key, cached);
        return cached.url;
    }
    if (cached) {
        URL.revokeObjectURL(cached.url);
        previewUrls.delete(key);
    }
    const url = URL.createObjectURL(blob);
    previewUrls.set(key, { source, url });
    while (previewUrls.size > MAX_IMAGE_PREVIEW_URLS) {
        const oldestKey = previewUrls.keys().next().value;
        if (oldestKey === undefined) break;
        const oldest = previewUrls.get(oldestKey);
        previewUrls.delete(oldestKey);
        previewSources.delete(oldestKey);
        if (oldest) URL.revokeObjectURL(oldest.url);
    }
    notifyPreviewChange();
    return url;
}

function removeCachedPreview(key: string, notify = true) {
    const cached = previewUrls.get(key);
    if (!cached) return false;
    URL.revokeObjectURL(cached.url);
    previewUrls.delete(key);
    if (notify) notifyPreviewChange();
    return true;
}

function notifyPreviewChange() {
    previewRevision += 1;
    previewListeners.forEach((listener) => listener());
}

/** 提取上传错误中的 HTTP 状态码，供导入等严模式入口识别 401/403/413/429 等不可降级失败。 */
export function extractUploadErrorStatus(error: unknown): number | undefined {
    if (!error || typeof error !== "object" || !("status" in error)) return undefined;
    const status = Number((error as { status?: unknown }).status);
    return Number.isFinite(status) && status > 0 ? status : undefined;
}

/** 提取可读的上传失败描述，确保非 Error 异常或空消息仍有清晰回退文案。 */
export function extractUploadErrorMessage(error: unknown, fallback: string): string {
    if (error instanceof Error && error.message.trim()) return error.message;
    if (typeof error === "string" && error.trim()) return error;
    return fallback;
}

/**
 * 统一的云端自动同步执行原语：
 * - 按账号与 source 去重并发请求，失败结果或 Blob 键不长期滞留缓存；
 * - 失败时保留 `STORAGE_SYNC_FAILED_EVENT` 通知（普通上传提示），并显式返回 `{ value: null, error }` 供调用方决定抛出或记录 `remoteUploadError`。
 */
export async function autoSyncToCloudResult<T extends { storageKey: string }>(
    source: string | Blob,
    upload: () => Promise<T | null>,
): Promise<AutoSyncToCloudResult<T>> {
    const config = await loadStorageConfig().catch(() => null);
    if (!config || !canUseGlobalStorage(config)) return { value: null };
    const owner = currentAccountId();
    if (autoSyncOwner !== owner) {
        autoSyncRequests.clear();
        autoSyncOwner = owner;
    }
    const existing = autoSyncRequests.get(source);
    if (existing) return existing.request as Promise<AutoSyncToCloudResult<T>>;
    const request: Promise<AutoSyncToCloudResult<T>> = upload().then(
        (value) => ({ value }),
        (error) => {
            reportStorageSyncFailure(error);
            return { value: null, error };
        },
    );
    const entry = { request };
    autoSyncRequests.set(source, entry);
    const result = await request;
    if ((source instanceof Blob || !result.value) && autoSyncRequests.get(source) === entry) autoSyncRequests.delete(source);
    return result;
}

export async function autoSyncToCloud<T extends { storageKey: string }>(source: string | Blob, upload: () => Promise<T | null>): Promise<T | null> {
    const { value } = await autoSyncToCloudResult(source, upload);
    return value;
}

export function clearAutoSyncCache(storageKey: string) {
    for (const [source, entry] of autoSyncRequests) {
        void entry.request
            .then((result) => {
                if (result.value?.storageKey === storageKey && autoSyncRequests.get(source) === entry) autoSyncRequests.delete(source);
            })
            .catch(() => undefined);
    }
}

function reportStorageSyncFailure(error: unknown) {
    if (typeof window === "undefined") return;
    window.dispatchEvent(new CustomEvent(STORAGE_SYNC_FAILED_EVENT, { detail: error instanceof Error ? error.message : "" }));
}

export function canUseGlobalStorage(config: StorageConfig) {
    const user = getAuthUserSnapshot();
    return (config.mode === "server_s3" || config.mode === "server_local") && Boolean(user && user.role !== "guest");
}

export async function uploadImage(input: string | Blob, options: UploadImageOptions = {}): Promise<UploadedImage> {
    const url = typeof input === "string" ? getProxyUrl(input) : input;
    let blob: Blob;
    if (typeof url === "string") {
        const response = await requestResponse(url);
        if (!response.ok) {
            const payload = await response.json().catch(() => null) as { msg?: string } | null;
            throw new Error(payload?.msg || `代理图片拉取失败：${response.status}`);
        }
        const contentType = response.headers.get("content-type") || "";
        if (contentType.includes("application/json")) {
            const payload = await response.json().catch(() => null) as { msg?: string } | null;
            throw new Error(payload?.msg || "代理图片下载失败");
        }
        blob = await response.blob();
    } else {
        blob = url;
    }
    // 预先分配本地键，作云端幂等键。
    const storageKey = `image:${getActiveUserScope()}:${nanoid()}`;
    let remoteUploadError = "";
    let remoteUploadStatus: number | undefined;
    if (!options.localOnly) {
        const syncResult = await autoSyncToCloudResult(blob, () =>
            maybeUploadImageToServer(blob, storageKey, options.onProgress),
        );
        if (syncResult.value) return syncResult.value;
        if (syncResult.error !== undefined) {
            if (isPermanentUploadError(syncResult.error)) throw syncResult.error;
            remoteUploadError = extractUploadErrorMessage(syncResult.error, "图片直传失败");
            remoteUploadStatus = extractUploadErrorStatus(syncResult.error);
        }
    }
    await store.setItem(storageKey, blob);
    const session = localMediaSession();
    const urlObj = storeLocalMediaObjectUrl("image", storageKey, blob, session, { replace: true });
    const meta = await readImageMeta(urlObj);
    return {
        url: urlObj,
        storageKey,
        width: meta.width,
        height: meta.height,
        bytes: blob.size,
        mimeType: blob.type || meta.mimeType,
        pendingRemoteUpload: remoteUploadError ? true : undefined,
        remoteUploadError: remoteUploadError || undefined,
        remoteUploadStatus,
    };
}

export async function readRemoteImageFile(source: string | Response, basename: string, reportedMime?: string) {
    const response = typeof source === "string" ? await requestResponse(getProxyUrl(source)) : source;
    if (!response.ok) {
        const payload = await response.json().catch(() => null) as { msg?: string } | null;
        throw new Error(payload?.msg || "代理图片拉取失败：" + response.status);
    }
    const blob = await response.blob();
    const type = imageMime(reportedMime) || imageMime(blob.type) || detectedImageMime(new Uint8Array(await blob.arrayBuffer()));
    const ext = imageExtension(type, true);
    return new File([blob], ext ? basename + "." + ext : basename, { type: type || blob.type });
}

function decodeImageFromUrl(url: string, signal: AbortSignal): Promise<HTMLImageElement> {
    return new Promise<HTMLImageElement>((resolve, reject) => {
        if (signal.aborted) {
            reject(createAbortError());
            return;
        }
        const img = new Image();
        const cleanup = () => {
            img.onload = null;
            img.onerror = null;
            signal.removeEventListener("abort", onAbort);
        };
        const onAbort = () => {
            cleanup();
            img.src = "";
            reject(createAbortError());
        };
        signal.addEventListener("abort", onAbort, { once: true });
        img.onload = () => {
            cleanup();
            resolve(img);
        };
        img.onerror = () => {
            cleanup();
            reject(new Error("图片加载失败（可能不支持跨域读取或资源不可用）"));
        };
        img.src = url;
    });
}

/**
 * 为 WebGL 纹理等需要跨域可读像素的场景拉取并解码为 HTMLImageElement：
 * - 经共享 HTTP 客户端 `requestBlob` 发起请求，同源自动携带 HttpOnly Cookie 并支持 401 刷新与 AbortSignal；
 * - 解码完成后立即释放临时 ObjectURL，杜绝内存泄漏。
 */
export async function loadCorsSafeImageElement(url: string, signal: AbortSignal): Promise<HTMLImageElement> {
    if (url.startsWith("data:") || url.startsWith("blob:")) {
        return decodeImageFromUrl(url, signal);
    }
    const blob = await requestBlob(url, {
        credentials: url.startsWith("/") ? "include" : "omit",
        mode: "cors",
        signal,
    });
    if (signal.aborted) throw createAbortError();
    const objectUrl = URL.createObjectURL(blob);
    try {
        return await decodeImageFromUrl(objectUrl, signal);
    } finally {
        URL.revokeObjectURL(objectUrl);
    }
}

export async function downloadGeneratedImage(url: string, basename: string, mimeType?: string, options?: { jpeg?: boolean }) {
    const sourceMime = imageMime(url) || imageMime(mimeType);
    if (options?.jpeg && /\/api\/v1\/files\//.test(url) && (sourceMime === "image/png" || sourceMime === "image/webp" || !sourceMime)) {
        const joiner = url.includes("?") ? "&" : "?";
        return saveAs(`${url}${joiner}format=jpeg`, `${basename}.jpg`);
    }
    const ext = imageExtension(sourceMime, true);
    if (ext) return saveAs(url, basename + "." + ext);
    try {
        const file = await readRemoteImageFile(url, basename);
        saveAs(file, file.name);
    } catch {
        saveAs(url);
    }
}

export async function uploadRemoteImageToServer(url: string, basename: string, reportedMime?: string): Promise<UploadedImage> {
    const blob = await readRemoteImageFile(url, basename, reportedMime);
    const config = await loadStorageConfig();
    if (!canUseGlobalStorage(config)) throw new Error("服务端对象存储未启用");
    if (!currentAccountId()) throw new Error("服务端存储需要先登录");
    const previewUrl = URL.createObjectURL(blob);
    let meta: { width: number; height: number; mimeType: string };
    try {
        meta = await readImageMeta(previewUrl);
    } finally {
        URL.revokeObjectURL(previewUrl);
    }
    const uploaded = await uploadBlobViaServer(blob, blob.name, { width: meta.width, height: meta.height });
    return {
        ...uploaded,
        width: uploaded.width || meta.width,
        height: uploaded.height || meta.height,
        mimeType: uploaded.mimeType || blob.type,
        bytes: uploaded.bytes || blob.size,
    };
}

export function clearStorageConfigCache() {
    clearPublicStorageConfigCache();
}

export async function resolveImageUrl(storageKey?: string, fallback = "") {
    if (!storageKey) return fallback;
    if (storageKey.startsWith("resource:")) {
        const { resolveResourceUrl, isResourceUrl } = await import("@/shared/api/resources");
        if (fallback && !fallback.startsWith("blob:") && (isResourceUrl(fallback) || fallback.startsWith("http"))) return fallback;
        return resolveResourceUrl(storageKey, fallback) || fallback;
    }
    return (await resolveLocalImageUrl(storageKey)) || fallback;
}

async function resolveLocalImageUrl(storageKey: string) {
    const session = localMediaSession();
    const cached = peekLocalMediaObjectUrl("image", storageKey);
    if (cached) return cached;
    const blob = await store.getItem<Blob>(storageKey);
    assertLocalMediaSession(session);
    if (!blob) return "";
    return storeLocalMediaObjectUrl("image", storageKey, blob, session);
}

async function maybeUploadImageToServer(blob: Blob, idempotencyKey?: string, onProgress?: (progress: number) => void): Promise<UploadedImage | null> {
    const config = await loadStorageConfig().catch(() => null);
    if (!config || !canUseGlobalStorage(config)) return null;
    if (!currentAccountId()) {
        throw new Error("服务端存储需要先登录");
    }
    const previewUrl = URL.createObjectURL(blob);
    let meta: { width: number; height: number; mimeType: string };
    try {
        meta = await readImageMeta(previewUrl);
    } finally {
        URL.revokeObjectURL(previewUrl);
    }
    const uploaded = await uploadBlobViaServer(blob, `image-${nanoid()}.${imageExtension(blob.type)}`, {
        width: meta.width,
        height: meta.height,
        idempotencyKey,
        onProgress,
    });
    return {
        ...uploaded,
        width: uploaded.width || meta.width,
        height: uploaded.height || meta.height,
        mimeType: uploaded.mimeType || blob.type || "image/png",
        bytes: uploaded.bytes || blob.size,
    };
}

export async function loadStorageConfig() {
    return fetchPublicStorageConfig();
}


export async function getImageBlob(storageKey: string) {
    if (resourceIdFromStorageKey(storageKey)) return getCachedResourceBlob(storageKey);
    return store.getItem<Blob>(storageKey);
}

export async function setImageBlob(storageKey: string, blob: Blob) {
    if (resourceIdFromStorageKey(storageKey)) return primeResourceBlobCache(storageKey, blob);
    const session = localMediaSession();
    await store.setItem(storageKey, blob);
    return storeLocalMediaObjectUrl("image", storageKey, blob, session, { replace: true });
}

export async function imageToDataUrl(image: { url?: string; dataUrl?: string; storageKey?: string }) {
    const resolvedUrl = image.storageKey
        ? await resolveImageUrl(image.storageKey, image.url || image.dataUrl || "")
        : "";
    const urls = [
        image.dataUrl && !image.dataUrl.startsWith("blob:") ? image.dataUrl : "",
        image.url && !image.url.startsWith("blob:") ? image.url : "",
        resolvedUrl,
    ].filter((url, index, list): url is string => Boolean(url) && list.indexOf(url) === index);
    if (!urls.length) return "";
    let lastError = "";
    for (const url of urls) {
        if (url.startsWith("data:")) return url;
        try {
            const proxyUrl = getProxyUrl(url);
            const response = await requestResponse(proxyUrl);
            if (!response.ok) {
                lastError = `读取参考图失败：${response.status}`;
                continue;
            }
            return blobToDataUrl(await response.blob());
        } catch (error) {
            lastError = error instanceof Error ? error.message : "读取参考图失败";
        }
    }
    throw new Error(lastError || "读取参考图失败");
}

const IMAGE_DELETE_BATCH_SIZE = 50;

export async function deleteStoredImages(keys: Iterable<string>) {
    // 受保护 key 由素材 store 通过端口提供，避免 services 反向依赖 stores。
    const assetKeys = getProtectedMediaKeys("image");
    const deletable = Array.from(new Set(keys)).filter((key) => !assetKeys.has(key) && !key.startsWith("resource:"));
    if (!deletable.length) return;
    for (let offset = 0; offset < deletable.length; offset += IMAGE_DELETE_BATCH_SIZE) {
        const batch = deletable.slice(offset, offset + IMAGE_DELETE_BATCH_SIZE);
        for (const key of batch) {
            releaseLocalMediaObjectUrls("image", key);
            clearAutoSyncCache(key);
        }
        await store.removeItems(batch, IMAGE_DELETE_BATCH_SIZE);
    }
}

export async function cleanupUnusedImages(usedData: unknown, storageKeys: ReadonlyMap<string, string> = new Map()) {
    const scope = getActiveUserScope();
    const localPrefix = `image:${scope}:`;
    const usedKeys = collectImageStorageKeys(usedData, new Set(), storageKeys);
    // 仅通过 getAllKeys() 扫描键名并分批删除，严禁 iterate() 将整库图片 Blob 一次性读入 JS 堆内存。
    const allKeys = await store.listKeys();
    const unused = allKeys.filter((key) => key.startsWith(localPrefix) && !usedKeys.has(key));
    await deleteStoredImages(unused);
}

/** 切换账号或页面卸载时回收本页 object URL，避免串号引用与内存泄漏。 */
export function clearLocalImageObjectUrls() {
    clearLocalMediaObjectUrls();
    previewUrls.forEach((entry) => URL.revokeObjectURL(entry.url));
    previewUrls.clear();
    previewSources.clear();
    previewRequests.clear();
    previewDeletes.clear();
    previewEpochs.clear();
}

if (typeof window !== "undefined") {
    window.addEventListener("pagehide", (event) => {
        if (!event.persisted) clearLocalImageObjectUrls();
    });
}

