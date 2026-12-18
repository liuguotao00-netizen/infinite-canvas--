import { requestResponse } from "@/services/api/request";
const CHUNK_THRESHOLD = 8 * 1024 * 1024; // 8MiB

export type ChunkUploadedObject = {
    id: string;
    url: string;
    storageKey: string;
    bytes: number;
    mimeType: string;
    width?: number;
    height?: number;
    durationMs?: number;
};

export type UploadMediaMeta = {
    width?: number;
    height?: number;
    durationMs?: number;
    idempotencyKey?: string;
};

type ApiEnvelope<T> = { code?: number; msg?: string; data?: T };

export function shouldUseChunkUpload(size: number) {
    return size >= CHUNK_THRESHOLD;
}

export async function uploadBlobViaServer(
    blob: Blob,
    filename: string,
    token: string,
    options?: UploadMediaMeta,
): Promise<ChunkUploadedObject> {
    const headers: Record<string, string> = { Authorization: `Bearer ${token}` };
    if (options?.idempotencyKey) headers["X-Idempotency-Key"] = options.idempotencyKey;
    if (shouldUseChunkUpload(blob.size)) {
        return uploadBlobInChunks(blob, filename, blob.type || "application/octet-stream", token, options);
    }
    const formData = new FormData();
    formData.append("file", blob, filename);
    if (options?.width && options.width > 0) formData.append("width", String(Math.round(options.width)));
    if (options?.height && options.height > 0) formData.append("height", String(Math.round(options.height)));
    if (options?.durationMs && options.durationMs > 0) formData.append("durationMs", String(Math.round(options.durationMs)));
    const response = await requestResponse("/api/v1/files", { method: "POST", headers, body: formData });
    const payload = (await response.json().catch(() => null)) as ApiEnvelope<ChunkUploadedObject> | null;
    if (!response.ok || payload?.code !== 0 || !payload.data) {
        throw new Error(payload?.msg || "服务端上传失败");
    }
    return payload.data;
}

async function uploadBlobInChunks(blob: Blob, filename: string, contentType: string, token: string, options?: UploadMediaMeta) {
    const auth = { Authorization: `Bearer ${token}` };
    const createRes = await requestResponse("/api/v1/uploads", {
        method: "POST",
        headers: { ...auth, "Content-Type": "application/json" },
        body: JSON.stringify({
            size: blob.size,
            filename,
            contentType,
            width: options?.width || 0,
            height: options?.height || 0,
            durationMs: options?.durationMs || 0,
        }),
    });
    const createPayload = (await createRes.json().catch(() => null)) as ApiEnvelope<{
        uploadId: string;
        chunkSize: number;
        chunkCount: number;
    }> | null;
    if (!createRes.ok || createPayload?.code !== 0 || !createPayload.data) {
        throw new Error(createPayload?.msg || "创建分片上传失败");
    }
    const { uploadId, chunkSize, chunkCount } = createPayload.data;
    for (let index = 0; index < chunkCount; index += 1) {
        const start = index * chunkSize;
        const end = Math.min(blob.size, start + chunkSize);
        const chunk = blob.slice(start, end);
        const putRes = await requestResponse(`/api/v1/uploads/${encodeURIComponent(uploadId)}/chunks/${index}`, {
            method: "PUT",
            headers: { ...auth, "Content-Type": "application/octet-stream" },
            body: chunk,
        });
        const putPayload = (await putRes.json().catch(() => null)) as ApiEnvelope<unknown> | null;
        if (!putRes.ok || putPayload?.code !== 0) {
            throw new Error(putPayload?.msg || `分片 ${index + 1}/${chunkCount} 上传失败`);
        }
    }
    const completeHeaders: Record<string, string> = { ...auth };
    if (options?.idempotencyKey) completeHeaders["X-Idempotency-Key"] = options.idempotencyKey;
    const completeRes = await requestResponse(`/api/v1/uploads/${encodeURIComponent(uploadId)}/complete`, {
        method: "POST",
        headers: completeHeaders,
    });
    const completePayload = (await completeRes.json().catch(() => null)) as ApiEnvelope<ChunkUploadedObject> | null;
    if (!completeRes.ok || completePayload?.code !== 0 || !completePayload.data) {
        throw new Error(completePayload?.msg || "合并分片失败");
    }
    return completePayload.data;
}
