"use client";

import localforage from "localforage";
import { saveAs } from "file-saver";

import { nanoid } from "nanoid";
import { createImageThumbnail } from "@/lib/image-thumbnail";
import { detectedImageMime, imageMime, readImageMeta } from "@/lib/image-utils";
import { createScopedLocalforageStore } from "@/lib/scoped-localforage";
import { getActiveUserScope } from "@/lib/user-scope";
import { apiGet } from "@/services/api/request";
import { comfyOutputStorageKey } from "@/services/api/workflow-generation";
import { uploadBlobViaServer } from "@/services/chunk-upload";
import { useUserStore } from "@/stores/use-user-store";

export type UploadedImage = {
    url: string;
    storageKey: string;
    width: number;
    height: number;
    bytes: number;
    mimeType: string;
};

type UploadImageOptions = {
    localOnly?: boolean;
    token?: string;
};

export type StorageConfig = {
    mode: string;
    allowUserGlobalProvider: boolean;
    autoSyncAllAssets: boolean;
};

const store = localforage.createInstance({ name: "mfncanvas", storeName: "image_files" });
const previewStore = createScopedLocalforageStore(localforage.createInstance({ name: "mfncanvas", storeName: "image_previews" }));
const objectUrls = new Map<string, string>();
const previewUrls = new Map<string, { source: string; url: string }>();
const previewSources = new Map<string, string>();
const previewRequests = new Map<string, { source: string; promise: Promise<string | undefined> }>();
const previewDeletes = new Map<string, Promise<void>>();
const previewEpochs = new Map<string, number>();
const previewListeners = new Set<() => void>();
const serverUrls = new Map<string, string>();
const previewQueue: Array<() => void> = [];
const IMAGE_PREVIEW_VERSION = 1;
const IMAGE_PREVIEW_CONCURRENCY = 2;
let previewRevision = 0;
let previewActive = 0;
let storageConfigPromise: Promise<StorageConfig> | null = null;
export const STORAGE_SYNC_FAILED_EVENT = "mfncanvas:storage-sync-failed";
const autoSyncRequests = new Map<string | Blob, Promise<{ storageKey: string } | null>>();
let autoSyncOwner = "";

type StoredImagePreview = {
    version: number;
    source: string;
    blob?: Blob;
};

export function previewUrlFor(key: string, source?: string) {
    const cached = previewUrls.get(key);
    return cached && (!source || cached.source === source) ? cached.url : undefined;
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
            const removal = (previewDeletes.get(key) || Promise.resolve())
                .then(() => previewStore.removeItem(key))
                .catch(() => undefined);
            previewDeletes.set(key, removal);
            return removal.finally(() => {
                if (previewDeletes.get(key) === removal) previewDeletes.delete(key);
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
    await previewDeletes.get(key);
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

        const response = await fetch(getProxyUrl(resolvedUrl));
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

function isLocalImageSource(source?: string) {
    const value = source?.trim();
    if (!value) return false;
    const lower = value.toLowerCase();
    return lower.startsWith("data:") || lower.startsWith("blob:") || lower.startsWith("image:") || (value.length > 256 && /^[a-z\d+/=\s]+$/i.test(value));
}

function isComfyImageSource(source?: string) {
    if (!source) return false;
    if (source.startsWith("comfy:")) return true;
    try {
        const parsed = new URL(source, "http://127.0.0.1:8189");
        if (parsed.protocol === "https:") parsed.protocol = "http:";
        return Boolean(comfyOutputStorageKey(parsed.href));
    } catch {
        return false;
    }
}

function cacheImagePreview(key: string, source: string, blob: Blob) {
    if (previewSources.get(key) !== source) return undefined;
    const cached = previewUrls.get(key);
    if (cached?.source === source) return cached.url;
    if (cached) URL.revokeObjectURL(cached.url);
    const url = URL.createObjectURL(blob);
    previewUrls.set(key, { source, url });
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

export async function autoSyncToCloud<T extends { storageKey: string }>(source: string | Blob, upload: () => Promise<T | null>): Promise<T | null> {
    const config = await loadStorageConfig().catch(() => null);
    if (!config?.autoSyncAllAssets || !canUseGlobalStorage(config)) return null;
    const owner = useUserStore.getState().token;
    if (autoSyncOwner !== owner) {
        autoSyncRequests.clear();
        autoSyncOwner = owner;
    }
    const existing = autoSyncRequests.get(source);
    if (existing) return existing as Promise<T | null>;
    const request = upload().catch((error) => {
        reportStorageSyncFailure(error);
        return null;
    });
    autoSyncRequests.set(source, request);
    const result = await request;
    if ((source instanceof Blob || !result) && autoSyncRequests.get(source) === request) autoSyncRequests.delete(source);
    return result;
}

export function clearAutoSyncCache(storageKey: string) {
    for (const [source, request] of autoSyncRequests) {
        void request.then((result) => {
            if (result?.storageKey === storageKey && autoSyncRequests.get(source) === request) autoSyncRequests.delete(source);
        });
    }
}

export async function autoSyncImage(url: string, resultId: string, storageKey?: string, mimeType?: string) {
    if (!url || storageKey) return null;
    return autoSyncToCloud(`image:${resultId}`, () => uploadRemoteImageToServer(url, "image", mimeType));
}

function reportStorageSyncFailure(error: unknown) {
    window.dispatchEvent(new CustomEvent(STORAGE_SYNC_FAILED_EVENT, { detail: error instanceof Error ? error.message : "" }));
}

export function canUseGlobalStorage(config: StorageConfig) {
    const user = useUserStore.getState().user;
    return (config.mode === "server_sqlite_s3" || config.mode === "server_local") && Boolean(user && user.role !== "guest");
}

function isLocalNetworkHost(hostname: string) {
    const host = hostname.toLowerCase().replace(/^\[|\]$/g, "");
    if (
        host === "localhost" ||
        host.endsWith(".localhost") ||
        host.endsWith(".local") ||
        host === "host.docker.internal" ||
        host === "::1"
    ) {
        return true;
    }
    if (
        host.includes(":") &&
        (host.startsWith("fc") ||
            host.startsWith("fd") ||
            /^fe[89ab]/.test(host))
    ) {
        return true;
    }
    const parts = host.split(".").map(Number);
    if (
        parts.length !== 4 ||
        parts.some((part) => !Number.isInteger(part) || part < 0 || part > 255)
    ) {
        return false;
    }
    const [a, b] = parts;
    return (
        a === 10 ||
        a === 127 ||
        (a === 172 && b >= 16 && b <= 31) ||
        (a === 192 && b === 168) ||
        (a === 169 && b === 254)
    );
}

export function getProxyUrl(url: string): string {
    if (!url.startsWith("http://") && !url.startsWith("https://")) {
        return url;
    }
    try {
        const parsed = new URL(url);
        if (
            isLocalNetworkHost(parsed.hostname) ||
            (typeof window !== "undefined" &&
                parsed.host === window.location.host)
        ) {
            return url;
        }
    } catch {
        return url;
    }
    return `/api/proxy-image?url=${encodeURIComponent(url)}`;
}

export async function uploadImage(input: string | Blob, options: UploadImageOptions = {}): Promise<UploadedImage> {
    const url = typeof input === "string" ? getProxyUrl(input) : input;
    let blob: Blob;
    if (typeof url === "string") {
        const response = await fetch(url);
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
    if (!options.localOnly) {
        const serverUpload = await maybeUploadImageToServer(blob, options.token);
        if (serverUpload) return serverUpload;
    }
    const storageKey = `image:${getActiveUserScope()}:${nanoid()}`;
    await store.setItem(storageKey, blob);
    const urlObj = URL.createObjectURL(blob);
    objectUrls.set(storageKey, urlObj);
    const meta = await readImageMeta(urlObj);
    return { url: urlObj, storageKey, width: meta.width, height: meta.height, bytes: blob.size, mimeType: blob.type || meta.mimeType };
}

export async function readRemoteImageFile(source: string | Response, basename: string, reportedMime?: string) {
    const response = typeof source === "string" ? await fetch(getProxyUrl(source)) : source;
    if (!response.ok) {
        const payload = await response.json().catch(() => null) as { msg?: string } | null;
        throw new Error(payload?.msg || "代理图片拉取失败：" + response.status);
    }
    const blob = await response.blob();
    const type = imageMime(reportedMime) || imageMime(blob.type) || detectedImageMime(new Uint8Array(await blob.arrayBuffer()));
    const ext = imageExtension(type, true);
    return new File([blob], ext ? basename + "." + ext : basename, { type: type || blob.type });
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
    const token = useUserStore.getState().token;
    if (!token) throw new Error("服务端存储需要先登录");
    const uploaded = await uploadBlobViaServer(blob, blob.name, token);
    const meta = await readImageMeta(uploaded.url);
    if (uploaded.storageKey?.startsWith("server:")) serverUrls.set(uploaded.storageKey.slice("server:".length), uploaded.url);
    return { ...uploaded, width: meta.width, height: meta.height, mimeType: uploaded.mimeType || blob.type, bytes: uploaded.bytes || blob.size };
}

export function clearStorageConfigCache() {
    storageConfigPromise = null;
}

export async function resolveImageUrl(storageKey?: string, fallback = "") {
    if (!storageKey) return fallback;
    if (storageKey.startsWith("resource:")) {
        const id = storageKey.slice("resource:".length);
        if (fallback && !fallback.startsWith("blob:") && (fallback.startsWith("/api/resources/") || fallback.startsWith("http"))) return fallback;
        const cachedUrl = serverUrls.get(`resource:${id}`);
        if (cachedUrl) return cachedUrl;
        const url = `/api/resources/${encodeURIComponent(id)}/file`;
        serverUrls.set(`resource:${id}`, url);
        return url;
    }
    if (storageKey.startsWith("server:")) {
        const id = storageKey.slice("server:".length);
        if (fallback && !fallback.startsWith("blob:")) return fallback;
        const localUrl = await resolveLocalImageUrl(storageKey).catch(() => "");
        if (localUrl) return localUrl;
        const cachedUrl = serverUrls.get(id);
        if (cachedUrl) return cachedUrl;
        const { getStorageObjectInfo } = await import("@/services/api/storage");
        const info = await getStorageObjectInfo(id).catch(() => null);
        if (!info) return fallback;
        const url = info.publicUrl || `/api/files/${encodeURIComponent(id)}/content`;
        serverUrls.set(id, url);
        return url;
    }
    return await resolveLocalImageUrl(storageKey) || fallback;
}

async function resolveLocalImageUrl(storageKey: string) {
    const cached = objectUrls.get(storageKey);
    if (cached) return cached;
    const blob = await store.getItem<Blob>(storageKey);
    if (!blob) return "";
    const url = URL.createObjectURL(blob);
    objectUrls.set(storageKey, url);
    return url;
}

async function maybeUploadImageToServer(blob: Blob, tokenOverride?: string): Promise<UploadedImage | null> {
    const config = await loadStorageConfig().catch(() => null);
    if (tokenOverride !== undefined && useUserStore.getState().token !== tokenOverride) {
        throw new Error("登录状态已变化");
    }
    if (!config || !canUseGlobalStorage(config)) return null;
    const token = tokenOverride === undefined ? useUserStore.getState().token : tokenOverride;
    if (!token) {
        throw new Error("服务端存储需要先登录");
    }
    const uploaded = await uploadBlobViaServer(blob, `image-${nanoid()}.${imageExtension(blob.type)}`, token);
    const meta = await readImageMeta(uploaded.url);
    if (uploaded.storageKey?.startsWith("server:")) serverUrls.set(uploaded.storageKey.slice("server:".length), uploaded.url);
    return { ...uploaded, width: meta.width, height: meta.height, mimeType: uploaded.mimeType || blob.type || "image/png", bytes: uploaded.bytes || blob.size };
}

export async function loadStorageConfig() {
    storageConfigPromise ||= apiGet<StorageConfig>("/api/storage/config");
    return storageConfigPromise;
}

function imageExtension(mimeType: string, generated = false) {
    if (mimeType === "image/jpeg") return "jpg";
    if (mimeType === "image/webp") return "webp";
    const type = imageMime(mimeType);
    if (generated || type === "image/gif" || type === "image/svg+xml") return type.slice(6).replace(/^svg\+xml$/, "svg");
    return "png";
}

export async function getImageBlob(storageKey: string) {
    return store.getItem<Blob>(storageKey);
}

export async function setImageBlob(storageKey: string, blob: Blob) {
    await store.setItem(storageKey, blob);
    const url = URL.createObjectURL(blob);
    objectUrls.set(storageKey, url);
    return url;
}

export async function imageToDataUrl(image: { url?: string; dataUrl?: string; storageKey?: string }) {
    const serverObjectId = image.storageKey?.startsWith("server:") ? image.storageKey.slice("server:".length) : "";
    const hasPersistedUrl = [image.dataUrl, image.url].some((url) => Boolean(url && !url.startsWith("blob:")));
    const localUrl = !useUserStore.getState().token && serverObjectId && image.storageKey && !hasPersistedUrl
        ? await resolveLocalImageUrl(image.storageKey).catch(() => "")
        : "";
    const resolvedUrl = image.storageKey
        ? await resolveImageUrl(image.storageKey, image.url || image.dataUrl || "")
        : "";
    const urls = [
        image.dataUrl && !image.dataUrl.startsWith("blob:") ? image.dataUrl : "",
        image.url && !image.url.startsWith("blob:") ? image.url : "",
        localUrl,
        resolvedUrl,
        serverObjectId ? `/api/files/${encodeURIComponent(serverObjectId)}/content` : "",
    ].filter((url, index, list): url is string => Boolean(url) && list.indexOf(url) === index);
    if (!urls.length) return "";
    let lastError = "";
    for (const url of urls) {
        if (url.startsWith("data:")) return url;
        try {
            const proxyUrl = getProxyUrl(url);
            const response = await fetch(proxyUrl);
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

export async function deleteStoredImages(keys: Iterable<string>, ownerToken?: string) {
    const { useAssetStore } = await import("@/stores/use-asset-store");
    const assetKeys = new Set(
        useAssetStore.getState().assets
            .map((a) => (a.kind !== "text" ? a.data.storageKey : null))
            .filter((k): k is string => Boolean(k))
    );
    await Promise.all(
        Array.from(new Set(keys)).map(async (key) => {
            if (assetKeys.has(key) || (ownerToken !== undefined && useUserStore.getState().token !== ownerToken)) return;
            if (key.startsWith("server:")) {
                await deleteServerImage(key);
                return;
            }
            const url = objectUrls.get(key);
            if (url) URL.revokeObjectURL(url);
            objectUrls.delete(key);
            await store.removeItem(key);
            clearAutoSyncCache(key);
        }),
    );
}

export async function cleanupUnusedImages(usedData: unknown, storageKeys: ReadonlyMap<string, string> = new Map(), ownerToken?: string) {
    const scope = getActiveUserScope();
    const localPrefix = `image:${scope}:`;
    const usedKeys = collectImageStorageKeys(usedData, new Set(), storageKeys);
    const unused = Array.from(new Set(storageKeys.values())).filter((key) => key.startsWith("server:") && !usedKeys.has(key));
    await store.iterate((_value, key) => {
        if (key.startsWith(localPrefix) && !usedKeys.has(key)) unused.push(key);
    });
    await deleteStoredImages(unused, ownerToken);
}

/** 切换账号时回收本页 object URL，避免串号引用。 */
export function clearLocalImageObjectUrls() {
    objectUrls.forEach((url) => URL.revokeObjectURL(url));
    objectUrls.clear();
    serverUrls.clear();
    previewUrls.forEach((entry) => URL.revokeObjectURL(entry.url));
    previewUrls.clear();
    previewSources.clear();
    previewRequests.clear();
    previewDeletes.clear();
    previewEpochs.clear();
}

export function collectImageStorageKeys(value: unknown, keys = new Set<string>(), knownUrls?: ReadonlyMap<string, string>, capturedUrls?: Map<string, string>) {
    if (typeof value === "string") {
        if (value.startsWith("image:") || value.startsWith("server:")) keys.add(value);
        const referencedKey = knownUrls?.get(value);
        if (referencedKey) keys.add(referencedKey);
        return keys;
    }
    if (!value || typeof value !== "object") return keys;
    if ("storageKey" in value && typeof value.storageKey === "string" && (value.storageKey.startsWith("image:") || value.storageKey.startsWith("server:"))) {
        keys.add(value.storageKey);
        if (capturedUrls) {
            for (const field of ["content", "url", "dataUrl"]) {
                const url = (value as Record<string, unknown>)[field];
                if (typeof url === "string" && url) capturedUrls.set(url, value.storageKey);
            }
        }
    }
    Object.values(value).forEach((item) => (Array.isArray(item) ? item.forEach((child) => collectImageStorageKeys(child, keys, knownUrls, capturedUrls)) : collectImageStorageKeys(item, keys, knownUrls, capturedUrls)));
    return keys;
}

async function deleteServerImage(storageKey: string) {
    const id = storageKey.slice("server:".length);
    if (!id) return;
    const token = useUserStore.getState().token;
    serverUrls.delete(id);
    if (!token) return;
    const response = await fetch(`/api/v1/files/${encodeURIComponent(id)}`, {
        method: "DELETE",
        headers: { Authorization: `Bearer ${token}` },
    });
    const payload = (await response.json().catch(() => null)) as { code?: number; msg?: string } | null;
    if (!response.ok || payload?.code !== 0) throw new Error(payload?.msg || "删除服务端图片失败");
    clearAutoSyncCache(storageKey);
}

function blobToDataUrl(blob: Blob) {
    return new Promise<string>((resolve, reject) => {
        const reader = new FileReader();
        reader.onload = () => resolve(String(reader.result || ""));
        reader.onerror = () => reject(new Error("读取图片失败"));
        reader.readAsDataURL(blob);
    });
}
