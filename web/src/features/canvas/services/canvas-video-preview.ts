import { downloadRemoteMedia } from "@/shared/media/file-storage";
import type { CanvasNodeData } from "@/shared/types/canvas";

// 限制缓存条目并回收 object URL，避免长时间浏览大量视频节点后内存持续增长。
const PREVIEW_CACHE_LIMIT = 64;
// 单飞封面请求缓存（非串行队列）：以对象包装保存 in-flight Promise。
const previewBySource = new Map<string, { promise: Promise<string | null> }>();
const previewUrlBySource = new Map<string, string>();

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
    const objectUrls: string[] = [];
    try {
        const loaded = new Promise<void>((resolve, reject) => {
            video.addEventListener("loadeddata", () => resolve(), { once: true });
            video.addEventListener("error", () => reject(new Error("Failed to read video frame")), { once: true });
        });
        video.src = source;
        video.load();
        try {
            await loaded;
        } catch (error) {
            const blob = await downloadRemoteMedia(source);
            const localUrl = URL.createObjectURL(blob);
            objectUrls.push(localUrl);
            const retry = new Promise<void>((resolve, reject) => {
                video.addEventListener("loadeddata", () => resolve(), { once: true });
                video.addEventListener("error", () => reject(new Error("Failed to read video frame")), { once: true });
            });
            video.src = localUrl;
            video.load();
            await retry;
            void error;
        }
        const canvas = document.createElement("canvas");
        canvas.width = video.videoWidth;
        canvas.height = video.videoHeight;
        canvas.getContext("2d")!.drawImage(video, 0, 0);
        const blob = await new Promise<Blob>((resolve, reject) => canvas.toBlob((result) => (result ? resolve(result) : reject(new Error("Failed to capture video frame"))), "image/png"));
        return URL.createObjectURL(blob);
    } finally {
        video.removeAttribute("src");
        video.load();
        objectUrls.forEach((url) => URL.revokeObjectURL(url));
    }
}

export function hydrateCanvasVideoPreview(_node: CanvasNodeData, source: string) {
    if (!source) return Promise.resolve(null);
    const cached = previewBySource.get(source);
    if (cached) {
        // 命中后刷新顺序，淘汰最久未使用的封面。
        previewBySource.delete(source);
        previewBySource.set(source, cached);
        return cached.promise;
    }
    const request = captureFirstFrame(source)
        .then((url) => {
            if (url) previewUrlBySource.set(source, url);
            return url;
        })
        .catch(() => null);
    previewBySource.set(source, { promise: request });
    trimPreviewCache();
    return request;
}
