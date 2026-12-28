import { apiGet, ApiError, apiPost, queryErrorMessage } from "@/shared/api/client";
import type { CanvasProject } from "@/shared/types/canvas";

/** 整画布历史快照列表项（不含大字段 payloadJson）。 */
export type CanvasSnapshotSummary = {
    id: string;
    canvasId: string;
    revision: number;
    reason: string;
    title: string;
    nodeCount: number;
    storageBytes: number;
    createdAt: string;
};

/** 画布历史快照列表响应载荷。 */
export type CanvasHistoryList = {
    snapshots: CanvasSnapshotSummary[];
    currentRevision: number;
};

/** 同账号复制或公开分享克隆后返回的新画布轻量摘要。 */
type CanvasProjectCloneSummary = {
    id: string;
    title: string;
    revision: number;
    nodeCount: number;
    thumbnailUrl?: string;
    createdAt: string;
    updatedAt: string;
};

/** 回滚历史快照后的画布结果（对齐后端 CanvasOperationsResult）。 */
export type CanvasRestoreHistoryResult = {
    revision: number;
    mutationId?: string;
    replayed?: boolean;
    project?: CanvasProject;
};

/** 统一格式化画布历史/复制/克隆相关请求错误（取消请求返回空串）。 */
export function formatCanvasHistoryError(error: unknown, fallback: string): string {
    return queryErrorMessage(error, fallback);
}

/** 识别画布历史回滚的 409 版本/编辑租约冲突。 */
export function resolveCanvasHistoryConflict(error: unknown): { isConflict: boolean; isLeaseConflict: boolean; message: string } {
    if (error instanceof ApiError && error.status === 409) {
        return {
            isConflict: true,
            isLeaseConflict: error.reason === "canvas_edit_lease_conflict",
            message: error.message || "",
        };
    }
    if (
        typeof error === "object" &&
        error !== null &&
        "status" in error &&
        (error as { status?: unknown }).status === 409
    ) {
        const reason = "reason" in error ? (error as { reason?: unknown }).reason : undefined;
        const msg = "message" in error && typeof (error as { message?: unknown }).message === "string" ? (error as { message: string }).message : "";
        return {
            isConflict: true,
            isLeaseConflict: reason === "canvas_edit_lease_conflict",
            message: msg,
        };
    }
    return { isConflict: false, isLeaseConflict: false, message: "" };
}

/** 获取指定画布的服务端历史快照列表。 */
export function listCanvasHistory(canvasId: string, signal?: AbortSignal) {
    return apiGet<CanvasHistoryList>(`/api/v1/canvas-projects/${encodeURIComponent(canvasId)}/history`, undefined, signal);
}

/** 按 expectedRevision 乐观锁将画布恢复至指定历史快照。 */
export function restoreCanvasHistory(canvasId: string, snapshotId: string, expectedRevision: number) {
    return apiPost<CanvasRestoreHistoryResult>(
        `/api/v1/canvas-projects/${encodeURIComponent(canvasId)}/history/${encodeURIComponent(snapshotId)}/restore`,
        { expectedRevision },
    );
}

/** 在当前账号内复制整张画布项目。 */
export function duplicateCanvasProject(canvasId: string, title?: string) {
    return apiPost<CanvasProjectCloneSummary>(
        `/api/v1/canvas-projects/${encodeURIComponent(canvasId)}/duplicate`,
        title ? { title } : {},
    );
}

/** 将公开分享画布跨账号深克隆到当前登录用户空间。 */
export function cloneSharedCanvas(token: string) {
    return apiPost<CanvasProjectCloneSummary>(`/api/v1/canvas-shares/${encodeURIComponent(token)}/clone`, {});
}
