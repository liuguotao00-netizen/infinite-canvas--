import type { StateStorage } from "zustand/middleware";

import { scopedIndexedDbStorage } from "@/shared/lib/indexed-db-storage";
import { getActiveUserScope } from "@/shared/lib/user-scope";
import type { CanvasProject } from "@/shared/types/canvas";
import { CANVAS_RECOVERY_BACKUP_EVENT } from "@/shared/lib/storage-events";
import type { CanvasRecoveryBackup, CanvasRecoveryReason, CanvasRecoveryRecord, CanvasRecoverySummary } from "@/features/canvas/services/sync/hydrate";

/**
 * 恢复副本持久化适配层：
 * - 恢复记录与可发现索引按账号 scope 落独立 IndexedDB 键；
 * - 真实 IndexedDB 路径通过单事务 setItems 原子写入恢复键与索引；
 * - 不支持事务的存储先写恢复键（可枚举），索引写失败不吞错，列表可通过枚举恢复键发现并支持重试修复索引。
 */
type RecoveryStorage = StateStorage & {
    keys?: () => Promise<string[]>;
    setItems?: (entries: Array<[string, string]>) => Promise<void>;
};

const CANVAS_RECOVERY_KEY_PREFIX = "mfncanvas:canvas-unverified-recovery:";
const CANVAS_RECOVERY_INDEX_KEY = "mfncanvas:canvas-recovery-index";

export function canvasRecoveryStorageKey(id: string) {
    return `${CANVAS_RECOVERY_KEY_PREFIX}${id}`;
}

function parseRecoveryRecords(raw: string | null): CanvasRecoveryRecord[] {
    if (!raw) return [];
    const parsed: unknown = JSON.parse(raw);
    if (!Array.isArray(parsed)) throw new Error("画布恢复副本格式无效");
    return parsed.filter((item): item is CanvasRecoveryRecord => Boolean(item && typeof item === "object" && (item as { project?: { id?: unknown } }).project?.id));
}

function parseRecoveryIndex(raw: string | null): CanvasRecoverySummary[] {
    if (!raw) return [];
    try {
        const parsed: unknown = JSON.parse(raw);
        if (!Array.isArray(parsed)) return [];
        return parsed.filter((item): item is CanvasRecoverySummary =>
            Boolean(item && typeof item === "object" && typeof (item as { projectId?: unknown }).projectId === "string"),
        );
    } catch {
        return [];
    }
}

function notifyRecoveryBackupSaved(projectId: string) {
    if (typeof window !== "undefined" && typeof window.dispatchEvent === "function") {
        window.dispatchEvent(new CustomEvent(CANVAS_RECOVERY_BACKUP_EVENT, { detail: { projectId } }));
    }
}

/**
 * 写入可找回的画布恢复副本：
 * 先写独立恢复键，再更新可发现索引；任一写入失败直接抛出，调用方禁止继续清理原稿或日志。
 * 事务存储原子提交；非事务存储先落恢复键，索引失败后恢复记录仍可经 keys() 枚举发现，重试可补齐索引。
 */
export async function storeUnverifiedCanvasRecovery(
    storage: RecoveryStorage,
    id: string,
    project: CanvasProject,
    cloudRevision: number | undefined,
    reason?: CanvasRecoveryReason,
): Promise<string> {
    const key = canvasRecoveryStorageKey(id);
    const [raw, indexRaw] = await Promise.all([storage.getItem(key), storage.getItem(CANVAS_RECOVERY_INDEX_KEY)]);
    const previous = parseRecoveryRecords(raw);
    const savedAt = new Date().toISOString();
    const record: CanvasRecoveryRecord = {
        project,
        savedAt,
        ...(cloudRevision !== undefined ? { cloudRevision } : {}),
        ...(reason ? { reason } : {}),
    };
    const recordsValue = JSON.stringify([...previous.slice(-2), record]);

    const summary: CanvasRecoverySummary = {
        projectId: id,
        title: project.title || "未命名画布",
        savedAt,
        nodeCount: project.nodes?.length ?? 0,
        ...(cloudRevision !== undefined ? { cloudRevision } : {}),
        ...(reason ? { reason } : {}),
    };
    const index = [summary, ...parseRecoveryIndex(indexRaw).filter((item) => item.projectId !== id)];
    const indexValue = JSON.stringify(index);

    if (typeof storage.setItems === "function") {
        await storage.setItems([
            [key, recordsValue],
            [CANVAS_RECOVERY_INDEX_KEY, indexValue],
        ]);
        notifyRecoveryBackupSaved(id);
        return savedAt;
    }

    if (typeof storage.keys === "function") {
        // 可枚举存储：先写恢复键，索引写失败时恢复记录仍可通过枚举恢复键发现。
        await storage.setItem(key, recordsValue);
        try {
            await storage.setItem(CANVAS_RECOVERY_INDEX_KEY, indexValue);
        } catch (error) {
            notifyRecoveryBackupSaved(id);
            throw error;
        }
        notifyRecoveryBackupSaved(id);
        return savedAt;
    }

    // 无法枚举的存储：先写索引再写恢复键，避免出现恢复记录已写入但列表遍寻不到的孤儿条目。
    await storage.setItem(CANVAS_RECOVERY_INDEX_KEY, indexValue);
    try {
        await storage.setItem(key, recordsValue);
    } catch (error) {
        try {
            if (indexRaw === null) await storage.removeItem(CANVAS_RECOVERY_INDEX_KEY);
            else await storage.setItem(CANVAS_RECOVERY_INDEX_KEY, indexRaw);
        } catch {
            // 索引回滚失败也无恢复记录，原稿仍在且可重试。
        }
        throw error;
    }
    notifyRecoveryBackupSaved(id);
    return savedAt;
}

/** 读取单个画布项目的最新已持久化恢复副本；损坏记录返回 null 不抛出，供远删重启收尾核对内容一致性。 */
export async function loadLatestCanvasRecoveryRecord(storage: RecoveryStorage, projectId: string): Promise<CanvasRecoveryRecord | null> {
    try {
        const records = parseRecoveryRecords(await storage.getItem(canvasRecoveryStorageKey(projectId)));
        return records[records.length - 1] ?? null;
    } catch {
        return null;
    }
}

/** 列出当前账号 scope 下可见的恢复副本（含最新完整项目，供导出/另存）；单条损坏不中断其余条目读取。 */
export async function listCanvasRecoveryBackups(storage: RecoveryStorage): Promise<CanvasRecoveryBackup[]> {
    const index = parseRecoveryIndex(await storage.getItem(CANVAS_RECOVERY_INDEX_KEY));
    const projectIds = new Set(index.map((item) => item.projectId));
    if (typeof storage.keys === "function") {
        try {
            for (const key of await storage.keys()) {
                if (key.startsWith(CANVAS_RECOVERY_KEY_PREFIX)) projectIds.add(key.slice(CANVAS_RECOVERY_KEY_PREFIX.length));
            }
        } catch {
            // 枚举失败时仍以索引中已记录的恢复副本为准。
        }
    }
    const backups: CanvasRecoveryBackup[] = [];
    for (const projectId of projectIds) {
        let records: CanvasRecoveryRecord[];
        try {
            records = parseRecoveryRecords(await storage.getItem(canvasRecoveryStorageKey(projectId)));
        } catch {
            // 单条恢复副本 JSON 损坏时跳过该条，保证其余恢复副本仍可正常列出与导出。
            continue;
        }
        const latest = records[records.length - 1];
        if (!latest?.project?.id) continue;
        backups.push({
            projectId,
            title: latest.project.title || "未命名画布",
            savedAt: latest.savedAt,
            nodeCount: latest.project.nodes?.length ?? 0,
            ...(latest.cloudRevision !== undefined ? { cloudRevision: latest.cloudRevision } : {}),
            ...(latest.reason ? { reason: latest.reason } : {}),
            project: latest.project,
        });
    }
    return backups.sort((left, right) => Date.parse(right.savedAt || "") - Date.parse(left.savedAt || ""));
}

/** 远端删除与本地编辑相遇：先保留可找回的草稿副本，再按策略不复活远端已删除节点。 */
export async function preserveDeletedDraftRecovery(
    projectId: string,
    base: CanvasProject | undefined,
    remote: CanvasProject,
    local: CanvasProject,
    cloudRevision: number | undefined,
) {
    if (!base) return;
    const remoteIds = new Set(remote.nodes.map((node) => node.id));
    const baseById = new Map(base.nodes.map((node) => [node.id, node]));
    const localDropped = local.nodes.some((node) => {
        const baseNode = baseById.get(node.id);
        return Boolean(baseNode) && !remoteIds.has(node.id) && JSON.stringify(baseNode) !== JSON.stringify(node);
    });
    if (!localDropped) return;
    await storeUnverifiedCanvasRecovery(scopedIndexedDbStorage(getActiveUserScope()), projectId, local, cloudRevision, "deleted_node_draft");
}
