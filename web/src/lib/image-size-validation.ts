import type { AdminImageCapabilityConfig } from "@/lib/admin-image-capability";
import { imageSizeRequest } from "@/lib/model-image-capability";

const IMAGE_SIZE_STEP = 16;
const IMAGE_MIN_PIXELS = 655360;
const IMAGE_MAX_PIXELS = 8294400;
const IMAGE_MAX_EDGE = 3840;
const IMAGE_MAX_RATIO = 3;

/** 管理端配置像素画幅时的通用边界（与影策 image-validation 一致）。 */
export function validateImageSize(width: number, height: number, requireStepAlignment = true) {
    if (!Number.isInteger(width) || !Number.isInteger(height) || width <= 0 || height <= 0) throw new Error("图像尺寸必须是正整数，例如 1024x1024");
    if (requireStepAlignment && (width % IMAGE_SIZE_STEP !== 0 || height % IMAGE_SIZE_STEP !== 0)) throw new Error("图像尺寸的宽高必须是 16 的倍数，请调整尺寸");
    if (Math.max(width, height) > IMAGE_MAX_EDGE) throw new Error("图像尺寸最长边不能超过 3840px，请调整尺寸");
    if (Math.max(width, height) / Math.min(width, height) > IMAGE_MAX_RATIO) throw new Error("图像宽高比不能超过 3:1，请调整尺寸");
    const pixels = width * height;
    if (pixels < IMAGE_MIN_PIXELS || pixels > IMAGE_MAX_PIXELS) throw new Error("图像总像素需在 655360 到 8294400 之间，请调整尺寸");
}

/** 画布尺寸选择器用：将合同尺寸值解析为请求参数（简化版，与影策 image-validation 一致）。 */
export function resolveImageRequestSize(profile: AdminImageCapabilityConfig, _quality: string | undefined, size: string) {
    return imageSizeRequest(profile, size);
}