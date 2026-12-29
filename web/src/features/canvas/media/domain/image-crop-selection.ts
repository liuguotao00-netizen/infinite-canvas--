import type { ImageCropRect } from "./media";

export type CropGrip = readonly [-1 | 0 | 1, -1 | 0 | 1];

type CropImageSize = {
    width: number;
    height: number;
};

const MIN_CROP_FRACTION = 0.06;

function clamp(value: number, min: number, max: number): number {
    return Math.min(max, Math.max(min, value));
}

/** 平移选框并严格约束在 [0, 1] 图像边界内。 */
export function translateSelection(rect: ImageCropRect, dx: number, dy: number): ImageCropRect {
    return {
        ...rect,
        x: clamp(rect.x + dx, 0, 1 - rect.width),
        y: clamp(rect.y + dy, 0, 1 - rect.height),
    };
}

/** 按指定目标像素宽高比（targetPixelRatio = W / H）在原图居中计算最大可用选框。 */
export function centeredAspectSelection(size: CropImageSize, targetPixelRatio: number, coverage = 0.8): ImageCropRect {
    const safeRatio = Math.max(0.05, targetPixelRatio);
    const normalizedRatio = (safeRatio * size.height) / Math.max(1, size.width);
    let width = coverage;
    let height = width / normalizedRatio;
    if (height > coverage) {
        height = coverage;
        width = height * normalizedRatio;
    }
    width = clamp(width, MIN_CROP_FRACTION, 1);
    height = clamp(height, MIN_CROP_FRACTION, 1);
    return {
        x: (1 - width) / 2,
        y: (1 - height) / 2,
        width,
        height,
    };
}

/** 在尽量保持原选框中心的前提下切换至目标像素宽高比并双向约束在边界内。 */
export function selectAspect(rect: ImageCropRect, size: CropImageSize, targetPixelRatio: number): ImageCropRect {
    const normalizedRatio = (Math.max(0.05, targetPixelRatio) * size.height) / Math.max(1, size.width);
    const centerX = rect.x + rect.width / 2;
    const centerY = rect.y + rect.height / 2;
    let width = rect.width;
    let height = width / normalizedRatio;
    if (height > 1) {
        height = 1;
        width = height * normalizedRatio;
    }
    if (width > 1) {
        width = 1;
        height = width / normalizedRatio;
    }
    width = clamp(width, MIN_CROP_FRACTION, 1);
    height = clamp(height, MIN_CROP_FRACTION, 1);
    return {
        x: clamp(centerX - width / 2, 0, 1 - width),
        y: clamp(centerY - height / 2, 0, 1 - height),
        width,
        height,
    };
}

/**
 * 拖动 8 个手柄缩放裁剪选框；当锁定宽高比时双向约束到 [0, 1] 边界，
 * 彻底避免贴边 clamp 后宽高比发生漂移。
 */
export function resizeSelection(
    rect: ImageCropRect,
    grip: CropGrip,
    dx: number,
    dy: number,
    aspectLocked: boolean,
): ImageCropRect {
    const [gx, gy] = grip;
    const left = rect.x;
    const top = rect.y;
    const right = rect.x + rect.width;
    const bottom = rect.y + rect.height;

    if (!aspectLocked) {
        let nextLeft = gx === -1 ? clamp(left + dx, 0, right - MIN_CROP_FRACTION) : left;
        let nextRight = gx === 1 ? clamp(right + dx, left + MIN_CROP_FRACTION, 1) : right;
        let nextTop = gy === -1 ? clamp(top + dy, 0, bottom - MIN_CROP_FRACTION) : top;
        let nextBottom = gy === 1 ? clamp(bottom + dy, top + MIN_CROP_FRACTION, 1) : bottom;
        return {
            x: nextLeft,
            y: nextTop,
            width: Math.max(MIN_CROP_FRACTION, nextRight - nextLeft),
            height: Math.max(MIN_CROP_FRACTION, nextBottom - nextTop),
        };
    }

    // 归一化坐标系中的宽高比 = rect.width / rect.height（已内含原图长宽比）
    const ratio = rect.width / Math.max(1e-6, rect.height);
    const minW = Math.max(MIN_CROP_FRACTION, MIN_CROP_FRACTION * ratio);
    const minH = Math.max(MIN_CROP_FRACTION, MIN_CROP_FRACTION / ratio);

    // 锚点：拖动边的对侧（单边拖动则另一轴以中心为锚点）
    const anchorX = gx === -1 ? right : gx === 1 ? left : (left + right) / 2;
    const anchorY = gy === -1 ? bottom : gy === 1 ? top : (top + bottom) / 2;

    const maxW = gx === -1 ? anchorX : gx === 1 ? 1 - anchorX : Math.min(anchorX, 1 - anchorX) * 2;
    const maxH = gy === -1 ? anchorY : gy === 1 ? 1 - anchorY : Math.min(anchorY, 1 - anchorY) * 2;
    const boundedMaxW = Math.min(maxW, maxH * ratio);
    const boundedMaxH = boundedMaxW / ratio;

    let nextW = rect.width;
    let nextH = rect.height;
    if (gx !== 0 && gy === 0) {
        nextW = clamp(rect.width + gx * dx, minW, boundedMaxW);
        nextH = nextW / ratio;
    } else if (gy !== 0 && gx === 0) {
        nextH = clamp(rect.height + gy * dy, minH, boundedMaxH);
        nextW = nextH * ratio;
    } else {
        const candidateW = rect.width + gx * dx;
        const candidateH = rect.height + gy * dy;
        if (Math.abs(candidateW - rect.width) >= Math.abs((candidateH - rect.height) * ratio)) {
            nextW = clamp(candidateW, minW, boundedMaxW);
            nextH = nextW / ratio;
        } else {
            nextH = clamp(candidateH, minH, boundedMaxH);
            nextW = nextH * ratio;
        }
    }

    const nextX = gx === -1 ? anchorX - nextW : gx === 1 ? anchorX : anchorX - nextW / 2;
    const nextY = gy === -1 ? anchorY - nextH : gy === 1 ? anchorY : anchorY - nextH / 2;
    return {
        x: clamp(nextX, 0, Math.max(0, 1 - nextW)),
        y: clamp(nextY, 0, Math.max(0, 1 - nextH)),
        width: nextW,
        height: nextH,
    };
}
