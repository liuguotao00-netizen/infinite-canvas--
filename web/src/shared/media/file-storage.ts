import { currentAccountId } from "@/shared/auth/session-snapshot";
import { requestBlob, requestResponse } from "@/shared/api/client";

import { nanoid } from "nanoid";

import { LOGIN_REQUIRED_MESSAGE } from "@/shared/auth/messages";
import { readImageMeta } from "@/shared/lib/image-utils";
import { getProtectedMediaKeys } from "@/shared/media/media-key-protection";
import { getActiveUserScope } from "@/shared/lib/user-scope";
import { releaseMediaElementDecoder } from "@/shared/lib/media-decoder";
import { uploadBlobViaServer } from "@/shared/media/chunk-upload";
import {
    autoSyncToCloudResult,
    canUseGlobalStorage,
    clearAutoSyncCache,
    extractUploadErrorMessage,
    extractUploadErrorStatus,
    getProxyUrl,
    loadStorageConfig,
} from "@/shared/media/image-storage";
import { isPermanentUploadError, mediaBlobStore } from "@/shared/media/media-store";
import { resourceIdFromStorageKey, withResourceProxy } from "@/shared/api/resources";
import { assertLocalMediaSession, localMediaSession, peekLocalMediaObjectUrl, releaseLocalMediaObjectUrls, storeLocalMediaObjectUrl } from "@/shared/media/local-media-object-urls";
import { getCachedResourceBlob, primeResourceBlobCache } from "@/shared/media/resource-blob-cache";

export type UploadedFile = {
    url: string;
    storageKey: string;
    bytes: number;
    mimeType: string;
    width?: number;
    height?: number;
    durationMs?: number;
    pendingRemoteUpload?: boolean;
    remoteUploadError?: string;
    remoteUploadStatus?: number;
};

const store = mediaBlobStore;

export async function uploadMediaFile(input: string | Blob, prefix = "file", syncId?: string, onProgress?: (progress: number) => void): Promise<UploadedFile> {
    const blob = typeof input === "string" ? await requestBlob(withResourceProxy(input)) : input;
    const storageKey = `${prefix}:${getActiveUserScope()}:${nanoid()}`;
    const previewUrl = URL.createObjectURL(blob);
    let retainPreview = false;
    try {
        const meta = await probeUploadMediaMeta(blob, previewUrl);
        let remoteUploadError = "";
        let remoteUploadStatus: number | undefined;
        const syncResult = await autoSyncToCloudResult(syncId || blob, async () =>
            uploadMediaBlobToServer(blob, input instanceof File ? input.name : prefix, storageKey, meta, onProgress),
        );
        if (syncResult.value) return { ...syncResult.value, ...preferMeta(syncResult.value, meta) };
        if (syncResult.error !== undefined) {
            if (isPermanentUploadError(syncResult.error)) throw syncResult.error;
            remoteUploadError = extractUploadErrorMessage(syncResult.error, "媒体直传失败");
            remoteUploadStatus = extractUploadErrorStatus(syncResult.error);
        }
        await store.setItem(storageKey, blob);
        storeLocalMediaObjectUrl("media", storageKey, blob, localMediaSession(), { replace: true, url: previewUrl });
        retainPreview = true;
        return {
            url: previewUrl,
            storageKey,
            bytes: blob.size,
            mimeType: blob.type || "application/octet-stream",
            ...meta,
            pendingRemoteUpload: remoteUploadError ? true : undefined,
            remoteUploadError: remoteUploadError || undefined,
            remoteUploadStatus,
        };
    } finally {
        if (!retainPreview) URL.revokeObjectURL(previewUrl);
    }
}

export async function uploadAssetMediaFile(file: File, prefix = "asset-media"): Promise<UploadedFile> {
    try {
        return await uploadMediaBlobToServer(file, file.name || `${prefix}-${nanoid()}`);
    } catch (error) {
        if (error instanceof Error && !error.message.includes("服务端对象存储未启用")) throw error;
        return uploadMediaFile(file, prefix);
    }
}

export async function downloadRemoteMedia(url: string, options?: { signal?: AbortSignal; direct?: boolean }) {
    const target = options?.direct ? withResourceProxy(url) : getProxyUrl(url);
    const response = await requestResponse(target, { signal: options?.signal });
    if (!response.ok) throw new Error(`媒体下载失败：${response.status}`);
    const blob = await response.blob();
    if (blob.type.includes("json") || blob.type.startsWith("text/")) {
        const text = await blob.text().catch(() => "");
        let message = "";
        try {
            const payload = JSON.parse(text) as { msg?: string; message?: string };
            message = payload.msg || payload.message || "";
        } catch {
            message = text;
        }
        throw new Error(message || "媒体下载失败");
    }
    return blob;
}

export async function uploadRemoteMediaToServer(url: string, filename: string): Promise<UploadedFile> {
    const blob = await downloadRemoteMedia(url);
    return uploadMediaBlobToServer(blob, filename);
}

async function uploadMediaBlobToServer(
    blob: Blob,
    filename: string,
    idempotencyKey?: string,
    knownMeta?: { width?: number; height?: number; durationMs?: number },
    onProgress?: (progress: number) => void,
): Promise<UploadedFile> {
    const config = await loadStorageConfig().catch(() => null);
    if (!config || !canUseGlobalStorage(config)) throw new Error("服务端对象存储未启用");
    if (!currentAccountId()) throw new Error(LOGIN_REQUIRED_MESSAGE);
    let meta = knownMeta;
    if (!meta) {
        const previewUrl = URL.createObjectURL(blob);
        try {
            meta = await probeUploadMediaMeta(blob, previewUrl);
        } finally {
            URL.revokeObjectURL(previewUrl);
        }
    }
    const uploaded = await uploadBlobViaServer(blob, filename, { ...meta, idempotencyKey, onProgress });
    return {
        ...uploaded,
        bytes: uploaded.bytes || blob.size,
        mimeType: uploaded.mimeType || blob.type || "application/octet-stream",
        ...preferMeta(uploaded, meta),
    };
}

function preferMeta(
    uploaded: { width?: number; height?: number; durationMs?: number },
    meta?: { width?: number; height?: number; durationMs?: number },
) {
    return {
        width: uploaded.width || meta?.width,
        height: uploaded.height || meta?.height,
        durationMs: uploaded.durationMs || meta?.durationMs,
    };
}

/** 上传前探测规格：图片宽高 / 视频宽高+时长 / 音频时长。 */
export async function probeUploadMediaMeta(blob: Blob, previewUrl?: string) {
    const url = previewUrl || URL.createObjectURL(blob);
    const revoke = !previewUrl;
    try {
        if (blob.type.startsWith("image/")) {
            const { width, height } = await readImageMeta(url);
            return { width, height };
        }
        if (blob.type.startsWith("video/")) return readVideoMeta(url);
        if (blob.type.startsWith("audio/")) return readAudioMeta(url);
        return {};
    } finally {
        if (revoke) URL.revokeObjectURL(url);
    }
}



export async function resolveMediaUrl(storageKey?: string, fallback = "", mimeType?: string) {
    if (!storageKey) return fallback;
    const session = localMediaSession();
    const cached = peekLocalMediaObjectUrl("media", storageKey);
    if (cached) return cached;
    const blob = await store.getItem<Blob>(storageKey).catch(() => null);
    if (blob) {
        assertLocalMediaSession(session);
        return storeLocalMediaObjectUrl("media", storageKey, blob, session);
    }
    if (storageKey.startsWith("resource:")) {
        const { resolveResourceUrl, resolveResourceVariantUrl, isResourceUrl } = await import("@/shared/api/resources");
        const playback = wantsPlaybackVariant(storageKey, mimeType);
        if (fallback && !fallback.startsWith("blob:") && (isResourceUrl(fallback) || fallback.startsWith("http"))) {
            return playback ? appendPlaybackVariant(fallback) : fallback;
        }
        return playback ? resolveResourceVariantUrl(storageKey, "playback", fallback) : resolveResourceUrl(storageKey, fallback);
    }
    return fallback;
}

function wantsPlaybackVariant(storageKey: string, mimeType?: string) {
    const mime = mimeType?.trim().toLowerCase() || "";
    if (mime.startsWith("video/")) return true;
    const prefix = storageKey.slice(0, Math.max(0, storageKey.indexOf(":"))).toLowerCase();
    return prefix === "video" || prefix.startsWith("video-") || prefix.endsWith("-video");
}

function appendPlaybackVariant(url: string) {
    if (!url.startsWith("/api/resources/") || /[?&]variant=/.test(url)) return url;
    return `${url}${url.includes("?") ? "&" : "?"}variant=playback`;
}

export async function getMediaBlob(storageKey: string) {
    if (resourceIdFromStorageKey(storageKey)) return getCachedResourceBlob(storageKey);
    return store.getItem<Blob>(storageKey);
}

export async function setMediaBlob(storageKey: string, blob: Blob) {
    if (resourceIdFromStorageKey(storageKey)) return primeResourceBlobCache(storageKey, blob);
    const session = localMediaSession();
    await store.setItem(storageKey, blob);
    return storeLocalMediaObjectUrl("media", storageKey, blob, session, { replace: true });
}

const MEDIA_DELETE_BATCH_SIZE = 50;

export async function deleteStoredMedia(keys: Iterable<string>) {
    // 受保护 key 由素材 store 通过端口提供，避免 services 反向依赖 stores。
    const assetKeys = getProtectedMediaKeys("media");
    const deletable = Array.from(new Set(keys)).filter((key) => !assetKeys.has(key) && !key.startsWith("resource:"));
    if (!deletable.length) return;
    for (let offset = 0; offset < deletable.length; offset += MEDIA_DELETE_BATCH_SIZE) {
        const batch = deletable.slice(offset, offset + MEDIA_DELETE_BATCH_SIZE);
        for (const key of batch) {
            releaseLocalMediaObjectUrls("media", key);
            clearAutoSyncCache(key);
        }
        await store.removeItems(batch, MEDIA_DELETE_BATCH_SIZE);
    }
}

export async function cleanupUnusedMedia(usedData: unknown) {
    const scope = getActiveUserScope();
    const usedKeys = collectMediaStorageKeys(usedData, scope);
    // 仅通过 getAllKeys() 扫描键名并分批删除，严禁 iterate() 将整库 Blob 一次性读入 JS 堆内存。
    const allKeys = await store.listKeys();
    const unused = allKeys.filter((key) => key.includes(`:${scope}:`) && !usedKeys.has(key));
    // 复用统一删除入口：回收 object URL、清理自动同步缓存并跳过受保护资源键。
    await deleteStoredMedia(unused);
}

const BARE_MEDIA_KEY_PREFIXES = ["image:", "video:", "audio:", "file:", "resource:"];
const SCOPED_MEDIA_KEY_PATTERN = /^[a-z0-9][a-z0-9_-]*:/i;

function isBareMediaStorageKey(value: string, scope?: string) {
    if (!value || !value.includes(":") || /\s/.test(value)) return false;
    const lower = value.toLowerCase();
    if (lower.startsWith("http:") || lower.startsWith("https:") || lower.startsWith("data:") || lower.startsWith("blob:")) {
        return false;
    }
    if (BARE_MEDIA_KEY_PREFIXES.some((prefix) => lower.startsWith(prefix))) return true;
    // 同步识别 uploadMediaFile(`${prefix}:${scope}:${id}`) 生成的扩展媒体前缀（如 asset-video / workflow-video / video-reference）。
    return Boolean(scope && value.includes(`:${scope}:`) && SCOPED_MEDIA_KEY_PATTERN.test(value));
}

function collectMediaStorageKeys(value: unknown, scope?: string, keys = new Set<string>(), seen = new Set<object>()) {
    if (typeof value === "string") {
        if (isBareMediaStorageKey(value, scope)) keys.add(value);
        return keys;
    }
    if (!value || typeof value !== "object") return keys;
    if (seen.has(value)) return keys;
    seen.add(value);
    if (Array.isArray(value)) {
        value.forEach((child) => collectMediaStorageKeys(child, scope, keys, seen));
        return keys;
    }
    if ("storageKey" in value && typeof value.storageKey === "string" && value.storageKey.includes(":")) keys.add(value.storageKey);
    Object.values(value).forEach((item) => collectMediaStorageKeys(item, scope, keys, seen));
    return keys;
}

const MEDIA_META_PROBE_TIMEOUT_MS = 15_000;

/** 探测完毕/失败/超时时统一硬释放临时媒体元素，避免游离解码器槽位泄漏。 */
function releaseProbeMediaElement(media: HTMLMediaElement) {
    media.onloadedmetadata = null;
    media.onerror = null;
    releaseMediaElementDecoder(media);
}

function readVideoMeta(url: string) {
    return new Promise<{ width: number; height: number; durationMs?: number }>((resolve) => {
        const video = document.createElement("video");
        let settled = false;
        const finish = () => {
            if (settled) return;
            settled = true;
            clearTimeout(timer);
            const width = video.videoWidth || 1280;
            const height = video.videoHeight || 720;
            const durationMs = Number.isFinite(video.duration) && video.duration > 0 ? Math.round(video.duration * 1000) : undefined;
            releaseProbeMediaElement(video);
            resolve({ width, height, durationMs });
        };
        const timer = setTimeout(finish, MEDIA_META_PROBE_TIMEOUT_MS);
        video.preload = "metadata";
        video.muted = true;
        video.playsInline = true;
        video.onloadedmetadata = finish;
        video.onerror = finish;
        video.src = url;
    });
}

function readAudioMeta(url: string) {
    return new Promise<{ durationMs?: number }>((resolve) => {
        const audio = document.createElement("audio");
        let settled = false;
        const finish = () => {
            if (settled) return;
            settled = true;
            clearTimeout(timer);
            const durationMs = Number.isFinite(audio.duration) && audio.duration > 0 ? Math.round(audio.duration * 1000) : undefined;
            releaseProbeMediaElement(audio);
            resolve({ durationMs });
        };
        const timer = setTimeout(finish, MEDIA_META_PROBE_TIMEOUT_MS);
        audio.preload = "metadata";
        audio.onloadedmetadata = finish;
        audio.onerror = finish;
        audio.src = url;
    });
}