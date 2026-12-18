"use client";
import { requestBlob, requestResponse } from "@/services/api/request";
import { readAccessToken } from "@/lib/auth-token";

import { nanoid } from "nanoid";

import { LOGIN_REQUIRED_MESSAGE } from "@/lib/auth-gate";
import { readImageMeta } from "@/lib/image-utils";
import { getActiveUserScope } from "@/lib/user-scope";
import { uploadBlobViaServer } from "@/services/chunk-upload";
import { autoSyncToCloud, canUseGlobalStorage, clearAutoSyncCache, getProxyUrl, loadStorageConfig } from "@/services/image-storage";
import { isPermanentUploadError, mediaBlobStore } from "@/services/media-store";
import { resourceIdFromStorageKey, withResourceProxy } from "@/services/api/resources";
import { assertLocalMediaSession, localMediaSession, peekLocalMediaObjectUrl, releaseLocalMediaObjectUrls, storeLocalMediaObjectUrl } from "@/services/local-media-object-urls";
import { getCachedResourceBlob, primeResourceBlobCache } from "@/services/resource-blob-cache";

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
};

const store = mediaBlobStore;

export async function uploadMediaFile(input: string | Blob, prefix = "file", syncId?: string, tokenOverride?: string): Promise<UploadedFile> {
    const blob = typeof input === "string" ? await requestBlob(input) : input;
    const storageKey = `${prefix}:${getActiveUserScope()}:${nanoid()}`;
    const previewUrl = URL.createObjectURL(blob);
    let retainPreview = false;
    try {
        const meta = await probeUploadMediaMeta(blob, previewUrl);
        let remoteUploadError = "";
        try {
            const uploaded = await autoSyncToCloud(syncId || blob, async () =>
                uploadMediaBlobToServer(blob, input instanceof File ? input.name : prefix, tokenOverride, storageKey, meta),
            );
            if (uploaded) return { ...uploaded, ...preferMeta(uploaded, meta) };
        } catch (error) {
            const message = error instanceof Error ? error.message : String(error || "");
            if (isPermanentUploadError(error)) throw error;
            remoteUploadError = message || "媒体直传失败";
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
    tokenOverride?: string,
    idempotencyKey?: string,
    knownMeta?: { width?: number; height?: number; durationMs?: number },
): Promise<UploadedFile> {
    const config = await loadStorageConfig().catch(() => null);
    if (tokenOverride !== undefined && readAccessToken() !== tokenOverride) {
        throw new Error("登录状态已变化");
    }
    if (!config || !canUseGlobalStorage(config)) throw new Error("服务端对象存储未启用");
    const token = tokenOverride === undefined ? readAccessToken() : tokenOverride;
    if (!token) throw new Error(LOGIN_REQUIRED_MESSAGE);
    let meta = knownMeta;
    if (!meta) {
        const previewUrl = URL.createObjectURL(blob);
        try {
            meta = await probeUploadMediaMeta(blob, previewUrl);
        } finally {
            URL.revokeObjectURL(previewUrl);
        }
    }
    const uploaded = await uploadBlobViaServer(blob, filename, token, { ...meta, idempotencyKey });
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

/** 上传前探测规格（对齐影策）：图片宽高 / 视频宽高+时长 / 音频时长。 */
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

export async function uploadMediaBlob(blob: Blob, filename: string): Promise<UploadedFile> {
    return uploadMediaBlobToServer(blob, filename);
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
        const { resolveResourceUrl, resolveResourceVariantUrl, isResourceUrl } = await import("@/services/api/resources");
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

export async function deleteStoredMedia(keys: Iterable<string>) {
    const { useAssetStore } = await import("@/stores/use-asset-store");
    const assetKeys = new Set(
        useAssetStore.getState().assets
            .map((a) => (a.kind === "video" || a.kind === "audio" ? a.data.storageKey : null))
            .filter((k): k is string => Boolean(k))
    );
    await Promise.all(
        Array.from(new Set(keys)).map(async (key) => {
            if (assetKeys.has(key) || key.startsWith("resource:")) return;
            releaseLocalMediaObjectUrls("media", key);
            await store.removeItem(key);
            clearAutoSyncCache(key);
        }),
    );
}

export async function cleanupUnusedMedia(usedData: unknown) {
    const scope = getActiveUserScope();
    const usedKeys = collectMediaStorageKeys(usedData);
    const unused: string[] = [];
    await store.iterate((_value, key) => {
        if (key.includes(`:${scope}:`) && !usedKeys.has(key)) unused.push(key);
    });
    await Promise.all(unused.map((key) => store.removeItem(key)));
}

export function collectMediaStorageKeys(value: unknown, keys = new Set<string>()) {
    if (!value || typeof value !== "object") return keys;
    if ("storageKey" in value && typeof value.storageKey === "string" && value.storageKey.includes(":")) keys.add(value.storageKey);
    Object.values(value).forEach((item) => (Array.isArray(item) ? item.forEach((child) => collectMediaStorageKeys(child, keys)) : collectMediaStorageKeys(item, keys)));
    return keys;
}

export function readVideoMeta(url: string) {
    return new Promise<{ width: number; height: number; durationMs?: number }>((resolve) => {
        const video = document.createElement("video");
        const done = () => {
            const durationMs = Number.isFinite(video.duration) && video.duration > 0 ? Math.round(video.duration * 1000) : undefined;
            resolve({ width: video.videoWidth || 1280, height: video.videoHeight || 720, durationMs });
        };
        video.onloadedmetadata = done;
        video.onerror = done;
        video.src = url;
    });
}

export function readAudioMeta(url: string) {
    return new Promise<{ durationMs?: number }>((resolve) => {
        const audio = document.createElement("audio");
        const done = () => {
            const durationMs = Number.isFinite(audio.duration) && audio.duration > 0 ? Math.round(audio.duration * 1000) : undefined;
            resolve({ durationMs });
        };
        audio.onloadedmetadata = done;
        audio.onerror = done;
        audio.src = url;
    });
}