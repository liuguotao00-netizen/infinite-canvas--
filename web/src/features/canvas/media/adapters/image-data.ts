import { getProxyUrl } from "@/shared/media/image-storage";
import { resolveUpscaleSize, type ImageCropRect, type ImageSplitParams, type ImageUpscaleAlgorithm, type ImageUpscaleParams } from "../domain/media";
import { imageDownloadMimeType, type ImageDownloadFormat } from "../domain/media-download";
import { imageRegionToPixelRect } from "../domain/media-recipe";
import type { ImageLayerRegion } from "../domain/image-layer-strategy";

async function loadImage(url: string) {
    const image = new Image();
    if (url.startsWith("http")) image.crossOrigin = "anonymous";
    image.src = getProxyUrl(url);
    await image.decode();
    return image;
}

function surface(width: number, height: number) {
    const canvas = document.createElement("canvas");
    canvas.width = Math.max(1, width);
    canvas.height = Math.max(1, height);
    const context = canvas.getContext("2d");
    if (!context) throw new Error("浏览器无法创建图像画布");
    return context;
}

function drawCrop(image: HTMLImageElement, x: number, y: number, width: number, height: number) {
    const ctx = surface(width, height);
    ctx.drawImage(image, x, y, width, height, 0, 0, ctx.canvas.width, ctx.canvas.height);
    return ctx.canvas.toDataURL("image/png");
}

export async function cropDataUrl(url: string, crop: ImageCropRect) {
    const image = await loadImage(url);
    return drawCrop(image, Math.floor(crop.x * image.width), Math.floor(crop.y * image.height), Math.ceil(crop.width * image.width), Math.ceil(crop.height * image.height));
}

function buildSplitCuts(lines: number[], size: number) {
    return [0, ...lines.map((line) => Math.round(line * size)).filter((line) => line > 0 && line < size).sort((a, b) => a - b), size];
}

export async function splitDataUrl(url: string, params: ImageSplitParams) {
    const image = await loadImage(url);
    const xCuts = buildSplitCuts(params.verticalLines, image.width);
    const yCuts = buildSplitCuts(params.horizontalLines, image.height);
    const pieces = [];
    for (let row = 0; row < yCuts.length - 1; row++) {
        const y = yCuts[row];
        for (let column = 0; column < xCuts.length - 1; column++) {
            const x = xCuts[column];
            pieces.push({ row, column, dataUrl: drawCrop(image, x, y, xCuts[column + 1] - x, yCuts[row + 1] - y) });
        }
    }
    return pieces;
}

function resize(source: HTMLImageElement | HTMLCanvasElement, width: number, height: number, algorithm: ImageUpscaleAlgorithm) {
    const ctx = surface(width, height);
    ctx.imageSmoothingEnabled = algorithm !== "nearest";
    ctx.imageSmoothingQuality = algorithm === "bilinear" ? "medium" : "high";
    ctx.drawImage(source, 0, 0, width, height);
    return ctx.canvas;
}

export async function upscaleDataUrl(url: string, params: ImageUpscaleParams) {
    let source: HTMLImageElement | HTMLCanvasElement = await loadImage(url);
    const { width, height } = resolveUpscaleSize(source.width, source.height, params.targetLongEdge);
    while (params.algorithm === "high" && source.width * 2 < width && source.height * 2 < height) {
        source = resize(source, source.width * 2, source.height * 2, "high");
    }
    return resize(source, width, height, params.algorithm).toDataURL("image/png");
}

/** 原像素区域提取：输出完整画布尺寸，区域外透明，保持对象在原画布中的位置和比例。 */
export async function extractRegionDataUrl(url: string, region: ImageLayerRegion, canvas: { width: number; height: number }) {
    if (!Number.isSafeInteger(canvas.width) || !Number.isSafeInteger(canvas.height) || canvas.width <= 0 || canvas.height <= 0) throw new Error("原图画布尺寸无效");
    const image = await loadImage(url);
    const sourceSize = { width: image.naturalWidth || image.width, height: image.naturalHeight || image.height };
    const rect = imageRegionToPixelRect(region, sourceSize);
    const ctx = surface(canvas.width, canvas.height);
    const scaleX = canvas.width / sourceSize.width;
    const scaleY = canvas.height / sourceSize.height;
    const x = rect.x * scaleX;
    const y = rect.y * scaleY;
    const width = rect.width * scaleX;
    const height = rect.height * scaleY;
    ctx.save();
    ctx.beginPath();
    if (region.shape === "ellipse") ctx.ellipse(x + width / 2, y + height / 2, width / 2, height / 2, 0, 0, Math.PI * 2);
    else if (region.shape === "rounded-rect") ctx.roundRect(x, y, width, height, Math.min(width, height) * (region.radiusRatio ?? 0));
    else ctx.rect(x, y, width, height);
    ctx.clip();
    ctx.drawImage(image, 0, 0, canvas.width, canvas.height);
    ctx.restore();
    return ctx.canvas.toDataURL("image/png");
}

/** 使用离屏 Canvas 将图片 Blob 转换为目标格式；转 JPEG 时先铺纯白底防止透明像素发黑。 */
export async function convertImageBlobFormat(blob: Blob, targetFormat: ImageDownloadFormat): Promise<Blob> {
    const targetMime = imageDownloadMimeType(targetFormat);
    const currentMime = (blob.type || "").split(";")[0].trim().toLowerCase();
    if (currentMime === targetMime || (targetFormat === "jpeg" && currentMime === "image/jpg")) {
        return blob;
    }
    const objectUrl = URL.createObjectURL(blob);
    try {
        const image = await loadImage(objectUrl);
        const width = image.naturalWidth || image.width;
        const height = image.naturalHeight || image.height;
        const ctx = surface(width, height);
        if (targetFormat === "jpeg") {
            ctx.fillStyle = "#ffffff";
            ctx.fillRect(0, 0, width, height);
        }
        ctx.drawImage(image, 0, 0, width, height);
        const quality = targetFormat === "png" ? undefined : 0.92;
        return await new Promise<Blob>((resolve, reject) => {
            ctx.canvas.toBlob(
                (converted) => {
                    if (!converted) reject(new Error(`图片转换为 ${targetFormat.toUpperCase()} 失败`));
                    else resolve(converted);
                },
                targetMime,
                quality,
            );
        });
    } finally {
        URL.revokeObjectURL(objectUrl);
    }
}
