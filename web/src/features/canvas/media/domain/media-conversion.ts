import { extractCanvasNodePrimaryVisual } from "../../lib/canvas-node-visual";
import type {
    CanvasMediaConversionOperation,
    CanvasMediaConversionState,
    CanvasNodeData,
} from "@/shared/types/canvas";

export const MEDIA_CONVERSION_OPERATIONS: readonly {
    id: CanvasMediaConversionOperation;
    label: string;
    description: string;
}[] = [
    { id: "edge-canny", label: "Canny 边缘", description: "黑底白线轮廓提取，适合结构控图" },
    { id: "invert-edge", label: "白底线稿", description: "白底黑线轮廓线稿，适合草图重绘" },
    { id: "sobel", label: "素描轮廓", description: "柔和梯度明暗素描，保留过渡细节" },
    { id: "grayscale", label: "灰度图", description: "标准 Rec.601 灰度，便于检查明暗层次" },
] as const;

export function createDefaultMediaConversionState(): CanvasMediaConversionState {
    return {
        operation: "edge-canny",
        status: "idle",
        edgeSensitivity: 50,
        maxDimension: 1024,
    };
}

function compactSource(value: string) {
    if (value.length <= 2048) return value;
    return `${value.slice(0, 1024)}|${value.slice(-1024)}|${value.length}`;
}

/** 计算上游输入节点内容指纹（接入 12 节点视觉提取注册表，确保锚点卡切换造型/主图后精准触发 stale）。 */
export function mediaConversionSourceFingerprint(node: CanvasNodeData): string {
    const metadata = node.metadata;
    const visual = extractCanvasNodePrimaryVisual(node);
    const source = [
        node.id,
        visual?.slotId || "",
        visual?.storageKey || metadata?.storageKey || "",
        compactSource(visual?.content || visual?.previewUrl || metadata?.content || metadata?.previewContent || ""),
        visual?.mimeType || metadata?.mimeType || "",
        metadata?.bytes || "",
        metadata?.naturalWidth || "",
        metadata?.naturalHeight || "",
    ].join("|");
    let hash = 2166136261;
    for (let index = 0; index < source.length; index += 1) {
        hash ^= source.charCodeAt(index);
        hash = Math.imul(hash, 16777619);
    }
    return `v1-${(hash >>> 0).toString(16).padStart(8, "0")}`;
}

function throwIfAborted(signal?: AbortSignal) {
    if (signal?.aborted) {
        throw new DOMException("图像预处理已取消", "AbortError");
    }
}

/** 纯像素处理函数（无 DOM 依赖，便于单元测试与离线运行）。 */
export function transformMediaPixels(
    source: Uint8ClampedArray,
    width: number,
    height: number,
    operation: CanvasMediaConversionOperation,
    signal?: AbortSignal,
    options?: { edgeSensitivity?: number },
): Uint8ClampedArray {
    if (source.length !== width * height * 4) {
        throw new Error("图片像素尺寸不匹配");
    }
    if (operation === "grayscale") return grayscalePixels(source, width, height, signal);
    if (operation === "sobel") return sobelSketchPixels(source, width, height, signal);
    return cannyPixels(source, width, height, operation === "invert-edge", signal, options?.edgeSensitivity);
}

function grayscalePixels(source: Uint8ClampedArray, width: number, height: number, signal?: AbortSignal) {
    const output = new Uint8ClampedArray(source);
    for (let y = 0; y < height; y += 1) {
        throwIfAborted(signal);
        for (let x = 0; x < width; x += 1) {
            const index = (y * width + x) * 4;
            const value = Math.round(source[index] * 0.299 + source[index + 1] * 0.587 + source[index + 2] * 0.114);
            output[index] = value;
            output[index + 1] = value;
            output[index + 2] = value;
        }
    }
    return output;
}

function toLuminance(source: Uint8ClampedArray, width: number, height: number, signal?: AbortSignal) {
    const gray = new Float32Array(width * height);
    for (let y = 0; y < height; y += 1) {
        throwIfAborted(signal);
        for (let x = 0; x < width; x += 1) {
            const index = (y * width + x) * 4;
            gray[y * width + x] = source[index] * 0.299 + source[index + 1] * 0.587 + source[index + 2] * 0.114;
        }
    }
    return gray;
}

function gaussianBlur3x3(gray: Float32Array, width: number, height: number, signal?: AbortSignal) {
    const output = new Float32Array(width * height);
    for (let y = 0; y < height; y += 1) {
        throwIfAborted(signal);
        const y0 = Math.max(0, y - 1) * width;
        const y1 = y * width;
        const y2 = Math.min(height - 1, y + 1) * width;
        for (let x = 0; x < width; x += 1) {
            const x0 = Math.max(0, x - 1);
            const x2 = Math.min(width - 1, x + 1);
            output[y1 + x] =
                (gray[y0 + x0] +
                    2 * gray[y0 + x] +
                    gray[y0 + x2] +
                    2 * gray[y1 + x0] +
                    4 * gray[y1 + x] +
                    2 * gray[y1 + x2] +
                    gray[y2 + x0] +
                    2 * gray[y2 + x] +
                    gray[y2 + x2]) /
                16;
        }
    }
    return output;
}

function sobelSketchPixels(source: Uint8ClampedArray, width: number, height: number, signal?: AbortSignal) {
    const gray = gaussianBlur3x3(toLuminance(source, width, height, signal), width, height, signal);
    const output = new Uint8ClampedArray(width * height * 4);
    for (let y = 0; y < height; y += 1) {
        throwIfAborted(signal);
        const y0 = Math.max(0, y - 1) * width;
        const y1 = y * width;
        const y2 = Math.min(height - 1, y + 1) * width;
        for (let x = 0; x < width; x += 1) {
            const x0 = Math.max(0, x - 1);
            const x2 = Math.min(width - 1, x + 1);
            const gx =
                -gray[y0 + x0] +
                gray[y0 + x2] -
                2 * gray[y1 + x0] +
                2 * gray[y1 + x2] -
                gray[y2 + x0] +
                gray[y2 + x2];
            const gy =
                -gray[y0 + x0] -
                2 * gray[y0 + x] -
                gray[y0 + x2] +
                gray[y2 + x0] +
                2 * gray[y2 + x] +
                gray[y2 + x2];
            const mag = Math.min(255, Math.round(Math.hypot(gx, gy) * 0.7));
            const sketch = 255 - mag;
            const idx = (y1 + x) * 4;
            output[idx] = sketch;
            output[idx + 1] = sketch;
            output[idx + 2] = sketch;
            output[idx + 3] = source[idx + 3];
        }
    }
    return output;
}

function nonMaximumSuppression(magnitude: Float32Array, direction: Float32Array, width: number, height: number, signal?: AbortSignal) {
    const output = new Float32Array(width * height);
    for (let y = 1; y < height - 1; y += 1) {
        throwIfAborted(signal);
        for (let x = 1; x < width - 1; x += 1) {
            const index = y * width + x;
            let angle = (direction[index] * 180) / Math.PI;
            if (angle < 0) angle += 180;
            let q = 0;
            let r = 0;
            if (angle < 22.5 || angle >= 157.5) {
                q = magnitude[index + 1];
                r = magnitude[index - 1];
            } else if (angle < 67.5) {
                q = magnitude[index + width - 1];
                r = magnitude[index - width + 1];
            } else if (angle < 112.5) {
                q = magnitude[index + width];
                r = magnitude[index - width];
            } else {
                q = magnitude[index - width - 1];
                r = magnitude[index + width + 1];
            }
            output[index] = magnitude[index] >= q && magnitude[index] >= r ? magnitude[index] : 0;
        }
    }
    return output;
}

function cannyPixels(
    source: Uint8ClampedArray,
    width: number,
    height: number,
    invert: boolean,
    signal?: AbortSignal,
    edgeSensitivity = 50,
) {
    const blurred = gaussianBlur3x3(toLuminance(source, width, height, signal), width, height, signal);
    const magnitude = new Float32Array(width * height);
    const direction = new Float32Array(width * height);
    let maximum = 0;
    for (let y = 1; y < height - 1; y += 1) {
        throwIfAborted(signal);
        for (let x = 1; x < width - 1; x += 1) {
            const index = y * width + x;
            const horizontal = blurred[index + 1] - blurred[index - 1];
            const vertical = blurred[index + width] - blurred[index - width];
            const value = Math.hypot(horizontal, vertical);
            magnitude[index] = value;
            direction[index] = Math.atan2(vertical, horizontal);
            if (value > maximum) maximum = value;
        }
    }

    const thinned = nonMaximumSuppression(magnitude, direction, width, height, signal);
    // 灵敏度 1..100（默认 50 -> 0.28）：灵敏度越高阈值越低，线稿细节越丰富。
    const clampedSensitivity = Math.max(1, Math.min(100, Number.isFinite(edgeSensitivity) ? edgeSensitivity : 50));
    const highRatio = Math.max(0.08, Math.min(0.55, 0.28 + (50 - clampedSensitivity) * 0.004));
    const high = maximum * highRatio;
    const low = high * 0.45;
    const edges = new Uint8Array(width * height);
    const stack: number[] = [];
    for (let index = 0; index < thinned.length; index += 1) {
        if (thinned[index] >= high && high > 0) {
            edges[index] = 2;
            stack.push(index);
        } else if (thinned[index] >= low && low > 0) {
            edges[index] = 1;
        }
    }
    while (stack.length) {
        throwIfAborted(signal);
        const index = stack.pop()!;
        const x = index % width;
        const y = Math.floor(index / width);
        for (let offsetY = -1; offsetY <= 1; offsetY += 1) {
            for (let offsetX = -1; offsetX <= 1; offsetX += 1) {
                if (!offsetX && !offsetY) continue;
                const nextX = x + offsetX;
                const nextY = y + offsetY;
                if (nextX < 0 || nextX >= width || nextY < 0 || nextY >= height) continue;
                const next = nextY * width + nextX;
                if (edges[next] !== 1) continue;
                edges[next] = 2;
                stack.push(next);
            }
        }
    }

    const output = new Uint8ClampedArray(width * height * 4);
    for (let index = 0; index < edges.length; index += 1) {
        const isEdge = edges[index] === 2;
        const pixel = invert ? (isEdge ? 0 : 255) : isEdge ? 255 : 0;
        const offset = index * 4;
        output[offset] = pixel;
        output[offset + 1] = pixel;
        output[offset + 2] = pixel;
        output[offset + 3] = source[offset + 3];
    }
    return output;
}
