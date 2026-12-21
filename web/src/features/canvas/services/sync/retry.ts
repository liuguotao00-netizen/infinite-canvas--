import { ApiError } from "@/shared/api/client";

/**
 * 画布/账号数据同步的重试与错误归约：
 * 统一退避档位与前端文案，避免 session / hydrate / 保存流程各自复制一份规则。
 */
const RETRY_DELAYS_MS = [2_000, 4_000, 8_000, 16_000, 30_000] as const;

export function remoteUserDataRetryDelay(attempt: number) {
    const normalized = Number.isFinite(attempt) ? Math.max(0, Math.floor(attempt)) : 0;
    return RETRY_DELAYS_MS[Math.min(normalized, RETRY_DELAYS_MS.length - 1)];
}

const RECONCILE_REASONS = [
    "canvas_revision_conflict",
    "canvas_field_conflict",
    "canvas_object_missing",
    "canvas_edit_lease_conflict",
    "canvas_mutation_id_reused",
    "canvas_media_assets_pending",
    "canvas_resources_missing",
];

/** 服务端明确要求重放/对齐本地编辑的冲突响应；这类错误不应直接走普通退避。 */
export function canReconcileCanvasRejection(error: unknown) {
    return (
        error instanceof ApiError &&
        [400, 409].includes(error.status || 0) &&
        RECONCILE_REASONS.includes(error.reason || "")
    );
}

export function formatCanvasSyncError(error: unknown): string {
    if (error instanceof ApiError) {
        if (error.reason === "canvas_revision_conflict") return "画布正在更新，将自动重放保存";
        if (error.reason === "canvas_edit_lease_conflict") return "其他窗口正在写入，稍后自动重试";
        if (error.status === 429) return error.message || "请求过于频繁，请稍后再试";
        if (error.status === 401) return "登录已失效，请重新登录后再同步";
        if (error.status === 403) return "当前没有云端写入权限";
        return error.message;
    }
    return error instanceof Error ? error.message : "画布同步失败";
}

export function isRetryableRemoteSyncError(error: unknown) {
    if (error instanceof ApiError) {
        return (
            error.status === 429 ||
            error.status === undefined ||
            error.status >= 500 ||
            error.reason === "canvas_edit_lease_conflict" ||
            error.reason === "canvas_revision_conflict" ||
            canReconcileCanvasRejection(error)
        );
    }
    if (error instanceof DOMException && error.name === "AbortError") return false;
    return true;
}
