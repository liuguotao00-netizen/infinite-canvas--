import pRetry, { AbortError as PRetryAbortError } from "p-retry";
import { ApiError } from "@/shared/api/client";
import { applyRemoteCanvasOperations, type CanvasOperationsRequest } from "@/shared/api/user-data";
import { repairPendingCanvasMutationRequest } from "@/features/canvas/lib/canvas-operations";
import type { CanvasMutationBatchState } from "@/features/canvas/services/canvas-mutation-batches";
import type { CanvasProject } from "@/shared/types/canvas";
import type { StateStorage } from "zustand/middleware";

/**
 * 画布待同步 mutation 的纯工具：
 * - 统一 mutationId 生成与 journal 校验/修复；
 * - 后端 revision 冲突（canvas_revision_conflict）做有限重放（250ms / 600ms / 1200ms）；
 * - journal 损坏时先写入有限备份，再重建为空 journal，避免损坏记录永久阻塞同步。
 */
export type PendingCanvasMutation = CanvasMutationBatchState & {
    projectId: string;
    baseline?: CanvasProject;
    prepared: CanvasProject;
    localPrepared: CanvasProject;
    rebaseSource?: CanvasProject;
    editVersions?: Record<string, number>;
    editSession?: string;
    createdAt: string;
};

export const CANVAS_MUTATION_JOURNAL_KEY = "mfncanvas:canvas-mutation-journal";
export const CANVAS_MUTATION_JOURNAL_BACKUP_KEY = "mfncanvas:canvas-mutation-journal:corrupt";
export const CANVAS_CONFIRMED_BASELINES_KEY = "mfncanvas:canvas-confirmed-baselines";

export function createCanvasMutationId() {
    if (typeof crypto !== "undefined" && typeof crypto.randomUUID === "function") return crypto.randomUUID();
    return `mut_${Date.now().toString(36)}_${Math.random().toString(36).slice(2, 10)}`;
}

/** 严格校验 journal；旧格式或损坏记录直接报错，由调用方备份后重建，不做兼容迁移。 */
export function parsePendingCanvasMutationJournal(raw: string | null): { entries: PendingCanvasMutation[]; repaired: boolean } {
    if (!raw) return { entries: [], repaired: false };
    const parsed = JSON.parse(raw) as PendingCanvasMutation[];
    if (!Array.isArray(parsed)) throw new Error("画布待同步记录格式无效，已保留原记录");
    let repaired = false;
    const entries: PendingCanvasMutation[] = [];
    for (const entry of parsed) {
        if (!(entry?.projectId && entry.request?.mutationId && Array.isArray(entry.request.operations) && entry.localPrepared)) {
            throw new Error("画布待同步请求格式无效，已保留原记录");
        }
        const request = repairPendingCanvasMutationRequest(entry.request, entry.baseline, entry.localPrepared);
        repaired ||= request !== entry.request;
        entries.push(request === entry.request ? entry : { ...entry, request });
    }
    return { entries, repaired };
}

export function serializePendingCanvasMutations(map: Iterable<PendingCanvasMutation>) {
    return JSON.stringify([...map]);
}

/**
 * 损坏 journal 的隔离与重建：
 * 1. 原始内容写入独立备份键，只保留最近 3 份，避免无限占用；
 * 2. 将正式 journal 重置为空数组，让后续会话可从远端快照重新 hydrate；
 * 3. 备份写入失败时不吞异常，避免静默丢失唯一恢复线索。
 */
export async function quarantineCorruptCanvasMutationJournal(storage: StateStorage, raw: string, cause?: unknown) {
    let backups: Array<{ raw: string; savedAt: string; error?: string }> = [];
    const previous = await storage.getItem(CANVAS_MUTATION_JOURNAL_BACKUP_KEY);
    if (previous) {
        try {
            const parsed: unknown = JSON.parse(previous);
            if (Array.isArray(parsed)) {
                backups = parsed.filter((item): item is { raw: string; savedAt: string; error?: string } =>
                    Boolean(item && typeof item === "object" && typeof (item as { raw?: unknown }).raw === "string"),
                );
            }
        } catch {
            backups = [];
        }
    }
    const error = cause instanceof Error ? cause.message : cause === undefined ? undefined : String(cause);
    backups = [...backups.slice(-2), { raw, savedAt: new Date().toISOString(), ...(error ? { error } : {}) }];
    await storage.setItem(CANVAS_MUTATION_JOURNAL_BACKUP_KEY, JSON.stringify(backups));
    await storage.setItem(CANVAS_MUTATION_JOURNAL_KEY, serializePendingCanvasMutations([]));
}

const CONCURRENT_WRITE_REPLAY_DELAYS_MS = [250, 600, 1200] as const;

export async function applyCanvasOperationsReplayingConcurrentWrites(
    projectId: string,
    request: CanvasOperationsRequest,
    assertSession: () => void,
) {
    // 版本冲突按固定退避表重放（p-retry）；非冲突/账号切换立即中止。
    return pRetry(
        async () => {
            assertSession();
            try {
                return await applyRemoteCanvasOperations(projectId, request);
            } catch (error) {
                if (!(error instanceof ApiError) || error.reason !== "canvas_revision_conflict") {
                    throw new PRetryAbortError(error instanceof Error ? error : new Error(String(error)));
                }
                throw error;
            }
        },
        {
            retries: CONCURRENT_WRITE_REPLAY_DELAYS_MS.length,
            minTimeout: CONCURRENT_WRITE_REPLAY_DELAYS_MS[0],
            maxTimeout: CONCURRENT_WRITE_REPLAY_DELAYS_MS[CONCURRENT_WRITE_REPLAY_DELAYS_MS.length - 1],
            factor: 2,
            onFailedAttempt: () => assertSession(),
        },
    );
}
