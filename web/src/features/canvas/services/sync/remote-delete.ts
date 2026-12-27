import type { StateStorage } from "zustand/middleware";
import type { CanvasRemotePort } from "@/features/canvas/services/ports/canvas-remote";

/** 已确认远端删除的清理意图：先于本地/journals 清理落盘，重启后据此继续收尾并阻止旧 ID 复活。 */
export const CONFIRMED_REMOTE_DELETIONS_KEY = "mfncanvas:canvas-remote-deletions";

export type ConfirmedRemoteCanvasDeletion = {
    projectId: string;
    confirmedAt: string;
    recoverySavedAt: string;
    cloudRevision?: number;
};

type RemoteCanvasExistence = "deleted" | "exists" | "unverified";

function parseConfirmedRemoteDeletions(raw: string | null): ConfirmedRemoteCanvasDeletion[] {
    if (!raw) return [];
    try {
        const parsed: unknown = JSON.parse(raw);
        if (!Array.isArray(parsed)) return [];
        return parsed.filter((item): item is ConfirmedRemoteCanvasDeletion =>
            Boolean(item && typeof item === "object" && typeof (item as { projectId?: unknown }).projectId === "string"),
        );
    } catch {
        // 删除意图记录不可读时保留本地数据，等待下一次核实，绝不误删。
        return [];
    }
}

export async function loadConfirmedRemoteCanvasDeletions(storage: StateStorage): Promise<ConfirmedRemoteCanvasDeletion[]> {
    return parseConfirmedRemoteDeletions(await storage.getItem(CONFIRMED_REMOTE_DELETIONS_KEY));
}

/**
 * 核实云端画布是否已删除：
 * 只接受 sync-status 明确返回 `exists === false` 的删除事实；单次 404、列表缺项、无权限与网络异常均不足为证。
 */
export async function verifyRemoteCanvasExistence(remote: CanvasRemotePort, projectId: string): Promise<RemoteCanvasExistence> {
    if (typeof remote.getCanvasSyncStatus !== "function") return "unverified";
    try {
        const status = await remote.getCanvasSyncStatus(projectId);
        if (status?.exists === false) return "deleted";
        if (status?.exists === true) return "exists";
        return "unverified";
    } catch {
        return "unverified";
    }
}

/**
 * 写入已确认远删的持久清理意图（调用方必须已先可靠写入并校验恢复副本）。
 * 清理意图与恢复副本分开落盘，便于调用方在两者之间复核最新本地内容是否继续变化。
 */
export async function persistConfirmedRemoteCanvasDeletion(
    storage: StateStorage,
    projectId: string,
    cloudRevision?: number,
    recoverySavedAt?: string,
): Promise<ConfirmedRemoteCanvasDeletion> {
    const existing = await loadConfirmedRemoteCanvasDeletions(storage);
    const now = new Date().toISOString();
    const marker: ConfirmedRemoteCanvasDeletion = {
        projectId,
        confirmedAt: now,
        recoverySavedAt: recoverySavedAt || now,
        ...(cloudRevision !== undefined ? { cloudRevision } : {}),
    };
    const next = [...existing.filter((item) => item.projectId !== projectId), marker];
    await storage.setItem(CONFIRMED_REMOTE_DELETIONS_KEY, JSON.stringify(next));
    return marker;
}

/** 备份后又检测到本地继续编辑时撤销尚未授权的清理意图，避免旧备份在重启收尾时清理新内容。 */
export async function removeConfirmedRemoteCanvasDeletion(storage: StateStorage, projectId: string): Promise<void> {
    const existing = await loadConfirmedRemoteCanvasDeletions(storage);
    const next = existing.filter((item) => item.projectId !== projectId);
    if (next.length === existing.length) return;
    await storage.setItem(CONFIRMED_REMOTE_DELETIONS_KEY, JSON.stringify(next));
}
