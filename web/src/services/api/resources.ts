/**
 * 资源引用合同（对齐影策 resources.ts 核心导出）。
 * IC 的 `/api/resources/:id/file` 走 OptionalAuth，就绪资源可直接作 img/video src。
 */

const BARE_RESOURCE_ID_PATTERN = /^[0-9a-f]{32}$/i;
const UUID_RESOURCE_ID_PATTERN = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;

export type ResourceAccessVariant = "original" | "playback" | "thumbnail";

export function resourceStorageKey(id: string) {
    return `resource:${id}`;
}

export function resourceIdFromStorageKey(storageKey?: string) {
    const trimmed = storageKey?.trim() || "";
    if (trimmed.startsWith("resource:")) return trimmed.slice("resource:".length).trim();
    if (BARE_RESOURCE_ID_PATTERN.test(trimmed) || UUID_RESOURCE_ID_PATTERN.test(trimmed)) return trimmed.toLowerCase();
    return "";
}

export function resourceFileUrl(id: string, variant?: ResourceAccessVariant) {
    const base = `/api/resources/${encodeURIComponent(id)}/file`;
    if (!variant || variant === "original") return base;
    return `${base}?variant=${encodeURIComponent(variant)}`;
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

export function playbackVariantUrl(id: string) {
    return resourceFileUrl(id, "playback");
}

export async function getResourceBlob(storageKey: string, signal?: AbortSignal) {
    const id = resourceIdFromStorageKey(storageKey);
    if (!id) return null;
    const response = await fetch(resourceFileUrl(id), { credentials: "include", cache: "no-store", signal: signal ?? AbortSignal.timeout(60_000) });
    if (!response.ok) throw new Error(`资源读取失败（${response.status}）`);
    return response.blob();
}
