import { getActiveUserScope } from "@/shared/lib/user-scope";

type MediaSession = { scope: string; generation: number };

/** 全局本地媒体 Blob URL 有界 LRU 缓存上限，防止长时间编辑画布无限积累未回收的 Object URL。 */
export const MAX_LOCAL_MEDIA_OBJECT_URLS = 128;

const entries = new Map<string, string>();
let generation = 0;

function evictOverflowEntries(limit = MAX_LOCAL_MEDIA_OBJECT_URLS) {
    while (entries.size > limit) {
        const oldestKey = entries.keys().next().value;
        if (oldestKey === undefined) break;
        const oldestUrl = entries.get(oldestKey);
        entries.delete(oldestKey);
        if (oldestUrl) URL.revokeObjectURL(oldestUrl);
    }
}

export function localMediaSession(): MediaSession {
    return { scope: getActiveUserScope(), generation };
}

export function assertLocalMediaSession(session: MediaSession) {
    if (session.generation !== generation || session.scope !== getActiveUserScope()) throw new DOMException("媒体所属账号已切换", "AbortError");
}

export function peekLocalMediaObjectUrl(kind: "image" | "media", key: string) {
    const id = `${getActiveUserScope()}:${kind}:${key}`;
    const url = entries.get(id);
    if (!url) return "";
    // 命中时刷新 LRU 顺序，将最近使用条目移到尾部。
    entries.delete(id);
    entries.set(id, url);
    return url;
}

export function storeLocalMediaObjectUrl(kind: "image" | "media", key: string, blob: Blob, session: MediaSession, options: { replace?: boolean; url?: string } = {}) {
    assertLocalMediaSession(session);
    const id = `${session.scope}:${kind}:${key}`;
    const previous = entries.get(id);
    if (previous && !options.replace) {
        entries.delete(id);
        entries.set(id, previous);
        return previous;
    }
    const url = options.url || URL.createObjectURL(blob);
    if (previous && previous !== url) {
        URL.revokeObjectURL(previous);
    }
    entries.delete(id);
    entries.set(id, url);
    evictOverflowEntries();
    return url;
}

export function releaseLocalMediaObjectUrls(kind: "image" | "media", key: string) {
    const suffix = `:${kind}:${key}`;
    for (const [id, url] of entries) {
        if (!id.endsWith(suffix)) continue;
        URL.revokeObjectURL(url);
        entries.delete(id);
    }
}

/** 只回收会话地址，不删除 IndexedDB 中尚未上传的原件。 */
export function clearLocalMediaObjectUrls() {
    generation += 1;
    entries.forEach((url) => URL.revokeObjectURL(url));
    entries.clear();
}

if (typeof window !== "undefined") {
    window.addEventListener("pagehide", (event) => {
        if (!event.persisted) clearLocalMediaObjectUrls();
    });
}
