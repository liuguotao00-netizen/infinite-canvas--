import type { CanvasOperationsRequest, CanvasOperationsResult } from "@/shared/api/user-data";
import { validateCanvasMutationRequest } from "@/features/canvas/lib/canvas-operations";
import type { CanvasMutationBatchState } from "@/features/canvas/services/canvas-mutation-batches";
import type { CanvasProject } from "@/shared/types/canvas";
import type { StateStorage } from "zustand/middleware";

/**
 * 画布待同步 mutation 与确认基线的按 projectId 分键持久化工具：
 * - journal 索引键 `CANVAS_MUTATION_JOURNAL_KEY` 只存轻量 `{ version: 3, ids: string[] }`，
 *   每画布日志独立存于 `journal:<projectId>`；
 * - baseline 索引键 `CANVAS_CONFIRMED_BASELINES_KEY` 只存轻量 `{ version: 2, ids: string[] }`，
 *   每画布基线独立存于 `baseline:<projectId>`；
 * - 写入时仅序列化变更的 projectId（通过单事务 setItems 原子落盘脏分键 + 轻量索引键），
 *   彻底消灭全账号所有画布在每次保存时整包 JSON.stringify。
 */
export type PendingCanvasMutation = CanvasMutationBatchState & {
    sealed?: boolean;
    projectId: string;
    baseline?: CanvasProject;
    prepared: CanvasProject;
    localPrepared: CanvasProject;
    rebaseSource?: CanvasProject;
    editVersions?: Record<string, number>;
    editSession?: string;
    /** 逻辑变更已自动执行媒体修复重绑的次数；重启与换 ID 不重置，最多 1 次。 */
    repairCount?: number;
    /** 普通版本冲突自动拉取合并的次数；有界重试，耗尽后保留 journal 与恢复副本阻断。 */
    reconcileCount?: number;
    createdAt: string;
};

export type ShardedSyncStorage = StateStorage & {
    setItems?: (entries: Array<[string, string]>) => Promise<void>;
};

export const CANVAS_MUTATION_JOURNAL_KEY = "mfncanvas:canvas-mutation-journal";
export const CANVAS_CONFIRMED_BASELINES_KEY = "mfncanvas:canvas-confirmed-baselines";

export function canvasJournalProjectKey(projectId: string) {
    return `${CANVAS_MUTATION_JOURNAL_KEY}:journal:${projectId}`;
}

export function canvasBaselineProjectKey(projectId: string) {
    return `${CANVAS_CONFIRMED_BASELINES_KEY}:baseline:${projectId}`;
}

export function createCanvasMutationId() {
    if (typeof crypto !== "undefined" && typeof crypto.randomUUID === "function") return crypto.randomUUID();
    return `mut_${Date.now().toString(36)}_${Math.random().toString(36).slice(2, 10)}`;
}

function validatePendingCanvasMutationEntry(entry: PendingCanvasMutation) {
    if (
        !entry?.projectId ||
        !entry.request?.mutationId ||
        entry.localPrepared?.id !== entry.projectId ||
        entry.prepared?.id !== entry.projectId ||
        (entry.baseline && entry.baseline.id !== entry.projectId)
    ) {
        throw new Error("画布待同步请求格式无效，已保留原记录");
    }
    if (entry.repairCount !== undefined && (!Number.isSafeInteger(entry.repairCount) || entry.repairCount < 0)) {
        throw new Error("画布待同步请求格式无效，已保留原记录");
    }
    if (entry.reconcileCount !== undefined && (!Number.isSafeInteger(entry.reconcileCount) || entry.reconcileCount < 0)) {
        throw new Error("画布待同步请求格式无效，已保留原记录");
    }
    validateCanvasMutationRequest(entry.request);
    if (entry.remainingOperations?.length) {
        validateCanvasMutationRequest({ ...entry.request, operations: [...entry.request.operations, ...entry.remainingOperations] });
    }
}

/** 严格校验 journal；支持纯内存数组序列化与分键索引格式。 */
export function parsePendingCanvasMutationJournal(raw: string | null): { entries: PendingCanvasMutation[]; repaired: boolean } {
    if (!raw) return { entries: [], repaired: false };
    const parsed = JSON.parse(raw) as { version?: number; entries?: PendingCanvasMutation[] };
    if (parsed?.version !== 2 || !Array.isArray(parsed.entries)) throw new Error("画布待同步请求格式无效，已保留原记录");
    const seen = new Set<string>();
    for (const entry of parsed.entries) {
        if (!entry?.projectId || seen.has(entry.projectId)) throw new Error("画布待同步请求格式无效，已保留原记录");
        validatePendingCanvasMutationEntry(entry);
        seen.add(entry.projectId);
    }
    return { entries: parsed.entries, repaired: false };
}

export function serializePendingCanvasMutations(map: Iterable<PendingCanvasMutation>) {
    return JSON.stringify({ version: 2, entries: [...map] });
}

/** 按 projectId 分键读取待同步 journal（索引键 + journal:<id>）。 */
export async function readPendingCanvasMutationJournal(
    storage: ShardedSyncStorage,
): Promise<{ entries: PendingCanvasMutation[]; repaired: boolean; sharded: boolean }> {
    const rawIndex = await storage.getItem(CANVAS_MUTATION_JOURNAL_KEY);
    if (!rawIndex) return { entries: [], repaired: false, sharded: true };
    const parsed = JSON.parse(rawIndex) as { version?: number; ids?: unknown; entries?: PendingCanvasMutation[] };
    if (parsed?.version === 3 && Array.isArray(parsed.ids)) {
        const ids = parsed.ids.filter((id): id is string => typeof id === "string" && id.trim().length > 0);
        if (ids.length !== parsed.ids.length) throw new Error("画布待同步请求格式无效，已保留原记录");
        const uniqueIds = [...new Set(ids)];
        const raws = await Promise.all(uniqueIds.map((id) => storage.getItem(canvasJournalProjectKey(id))));
        const entries: PendingCanvasMutation[] = [];
        for (let index = 0; index < uniqueIds.length; index += 1) {
            const itemRaw = raws[index];
            if (!itemRaw) throw new Error("画布待同步请求格式无效，已保留原记录");
            const entry = JSON.parse(itemRaw) as PendingCanvasMutation;
            if (entry.projectId !== uniqueIds[index]) throw new Error("画布待同步请求格式无效，已保留原记录");
            validatePendingCanvasMutationEntry(entry);
            entries.push(entry);
        }
        return { entries, repaired: false, sharded: true };
    }
    const inline = parsePendingCanvasMutationJournal(rawIndex);
    return { ...inline, sharded: false };
}

/** 按 projectId 增量写入待同步 journal：只序列化变更的 projectId，删去已移除分键。 */
export async function writePendingCanvasMutationJournal(
    storage: ShardedSyncStorage,
    entries: ReadonlyMap<string, PendingCanvasMutation>,
    options: {
        previousIds?: ReadonlySet<string>;
        dirtyIds?: ReadonlySet<string>;
    } = {},
): Promise<Set<string>> {
    const ids = [...entries.keys()];
    const indexPayload = JSON.stringify({ version: 3, ids });
    const toWriteIds = options.dirtyIds ? ids.filter((id) => options.dirtyIds!.has(id)) : ids;
    const writes: Array<[string, string]> = [];
    for (const id of toWriteIds) {
        const entry = entries.get(id);
        if (entry) writes.push([canvasJournalProjectKey(id), JSON.stringify(entry)]);
    }
    const removedIds = options.previousIds ? [...options.previousIds].filter((id) => !entries.has(id)) : [];
    // 分键先写入，索引键作为最终提交点（同时保持对 CANVAS_MUTATION_JOURNAL_KEY 写门控的可观测性）。
    if (writes.length) {
        if (typeof storage.setItems === "function") {
            await storage.setItems(writes);
        } else {
            for (const [key, value] of writes) await storage.setItem(key, value);
        }
    }
    await storage.setItem(CANVAS_MUTATION_JOURNAL_KEY, indexPayload);
    for (const id of removedIds) {
        await storage.removeItem(canvasJournalProjectKey(id));
    }
    return new Set(ids);
}

/** 损坏 journal 硬切重建为空分键索引，不保留冗余历史备份链。 */
export async function resetCorruptCanvasMutationJournal(storage: ShardedSyncStorage) {
    await storage.setItem(CANVAS_MUTATION_JOURNAL_KEY, JSON.stringify({ version: 3, ids: [] }));
}

/** 按 projectId 分键读取已确认画布基线（索引键 + baseline:<id>），同时返回是否已分键落盘。 */
export async function readConfirmedCanvasBaselinesWithFormat(
    storage: ShardedSyncStorage,
): Promise<{ projects: CanvasProject[]; sharded: boolean }> {
    const raw = await storage.getItem(CANVAS_CONFIRMED_BASELINES_KEY);
    if (!raw) return { projects: [], sharded: true };
    const parsed = JSON.parse(raw) as unknown;
    if (Array.isArray(parsed)) {
        return {
            projects: parsed.filter((item): item is CanvasProject =>
                Boolean(item && typeof item === "object" && typeof (item as { id?: unknown }).id === "string"),
            ),
            sharded: false,
        };
    }
    if (!parsed || typeof parsed !== "object") return { projects: [], sharded: true };
    const index = parsed as { version?: number; ids?: unknown };
    if (index.version !== 2 || !Array.isArray(index.ids)) return { projects: [], sharded: true };
    const ids = [...new Set(index.ids.filter((id): id is string => typeof id === "string" && id.trim().length > 0))];
    const raws = await Promise.all(ids.map((id) => storage.getItem(canvasBaselineProjectKey(id))));
    const projects: CanvasProject[] = [];
    for (let i = 0; i < ids.length; i += 1) {
        const itemRaw = raws[i];
        if (!itemRaw) continue;
        try {
            const project = JSON.parse(itemRaw) as CanvasProject;
            if (project?.id === ids[i]) projects.push(project);
        } catch {
            // 单项损坏跳过，由远端快照重建。
        }
    }
    return { projects, sharded: true };
}

/** 按 projectId 分键读取已确认画布基线（索引键 + baseline:<id>）。 */
export async function readConfirmedCanvasBaselines(storage: ShardedSyncStorage): Promise<CanvasProject[]> {
    return (await readConfirmedCanvasBaselinesWithFormat(storage)).projects;
}

/** 按 projectId 增量写入已确认基线：只序列化变更的 baseline:<id>，不重写其他画布基线。 */
export async function writeConfirmedCanvasBaselines(
    storage: ShardedSyncStorage,
    baselines: ReadonlyMap<string, CanvasProject>,
    options: {
        previousIds?: ReadonlySet<string>;
        dirtyIds?: ReadonlySet<string>;
    } = {},
): Promise<Set<string>> {
    const ids = [...baselines.keys()];
    const indexPayload = JSON.stringify({ version: 2, ids });
    const toWriteIds = options.dirtyIds ? ids.filter((id) => options.dirtyIds!.has(id)) : ids;
    const writes: Array<[string, string]> = [];
    for (const id of toWriteIds) {
        const project = baselines.get(id);
        if (project) writes.push([canvasBaselineProjectKey(id), JSON.stringify(project)]);
    }
    const removedIds = options.previousIds ? [...options.previousIds].filter((id) => !baselines.has(id)) : [];
    if (writes.length) {
        if (typeof storage.setItems === "function") {
            await storage.setItems(writes);
        } else {
            for (const [key, value] of writes) await storage.setItem(key, value);
        }
    }
    await storage.setItem(CANVAS_CONFIRMED_BASELINES_KEY, indexPayload);
    for (const id of removedIds) {
        await storage.removeItem(canvasBaselineProjectKey(id));
    }
    return new Set(ids);
}

/**
 * 带 baseRevision 的画布操作不做盲目重放：版本过期必须由上层拉取最新画布并三方合并后再提交，
 * 否则重复提交同一份基于旧基线的差异操作会覆盖远端新内容。
 */
export async function applyCanvasOperationsReplayingConcurrentWrites(
    projectId: string,
    request: CanvasOperationsRequest,
    assertSession: () => void,
    send: (projectId: string, request: CanvasOperationsRequest) => Promise<CanvasOperationsResult>,
) {
    assertSession();
    return send(projectId, request);
}
