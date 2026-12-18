"use client";

import localforage from "localforage";

import { createScopedLocalforageStore } from "@/lib/scoped-localforage";

/** 媒体本地缓存相关 IndexedDB store 的唯一打开入口。 */
export const imageBlobStore = localforage.createInstance({ name: "mfncanvas", storeName: "image_files" });
export const mediaBlobStore = localforage.createInstance({ name: "mfncanvas", storeName: "media_files" });
export const imagePreviewStore = createScopedLocalforageStore(localforage.createInstance({ name: "mfncanvas", storeName: "image_previews" }));

const LOCAL_MEDIA_PREFIXES = ["image", "file", "video", "audio", "asset-media"];

/** 本地待上传/离线媒体 storageKey（非服务端 resource: 资源）。 */
export function isLocalMediaStorageKey(key: string) {
    if (!key || key.startsWith("resource:")) return false;
    const separator = key.indexOf(":");
    if (separator <= 0) return false;
    const prefix = key.slice(0, separator);
    return LOCAL_MEDIA_PREFIXES.includes(prefix);
}

export function collectLocalMediaKeys(value: unknown, keys = new Set<string>) {
    if (typeof value === "string") {
        if (isLocalMediaStorageKey(value)) keys.add(value);
        return keys;
    }
    if (!value || typeof value !== "object") return keys;
    if ("storageKey" in value && typeof (value as { storageKey?: string }).storageKey === "string") {
        const key = (value as { storageKey: string }).storageKey;
        if (isLocalMediaStorageKey(key)) keys.add(key);
    }
    Object.values(value).forEach((item) => (Array.isArray(item) ? item.forEach((child) => collectLocalMediaKeys(child, keys)) : collectLocalMediaKeys(item, keys)));
    return keys;
}

const PERMANENT_UPLOAD_ERROR_PATTERN = /登录|权限|未启用|超限|过大|只读|配额|禁止|无权/;

/** 服务端上传错误是否为不可降级本地的永久错误。 */
export function isPermanentUploadError(error: unknown) {
    const message = error instanceof Error ? error.message : String(error || "");
    return PERMANENT_UPLOAD_ERROR_PATTERN.test(message);
}
