import PQueue from "p-queue";
import { currentAccountId } from "@/shared/auth/session-snapshot";

/**
 * 本机暂存媒体重传（对齐影策 user-data-sync-media）：
 * 用本地 storageKey 作 X-Idempotency-Key，成功后返回 resource: 引用。
 */
import { getActiveUserScope, isScopedIdbKey } from "@/shared/lib/user-scope";
import { getResourceBlob, isResourceUrl, resourceFileUrl, resourceIdFromStorageKey } from "@/shared/api/resources";
import { uploadBlobViaServer } from "@/shared/media/chunk-upload";
import { probeUploadMediaMeta } from "@/shared/media/file-storage";
import { collectLocalMediaKeys, imageBlobStore, isLocalMediaStorageKey, isPermanentUploadError, mediaBlobStore } from "@/shared/media/media-store";

const imageStore = imageBlobStore;
const mediaStore = mediaBlobStore;

const BACKOFF_MS = [2000, 4000, 8000, 16000, 30000];

// 待同步媒体串行队列（p-queue 并发 1），reset 时整体重建。
let syncQueue = new PQueue({ concurrency: 1 });
let retryAttempt = 0;
let retryTimer: ReturnType<typeof setTimeout> | null = null;
let installed = false;
let syncEpoch = 0;

function handleOnline() {
    retryAttempt = 0;
    schedulePendingMediaRetry();
}


async function uploadLocalStorageKey(storageKey: string): Promise<{ storageKey: string; url: string } | null> {
    if (!isLocalMediaStorageKey(storageKey)) return null;
    const token = currentAccountId();
    if (!token) return null;
    const blob = (await imageStore.getItem<Blob>(storageKey)) || (await mediaStore.getItem<Blob>(storageKey));
    if (!blob) return null;
    const filename = storageKey.replace(/[:/]/g, "-");
    const meta = await probeUploadMediaMeta(blob);
    const uploaded = await uploadBlobViaServer(blob, filename, { ...meta, idempotencyKey: storageKey });
    return { storageKey: uploaded.storageKey, url: uploaded.url };
}

export class CanvasMediaReferencePendingError extends Error {
    readonly keys: string[];
    constructor(keys: string[]) {
        super("素材尚未完成上传，相关画布请求已阻断等待重试");
        this.name = "CanvasMediaReferencePendingError";
        this.keys = keys;
    }
}

export async function ensureRemoteResourceReferences<T>(payload: T, onUploaded?: (localKey: string, remote: { storageKey: string; url: string }) => void, options: { strict?: boolean } = {}): Promise<T> {
    const keys = [...collectLocalMediaKeys(payload)];
    if (!keys.length) return payload;
    const replacements = new Map<string, { storageKey: string; url: string }>();
    for (const key of keys) {
        try {
            const remote = await uploadLocalStorageKey(key);
            if (remote) {
                replacements.set(key, remote);
                onUploaded?.(key, remote);
            }
        } catch (error) {
            if (isPermanentUploadError(error)) throw error;
            schedulePendingMediaRetry();
        }
    }
    const next = replacements.size ? (rewriteStorageKeys(payload, replacements) as T) : payload;
    if (options.strict) {
        const residual = [...collectLocalMediaKeys(next)];
        if (residual.length) throw new CanvasMediaReferencePendingError(residual);
    }
    return next;
}

function rewriteStorageKeys(value: unknown, replacements: Map<string, { storageKey: string; url: string }>): unknown {
    if (typeof value === "string") {
        const remote = replacements.get(value);
        return remote ? remote.storageKey : value;
    }
    if (!value || typeof value !== "object") return value;
    if (Array.isArray(value)) return value.map((item) => rewriteStorageKeys(item, replacements));
    const record = value as Record<string, unknown>;
    const next: Record<string, unknown> = { ...record };
    if (typeof record.storageKey === "string" && replacements.has(record.storageKey)) {
        // 对齐影策 applyResourceReference：storageKey 升为 resource: 后，展示字段一律改写为 file URL。
        const remote = replacements.get(record.storageKey)!;
        const resourceId = resourceIdFromStorageKey(remote.storageKey);
        const url = resourceId ? resourceFileUrl(resourceId) : remote.url;
        next.storageKey = remote.storageKey;
        for (const field of ["url", "dataUrl", "content", "previewContent", "coverUrl"]) {
            if (typeof record[field] === "string") next[field] = url;
        }
    } else if (typeof record.storageKey === "string") {
        // 已是 resource: 但 cover/dataUrl 仍是空或 blob: 时，按影策补齐展示 URL。
        const resourceId = resourceIdFromStorageKey(record.storageKey);
        if (resourceId) {
            const url = resourceFileUrl(resourceId);
            for (const field of ["url", "dataUrl", "content", "previewContent", "coverUrl"]) {
                const current = record[field];
                if (typeof current === "string" && (current.startsWith("blob:") || !current.trim())) next[field] = url;
            }
        }
    }
    for (const [key, child] of Object.entries(record)) {
        if (key === "storageKey") continue;
        next[key] = rewriteStorageKeys(child, replacements);
    }
    return next;
}

async function flushPendingLocalBlobs() {
    const scope = getActiveUserScope();
    const keys = new Set<string>();
    for (const store of [imageStore, mediaStore]) {
        const all = await store.keys();
        all.filter((key) => isScopedIdbKey(key, scope) || key.includes(`:${scope}:`)).forEach((key) => keys.add(key));
    }
    for (const key of keys) {
        if (!isLocalMediaStorageKey(key)) continue;
        try {
            await uploadLocalStorageKey(key);
        } catch (error) {
            
            if (isPermanentUploadError(error)) return;
            throw error;
        }
    }
}

function schedulePendingMediaRetry() {
    if (retryTimer) return;
    const delay = BACKOFF_MS[Math.min(retryAttempt, BACKOFF_MS.length - 1)];
    const epoch = syncEpoch;
    retryTimer = setTimeout(() => {
        retryTimer = null;
        if (epoch !== syncEpoch) return;
        void withPendingMediaSyncExclusive(async () => {
            if (epoch !== syncEpoch) return;
            try {
                await flushPendingLocalBlobs();
                if (epoch !== syncEpoch) return;
                retryAttempt = 0;
            } catch {
                if (epoch !== syncEpoch) return;
                retryAttempt += 1;
                schedulePendingMediaRetry();
            }
        });
    }, delay);
}

function withPendingMediaSyncExclusive<T>(operation: () => Promise<T>): Promise<T> {
    return syncQueue.add(operation) as Promise<T>;
}

export function installPendingMediaSync() {
    if (installed || typeof window === "undefined") return;
    installed = true;
    window.addEventListener("online", handleOnline);
    schedulePendingMediaRetry();
}

export async function restoreRemoteTextNodeContents<T>(value: T): Promise<T> {
    if (!value || typeof value !== "object" || Array.isArray(value)) return value;
    const record = value as Record<string, unknown>;
    if (!Array.isArray(record.nodes)) return value;
    const nodes = await Promise.all(
        record.nodes.map(async (item) => {
            if (!item || typeof item !== "object" || Array.isArray(item)) return item;
            const node = item as Record<string, unknown>;
            if (node.type !== "text") return item;
            const metadata = node.metadata;
            if (!metadata || typeof metadata !== "object" || Array.isArray(metadata)) return item;
            const nextMetadata = { ...(metadata as Record<string, unknown>) };
            const storageKey = typeof nextMetadata.storageKey === "string" ? nextMetadata.storageKey : "";
            const content = typeof nextMetadata.content === "string" ? nextMetadata.content : "";
            if (!resourceIdFromStorageKey(storageKey) || !isResourceUrl(content)) return item;
            const prompt = typeof nextMetadata.prompt === "string" ? nextMetadata.prompt : "";
            let restored = prompt && !isResourceUrl(prompt) ? prompt : "";
            if (!restored) {
                try {
                    restored = (await (await getResourceBlob(storageKey))?.text()) || "";
                } catch {
                    restored = "";
                }
            }
            if (!restored) return item;
            return { ...node, metadata: { ...nextMetadata, content: restored, ...(prompt && !isResourceUrl(prompt) ? {} : { prompt: restored }) } };
        }),
    );
    return { ...record, nodes } as T;
}

/** 切号/登出时清理定时器、事件监听与在途队列，并由后续 install 按新 scope 重建。 */
export function resetPendingMediaSync() {
    syncEpoch += 1;
    if (retryTimer) {
        clearTimeout(retryTimer);
        retryTimer = null;
    }
    retryAttempt = 0;
    if (installed && typeof window !== "undefined") window.removeEventListener("online", handleOnline);
    installed = false;
    syncQueue = new PQueue({ concurrency: 1 });
}
