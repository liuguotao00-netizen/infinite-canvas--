import { canvasNodeVideoPreviewUrl } from "@/lib/canvas/canvas-media-preview";
import { downloadRemoteMedia } from "@/services/file-storage";
import type { CanvasNodeData } from "@/types/canvas";

const previewBySource = new Map<string, Promise<string | null>>();

export function canvasVideoPosterUrl(node: CanvasNodeData) {
    return canvasNodeVideoPreviewUrl(node) || node.metadata?.previewContent || "";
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

export function hydrateCanvasVideoPreview(node: CanvasNodeData, source: string) {
    const existing = canvasVideoPosterUrl(node);
    if (existing) return Promise.resolve(existing);
    if (!source) return Promise.resolve(null);
    const cached = previewBySource.get(source);
    if (cached) return cached;
    const request = captureFirstFrame(source).catch(() => null);
    previewBySource.set(source, request);
    return request;
}
