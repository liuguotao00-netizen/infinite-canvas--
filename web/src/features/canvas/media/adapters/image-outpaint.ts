import { computeOutpaintLayout, type CanvasImageOutpaintParams } from "@/features/canvas/media/domain/image-outpaint";
import { uploadMediaFile } from "@/shared/media/file-storage";

type OutpaintGuideUploadResult = {
    url: string;
    storageKey: string;
    width: number;
    height: number;
};

function loadImageElement(src: string): Promise<HTMLImageElement> {
    return new Promise((resolve, reject) => {
        const img = new Image();
        img.crossOrigin = "anonymous";
        img.onload = () => resolve(img);
        img.onerror = () => reject(new Error("无法加载原图用于扩图合成"));
        img.src = src;
    });
}

/**
 * L2 浏览器离屏 Canvas 适配器：
 * 将原图绘制到带透明留白的扩展画布上并导出为 PNG 上传托管存储，
 * 供下游图像编辑模型精准感知四向扩展边界。
 */
export async function renderAndUploadOutpaintGuide(
    sourceUrl: string,
    sourceWidth: number,
    sourceHeight: number,
    params: CanvasImageOutpaintParams,
): Promise<OutpaintGuideUploadResult | null> {
    if (typeof document === "undefined" || !sourceUrl.trim()) return null;
    try {
        const img = await loadImageElement(sourceUrl);
        const naturalWidth = img.naturalWidth || sourceWidth;
        const naturalHeight = img.naturalHeight || sourceHeight;
        const layout = computeOutpaintLayout(naturalWidth, naturalHeight, params);
        if (!layout.hasExpansion) return null;

        const canvas = document.createElement("canvas");
        canvas.width = layout.canvasWidth;
        canvas.height = layout.canvasHeight;
        const ctx = canvas.getContext("2d");
        if (!ctx) return null;
        ctx.clearRect(0, 0, layout.canvasWidth, layout.canvasHeight);
        ctx.drawImage(img, layout.offsetX, layout.offsetY, layout.sourceWidth, layout.sourceHeight);

        const blob = await new Promise<Blob | null>((resolve) => canvas.toBlob(resolve, "image/png"));
        if (!blob) return null;
        const uploaded = await uploadMediaFile(blob, "outpaint-guide");
        if (!uploaded?.storageKey && !uploaded?.url) return null;
        return {
            url: uploaded.url || "",
            storageKey: uploaded.storageKey || "",
            width: layout.canvasWidth,
            height: layout.canvasHeight,
        };
    } catch {
        return null;
    }
}
