import { remoteErrorInfo } from "@/features/canvas/services/ports/canvas-remote";

/**
 * 画布/账号数据同步的重试与错误归约：
 * 统一退避档位、拒绝分类与前端文案，避免 session / hydrate / 保存流程各自复制规则。
 */
const RETRY_DELAYS_MS = [2_000, 4_000, 8_000, 16_000, 30_000] as const;

export function remoteUserDataRetryDelay(attempt: number) {
    const normalized = Number.isFinite(attempt) ? Math.max(0, Math.floor(attempt)) : 0;
    return RETRY_DELAYS_MS[Math.min(normalized, RETRY_DELAYS_MS.length - 1)];
}

/** 明确停止自动重试的阻断错误（修复次数耗尽、本地写盘失败等）；保留 journal/草稿，等待用户处理。 */
export class CanvasSyncBlockedError extends Error {
    readonly reason: string;
    constructor(message: string, reason = "blocked") {
        super(message);
        this.name = "CanvasSyncBlockedError";
        this.reason = reason;
    }
}

/** 服务端明确拒绝且确认该批未应用，可在对齐基线后按新 ID 重建的冲突。 */
const RECONCILE_REASONS = [
    "canvas_revision_conflict",
    "canvas_field_conflict",
    "canvas_object_missing",
    "canvas_edit_lease_conflict",
];

const MEDIA_RECONCILE_REASONS = ["canvas_media_assets_pending", "canvas_resources_missing"];

export function isCanvasMediaReconcileError(error: unknown) {
    const info = remoteErrorInfo(error);
    return Boolean(info && [400, 409].includes(info.status || 0) && MEDIA_RECONCILE_REASONS.includes(info.reason || ""));
}

/** 服务端明确要求重放/对齐本地编辑的冲突响应；同类请求不得走普通退避。 */
export function canReconcileCanvasRejection(error: unknown) {
    const info = remoteErrorInfo(error);
    return Boolean(info && [400, 409].includes(info.status || 0) && RECONCILE_REASONS.includes(info.reason || ""));
}

export function formatCanvasSyncError(error: unknown): string {
    if (error instanceof CanvasSyncBlockedError) return error.message;
    const info = remoteErrorInfo(error);
    if (info) {
        if (info.reason === "canvas_revision_conflict") return "画布已被其他写入更新，正在合并后重试";
        if (info.reason === "canvas_field_conflict") return "画布节点存在并发字段冲突，正在合并后重试";
        if (info.reason === "canvas_edit_lease_conflict") return "其他窗口正在写入，稍后自动重试";
        if (info.reason === "canvas_media_assets_pending") return "素材尚未同步完成，正在核对并重试";
        if (info.reason === "canvas_mutation_id_reused") return "同步请求身份不一致，正在核对云端结果后重新合并";
        if (info.reason === "asset_in_use") return "素材正在被画布使用，请先解除引用后再替换、归档或删除";
        if (info.status === 429) return info.message || "请求过于频繁，请稍后再试";
        if (info.status === 401) return "登录已失效，请重新登录后再同步";
        if (info.status === 403) return "当前没有云端写入权限";
        if (info.message) return info.message;
    }
    return error instanceof Error ? error.message : "画布同步失败";
}

export function isRetryableRemoteSyncError(error: unknown) {
    if (error instanceof CanvasSyncBlockedError) return false;
    const info = remoteErrorInfo(error);
    if (info) {
        return (
            info.status === 429 ||
            info.status === undefined ||
            info.status >= 500 ||
            info.reason === "canvas_edit_lease_conflict" ||
            info.reason === "canvas_revision_conflict" ||
            canReconcileCanvasRejection(error) ||
            isCanvasMediaReconcileError(error)
        );
    }
    if (error instanceof DOMException && error.name === "AbortError") return false;
    if (typeof error === "object" && error !== null && "name" in error && (error as { name?: string }).name === "CanvasMediaReferencePendingError") return false;
    return true;
}
