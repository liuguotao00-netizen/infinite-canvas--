/**
 * 资源引用合同与同源文件端点（shared 层，无业务状态依赖）。
 *
 * - 展示用签名直链解析见 `@/shared/api/resource-access`；
 * - 需要读取字节时走同源 `proxy=1`（Cookie 会话由请求层统一携带）。
 */
import { requestResponse } from "@/shared/api/client";

const BARE_RESOURCE_ID_PATTERN = /^[0-9a-f]{32}$/i;
const UUID_RESOURCE_ID_PATTERN = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;
const RESOURCE_FILE_PATH_PATTERN = /\/api\/resources\/[^/]+\/file$/;

export type ResourceAccessVariant = "original" | "playback";
export type ResourceAccessPurpose = "display" | "copy" | "download" | "browser-process";
export type ResourceAccessDelivery = "origin" | "platform-local" | "platform-proxy";

export type ResourceAccessOptions = {
    purpose?: ResourceAccessPurpose;
    variant?: ResourceAccessVariant;
    downloadName?: string;
};

export type ResourceAccess = {
    resourceId: string;
    requestedVariant: ResourceAccessVariant;
    actualVariant: ResourceAccessVariant;
    url: string;
    delivery: ResourceAccessDelivery;
    /** 下载用途规范化后的附件名；仅下载用途返回，前端可用于展示文件名。 */
    downloadName?: string;
    issuedAt: string;
    expiresAt?: string | null;
    refreshAt: string;
    revision: string;
    fallbackReason?: string;
};

export type ResourceAccessRequestItem = ResourceAccessOptions & { resourceId: string };

export type ResourceAccessResult = {
    resourceId: string;
    access?: ResourceAccess;
    error?: { code: number; reason: string; msg: string };
};

export function resourceStorageKey(id: string) {
    return `resource:${id}`;
}

const RESOURCE_FILE_ID_PATTERN = /\/api\/resources\/([^/?#]+)\/file(?:[?#]|$)/;

/** 从同源资源文件地址 `/api/resources/{id}/file` 中提取资源 ID。 */
export function resourceIdFromUrl(url?: string) {
    const match = url ? RESOURCE_FILE_ID_PATTERN.exec(url) : null;
    if (!match) return "";
    try {
        return decodeURIComponent(match[1]);
    } catch {
        return match[1];
    }
}

export function resourceIdFromStorageKey(storageKey?: string) {
    const trimmed = storageKey?.trim() || "";
    if (trimmed.startsWith("resource:")) return trimmed.slice("resource:".length).trim();
    if (BARE_RESOURCE_ID_PATTERN.test(trimmed) || UUID_RESOURCE_ID_PATTERN.test(trimmed)) return trimmed.toLowerCase();
    return "";
}

export function resourceFileUrl(id: string, variant?: ResourceAccessVariant, options?: { proxy?: boolean; download?: boolean }) {
    const params = new URLSearchParams();
    if (variant && variant !== "original") params.set("variant", variant);
    if (options?.proxy) params.set("proxy", "1");
    if (options?.download) params.set("download", "1");
    const query = params.toString();
    const base = `/api/resources/${encodeURIComponent(id)}/file`;
    return query ? `${base}?${query}` : base;
}

/** 给资源文件同源地址追加 proxy=1，强制后端流式返回字节。 */
export function withResourceProxy(url: string) {
    if (!url) return url;
    const separator = url.indexOf("?");
    const base = separator >= 0 ? url.slice(0, separator) : url;
    const query = separator >= 0 ? url.slice(separator + 1) : "";
    if (!RESOURCE_FILE_PATH_PATTERN.test(base)) return url;
    const params = new URLSearchParams(query);
    if (params.get("proxy") === "1") return url;
    params.set("proxy", "1");
    return `${base}?${params.toString()}`;
}

/** 资源引用本身已含稳定 ID；恢复/展示阶段不查元数据，避免隐式 N+1（影策同构）。 */
export function resolveResourceUrl(storageKey?: string, fallback = "") {
    const id = resourceIdFromStorageKey(storageKey);
    return id ? resourceFileUrl(id) : fallback;
}

export function resolveResourceVariantUrl(storageKey: string | undefined, variant: ResourceAccessVariant, fallback = "") {
    const id = resourceIdFromStorageKey(storageKey);
    return id ? resourceFileUrl(id, variant) : fallback;
}

export function isResourceUrl(url?: string) {
    const path = url?.split(/[?#]/, 1)[0] || "";
    return path.startsWith("/api/resources/") && path.endsWith("/file");
}

/** 同源读取资源字节（Cookie 会话），供预览/合成等必须拿到 Blob 的场景使用。 */
export async function getResourceBlob(storageKey: string, signal?: AbortSignal) {
    const id = resourceIdFromStorageKey(storageKey);
    if (!id) return null;
    const response = await requestResponse(resourceFileUrl(id, undefined, { proxy: true }), {
        credentials: "include",
        cache: "no-store",
        signal: signal ?? AbortSignal.timeout(60_000),
    });
    if (!response.ok) throw new Error(`资源读取失败（${response.status}）`);
    return response.blob();
}
