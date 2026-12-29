import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";
import { canvasMediaBaseName } from "./media";

export type ImageDownloadFormat = "png" | "jpeg" | "webp";

const WINDOWS_RESERVED_NAMES = /^(con|prn|aux|nul|com[1-9]|lpt[1-9])$/i;
const MAX_SEGMENT_LENGTH = 64;

/** 图层组仍在合成时返回 true，禁止下载残缺或过期合成图。 */
export function isCanvasMediaCompositePending(node: Pick<CanvasNodeData, "metadata"> | null | undefined): boolean {
    return node?.metadata?.imageLayerGroup?.compositeStatus === "updating";
}

function normalizeImageFormat(raw: unknown): ImageDownloadFormat | undefined {
    if (typeof raw !== "string") return undefined;
    const value = raw.trim().toLowerCase();
    if (value === "jpg" || value === "jpeg" || value === "image/jpeg" || value === "image/jpg") return "jpeg";
    if (value === "webp" || value === "image/webp") return "webp";
    if (value === "png" || value === "image/png") return "png";
    return undefined;
}

/** 解析节点声明的目标图片输出格式（优先 imageOutputFormat，其次 imageParameters 中的 outputFormat/output_format）。 */
export function preferredImageDownloadFormat(node: Pick<CanvasNodeData, "type" | "metadata"> | null | undefined): ImageDownloadFormat | undefined {
    if (!node) return undefined;
    if (node.type !== CanvasNodeType.Image && node.type !== CanvasNodeType.Panorama) return undefined;
    const direct = normalizeImageFormat(node.metadata?.imageOutputFormat);
    if (direct) return direct;
    const rawParams = node.metadata?.imageParameters?.trim();
    if (!rawParams) return undefined;
    try {
        const parsed = JSON.parse(rawParams) as Record<string, unknown>;
        return normalizeImageFormat(parsed.outputFormat ?? parsed.output_format);
    } catch {
        return undefined;
    }
}

export function imageDownloadMimeType(format: ImageDownloadFormat): string {
    if (format === "jpeg") return "image/jpeg";
    if (format === "webp") return "image/webp";
    return "image/png";
}

export function imageDownloadExtension(format: ImageDownloadFormat): string {
    if (format === "jpeg") return "jpg";
    return format;
}

/**
 * 清理跨平台（Windows/macOS/Linux）文件名片段：
 * 去除控制字符与非法路径字符、剔除尾部点/空格、截断过长文本并规避 Windows 保留设备名。
 */
export function sanitizeDownloadSegment(raw: string | undefined, fallback: string): string {
    const cleaned = (raw || "")
        .replace(/[\u0000-\u001f\u007f]/g, "")
        .replace(/[<>:"/\\|?*]+/g, "_")
        .replace(/\s+/g, " ")
        .trim()
        .replace(/[. ]+$/g, "")
        .slice(0, MAX_SEGMENT_LENGTH)
        .trim();
    const candidate = cleaned || fallback;
    if (WINDOWS_RESERVED_NAMES.test(candidate)) {
        return `_${candidate}`;
    }
    return candidate;
}

function formatDownloadDate(date: Date): string {
    const year = date.getFullYear();
    const month = String(date.getMonth() + 1).padStart(2, "0");
    const day = String(date.getDate()).padStart(2, "0");
    return `${year}${month}${day}`;
}

/** 生成跨平台安全下载基础文件名（不含扩展名）：`画布名_节点名_YYYYMMDD`。 */
export function buildCanvasMediaDownloadBaseName(
    node: Pick<CanvasNodeData, "id" | "type" | "title" | "metadata">,
    projectTitle?: string,
    date: Date = new Date(),
): string {
    const rawNodeLabel = node.metadata?.originalFileName?.replace(/\.[^.]+$/, "") || node.title?.trim() || "";
    const nodeSegment = rawNodeLabel ? sanitizeDownloadSegment(rawNodeLabel, canvasMediaBaseName(node)) : "";
    const projectSegment = projectTitle?.trim() ? sanitizeDownloadSegment(projectTitle, "") : "";
    const dateStamp = formatDownloadDate(date);
    if (projectSegment && nodeSegment) {
        return `${projectSegment}_${nodeSegment}_${dateStamp}`;
    }
    if (nodeSegment) {
        return `${nodeSegment}_${dateStamp}`;
    }
    if (projectSegment) {
        return `${projectSegment}_${canvasMediaBaseName(node)}_${dateStamp}`;
    }
    return `${canvasMediaBaseName(node)}_${dateStamp}`;
}
