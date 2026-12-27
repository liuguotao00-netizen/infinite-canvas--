import { parseApiEnvelope, requestBlob } from "@/shared/api/client";
export type EagleFolder = {
    id: string;
    name: string;
    parentId?: string;
};

type EagleLibrary = {
    applicationVersion: string;
    libraryName: string;
    folders: EagleFolder[];
};

export type EagleItem = {
    id: string;
    name: string;
    size: number;
    extension: string;
    tags: string[];
    folderIds: string[];
    url: string;
    annotation: string;
    modificationTime: number;
    width?: number;
    height?: number;
    deleted: boolean;
};

type EagleAddItemInput = {
    url: string;
    name: string;
    folderId?: string;
    tags?: string[];
    annotation?: string;
    website?: string;
    modificationTime?: number;
};

async function eagleJson<T>(path: string, init: RequestInit = {}) {
    // 同源 Cookie 认证由 requestResponse 自动携带；响应统一走 parseApiEnvelope（顶层 reason / ApiError）。
    const { requestResponse } = await import("@/shared/api/client");
    const headers = new Headers(init.headers);
    if (init.body && !headers.has("Content-Type")) headers.set("Content-Type", "application/json");
    const response = await requestResponse(path, { ...init, headers });
    return parseApiEnvelope<T>(response);
}

export async function getEagleLibrary(baseUrl: string, signal?: AbortSignal) {
    const params = new URLSearchParams({ baseUrl });
    return eagleJson<{ library: EagleLibrary }>(`/api/plugins/eagle/library?${params}`, { signal });
}

export async function listEagleItems(input: { baseUrl: string; folderId?: string; keyword?: string; limit?: number; offset?: number; signal?: AbortSignal }) {
    const params = new URLSearchParams({ baseUrl: input.baseUrl });
    if (input.folderId) params.set("folderId", input.folderId);
    if (input.keyword) params.set("keyword", input.keyword);
    if (input.limit !== undefined) params.set("limit", String(input.limit));
    if (input.offset !== undefined) params.set("offset", String(input.offset));
    return eagleJson<{ items: EagleItem[] }>(`/api/plugins/eagle/items?${params}`, { signal: input.signal });
}

export function eagleItemThumbnailUrl(itemId: string, baseUrl: string) {
    return `/api/plugins/eagle/items/${encodeURIComponent(itemId)}/thumbnail?baseUrl=${encodeURIComponent(baseUrl)}`;
}

export function eagleItemFileUrl(itemId: string, baseUrl: string) {
    return `/api/plugins/eagle/items/${encodeURIComponent(itemId)}/file?baseUrl=${encodeURIComponent(baseUrl)}`;
}

export async function downloadEagleItem(itemId: string, baseUrl: string, signal?: AbortSignal) {
    return requestBlob(eagleItemFileUrl(itemId, baseUrl), { signal });
}

export async function addEagleItem(baseUrl: string, input: EagleAddItemInput, signal?: AbortSignal) {
    const params = new URLSearchParams({ baseUrl });
    return eagleJson<{ item: { id?: string } }>(`/api/plugins/eagle/items?${params}`, {
        method: "POST",
        body: JSON.stringify(input),
        signal,
    });
}

export async function createEagleFolder(baseUrl: string, input: { name: string; parentId?: string }) {
    const params = new URLSearchParams({ baseUrl });
    return eagleJson<{ created: boolean }>(`/api/plugins/eagle/folders?${params}`, {
        method: "POST",
        body: JSON.stringify(input),
    });
}
