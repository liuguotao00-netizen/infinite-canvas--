import { AUTH_TOKEN_KEY } from "@/services/api/auth";
import { useUserStore } from "@/stores/use-user-store";

export type EagleFolder = {
    id: string;
    name: string;
    parentId?: string;
};

export type EagleLibrary = {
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

export type EagleAddItemInput = {
    url: string;
    name: string;
    folderId?: string;
    tags?: string[];
    annotation?: string;
    website?: string;
    modificationTime?: number;
};

type ApiEnvelope<T> = { code?: number; data?: T; msg?: string };

function authHeaders(extra?: HeadersInit) {
    const headers = new Headers(extra);
    const token = useUserStore.getState().token || (typeof localStorage !== "undefined" ? localStorage.getItem(AUTH_TOKEN_KEY) : "") || "";
    if (token) headers.set("Authorization", `Bearer ${token}`);
    return headers;
}

async function eagleJson<T>(path: string, init: RequestInit = {}) {
    const headers = authHeaders(init.headers);
    if (init.body && !headers.has("Content-Type")) headers.set("Content-Type", "application/json");
    const response = await fetch(path, { ...init, headers });
    let payload: ApiEnvelope<T> = {};
    try {
        payload = (await response.json()) as ApiEnvelope<T>;
    } catch {
        payload = {};
    }
    if (!response.ok || payload.code !== 0) throw new Error(payload.msg || "Eagle 请求失败");
    return payload.data as T;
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
    const response = await fetch(eagleItemFileUrl(itemId, baseUrl), { headers: authHeaders(), signal });
    if (!response.ok) {
        let message = "读取 Eagle 素材失败";
        try {
            const body = (await response.json()) as { msg?: string };
            message = body.msg || message;
        } catch {
            // 保留通用错误。
        }
        throw new Error(message);
    }
    return response.blob();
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
