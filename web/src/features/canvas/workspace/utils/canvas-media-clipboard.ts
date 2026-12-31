import { saveAs } from "file-saver";

import { resolveMediaUrl } from "@/shared/media/file-storage";
import { getProxyUrl, resolveImageUrl } from "@/shared/media/image-storage";
import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";
import {
    buildCanvasMediaDownloadBaseName,
    isCanvasMediaCompositePending,
} from "@/features/canvas/media/domain/media-download";

const DEFAULT_DOWNLOAD_THROTTLE_MS = 180;

function isLocalUrl(url: string): boolean {
    return url.startsWith("data:") || url.startsWith("blob:");
}

function loadImageElement(src: string): Promise<HTMLImageElement> {
    return new Promise((resolve, reject) => {
        const image = new Image();
        if (!isLocalUrl(src)) {
            image.crossOrigin = "anonymous";
        }
        image.onload = () => resolve(image);
        image.onerror = () => reject(new Error("图片加载失败，无法复制到剪贴板"));
        image.src = isLocalUrl(src) ? src : getProxyUrl(src);
    });
}

function canvasToPngBlob(canvas: HTMLCanvasElement): Promise<Blob> {
    return new Promise((resolve, reject) => {
        canvas.toBlob((blob) => {
            if (!blob) {
                reject(new Error("图片编码为 PNG 失败"));
                return;
            }
            resolve(blob);
        }, "image/png");
    });
}

/**
 * 将图片 URL 绘制到离屏 Canvas 并编码为 `image/png` Blob 写入系统剪贴板。
 * 外部跨域图片自动经由同源代理加载以避免 Canvas 污染。
 */
export async function copyImageUrlAsPngToClipboard(imageUrl: string): Promise<void> {
    const trimmed = imageUrl.trim();
    if (!trimmed) {
        throw new Error("图片地址为空");
    }
    if (typeof navigator === "undefined" || !navigator.clipboard?.write || typeof ClipboardItem === "undefined") {
        throw new Error("当前浏览器环境不支持图片剪贴板写入");
    }

    const image = await loadImageElement(trimmed);
    const width = image.naturalWidth || image.width;
    const height = image.naturalHeight || image.height;
    if (!width || !height) {
        throw new Error("图片尺寸无效");
    }

    const canvas = document.createElement("canvas");
    canvas.width = width;
    canvas.height = height;
    const ctx = canvas.getContext("2d");
    if (!ctx) {
        throw new Error("无法创建 2D 绘图上下文");
    }
    ctx.drawImage(image, 0, 0, width, height);

    const pngBlob = await canvasToPngBlob(canvas);
    await navigator.clipboard.write([new ClipboardItem({ "image/png": pngBlob })]);
}

type BatchDownloadOptions = {
    /** 相邻两次下载的间隔毫秒数，防止浏览器拦截连续下载。默认 180ms。 */
    throttleMs?: number;
    /** 当前画布标题，用于生成跨平台安全文件名 `画布名_节点名_YYYYMMDD.ext`。 */
    projectTitle?: string;
    /** 可选固定日期，便于单测确定性校验。 */
    date?: Date;
    /** 可选的自定义媒体 URL 解析器（方便注入预签名地址或测试）。 */
    resolveUrl?: (node: CanvasNodeData) => Promise<string | undefined> | string | undefined;
    /** 由组合根注入单源节点下载端口（自动复用 imageOutputFormat 转码与安全命名）。 */
    downloadNode?: (node: CanvasNodeData) => Promise<void>;
    /** 每个媒体节点处理完成时的进度回调。 */
    onProgress?: (completed: number, total: number, node: CanvasNodeData) => void;
};

function isDownloadableMediaNode(node: CanvasNodeData): boolean {
    if (node.type === CanvasNodeType.ColorGrade) {
        const extra = (node.metadata || {}) as Record<string, unknown>;
        return Boolean(
            node.metadata?.content ||
                node.metadata?.storageKey ||
                node.metadata?.previewContent ||
                (typeof extra.resultDataUrl === "string" && extra.resultDataUrl.trim()),
        );
    }
    return (
        node.type === CanvasNodeType.Image ||
        node.type === CanvasNodeType.Panorama ||
        node.type === CanvasNodeType.MediaConversion ||
        node.type === CanvasNodeType.Video ||
        node.type === CanvasNodeType.Audio
    );
}

function inferExtension(node: CanvasNodeData, url: string): string {
    const mime = (node.metadata?.mimeType || "").toLowerCase();
    if (mime.includes("png")) return "png";
    if (mime.includes("jpeg") || mime.includes("jpg")) return "jpg";
    if (mime.includes("webp")) return "webp";
    if (mime.includes("gif")) return "gif";
    if (mime.includes("mp4")) return "mp4";
    if (mime.includes("webm")) return "webm";
    if (mime.includes("mpeg") || mime.includes("mp3")) return "mp3";
    if (mime.includes("wav")) return "wav";
    if (mime.includes("ogg")) return "ogg";
    if (mime.includes("flac")) return "flac";

    const cleanUrl = url.split(/[?#]/)[0] || "";
    const match = cleanUrl.match(/\.([a-z0-9]{2,5})$/i);
    if (match) return match[1].toLowerCase();

    if (node.type === CanvasNodeType.Video) return "mp4";
    if (node.type === CanvasNodeType.Audio) return "mp3";
    return "png";
}

async function resolveNodeMediaUrl(node: CanvasNodeData, customResolver?: BatchDownloadOptions["resolveUrl"]): Promise<string | undefined> {
    if (customResolver) {
        const custom = await customResolver(node);
        if (custom?.trim()) return custom.trim();
    }
    const storageKey = node.metadata?.storageKey?.trim();
    const content = node.metadata?.content?.trim();
    if (!storageKey && !content) return undefined;

    try {
        if (node.type === CanvasNodeType.Image || node.type === CanvasNodeType.Panorama) {
            return (await resolveImageUrl(storageKey, content)) || content;
        }
        return (await resolveMediaUrl(storageKey, content)) || content;
    } catch {
        return content;
    }
}

function sleep(ms: number): Promise<void> {
    if (ms <= 0) return Promise.resolve();
    return new Promise((resolve) => setTimeout(resolve, ms));
}

/**
 * 顺序批量下载选中画布节点中的图片/视频/音频原文件，带轻微节流防浏览器拦截。
 */
export async function batchDownloadCanvasNodesMedia(
    nodes: CanvasNodeData[],
    options: BatchDownloadOptions = {},
): Promise<{ downloaded: number; skipped: number }> {
    const throttleMs = options.throttleMs ?? DEFAULT_DOWNLOAD_THROTTLE_MS;
    let downloaded = 0;
    let skipped = 0;
    const total = nodes.length;

    for (let i = 0; i < nodes.length; i += 1) {
        const node = nodes[i];
        if (!isDownloadableMediaNode(node) || isCanvasMediaCompositePending(node)) {
            skipped += 1;
            options.onProgress?.(i + 1, total, node);
            continue;
        }

        if (options.downloadNode) {
            try {
                await options.downloadNode(node);
                downloaded += 1;
            } catch {
                skipped += 1;
            }
            options.onProgress?.(i + 1, total, node);
            if (i < nodes.length - 1 && throttleMs > 0) {
                await sleep(throttleMs);
            }
            continue;
        }

        const url = await resolveNodeMediaUrl(node, options.resolveUrl);
        if (!url) {
            skipped += 1;
            options.onProgress?.(i + 1, total, node);
            continue;
        }

        try {
            const base = buildCanvasMediaDownloadBaseName(node, options.projectTitle, options.date);
            const ext = inferExtension(node, url);
            saveAs(url, `${base}.${ext}`);
            downloaded += 1;
        } catch {
            skipped += 1;
        }

        options.onProgress?.(i + 1, total, node);
        if (i < nodes.length - 1 && throttleMs > 0) {
            await sleep(throttleMs);
        }
    }

    return { downloaded, skipped };
}
