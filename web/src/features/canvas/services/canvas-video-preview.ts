import { clearCanvasVideoTimeCache } from "@/features/canvas/lib/canvas-video-playback-memory";
import { releaseMediaElementDecoder } from "@/shared/lib/media-decoder";
import { getActiveUserScope } from "@/shared/lib/user-scope";
import type { CanvasNodeData } from "@/shared/types/canvas";

// 限制缓存条目并回收 object URL，避免长时间浏览大量视频节点后内存持续增长。
const PREVIEW_CACHE_LIMIT = 64;
const PREVIEW_LOAD_TIMEOUT_MS = 15_000;
// 单飞封面请求缓存（按 <userScope>:<source> 隔离，非串行队列）：以对象包装保存 in-flight Promise。
const previewBySource = new Map<string, { promise: Promise<string | null> }>();
const previewUrlBySource = new Map<string, string>();
let previewCacheEpoch = 0;

function trimPreviewCache() {
    while (previewBySource.size > PREVIEW_CACHE_LIMIT) {
        const oldest = previewBySource.keys().next().value;
        if (!oldest) break;
        previewBySource.delete(oldest);
        const url = previewUrlBySource.get(oldest);
        previewUrlBySource.delete(oldest);
        if (url) URL.revokeObjectURL(url);
    }
}

async function captureFirstFrame(source: string) {
    const video = document.createElement("video");
    video.crossOrigin = "anonymous";
    video.muted = true;
    video.playsInline = true;
    video.preload = "auto";
    let timer: ReturnType<typeof setTimeout> | null = null;
    try {
        const loaded = new Promise<void>((resolve, reject) => {
            const onLoaded = () => {
                if (timer !== null) clearTimeout(timer);
                resolve();
            };
            const onError = () => {
                if (timer !== null) clearTimeout(timer);
                reject(new Error("Failed to read video frame"));
            };
            timer = setTimeout(() => {
                video.removeEventListener("loadeddata", onLoaded);
                video.removeEventListener("error", onError);
                reject(new Error("Timed out reading video frame"));
            }, PREVIEW_LOAD_TIMEOUT_MS);
            video.addEventListener("loadeddata", onLoaded, { once: true });
            video.addEventListener("error", onError, { once: true });
        });
        video.src = source;
        video.load();
        // 严禁在首帧加载失败时整包下载视频回退，避免大视频导致浏览器内存暴涨 OOM。
        await loaded;
        if (!video.videoWidth || !video.videoHeight) {
            throw new Error("Video frame dimensions unavailable");
        }
        const canvas = document.createElement("canvas");
        canvas.width = video.videoWidth;
        canvas.height = video.videoHeight;
        const context = canvas.getContext("2d");
        if (!context) {
            throw new Error("Canvas 2D context unavailable");
        }
        context.drawImage(video, 0, 0);
        const blob = await new Promise<Blob>((resolve, reject) =>
            canvas.toBlob((result) => (result ? resolve(result) : reject(new Error("Failed to capture video frame"))), "image/png"),
        );
        return URL.createObjectURL(blob);
    } finally {
        if (timer !== null) clearTimeout(timer);
        releaseMediaElementDecoder(video);
    }
}

export function hydrateCanvasVideoPreview(_node: CanvasNodeData, source: string) {
    if (!source) return Promise.resolve(null);
    const cacheKey = `${getActiveUserScope()}:${source}`;
    const cached = previewBySource.get(cacheKey);
    if (cached) {
        // 命中后刷新顺序，淘汰最久未使用的封面。
        previewBySource.delete(cacheKey);
        previewBySource.set(cacheKey, cached);
        return cached.promise;
    }
    const epoch = previewCacheEpoch;
    const entry: { promise: Promise<string | null> } = { promise: Promise.resolve(null) };
    const request = captureFirstFrame(source)
        .then((url) => {
            if (!url) return null;
            // 若在异步抓帧期间已切号/登出或被 64 条 LRU 淘汰，立即释放孤儿 Blob URL，绝不写回或跨号泄漏。
            if (epoch !== previewCacheEpoch || previewBySource.get(cacheKey) !== entry) {
                URL.revokeObjectURL(url);
                return null;
            }
            const existing = previewUrlBySource.get(cacheKey);
            if (existing && existing !== url) URL.revokeObjectURL(existing);
            previewUrlBySource.set(cacheKey, url);
            return url;
        })
        .catch(() => {
            if (previewBySource.get(cacheKey) === entry) {
                previewBySource.delete(cacheKey);
            }
            return null;
        });
    entry.promise = request;
    previewBySource.set(cacheKey, entry);
    trimPreviewCache();
    return request;
}

/** 同步读取当前账号下已缓存的视频首帧封面 Blob URL，未命中返回 undefined（不触发抓帧）。 */
export function peekCanvasVideoPreview(source: string): string | undefined {
    if (!source) return undefined;
    return previewUrlBySource.get(`${getActiveUserScope()}:${source}`);
}

/** 登出、切号或页面卸载时主动回收全部视频封面 Blob URL 与播放进度记忆，防止跨账号串号与内存泄漏。 */
export function clearCanvasVideoPreviewCache() {
    previewCacheEpoch += 1;
    for (const url of previewUrlBySource.values()) URL.revokeObjectURL(url);
    previewUrlBySource.clear();
    previewBySource.clear();
    clearCanvasVideoTimeCache();
}

if (typeof window !== "undefined") {
    window.addEventListener("pagehide", (event) => {
        if (!event.persisted) clearCanvasVideoPreviewCache();
    });
}
