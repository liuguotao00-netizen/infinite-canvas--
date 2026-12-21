import { apiPost, parseUploadResponse, uploadWithProgress } from "@/shared/api/client";

const CHUNK_THRESHOLD = 8 * 1024 * 1024; // 8MiB

type ChunkUploadedObject = {
    id: string;
    url: string;
    storageKey: string;
    bytes: number;
    mimeType: string;
    width?: number;
    height?: number;
    durationMs?: number;
};

type UploadMediaMeta = {
    width?: number;
    height?: number;
    durationMs?: number;
    idempotencyKey?: string;
    /** 上传进度回调，值域 0..1；分片上传按已完成分片推进，合并阶段置 1。 */
    onProgress?: (progress: number) => void;
    signal?: AbortSignal;
};

function shouldUseChunkUpload(size: number) {
    return size >= CHUNK_THRESHOLD;
}

/**
 * 服务端媒体上传统一入口：
 * - 普通文件（multipart）、分片（原始二进制）、合并均经 `uploadWithProgress` 发送，
 *   统一复用 Cookie 会话、真实进度、401 刷新、网络重试与 AbortSignal；
 * - 响应解析统一使用 `parseUploadResponse`，不再手写 envelope 校验；
 * - 浏览器端完全依赖 HttpOnly Cookie 认证，不再接收 token 占位参数。
 */
export async function uploadBlobViaServer(
    blob: Blob,
    filename: string,
    options?: UploadMediaMeta,
): Promise<ChunkUploadedObject> {
    options?.onProgress?.(0);
    if (shouldUseChunkUpload(blob.size)) {
        return uploadBlobInChunks(blob, filename, blob.type || "application/octet-stream", options);
    }
    const formData = new FormData();
    formData.append("file", blob, filename);
    if (options?.width && options.width > 0) formData.append("width", String(Math.round(options.width)));
    if (options?.height && options.height > 0) formData.append("height", String(Math.round(options.height)));
    if (options?.durationMs && options.durationMs > 0) formData.append("durationMs", String(Math.round(options.durationMs)));
    const headers: Record<string, string> = {};
    if (options?.idempotencyKey) headers["X-Idempotency-Key"] = options.idempotencyKey;
    const response = await uploadWithProgress("/api/v1/files", formData, {
        headers,
        onProgress: options?.onProgress,
        signal: options?.signal,
    });
    const uploaded = await parseUploadResponse<ChunkUploadedObject>(response, "服务端上传失败");
    options?.onProgress?.(1);
    return uploaded;
}

async function uploadBlobInChunks(
    blob: Blob,
    filename: string,
    contentType: string,
    options?: UploadMediaMeta,
) {
    // 创建会话沿用后端 JSON 契约（统一 apiPost 解析信封）。
    const created = await apiPost<{ uploadId: string; chunkSize: number; chunkCount: number }>(
        "/api/v1/uploads",
        {
            size: blob.size,
            filename,
            contentType,
            width: options?.width || 0,
            height: options?.height || 0,
            durationMs: options?.durationMs || 0,
        },
        options?.signal,
    );
    const { uploadId, chunkSize, chunkCount } = created;
    for (let index = 0; index < chunkCount; index += 1) {
        const start = index * chunkSize;
        const end = Math.min(blob.size, start + chunkSize);
        const chunk = blob.slice(start, end);
        // 后端 PUT /uploads/:id/chunks/:index 直接读取原始请求体，因此发送 application/octet-stream。
        const putResponse = await uploadWithProgress(`/api/v1/uploads/${encodeURIComponent(uploadId)}/chunks/${index}`, chunk, {
            method: "PUT",
            contentType: "application/octet-stream",
            signal: options?.signal,
        });
        await parseUploadResponse<unknown>(putResponse, `分片 ${index + 1}/${chunkCount} 上传失败`);
        // 分片阶段占 0.9，剩余 0.1 留给服务端合并与落盘，避免过早显示“正在保存”。
        options?.onProgress?.(((index + 1) / chunkCount) * 0.9);
    }
    const completeHeaders: Record<string, string> = {};
    if (options?.idempotencyKey) completeHeaders["X-Idempotency-Key"] = options.idempotencyKey;
    const completeResponse = await uploadWithProgress(`/api/v1/uploads/${encodeURIComponent(uploadId)}/complete`, null, {
        headers: completeHeaders,
        signal: options?.signal,
    });
    const completed = await parseUploadResponse<ChunkUploadedObject>(completeResponse, "合并分片失败");
    options?.onProgress?.(1);
    return completed;
}
