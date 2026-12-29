import { resourceStorageLocation, resourceStorageTitle } from "@/shared/lib/resource-storage-status";
import { CanvasNodeType, type CanvasNodeData, type Position } from "@/shared/types/canvas";
import { releaseMediaElementDecoder } from "@/shared/lib/media-decoder";

const VIDEO_NODE_MAX_WIDTH = 420;
const VIDEO_NODE_MAX_HEIGHT = 420;
const AUDIO_NODE_SIZE = { width: 340, height: 160 };

function fitNodeSize(width: number, height: number, maxWidth = 640, maxHeight = 640) {
    const w = Math.max(1, width);
    const h = Math.max(1, height);
    const scale = Math.min(1, maxWidth / w, maxHeight / h);
    return { width: w * scale, height: h * scale };
}



export function uploadVeilOpacity(percent = 0) {
    return 1 - (Math.min(100, Math.max(0, percent)) / 100) * 0.9;
}

const UPLOAD_PREVIEW_SAVING_CLARITY = 0.88;

export function uploadPreviewClarity(percent?: number) {
    const progress = Math.min(100, Math.max(0, percent ?? 0)) / 100;
    return Math.round(UPLOAD_PREVIEW_SAVING_CLARITY * progress * progress * 1000) / 1000;
}

export async function createFileUploadPlaceholder(id: string, file: File, position: Position) {
    if (file.type.startsWith("image/")) return createImageUploadPlaceholder(id, file, position, await readUploadImageSize(file));
    if (file.type.startsWith("video/")) {
        const [width, height] = await readUploadVideoSize(file);
        const size = fitNodeSize(width, height, VIDEO_NODE_MAX_WIDTH, VIDEO_NODE_MAX_HEIGHT);
        return {
            ...size,
            id,
            type: CanvasNodeType.Video,
            title: file.name,
            position: { x: position.x - size.width / 2, y: position.y - size.height / 2 },
            metadata: { fileUpload: "uploading" as const, originalFileName: file.name, bytes: file.size, mimeType: file.type, naturalWidth: width, naturalHeight: height },
        } satisfies CanvasNodeData;
    }
    const size = AUDIO_NODE_SIZE;
    return {
        id,
        type: CanvasNodeType.Audio,
        title: file.name,
        position: { x: position.x - size.width / 2, y: position.y - size.height / 2 },
        width: size.width,
        height: size.height,
        metadata: { fileUpload: "uploading" as const, originalFileName: file.name, bytes: file.size, mimeType: file.type },
    } satisfies CanvasNodeData;
}

async function readUploadVideoSize(file: File): Promise<[number, number]> {
    const url = URL.createObjectURL(file);
    const video = document.createElement("video");
    try {
        return await new Promise((resolve, reject) => {
            const timer = window.setTimeout(() => reject(new Error("视频尺寸读取超时，请确认文件可播放")), 15000);
            video.onloadedmetadata = () => {
                window.clearTimeout(timer);
                if (video.videoWidth && video.videoHeight) resolve([video.videoWidth, video.videoHeight]);
                else reject(new Error("无法读取视频尺寸"));
            };
            video.onerror = () => {
                window.clearTimeout(timer);
                reject(new Error("无法读取视频，请确认格式受浏览器支持"));
            };
            video.preload = "metadata";
            video.src = url;
        });
    } finally {
        video.onloadedmetadata = null;
        video.onerror = null;
        releaseMediaElementDecoder(video);
        URL.revokeObjectURL(url);
    }
}

async function readUploadImageSize(file: File): Promise<{ width: number; height: number }> {
    const url = URL.createObjectURL(file);
    const image = new Image();
    try {
        image.src = url;
        await image.decode();
        if (!image.naturalWidth || !image.naturalHeight) throw new Error("无法读取图片尺寸，请重新选择图片");
        return { width: image.naturalWidth, height: image.naturalHeight };
    } finally {
        URL.revokeObjectURL(url);
    }
}

export function createImageUploadPlaceholder(id: string, file: Pick<File, "name" | "size" | "type">, position: Position, naturalSize: { width: number; height: number }): CanvasNodeData {
    const size = fitNodeSize(naturalSize.width, naturalSize.height);
    return {
        id,
        type: CanvasNodeType.Image,
        title: file.name,
        position: { x: position.x - size.width / 2, y: position.y - size.height / 2 },
        ...size,
        metadata: { fileUpload: "uploading", originalFileName: file.name, naturalWidth: naturalSize.width, naturalHeight: naturalSize.height, bytes: file.size, mimeType: file.type },
    };
}

export function interruptFileUpload(node: CanvasNodeData): CanvasNodeData {
    if (node.metadata?.fileUpload !== "uploading") return node;
    return { ...node, metadata: { ...node.metadata, fileUpload: "error", errorDetails: "上传已中断，请重新选择文件上传" } };
}

export function canvasMetadataHasBlobUrl(metadata?: CanvasNodeData["metadata"]) {
    return Boolean(metadata?.content?.startsWith("blob:"));
}

/** 节点上传进度/状态标签（进度来自纯内存瞬态存储，绝不回读持久文档 metadata）。 */
export function formatFileUploadStatusLabel(node: CanvasNodeData, uploadProgress?: number): string | null {
    const upload = node.metadata?.fileUpload;
    if (!upload) return null;
    if (upload === "error") return "上传失败";
    if (uploadProgress === 100) return "处理中";
    if (uploadProgress !== undefined) return `${uploadProgress}%`;
    return "准备中";
}

type CanvasMediaUploadStatus = {
    text: string;
    title: string;
    dotColor: string;
    onDarkTextColor: string;
    pulse: boolean;
    tone: "uploading" | "error" | "oss" | "local" | "none";
};

/** 媒体节点（图片/视频/全景图/音频）唯一的上传与云端存储状态解析规则。 */
export function resolveMediaUploadStatus(node: CanvasNodeData, uploadStatusLabel?: string | null): CanvasMediaUploadStatus {
    const storageKey = node.metadata?.storageKey;
    if (uploadStatusLabel) {
        if (node.metadata?.fileUpload === "error") {
            return {
                text: "上传失败",
                title: node.metadata?.errorDetails || "上传失败",
                dotColor: "#f87171",
                onDarkTextColor: "#fecaca",
                pulse: false,
                tone: "error",
            };
        }
        const text = uploadStatusLabel === "准备中" || uploadStatusLabel === "处理中" ? uploadStatusLabel : `上传中 ${uploadStatusLabel}`;
        return {
            text,
            title: text,
            dotColor: "#60a5fa",
            onDarkTextColor: "rgba(255, 255, 255, 0.92)",
            pulse: true,
            tone: "uploading",
        };
    }

    const storageLocation = resourceStorageLocation(storageKey);
    const title = resourceStorageTitle(storageKey);
    if (storageLocation === "oss") {
        return { text: "已上传", title, dotColor: "#4ade80", onDarkTextColor: "rgba(255, 255, 255, 0.92)", pulse: false, tone: "oss" };
    }
    if (storageLocation === "local") {
        return { text: "仅本机", title, dotColor: "#fbbf24", onDarkTextColor: "rgba(255, 255, 255, 0.92)", pulse: false, tone: "local" };
    }
    return { text: "未上传", title, dotColor: "rgba(255, 255, 255, 0.55)", onDarkTextColor: "rgba(255, 255, 255, 0.85)", pulse: false, tone: "none" };
}
