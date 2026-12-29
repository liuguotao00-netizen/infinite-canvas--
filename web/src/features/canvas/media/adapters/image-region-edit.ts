import { downloadRemoteMedia } from "@/shared/media/file-storage";
import { getImageBlob, resolveImageUrl } from "@/shared/media/image-storage";
import {
    IMAGE_REGION_COLOR,
    type ImageEditRegion,
    type ImageEditRegionSize,
} from "../domain/image-region-edit";

type LoadedRegionEditSourceImage = {
    image: HTMLImageElement;
    size: ImageEditRegionSize;
    url: string;
    dispose: () => void;
};

const SOURCE_IMAGE_LOAD_TIMEOUT_MS = 15000;

function decodeImageElement(src: string, signal?: AbortSignal): Promise<HTMLImageElement> {
    return new Promise((resolve, reject) => {
        if (!src.trim()) {
            reject(new Error("图片地址为空"));
            return;
        }
        if (signal?.aborted) {
            reject(new DOMException("图片读取已取消", "AbortError"));
            return;
        }
        const image = new Image();
        let settled = false;
        const finish = (error?: Error) => {
            if (settled) return;
            settled = true;
            clearTimeout(timer);
            signal?.removeEventListener("abort", onAbort);
            image.onload = null;
            image.onerror = null;
            if (error) {
                image.src = "";
                reject(error);
            } else {
                resolve(image);
            }
        };
        const onAbort = () => finish(new DOMException("图片读取已取消", "AbortError"));
        const timer = setTimeout(() => finish(new Error("图片读取超时")), SOURCE_IMAGE_LOAD_TIMEOUT_MS);
        image.onload = () => {
            const width = image.naturalWidth || image.width;
            const height = image.naturalHeight || image.height;
            finish(width > 0 && height > 0 ? undefined : new Error("图片尺寸无效"));
        };
        image.onerror = () => finish(new Error("图片加载失败，无法处理该图片"));
        signal?.addEventListener("abort", onAbort, { once: true });
        image.src = src;
    });
}

function isSameOriginSafeUrl(url: string): boolean {
    const trimmed = url.trim().toLowerCase();
    return trimmed.startsWith("data:") || trimmed.startsWith("blob:");
}

/**
 * 安全加载区域编辑源图：
 * - 优先解析站内/云端 URL，并优先复用本地缓存 Blob 或通过 `downloadRemoteMedia` 下载为同源 Blob URL；
 * - 彻底避免云端 OSS/S3 跨源图直接绘制到 `<canvas>` 触发 `SecurityError: tainted canvas`；
 * - 调用方在弹窗关闭或换图时调用 `dispose()` 释放临时 Object URL。
 */
export async function loadRegionEditSourceImage(
    sourceUrl: string,
    storageKey?: string,
    signal?: AbortSignal,
): Promise<LoadedRegionEditSourceImage> {
    signal?.throwIfAborted();
    const resolvedUrl = storageKey
        ? (await resolveImageUrl(storageKey, sourceUrl)) || sourceUrl
        : sourceUrl;
    signal?.throwIfAborted();

    let objectUrl = "";
    const revokeObjectUrl = () => {
        if (!objectUrl) return;
        URL.revokeObjectURL(objectUrl);
        objectUrl = "";
    };

    try {
        let usableUrl = resolvedUrl.trim();
        if (!usableUrl || !isSameOriginSafeUrl(usableUrl)) {
            let blob = storageKey ? await getImageBlob(storageKey).catch(() => null) : null;
            signal?.throwIfAborted();
            if (!blob) {
                if (!usableUrl) throw new Error("图片地址为空");
                blob = await downloadRemoteMedia(usableUrl, { signal });
                signal?.throwIfAborted();
            }
            objectUrl = URL.createObjectURL(blob);
            usableUrl = objectUrl;
        }
        const image = await decodeImageElement(usableUrl, signal);
        const size: ImageEditRegionSize = {
            width: image.naturalWidth || image.width,
            height: image.naturalHeight || image.height,
        };
        return {
            image,
            size,
            url: usableUrl,
            dispose: revokeObjectUrl,
        };
    } catch (error) {
        revokeObjectUrl();
        throw error;
    }
}

/** 复用统一同源图片加载器，适配共享涂鸦标注弹窗的图片源格式，避免 UI 层直引下载/存储适配器。 */
export async function loadCanvasAnnotationSourceImage(
    sourceUrl: string,
    storageKey?: string,
    signal?: AbortSignal,
) {
    const loaded = await loadRegionEditSourceImage(sourceUrl, storageKey, signal);
    return {
        image: loaded.image,
        width: loaded.size.width,
        height: loaded.size.height,
        url: loaded.url,
        dataUrl: loaded.url.startsWith("data:") ? loaded.url : "",
        dispose: loaded.dispose,
    };
}

function createCanvasContext(width: number, height: number, errorMessage: string): {
    canvas: HTMLCanvasElement;
    context: CanvasRenderingContext2D;
} {
    if (!Number.isFinite(width) || !Number.isFinite(height) || width <= 0 || height <= 0) {
        throw new Error("原图尺寸无效");
    }
    const canvas = document.createElement("canvas");
    canvas.width = Math.round(width);
    canvas.height = Math.round(height);
    const context = canvas.getContext("2d");
    if (!context) throw new Error(errorMessage);
    return { canvas, context };
}

function badgeRadius(size: ImageEditRegionSize): number {
    return Math.max(12, Math.round(Math.min(size.width, size.height) * 0.022));
}

/** 渲染原图叠加蓝色编号矩形框参考图（JPEG 0.92），用于支持多参考图的模型精准定位。 */
export function renderRegionAnnotatedImage(
    image: HTMLImageElement,
    regions: readonly ImageEditRegion[],
): string {
    const size: ImageEditRegionSize = {
        width: image.naturalWidth || image.width,
        height: image.naturalHeight || image.height,
    };
    const { canvas, context } = createCanvasContext(size.width, size.height, "无法创建标注画布");
    context.drawImage(image, 0, 0, canvas.width, canvas.height);

    const line = Math.max(2, Math.round(Math.min(canvas.width, canvas.height) * 0.004));
    const radius = badgeRadius({ width: canvas.width, height: canvas.height });
    const ordered = [...regions].sort((a, b) => a.index - b.index);

    for (const region of ordered) {
        context.lineWidth = line;
        context.strokeStyle = IMAGE_REGION_COLOR;
        context.strokeRect(
            region.x + line / 2,
            region.y + line / 2,
            Math.max(1, region.width - line),
            Math.max(1, region.height - line),
        );

        const cx = Math.min(Math.max(region.x + radius, radius), canvas.width - radius);
        const cy = Math.min(Math.max(region.y + radius, radius), canvas.height - radius);
        context.beginPath();
        context.arc(cx, cy, radius, 0, Math.PI * 2);
        context.fillStyle = IMAGE_REGION_COLOR;
        context.fill();

        context.fillStyle = "#ffffff";
        context.font = `600 ${Math.round(radius * 1.15)}px sans-serif`;
        context.textAlign = "center";
        context.textBaseline = "middle";
        context.fillText(String(region.index), cx, cy + radius * 0.05);
    }

    const dataUrl = canvas.toDataURL("image/jpeg", 0.92);
    if (!dataUrl.startsWith("data:image/jpeg")) throw new Error("标注参考图导出失败");
    return dataUrl;
}

/** 导出 OpenAI 兼容透明通道蒙版 PNG：黑色不透明（alpha=255）保持不变，区域内透明（alpha=0）可编辑。 */
export function exportRegionMask(
    size: ImageEditRegionSize,
    regions: readonly ImageEditRegion[],
): string {
    if (!regions.length) throw new Error("请先框选需要修改的区域");
    const { canvas, context } = createCanvasContext(size.width, size.height, "无法创建遮罩画布");
    context.fillStyle = "#000000";
    context.fillRect(0, 0, canvas.width, canvas.height);
    for (const region of regions) {
        context.clearRect(region.x, region.y, region.width, region.height);
    }
    const png = canvas.toDataURL("image/png");
    if (!png.startsWith("data:image/png")) throw new Error("遮罩导出失败");
    return png;
}

/** 裁剪单框缩略图（最大边 192px，JPEG 0.8），供右侧区域卡片网格与 `@区域N` 菜单展示。 */
export function renderRegionThumbnail(
    image: HTMLImageElement,
    region: ImageEditRegion,
    maxEdge = 192,
): string {
    if (region.width <= 0 || region.height <= 0) return "";
    const scale = Math.min(1, maxEdge / Math.max(region.width, region.height, 1));
    const width = Math.max(1, Math.round(region.width * scale));
    const height = Math.max(1, Math.round(region.height * scale));
    const canvas = document.createElement("canvas");
    canvas.width = width;
    canvas.height = height;
    const context = canvas.getContext("2d");
    if (!context) return "";
    context.drawImage(image, region.x, region.y, region.width, region.height, 0, 0, width, height);
    return canvas.toDataURL("image/jpeg", 0.8);
}
