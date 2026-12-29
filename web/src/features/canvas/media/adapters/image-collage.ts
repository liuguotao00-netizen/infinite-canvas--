import { requestDisplayResourceAccess } from "@/shared/api/resource-access";
import { resourceIdFromStorageKey, resourceStorageKey } from "@/shared/api/resources";
import { getProxyUrl } from "@/shared/media/image-storage";
import {
    COLLAGE_BACKGROUNDS,
    type CanvasCollageImageItem,
    type CollageBackgroundId,
    type CollageCanvasPlan,
    type CollageSlotState,
} from "../domain/image-collage";

function isLocalUrl(url: string): boolean {
    return url.startsWith("data:") || url.startsWith("blob:");
}

export async function resolveCollageItemUrl(item: CanvasCollageImageItem): Promise<string> {
    const resourceId = resourceIdFromStorageKey(item.storageKey?.trim() || "");
    if (resourceId) {
        try {
            const access = await requestDisplayResourceAccess(resourceStorageKey(resourceId), "original", "display");
            if (access.url) return access.url;
        } catch {
            // 回退到已有地址
        }
    }
    return item.src;
}

export function loadCollageImageElement(url: string): Promise<HTMLImageElement> {
    return new Promise((resolve, reject) => {
        const img = new Image();
        if (!isLocalUrl(url)) {
            img.crossOrigin = "anonymous";
        }
        img.onload = () => resolve(img);
        img.onerror = () => reject(new Error(`加载图片失败：${url}`));
        img.src = isLocalUrl(url) ? url : getProxyUrl(url);
    });
}

function drawRoundedSlotImage(
    ctx: CanvasRenderingContext2D,
    image: HTMLImageElement,
    slot: CollageSlotState,
    dx: number,
    dy: number,
    dw: number,
    dh: number,
    radius: number,
) {
    const sw = image.naturalWidth || image.width;
    const sh = image.naturalHeight || image.height;
    if (!sw || !sh || dw <= 0 || dh <= 0) return;

    const clampedRadius = Math.max(0, Math.min(radius, Math.min(dw, dh) / 2));
    ctx.save();
    ctx.beginPath();
    if (clampedRadius > 0 && typeof ctx.roundRect === "function") {
        ctx.roundRect(dx, dy, dw, dh, clampedRadius);
    } else {
        ctx.rect(dx, dy, dw, dh);
    }
    ctx.clip();

    const baseScale = Math.max(dw / sw, dh / sh);
    const scale = baseScale * Math.max(1, slot.zoom);
    const drawW = sw * scale;
    const drawH = sh * scale;
    const maxShiftX = Math.max(0, (drawW - dw) / 2);
    const maxShiftY = Math.max(0, (drawH - dh) / 2);
    const drawX = dx + (dw - drawW) / 2 + slot.offsetX * maxShiftX;
    const drawY = dy + (dh - drawH) / 2 + slot.offsetY * maxShiftY;

    ctx.drawImage(image, drawX, drawY, drawW, drawH);
    ctx.restore();
}

function drawCollageToCanvas(
    canvas: HTMLCanvasElement,
    plan: CollageCanvasPlan,
    slots: readonly CollageSlotState[],
    imagesById: ReadonlyMap<string, HTMLImageElement>,
    options: { background: CollageBackgroundId; radius: number },
) {
    canvas.width = plan.width;
    canvas.height = plan.height;
    const ctx = canvas.getContext("2d");
    if (!ctx) throw new Error("无法创建拼图绘制上下文");
    ctx.clearRect(0, 0, plan.width, plan.height);

    const bgSpec = COLLAGE_BACKGROUNDS.find((item) => item.id === options.background);
    if (bgSpec?.fill) {
        ctx.fillStyle = bgSpec.fill;
        ctx.fillRect(0, 0, plan.width, plan.height);
    }

    for (const slotPlan of plan.slots) {
        const slot = slots[slotPlan.slotIndex];
        const image = slot ? imagesById.get(slot.itemId) : undefined;
        if (!slot || !image) continue;
        drawRoundedSlotImage(ctx, image, slot, slotPlan.x, slotPlan.y, slotPlan.width, slotPlan.height, options.radius);
    }
}

/** 离屏渲染高分辨率拼图并导出 PNG Blob。 */
export async function renderCollageToBlob(
    plan: CollageCanvasPlan,
    slots: readonly CollageSlotState[],
    imagesById: ReadonlyMap<string, HTMLImageElement>,
    options: { background: CollageBackgroundId; radius: number },
): Promise<Blob> {
    const canvas = document.createElement("canvas");
    drawCollageToCanvas(canvas, plan, slots, imagesById, options);
    return new Promise<Blob>((resolve, reject) => {
        canvas.toBlob((blob) => {
            if (!blob) {
                reject(new Error("生成拼图 PNG 失败"));
                return;
            }
            resolve(blob);
        }, "image/png");
    });
}
