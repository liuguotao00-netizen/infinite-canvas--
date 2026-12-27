export function fitNodeSize(width: number, height: number, maxWidth = 640, maxHeight = 640) {
    const w = Math.max(1, width);
    const h = Math.max(1, height);
    const scale = Math.min(1, maxWidth / w, maxHeight / h);
    return { width: w * scale, height: h * scale };
}

export function nodeSizeFromRatio(size: string, baseWidth: number, baseHeight: number) {
    const match = size?.match(/^(\d+)(?:x|:)(\d+)/);
    if (!match) return null;
    const width = Number(match[1]);
    const height = Number(match[2]);
    const ratio = width / Math.max(1, height);
    if (ratio < 0.25 || ratio > 4) return { width: baseWidth, height: baseHeight };
    return ratio >= baseWidth / baseHeight ? { width: baseWidth, height: baseWidth / ratio } : { width: baseHeight * ratio, height: baseHeight };
}

/** 图片节点统一最大预览框；占位尺寸与任务结果回读共用，保证同比例一致。 */
export const IMAGE_NODE_MAX_SIZE = { width: 420, height: 420 } as const;

/** 图片按比例换算预览框尺寸：与结果落盘 fitNodeSize(max 420x420) 使用同一几何口径。 */
export function imageNodeSizeFromRatio(size: string, maxWidth: number = IMAGE_NODE_MAX_SIZE.width, maxHeight: number = IMAGE_NODE_MAX_SIZE.height) {
    const match = String(size || "").trim().match(/^(\d+(?:\.\d+)?)\s*[x:]\s*(\d+(?:\.\d+)?)/i);
    if (!match) return null;
    const width = Number(match[1]);
    const height = Number(match[2]);
    if (!Number.isFinite(width) || !Number.isFinite(height) || width <= 0 || height <= 0) return null;
    const ratio = width / height;
    if (ratio < 0.25 || ratio > 4) return null;
    return ratio >= 1 ? fitNodeSize(ratio * 1000, 1000, maxWidth, maxHeight) : fitNodeSize(1000, 1000 / ratio, maxWidth, maxHeight);
}
