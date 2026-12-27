import type { StateStorage } from "zustand/middleware";

import type { CanvasProject } from "@/shared/types/canvas";
import type { CanvasStatePort } from "@/shared/types/state-ports";
import type { PendingCanvasMutation } from "@/features/canvas/services/sync/mutations";
import { sameCanvasRecoveryContent, selectLatestCanvasProject } from "@/features/canvas/services/sync/hydrate";
import { loadLatestCanvasRecoveryRecord, storeUnverifiedCanvasRecovery } from "@/features/canvas/services/sync/recovery";
import {
    persistConfirmedRemoteCanvasDeletion,
    removeConfirmedRemoteCanvasDeletion,
    type ConfirmedRemoteCanvasDeletion,
} from "@/features/canvas/services/sync/remote-delete";
import { CanvasSyncBlockedError } from "@/features/canvas/services/sync/retry";

type RemoteCanvasDeletionApplyDeps = {
    ports: { canvas: CanvasStatePort };
    pendingCanvasMutations: Map<string, PendingCanvasMutation>;
    acknowledgedProjects: Map<string, CanvasProject>;
    confirmedRemoteDeletions: Map<string, ConfirmedRemoteCanvasDeletion>;
    verifiedProjects: Set<string>;
    deferredCanvasRefreshes: Map<string, number>;
    persistPendingCanvasMutationJournal: (scope?: string, assertSession?: () => void) => Promise<void>;
    persistConfirmedCanvasBaselines: (scope?: string, assertSession?: () => void) => Promise<void>;
    setSaveStatus: (id: string, status: "idle" | "pending" | "saving" | "saved" | "error" | "conflict", detail?: string) => void;
    releaseCanvasLeases: (projectId: string) => void;
};

type RemoteCanvasDeletionApplyInput = {
    projectId: string;
    cloudRevision?: number;
    scope: string;
    assertSession: () => void;
    storage: StateStorage;
};

type RemoteCanvasDeletionApplyResult = {
    status: "confirmed_deleted" | "already_absent" | "conflict" | "unverified";
};

function persistenceBlockedMessage(error: unknown) {
    const message = error instanceof Error ? error.message : "未知错误";
    return `本地恢复副本或清理记录写入失败，已保留画布与待同步日志：${message}`;
}

/**
 * 确认远删后的协调流程（唯一实现）：
 * 1. 读取当前 store 与编辑队列的最新本地内容，先写恢复副本与可发现索引；
 * 2. 备份写入期间本地继续编辑或删除时，不以旧备份授权清理，更新恢复副本并保留最新内容待核对；
 * 3. 内容稳定后才写持久清理意图，写入后再次复核最新内容，再清理本项目状态；写失败一律保留原稿与日志。
 */
async function applyCanvasRemoteDeletion(
    deps: RemoteCanvasDeletionApplyDeps,
    input: RemoteCanvasDeletionApplyInput,
    requireBaseline: boolean,
): Promise<RemoteCanvasDeletionApplyResult> {
    const { projectId, cloudRevision, scope, assertSession, storage } = input;
    const storeProject = deps.ports.canvas.getProjects().find((project) => project.id === projectId);
    if (!storeProject) return { status: "already_absent" };
    const pending = deps.pendingCanvasMutations.get(projectId);
    if (requireBaseline) {
        // 与调用方口径保持一致：优先使用已确认基线，缺失时兼容读取待同步 journal 中的 baseline。
        const baseline = deps.acknowledgedProjects.get(projectId) ?? pending?.baseline;
        if (!baseline || baseline.id !== projectId) {
            deps.setSaveStatus(projectId, "conflict", "云端画布未找到且缺少已确认基线，已保留本地草稿与待同步日志待核对");
            return { status: "unverified" };
        }
    }

    const backupProject = structuredClone(selectLatestCanvasProject(storeProject, pending) ?? storeProject);
    if (!requireBaseline) {
        // 重启收尾：先与上次落盘的恢复副本比对内容；若本地在撤销清理意图失败后产生了新编辑，绝不用新编辑覆盖旧备份并删掉本地项目。
        const existingRecovery = await loadLatestCanvasRecoveryRecord(storage, projectId);
        assertSession();
        if (existingRecovery && !sameCanvasRecoveryContent(backupProject, existingRecovery.project)) {
            try {
                await storeUnverifiedCanvasRecovery(storage, projectId, backupProject, cloudRevision, "remote_deleted");
            } catch (error) {
                assertSession();
                const message = persistenceBlockedMessage(error);
                deps.setSaveStatus(projectId, "error", message);
                throw new CanvasSyncBlockedError(message, "local_persistence");
            }
            try {
                await removeConfirmedRemoteCanvasDeletion(storage, projectId);
            } catch {
                // 尽力撤销旧清理意图；即便撤销失败，最新内容已落恢复副本且原稿仍保留待核对。
            }
            assertSession();
            deps.confirmedRemoteDeletions.delete(projectId);
            deps.setSaveStatus(projectId, "conflict", "云端画布已删除，但恢复备份期间本地继续编辑，已保留最新内容待核对");
            return { status: "conflict" };
        }
    }
    let recoverySavedAt: string;
    try {
        recoverySavedAt = await storeUnverifiedCanvasRecovery(storage, projectId, backupProject, cloudRevision, "remote_deleted");
    } catch (error) {
        assertSession();
        const message = persistenceBlockedMessage(error);
        deps.setSaveStatus(projectId, "error", message);
        throw new CanvasSyncBlockedError(message, "local_persistence");
    }
    assertSession();

    const afterBackupStore = deps.ports.canvas.getProjects().find((project) => project.id === projectId);
    if (!afterBackupStore) return { status: "already_absent" };
    const afterBackupPending = deps.pendingCanvasMutations.get(projectId);
    const afterBackupCandidate = selectLatestCanvasProject(afterBackupStore, afterBackupPending) ?? afterBackupStore;
    if (!sameCanvasRecoveryContent(afterBackupCandidate, backupProject)) {
        // 备份期间本地又有新编辑：先把最新内容也写入恢复副本，但本轮不用旧备份授权清理新内容。
        const latestSnapshot = structuredClone(afterBackupCandidate);
        try {
            await storeUnverifiedCanvasRecovery(storage, projectId, latestSnapshot, cloudRevision, "remote_deleted");
        } catch (error) {
            assertSession();
            const message = persistenceBlockedMessage(error);
            deps.setSaveStatus(projectId, "error", message);
            throw new CanvasSyncBlockedError(message, "local_persistence");
        }
        assertSession();
        deps.setSaveStatus(projectId, "conflict", "云端画布已删除，但恢复备份期间本地继续编辑，已保留最新内容待核对");
        return { status: "conflict" };
    }

    let marker: ConfirmedRemoteCanvasDeletion;
    try {
        marker = await persistConfirmedRemoteCanvasDeletion(storage, projectId, cloudRevision, recoverySavedAt);
    } catch (error) {
        assertSession();
        const message = persistenceBlockedMessage(error);
        deps.setSaveStatus(projectId, "error", message);
        throw new CanvasSyncBlockedError(message, "local_persistence");
    }
    assertSession();

    const afterMarkerStore = deps.ports.canvas.getProjects().find((project) => project.id === projectId);
    const afterMarkerPending = deps.pendingCanvasMutations.get(projectId);
    const afterMarkerCandidate = afterMarkerStore ? selectLatestCanvasProject(afterMarkerStore, afterMarkerPending) ?? afterMarkerStore : undefined;
    if (afterMarkerCandidate && !sameCanvasRecoveryContent(afterMarkerCandidate, backupProject)) {
        // 先将最新内容刷新进恢复副本，再尝试撤销清理意图，确保无论撤销成功与否都不会丢失最新编辑。
        const latestSnapshot = structuredClone(afterMarkerCandidate);
        try {
            await storeUnverifiedCanvasRecovery(storage, projectId, latestSnapshot, cloudRevision, "remote_deleted");
        } catch (error) {
            assertSession();
            const message = persistenceBlockedMessage(error);
            deps.setSaveStatus(projectId, "error", message);
            throw new CanvasSyncBlockedError(message, "local_persistence");
        }
        try {
            await removeConfirmedRemoteCanvasDeletion(storage, projectId);
        } catch (error) {
            assertSession();
            const message = persistenceBlockedMessage(error);
            deps.setSaveStatus(projectId, "error", message);
            throw new CanvasSyncBlockedError(message, "local_persistence");
        }
        assertSession();
        deps.setSaveStatus(projectId, "conflict", "云端画布已删除，但恢复备份期间本地继续编辑，已保留最新内容待核对");
        return { status: "conflict" };
    }

    // 在落盘 journal/baselines 前先备份内存状态；任一 IndexedDB 持久化失败立即原子回滚内存，
    // 绝不允许项目滞留本地 store 却因内存已被标记 confirmedRemoteDeletions 而永久跳过同步。
    const prevConfirmed = deps.confirmedRemoteDeletions.get(projectId);
    const prevPending = deps.pendingCanvasMutations.get(projectId);
    const prevAcknowledged = deps.acknowledgedProjects.get(projectId);
    const prevVerified = deps.verifiedProjects.has(projectId);
    const prevDeferred = deps.deferredCanvasRefreshes.get(projectId);
    const rollbackMemory = () => {
        if (prevConfirmed !== undefined) deps.confirmedRemoteDeletions.set(projectId, prevConfirmed);
        else deps.confirmedRemoteDeletions.delete(projectId);
        if (prevPending !== undefined) deps.pendingCanvasMutations.set(projectId, prevPending);
        if (prevAcknowledged !== undefined) deps.acknowledgedProjects.set(projectId, prevAcknowledged);
        if (prevVerified) deps.verifiedProjects.add(projectId);
        if (prevDeferred !== undefined) deps.deferredCanvasRefreshes.set(projectId, prevDeferred);
    };

    deps.confirmedRemoteDeletions.set(projectId, marker);
    deps.pendingCanvasMutations.delete(projectId);
    deps.acknowledgedProjects.delete(projectId);
    deps.verifiedProjects.delete(projectId);
    deps.deferredCanvasRefreshes.delete(projectId);
    try {
        // 两次持久化都以本次确认的账号 scope 固定写入目标，写前/写后复核会话；
        // 等待期间切号必须中止，旧操作不得把内存状态写进新账号 journal/baseline。
        assertSession();
        await deps.persistPendingCanvasMutationJournal(scope, assertSession);
        assertSession();
        await deps.persistConfirmedCanvasBaselines(scope, assertSession);
        assertSession();
    } catch (error) {
        rollbackMemory();
        throw error;
    }
    deps.releaseCanvasLeases(projectId);
    deps.ports.canvas.updateProjects((projects) => projects.filter((project) => project.id !== projectId));
    await deps.ports.canvas.flushPersistence();
    return { status: "confirmed_deleted" };
}

/** 权威 `exists === false` 且同账号同项目存在已确认基线时，确认远删并清理。 */
export function applyConfirmedRemoteCanvasDeletion(deps: RemoteCanvasDeletionApplyDeps, input: RemoteCanvasDeletionApplyInput) {
    return applyCanvasRemoteDeletion(deps, input, true);
}

/** 启动收尾：按已持久化清理意图继续完成远删清理，仍要求恢复副本内容与当前本地一致。 */
export function completeConfirmedRemoteCanvasDeletion(deps: RemoteCanvasDeletionApplyDeps, input: RemoteCanvasDeletionApplyInput) {
    return applyCanvasRemoteDeletion(deps, input, false);
}
