import { currentAccountId } from "@/shared/auth/session-snapshot";
/**
 * 账号数据同步（对齐影策 user-data-sync 合同）：
 * SyncSessionState → canvasOps → pipeline 严格单向装配（零延迟回填与循环导入）；
 * exclusive → initialize → saveNow(媒体→素材→画布分键 journal ops) → autoSync(返回 dispose) / lease proofs。
 */

import { canvasContentHash, sameCanvasContent } from "@/features/canvas/lib/canvas-content";
import { normalizeCanvasProject } from "@/features/canvas/lib/canvas-metadata";
import { loadCanvasTextMerger, rebaseCanvasLocalEdits } from "@/features/canvas/lib/merge";
import { getActiveUserScope } from "@/shared/lib/user-scope";
import { scopedIndexedDbStorage } from "@/shared/lib/indexed-db-storage";
import { appQueryClient } from "@/shared/lib/query-client";
import { runWithCanvasChangeOrigin } from "@/features/canvas/services/canvas-change-context";
import { canvasEditLeases } from "@/features/canvas/services/canvas-edit-leases";
import type { CanvasMediaAssetService } from "@/features/canvas/services/canvas-media-assets";
import { writePendingCanvasMutationJournal, type ShardedSyncStorage } from "@/features/canvas/services/sync/mutations";
import type { CanvasProject } from "@/shared/types/canvas";
import type { AssetStatePort, CanvasStatePort } from "@/shared/types/state-ports";
import type {
    CanvasSyncOutboxDeleteItem,
    CanvasSyncOutboxMutationItem,
    CanvasSyncOutboxSnapshot,
} from "@/shared/runtime-bridge";
import { applyRemoteAssetAcknowledgements, mergeRemoteCanvasSnapshot, selectLatestCanvasProject } from "@/features/canvas/services/sync/hydrate";
import { storeUnverifiedCanvasRecovery } from "@/features/canvas/services/sync/recovery";
import { verifyRemoteCanvasExistence } from "@/features/canvas/services/sync/remote-delete";
import { applyConfirmedRemoteCanvasDeletion, completeConfirmedRemoteCanvasDeletion } from "@/features/canvas/services/sync/remote-delete-apply";
import { remoteErrorInfo, type CanvasRemotePort } from "@/features/canvas/services/ports/canvas-remote";
import { CanvasSyncBlockedError, isRetryableRemoteSyncError, remoteUserDataRetryDelay } from "@/features/canvas/services/sync/retry";
import { createSyncSessionState } from "@/features/canvas/services/sync/session-state";
import { createUserDataSyncCanvasOps } from "@/features/canvas/services/user-data-sync-canvas";
import { createUserDataSyncPipeline } from "@/features/canvas/services/user-data-sync-pipeline";

/**
 * 账号数据同步运行时：所有端口与内部状态归属 SyncSessionState，严格单向装配（无 let canvasOps! 回填）。
 */
export function createUserDataSync(
    ports: { canvas: CanvasStatePort; asset: AssetStatePort },
    mediaAssets: CanvasMediaAssetService,
    remote: CanvasRemotePort,
) {
    const state = createSyncSessionState(ports);
    let activeAutoSyncDispose: (() => void) | null = null;
    // 静默回写已确认远端快照时的同步保护集：阻止 Store 订阅回调误判本地脏变更并调度多余的 400ms 排同步。
    const silentStoreWriteProjectIds = new Set<string>();

    function requireRemoteUserDataBaseline() {
        if (!state.activeRemoteUserId || state.phase !== "ready") {
            throw new Error("云端同步会话尚未建立，当前内容已保留在本地");
        }
    }

    function scheduleRemoteUserDataSync() {
        if (!state.syncEnabled || !state.activeRemoteUserId || state.phase !== "ready") return;
        if (state.syncPromise) {
            state.autoSyncQueued = true;
            return;
        }
        state.autoSyncQueued = false;
        state.syncQueued = true;
        state.clearSyncTimer();
        state.syncTimer = window.setTimeout(() => {
            state.syncTimer = null;
            state.syncQueued = false;
            void saveRemoteUserDataNow().catch(() => undefined);
        }, 400);
    }

    function scheduleRemoteUserDataRetry(error?: unknown) {
        if (error && !isRetryableRemoteSyncError(error)) return;
        state.clearSyncTimer();
        const errorInfo = remoteErrorInfo(error);
        const leaseBackoff = errorInfo?.reason === "canvas_edit_lease_conflict" ? 1200 : 0;
        const rateLimitBackoff = errorInfo?.status === 429 ? 5000 : 0;
        const delay = Math.max(leaseBackoff, rateLimitBackoff, remoteUserDataRetryDelay(state.syncRetryAttempt++));
        state.syncTimer = window.setTimeout(() => {
            state.syncTimer = null;
            scheduleRemoteUserDataSync();
        }, delay);
    }

    function scheduleHydrationRetry() {
        state.clearSyncTimer();
        const delay = remoteUserDataRetryDelay(state.syncRetryAttempt++);
        const uid = state.activeRemoteUserId;
        state.syncTimer = window.setTimeout(() => {
            state.syncTimer = null;
            if (uid) void syncRemoteUserData(uid).catch(() => undefined);
        }, delay);
    }

    // 1. 先构造画布/素材操作层（只依赖 SyncSessionState，不依赖 pipeline）。
    const canvasOps = createUserDataSyncCanvasOps({
        ports,
        remote,
        mediaAssets,
        getActiveRemoteUserId: () => state.activeRemoteUserId,
        getSessionEpoch: () => state.sessionEpoch,
        isIncrementalSession: () => state.incrementalSession,
        pendingCanvasMutations: state.pendingCanvasMutations,
        acknowledgedProjects: state.acknowledgedProjects,
        acknowledgedAssets: state.acknowledgedAssets,
        confirmedRemoteDeletions: state.confirmedRemoteDeletions,
        verifiedProjects: state.verifiedProjects,
        remoteProjectLoadPromises: state.remoteProjectLoadPromises,
        deferredCanvasRefreshes: state.deferredCanvasRefreshes,
        setSaveStatus: state.setSaveStatus,
        hasRemoteUserDataSyncSession: state.hasRemoteUserDataSyncSession,
        withRemoteUserDataSyncExclusive: state.withRemoteUserDataSyncExclusive,
        scheduleRemoteUserDataSync,
        persistPendingCanvasMutationJournal: state.persistPendingCanvasMutationJournal,
        persistConfirmedCanvasBaselines: state.persistConfirmedCanvasBaselines,
        markBaselineDirty: (projectId) => {
            const baseline = state.acknowledgedProjects.get(projectId);
            if (baseline) state.setAcknowledgedProject(projectId, baseline);
        },
        markJournalDirty: state.markPendingCanvasMutationDirty,
        invalidateProjectCleanMarker: state.invalidateProjectCleanMarker,
        notifyOutboxListeners: state.notifyOutboxListeners,
    });

    // 2. 再构造保存流水线（显式注入已完备的 canvasOps，零延迟回填）。
    const pipeline = createUserDataSyncPipeline({
        ports,
        remote,
        mediaAssets,
        getSessionEpoch: () => state.sessionEpoch,
        setSaveStatus: state.setSaveStatus,
        pendingCanvasMutations: state.pendingCanvasMutations,
        acknowledgedProjects: state.acknowledgedProjects,
        acknowledgedAssets: state.acknowledgedAssets,
        confirmedRemoteDeletions: state.confirmedRemoteDeletions,
        verifiedProjects: state.verifiedProjects,
        deferredCanvasRefreshes: state.deferredCanvasRefreshes,
        persistPendingCanvasMutationJournal: state.persistPendingCanvasMutationJournal,
        persistConfirmedCanvasBaselines: state.persistConfirmedCanvasBaselines,
        markBaselineDirty: (projectId) => {
            const baseline = state.acknowledgedProjects.get(projectId);
            if (baseline) state.setAcknowledgedProject(projectId, baseline);
        },
        markJournalDirty: state.markPendingCanvasMutationDirty,
        invalidateProjectCleanMarker: state.invalidateProjectCleanMarker,
        enqueueDirtyProjects: state.enqueueDirtyProjects,
        markSyncQueued: () => {
            state.syncQueued = true;
        },
        loadAssetsForUseUnlocked: canvasOps.loadAssetsForUseUnlocked,
        loadAssetsByResourceKeysUnlocked: canvasOps.loadAssetsByResourceKeysUnlocked,
        flushDeferredCanvasRefreshUnlocked: canvasOps.flushDeferredCanvasRefreshUnlocked,
    });

    function remoteDeletionDeps() {
        return {
            ports,
            pendingCanvasMutations: state.pendingCanvasMutations,
            acknowledgedProjects: state.acknowledgedProjects,
            confirmedRemoteDeletions: state.confirmedRemoteDeletions,
            verifiedProjects: state.verifiedProjects,
            deferredCanvasRefreshes: state.deferredCanvasRefreshes,
            persistPendingCanvasMutationJournal: state.persistPendingCanvasMutationJournal,
            persistConfirmedCanvasBaselines: state.persistConfirmedCanvasBaselines,
            setSaveStatus: state.setSaveStatus,
            releaseCanvasLeases: (projectId: string) => {
                void canvasEditLeases.releaseAll(projectId);
            },
        };
    }

    function applyLatestLocalProject(projectId: string, latest: CanvasProject, current: CanvasProject | undefined) {
        if (current && sameCanvasContent(current, latest)) return;
        ports.canvas.updateProjects((projects) =>
            projects.map((project) => (project.id === projectId ? { ...latest, viewport: project.viewport ?? latest.viewport } : project)),
        );
    }

    async function sweepConfirmedRemoteDeletions(epoch = state.sessionEpoch, scope = getActiveUserScope()) {
        if (!state.confirmedRemoteDeletions.size) return;
        const token = currentAccountId();
        const assertSession = () => {
            if (epoch !== state.sessionEpoch || scope !== getActiveUserScope() || (token && token !== currentAccountId())) {
                throw new CanvasSyncBlockedError("账号已切换，已停止旧会话保存", "session_changed");
            }
        };
        const storage = scopedIndexedDbStorage(scope);
        for (const [projectId, marker] of [...state.confirmedRemoteDeletions.entries()]) {
            if (epoch !== state.sessionEpoch || scope !== getActiveUserScope()) return;
            const local = ports.canvas.getProjects().find((project) => project.id === projectId);
            if (local) {
                try {
                    await completeConfirmedRemoteCanvasDeletion(remoteDeletionDeps(), {
                        projectId,
                        cloudRevision: marker.cloudRevision,
                        scope,
                        assertSession,
                        storage,
                    });
                } catch (error) {
                    if (epoch !== state.sessionEpoch || scope !== getActiveUserScope()) return;
                    if (error instanceof CanvasSyncBlockedError && error.reason === "session_changed") return;
                }
                if (epoch !== state.sessionEpoch || scope !== getActiveUserScope()) return;
                continue;
            }
            const journalChanged = state.deletePendingCanvasMutation(projectId);
            const baselineChanged = state.deleteAcknowledgedProject(projectId);
            state.verifiedProjects.delete(projectId);
            state.deferredCanvasRefreshes.delete(projectId);
            if (epoch !== state.sessionEpoch || scope !== getActiveUserScope()) return;
            if (journalChanged) await state.persistPendingCanvasMutationJournal(scope, assertSession);
            if (baselineChanged) await state.persistConfirmedCanvasBaselines(scope, assertSession);
        }
    }

    async function saveRemoteCanvasIfDirty(projectId: string): Promise<boolean> {
        if (!state.hasRemoteUserDataSyncSession()) return false;
        if (!state.hasPendingCanvasProjectChanges(projectId)) return false;
        await saveRemoteUserDataNow([projectId]);
        return true;
    }

    function setRemoteUserDataSyncEnabled(enabled: boolean) {
        state.syncEnabled = enabled;
        if (enabled && state.hasRemoteUserDataSyncSession()) scheduleRemoteUserDataSync();
    }

    async function initializeRemoteUserDataSession(userId: string) {
        await state.withRemoteUserDataSyncExclusive(async () => {
            state.activeRemoteUserId = userId;
            state.phase = "hydrating";
            const epoch = state.sessionEpoch;
            const scope = getActiveUserScope();
            try {
                await canvasOps.loadPendingCanvasDeletes();
                if (epoch !== state.sessionEpoch || scope !== getActiveUserScope()) return;
                await state.loadConfirmedRemoteDeletionsForScope(scope, epoch);
                if (epoch !== state.sessionEpoch || scope !== getActiveUserScope()) return;
                await state.loadPendingCanvasMutationJournal(scope);
                if (epoch !== state.sessionEpoch || scope !== getActiveUserScope()) return;
                await state.loadConfirmedCanvasBaselines();
                if (epoch !== state.sessionEpoch || scope !== getActiveUserScope()) return;
                await sweepConfirmedRemoteDeletions(epoch, scope);
                if (epoch !== state.sessionEpoch || scope !== getActiveUserScope()) return;
                await mediaAssets.refreshTombstones().catch(() => undefined);
                if (epoch !== state.sessionEpoch || scope !== getActiveUserScope()) return;

                for (const pending of state.pendingCanvasMutations.values()) {
                    if (pending.baseline && !state.confirmedRemoteDeletions.has(pending.projectId)) {
                        state.setAcknowledgedProject(pending.projectId, pending.baseline);
                    }
                }
                if (epoch !== state.sessionEpoch || scope !== getActiveUserScope()) return;
                state.phase = "ready";
                state.notifyReady();
                void canvasOps.retryPendingCanvasDeletes().then(() => scheduleRemoteUserDataSync());
                if (state.pendingCanvasMutations.size) scheduleRemoteUserDataSync();
                else {
                    const dirty = ports.canvas
                        .getProjects()
                        .some((project) => !state.isProjectMatchingBaseline(project, state.acknowledgedProjects.get(project.id)));
                    if (dirty) scheduleRemoteUserDataSync();
                }
            } catch (error) {
                if (epoch === state.sessionEpoch) state.phase = "failed";
                throw error;
            }
        });
    }

    async function syncRemoteUserData(userId?: string | null) {
        const uid = userId || state.activeRemoteUserId;
        if (!uid) return;
        const epoch = state.sessionEpoch;
        await state.withRemoteUserDataSyncExclusive(async () => {
            if (epoch !== state.sessionEpoch) return;
            state.activeRemoteUserId = uid;
            state.phase = "hydrating";
            const scope = getActiveUserScope();
            const token = currentAccountId();
            const isCurrentSession = () => epoch === state.sessionEpoch && scope === getActiveUserScope() && token === currentAccountId();
            const assertSession = () => {
                if (!isCurrentSession()) throw new CanvasSyncBlockedError("账号已切换，已停止旧会话保存", "session_changed");
            };
            try {
                if (!token) throw new Error("请先登录");
                await canvasOps.loadPendingCanvasDeletes();
                if (!isCurrentSession()) return;
                await state.loadConfirmedRemoteDeletionsForScope(scope, epoch);
                if (!isCurrentSession()) return;
                await state.loadPendingCanvasMutationJournal(scope);
                if (!isCurrentSession()) return;
                await state.loadConfirmedCanvasBaselines();
                if (!isCurrentSession()) return;
                await sweepConfirmedRemoteDeletions(epoch, scope);
                if (!isCurrentSession()) return;

                const projectIdsBeforeSnapshot = new Set(ports.canvas.getProjects().map((project) => project.id));
                const snapshot = await remote.getUserDataSnapshot();
                if (!isCurrentSession()) return;
                const outboxIds = new Set(canvasOps.listPendingCanvasDeletes().map((entry) => entry.projectId));
                const confirmedDeletedIds = new Set(state.confirmedRemoteDeletions.keys());
                const remoteProjects = snapshot.projects.filter((project) => !outboxIds.has(project.id) && !confirmedDeletedIds.has(project.id));
                const localAtMerge = ports.canvas.getProjects().filter((project) => !outboxIds.has(project.id) && !confirmedDeletedIds.has(project.id));
                const localIdsAtMerge = new Set(localAtMerge.map((project) => project.id));
                const locallyDeletedDuringRequest = new Set(
                    [...projectIdsBeforeSnapshot].filter((id) => !localIdsAtMerge.has(id) && !outboxIds.has(id) && !confirmedDeletedIds.has(id)),
                );
                const { merged, acknowledgedRemote, dirtyProjects, missingAcknowledgedProjects } = mergeRemoteCanvasSnapshot(
                    localAtMerge,
                    remoteProjects,
                    new Set(state.acknowledgedProjects.keys()),
                    { acknowledgedBaselines: state.acknowledgedProjects, locallyDeletedIds: locallyDeletedDuringRequest },
                );
                for (const remoteProject of acknowledgedRemote) {
                    if (!state.confirmedRemoteDeletions.has(remoteProject.id)) state.setAcknowledgedProject(remoteProject.id, remoteProject);
                }
                const snapshotChangesStore =
                    remoteProjects.length > 0 || dirtyProjects.length > 0 || merged.length !== ports.canvas.getProjects().length;
                if (dirtyProjects.length) state.enqueueDirtyProjects(dirtyProjects);
                if (snapshotChangesStore) {
                    ports.canvas.setProjects(merged);
                    await ports.canvas.flushPersistence();
                    if (!isCurrentSession()) return;
                }

                for (const candidate of missingAcknowledgedProjects) {
                    if (!isCurrentSession()) return;
                    const candidateId = candidate.id;
                    const baselineNow = state.acknowledgedProjects.get(candidateId);
                    if (!baselineNow || baselineNow.id !== candidateId) continue;
                    const beforeVerify = ports.canvas.getProjects().find((project) => project.id === candidateId);
                    if (!beforeVerify) continue;
                    const existence = await verifyRemoteCanvasExistence(remote, candidateId);
                    if (!isCurrentSession()) return;
                    const baselineAfterVerify = state.acknowledgedProjects.get(candidateId);
                    if (!baselineAfterVerify || baselineAfterVerify.id !== candidateId) continue;
                    const storeLatest = ports.canvas.getProjects().find((project) => project.id === candidateId);
                    if (!storeLatest) continue;
                    if (existence === "deleted") {
                        try {
                            const result = await applyConfirmedRemoteCanvasDeletion(remoteDeletionDeps(), {
                                projectId: candidateId,
                                cloudRevision: baselineAfterVerify.revision,
                                scope,
                                assertSession,
                                storage: scopedIndexedDbStorage(scope),
                            });
                            if (result.status === "conflict") {
                                if (!isCurrentSession()) return;
                                const latestForQueue = ports.canvas.getProjects().find((project) => project.id === candidateId);
                                const pendingNow = state.pendingCanvasMutations.get(candidateId);
                                const latestCandidate = selectLatestCanvasProject(latestForQueue, pendingNow) ?? latestForQueue;
                                if (latestCandidate) {
                                    applyLatestLocalProject(candidateId, latestCandidate, latestForQueue);
                                    state.enqueueDirtyProjects([latestCandidate]);
                                }
                                await state.persistPendingCanvasMutationJournal(scope, assertSession);
                                if (!isCurrentSession()) return;
                                state.setSaveStatus(candidateId, "conflict", "云端画布已删除，但恢复备份期间本地继续编辑，已保留最新内容待核对");
                            }
                        } catch (error) {
                            if (!isCurrentSession()) return;
                            if (error instanceof CanvasSyncBlockedError && error.reason === "session_changed") return;
                        }
                        continue;
                    }
                    const pendingNow = state.pendingCanvasMutations.get(candidateId);
                    const latestCandidate = selectLatestCanvasProject(storeLatest, pendingNow) ?? storeLatest;
                    applyLatestLocalProject(candidateId, latestCandidate, storeLatest);
                    state.enqueueDirtyProjects([latestCandidate]);
                    await state.persistPendingCanvasMutationJournal(scope, assertSession);
                    if (!isCurrentSession()) return;
                    state.setSaveStatus(
                        candidateId,
                        "conflict",
                        existence === "exists"
                            ? "云端画布列表缺少该项，已保留本地草稿与待同步日志待核对"
                            : "无法确认云端画布删除状态，已保留本地草稿与待同步日志待核对",
                    );
                }
                if (!isCurrentSession()) return;

                await applyRemoteAssetAcknowledgements(ports.asset, snapshot.assetRevisions, state.acknowledgedAssets);
                if (!isCurrentSession()) return;

                state.enqueueDirtyProjects(ports.canvas.getProjects().filter((project) => !state.confirmedRemoteDeletions.has(project.id)));
                await ports.canvas.flushPersistence();
                if (!isCurrentSession()) return;
                await state.persistPendingCanvasMutationJournal(scope, assertSession);
                await state.persistConfirmedCanvasBaselines(scope, assertSession);
                if (!isCurrentSession()) return;
                state.incrementalSession = true;
                state.verifiedProjects.clear();
                for (const project of snapshot.projects) {
                    if (!state.confirmedRemoteDeletions.has(project.id)) state.verifiedProjects.add(project.id);
                }
                state.phase = "ready";
                state.notifyReady();
                void canvasOps.retryPendingCanvasDeletes();
                scheduleRemoteUserDataSync();
            } catch (error) {
                if (epoch === state.sessionEpoch) {
                    state.phase = "failed";
                    ports.asset.setAccountAssetsReady(true);
                    scheduleHydrationRetry();
                }
                throw error;
            }
        });
    }

    async function saveRemoteUserDataNow(input?: string | readonly string[]) {
        if (!state.syncEnabled && state.phase !== "ready") return;
        requireRemoteUserDataBaseline();
        const epoch = state.sessionEpoch;
        const operation = state.withRemoteUserDataSyncExclusive(async () => {
            requireRemoteUserDataBaseline();
            if (epoch !== state.sessionEpoch) throw new Error("账号已切换，已停止旧会话保存");
            await pipeline.drainRemoteUserDataChanges({ projectId: input });
        });
        state.syncPromise = operation.then(
            () => undefined,
            () => undefined,
        );
        let failed = false;
        let syncError: unknown;
        try {
            await operation;
            if (epoch === state.sessionEpoch) state.syncRetryAttempt = 0;
        } catch (error) {
            failed = true;
            syncError = error;
        } finally {
            state.syncPromise = null;
            if (epoch === state.sessionEpoch && (state.autoSyncQueued || state.syncQueued)) scheduleRemoteUserDataSync();
        }
        if (failed) {
            if (epoch === state.sessionEpoch && isRetryableRemoteSyncError(syncError)) scheduleRemoteUserDataRetry(syncError);
            throw syncError;
        }
    }

    /**
     * 安装远端自动同步监听（`online` 事件 + canvas/asset Store 订阅），并返回幂等 `dispose()` 清理函数：
     * canvas 订阅优先通过对象引用与 `localVersion` 脏标记 O(1) 过滤未变更画布，彻底替代全账号全量 canonicalize 深比较。
     */
    function installRemoteUserDataAutoSync(): () => void {
        if (activeAutoSyncDispose) return activeAutoSyncDispose;
        const handleOnline = () => {
            state.syncRetryAttempt = 0;
            if (state.phase === "ready") {
                void canvasOps.retryPendingCanvasDeletes().then(scheduleRemoteUserDataSync);
            } else if (state.activeRemoteUserId && state.phase === "failed") {
                void syncRemoteUserData(state.activeRemoteUserId).catch(() => undefined);
            }
        };
        if (typeof window !== "undefined") {
            window.addEventListener("online", handleOnline);
        }
        const canvasBridge = ports.canvas;
        let previousProjects = canvasBridge.getProjects();
        const previousVersions = new Map<string, number>();
        for (const project of previousProjects) {
            const version = state.readLocalVersion(project.id);
            if (version !== undefined) previousVersions.set(project.id, version);
        }
        const unsubscribeCanvas = canvasBridge.subscribe((projects) => {
            const previous = previousProjects;
            previousProjects = projects;
            const before = new Map(previous.map((project) => [project.id, project]));
            const activeIds = new Set<string>();
            let dirty = false;
            for (const project of projects) {
                activeIds.add(project.id);
                const prevProject = before.get(project.id);
                const currentVersion = state.readLocalVersion(project.id);
                const prevVersion = previousVersions.get(project.id);
                if (currentVersion !== undefined) previousVersions.set(project.id, currentVersion);
                if (state.phase !== "ready" || !state.syncEnabled) continue;
                // 静默回写已确认远端快照（无新本地编辑）直接跳过，禁止误触发 pending 与 400ms 空跑同步。
                if (silentStoreWriteProjectIds.has(project.id)) continue;
                // 同一对象引用或相同 localVersion（仅 viewport 变化）直接 O(1) 跳过，不做 canonicalize 深比较。
                if (prevProject === project) continue;
                if (prevProject && currentVersion !== undefined && prevVersion !== undefined && currentVersion === prevVersion) continue;
                const acknowledged = state.acknowledgedProjects.get(project.id);
                if (
                    acknowledged &&
                    !state.pendingCanvasMutations.has(project.id) &&
                    state.isProjectMatchingBaseline(project, acknowledged)
                ) {
                    continue;
                }
                const changed =
                    prevProject === undefined ||
                    (currentVersion !== undefined && prevVersion !== undefined && currentVersion !== prevVersion) ||
                    !sameCanvasContent(prevProject, project);
                if (changed) {
                    state.invalidateProjectCleanMarker(project.id);
                    dirty = true;
                    state.setSaveStatus(project.id, "pending");
                }
            }
            for (const id of [...previousVersions.keys()]) {
                if (!activeIds.has(id)) previousVersions.delete(id);
            }
            if (dirty) scheduleRemoteUserDataSync();
        });
        const unsubscribeAsset = ports.asset.subscribe(() => {
            if (state.phase === "ready" && state.syncEnabled) scheduleRemoteUserDataSync();
        });

        let disposed = false;
        const dispose = () => {
            if (disposed) return;
            disposed = true;
            if (typeof window !== "undefined") {
                window.removeEventListener("online", handleOnline);
            }
            unsubscribeCanvas();
            unsubscribeAsset();
            state.clearSyncTimer();
            if (activeAutoSyncDispose === dispose) activeAutoSyncDispose = null;
        };
        activeAutoSyncDispose = dispose;
        return dispose;
    }

    let cachedOutboxSnapshot: CanvasSyncOutboxSnapshot | null = null;

    function sameOutboxMutation(left: CanvasSyncOutboxMutationItem, right: CanvasSyncOutboxMutationItem): boolean {
        return (
            left.projectId === right.projectId &&
            left.projectTitle === right.projectTitle &&
            left.mutationId === right.mutationId &&
            left.baseRevision === right.baseRevision &&
            left.operationCount === right.operationCount &&
            left.updatedAt === right.updatedAt &&
            left.repairCount === right.repairCount &&
            left.reconcileCount === right.reconcileCount
        );
    }

    function sameOutboxDelete(left: CanvasSyncOutboxDeleteItem, right: CanvasSyncOutboxDeleteItem): boolean {
        return (
            left.projectId === right.projectId &&
            left.title === right.title &&
            left.requestedAt === right.requestedAt &&
            left.error === right.error
        );
    }

    function sameOutboxSnapshot(left: CanvasSyncOutboxSnapshot, right: CanvasSyncOutboxSnapshot): boolean {
        if (
            left.phase !== right.phase ||
            left.syncing !== right.syncing ||
            left.syncQueued !== right.syncQueued ||
            left.retryAttempt !== right.retryAttempt ||
            left.pendingMutations.length !== right.pendingMutations.length ||
            left.pendingDeletes.length !== right.pendingDeletes.length
        ) {
            return false;
        }
        for (let i = 0; i < left.pendingMutations.length; i += 1) {
            if (!sameOutboxMutation(left.pendingMutations[i]!, right.pendingMutations[i]!)) return false;
        }
        for (let i = 0; i < left.pendingDeletes.length; i += 1) {
            if (!sameOutboxDelete(left.pendingDeletes[i]!, right.pendingDeletes[i]!)) return false;
        }
        return true;
    }

    /** 汇总当前离线/弱网同步 Outbox 实时快照，结果按内容做引用缓存以适配 useSyncExternalStore。 */
    function getCanvasSyncOutboxSnapshot(): CanvasSyncOutboxSnapshot {
        const titleById = new Map<string, string>();
        for (const project of ports.canvas.getProjects()) {
            titleById.set(project.id, project.title || "未命名画布");
        }
        const pendingMutations: CanvasSyncOutboxMutationItem[] = [...state.pendingCanvasMutations.values()]
            .map((entry) => ({
                projectId: entry.projectId,
                projectTitle:
                    titleById.get(entry.projectId) ||
                    entry.localPrepared?.title ||
                    entry.prepared?.title ||
                    "未命名画布",
                mutationId: entry.request.mutationId,
                ...(entry.request.baseRevision !== undefined ? { baseRevision: entry.request.baseRevision } : {}),
                operationCount: entry.request.operations.length + (entry.remainingOperations?.length ?? 0),
                updatedAt: entry.createdAt || entry.localPrepared?.updatedAt || "",
                repairCount: entry.repairCount ?? 0,
                reconcileCount: entry.reconcileCount ?? 0,
            }))
            .sort((left, right) => {
                const diff = Date.parse(right.updatedAt || "") - Date.parse(left.updatedAt || "");
                if (Number.isFinite(diff) && diff !== 0) return diff;
                return left.projectId.localeCompare(right.projectId);
            });
        const pendingDeletes: CanvasSyncOutboxDeleteItem[] = canvasOps
            .listPendingCanvasDeletes()
            .sort((left, right) => {
                const diff = Date.parse(right.requestedAt || "") - Date.parse(left.requestedAt || "");
                if (Number.isFinite(diff) && diff !== 0) return diff;
                return left.projectId.localeCompare(right.projectId);
            });
        const next: CanvasSyncOutboxSnapshot = {
            phase: state.phase,
            syncing: Boolean(state.syncPromise),
            syncQueued: state.syncQueued,
            retryAttempt: state.syncRetryAttempt,
            pendingMutations,
            pendingDeletes,
        };
        if (cachedOutboxSnapshot && sameOutboxSnapshot(cachedOutboxSnapshot, next)) {
            return cachedOutboxSnapshot;
        }
        cachedOutboxSnapshot = next;
        return next;
    }

    function subscribeCanvasSyncOutbox(listener: () => void): () => void {
        return state.subscribeOutbox(listener);
    }

    /**
     * 冲突态安全逃生通道（ADR 0008）：
     * 1. 捕获起始本地快照与版本号，先把冲突副本可靠写入恢复副本（失败立即抛出，绝不丢数据）；
     * 2. 拉取云端最新 revision 并绑定本地媒体 assetId 后再计算 remoteContentHash（消除基线哈希漂移）；
     * 3. 若拉取远端期间本地产生了新编辑，以起始快照为基线走唯一三方合并 rebaseCanvasLocalEdits 保留新编辑；
     * 4. 先持久化清理 IndexedDB 阻塞 journal，确认落盘与远端拉取全部成功后再清内存 pendingCanvasMutations 并更新 Store。
     */
    async function resolveCanvasConflictWithRemote(projectId: string): Promise<void> {
        const targetId = projectId.trim();
        if (!targetId) throw new Error("画布 ID 不能为空");
        const epoch = state.sessionEpoch;
        await state.withRemoteUserDataSyncExclusive(async () => {
            requireRemoteUserDataBaseline();
            const scope = getActiveUserScope();
            const token = currentAccountId();
            const assertSession = () => {
                if (epoch !== state.sessionEpoch || scope !== getActiveUserScope() || (token && token !== currentAccountId())) {
                    throw new CanvasSyncBlockedError("账号已切换，已停止冲突恢复操作", "session_changed");
                }
            };
            assertSession();

            const storage = scopedIndexedDbStorage(scope) as ShardedSyncStorage;
            const localAtStart = ports.canvas.getProjects().find((project) => project.id === targetId);
            const startSnapshot = localAtStart ? structuredClone(localAtStart) : undefined;
            const startLocalVersion = state.readLocalVersion(targetId);

            if (startSnapshot) {
                const backupRevision = state.acknowledgedProjects.get(targetId)?.revision ?? startSnapshot.revision;
                await storeUnverifiedCanvasRecovery(
                    storage,
                    targetId,
                    structuredClone(startSnapshot),
                    backupRevision,
                    "conflict_reset",
                );
                assertSession();
            }

            const remoteProject = normalizeCanvasProject(
                await remote.restoreRemoteTextNodeContents((await remote.getCanvasProject(targetId)).project),
            );
            assertSession();

            try {
                await canvasOps.preloadCanvasMediaReferencesUnlocked(remoteProject.nodes);
            } catch {
                // 素材预检失败不阻断云端最新画布恢复，保持原媒体引用等待后续核实。
            }
            assertSession();

            const localAfterFetch = ports.canvas.getProjects().find((project) => project.id === targetId);
            let boundRemoteProject: CanvasProject = {
                ...remoteProject,
                viewport: localAfterFetch?.viewport || remoteProject.viewport || { x: 0, y: 0, k: 1 },
            };
            const boundRemote = mediaAssets.bindNodes({
                canvasId: targetId,
                previousNodes: localAfterFetch?.nodes || [],
                nodes: boundRemoteProject.nodes,
                source: "remote",
                allowRegister: false,
            });
            if (boundRemote.changedNodeIds.length) {
                boundRemoteProject = { ...boundRemoteProject, nodes: boundRemote.nodes };
            }
            // remoteContentHash 必须在 mediaAssets.bindNodes 补写 assetId 之后计算，避免基线哈希漂移。
            const hash = await canvasContentHash(boundRemoteProject);
            assertSession();
            const cleanRemoteBaseline: CanvasProject = {
                ...boundRemoteProject,
                remoteContentHash: hash,
            };

            const hasLocalEditsSinceStart = (): boolean => {
                if (!startSnapshot) return false;
                const latest = ports.canvas.getProjects().find((project) => project.id === targetId);
                if (!latest) return false;
                const currentVersion = state.readLocalVersion(targetId);
                if (startLocalVersion !== undefined && currentVersion !== undefined && currentVersion === startLocalVersion) {
                    return false;
                }
                return !sameCanvasContent(startSnapshot, latest);
            };

            const buildResolvedProject = (
                latestLocal: CanvasProject | undefined,
                textMerger?: Awaited<ReturnType<typeof loadCanvasTextMerger>>,
            ): CanvasProject => {
                if (!startSnapshot || !latestLocal || !textMerger || sameCanvasContent(startSnapshot, latestLocal)) {
                    return {
                        ...cleanRemoteBaseline,
                        viewport: latestLocal?.viewport || cleanRemoteBaseline.viewport,
                    };
                }
                const rebased = rebaseCanvasLocalEdits(startSnapshot, cleanRemoteBaseline, latestLocal, textMerger);
                let mergedProject: CanvasProject = {
                    ...rebased,
                    viewport: latestLocal.viewport || cleanRemoteBaseline.viewport,
                    remoteContentHash: hash,
                };
                const boundMerged = mediaAssets.bindNodes({
                    canvasId: targetId,
                    previousNodes: latestLocal.nodes,
                    nodes: mergedProject.nodes,
                    source: "remote",
                    allowRegister: false,
                });
                if (boundMerged.changedNodeIds.length) {
                    mergedProject = { ...mergedProject, nodes: boundMerged.nodes };
                }
                return mergedProject;
            };

            // 先持久化清理 IndexedDB 中的阻塞 journal；写盘失败提前抛出，绝不提前破坏内存 pendingCanvasMutations 与 Store。
            if (state.pendingCanvasMutations.has(targetId)) {
                const remainingMutations = new Map(state.pendingCanvasMutations);
                remainingMutations.delete(targetId);
                await writePendingCanvasMutationJournal(storage, remainingMutations, {
                    previousIds: new Set(state.pendingCanvasMutations.keys()),
                    dirtyIds: new Set(),
                });
                assertSession();
            }

            // journal 落盘完成后（覆写 Store 之前）重新检查最新本地项目与版本号：
            // 无论新编辑发生在远端拉取期还是 journal 写盘期，先加载文本合并器，再于零 await 同步临界区内三方合并。
            let textMerger: Awaited<ReturnType<typeof loadCanvasTextMerger>> | undefined;
            if (hasLocalEditsSinceStart()) {
                textMerger = await loadCanvasTextMerger();
                assertSession();
            }

            // 同步临界区（零 await）：读取此刻最新本地快照并先校验拉取/写盘期间是否已被删除，绝不原地复活已删画布。
            const latestLocalBeforeCommit = ports.canvas.getProjects().find((project) => project.id === targetId);
            const deletedDuringResolve =
                (Boolean(startSnapshot) && !latestLocalBeforeCommit) ||
                state.confirmedRemoteDeletions.has(targetId) ||
                canvasOps.listPendingCanvasDeletes().some((entry) => entry.projectId === targetId);
            if (deletedDuringResolve) {
                state.deletePendingCanvasMutation(targetId);
                state.deferredCanvasRefreshes.delete(targetId);
                state.invalidateProjectCleanMarker(targetId);
                state.acknowledgedProjects.delete(targetId);
                state.verifiedProjects.delete(targetId);
                void canvasEditLeases.releaseAll(targetId);
                state.setSaveStatus(targetId, "idle");
                await state.persistConfirmedCanvasBaselines(scope, assertSession);
                state.notifyOutboxListeners();
                return;
            }

            const resolvedProject = buildResolvedProject(latestLocalBeforeCommit, textMerger);
            const hasPreservedNewEdits = !sameCanvasContent(cleanRemoteBaseline, resolvedProject);

            state.deletePendingCanvasMutation(targetId);
            state.deferredCanvasRefreshes.delete(targetId);
            state.invalidateProjectCleanMarker(targetId);
            void canvasEditLeases.releaseAll(targetId);

            state.setAcknowledgedProject(targetId, cleanRemoteBaseline);
            state.verifiedProjects.add(targetId);
            // 无论是否保留新编辑，都由本流程显式决定是否入队排同步，防止 Store 订阅回调同步触发多余的 pending/400ms 排同步。
            silentStoreWriteProjectIds.add(targetId);
            try {
                runWithCanvasChangeOrigin({ kind: "remote" }, () => {
                    ports.canvas.updateProjects((projects) =>
                        projects.some((item) => item.id === targetId)
                            ? projects.map((item) => (item.id === targetId ? resolvedProject : item))
                            : [...projects, resolvedProject],
                    );
                });
            } finally {
                silentStoreWriteProjectIds.delete(targetId);
            }

            if (hasPreservedNewEdits) {
                state.enqueueDirtyProjects([resolvedProject]);
                state.setSaveStatus(targetId, "pending");
                await state.persistPendingCanvasMutationJournal(scope, assertSession);
            } else {
                const acknowledged = state.acknowledgedProjects.get(targetId);
                if (acknowledged) {
                    state.markProjectCleanAgainstBaseline(targetId, resolvedProject, acknowledged);
                }
                state.setSaveStatus(targetId, "saved");
            }

            await ports.canvas.flushPersistence();
            assertSession();
            await state.persistConfirmedCanvasBaselines(scope, assertSession);
            if (hasPreservedNewEdits) {
                scheduleRemoteUserDataSync();
            }
            void appQueryClient.invalidateQueries({ queryKey: ["canvas-library"] });
            state.notifyOutboxListeners();
        });
    }

    function resetRemoteUserDataSync() {
        cachedOutboxSnapshot = null;
        silentStoreWriteProjectIds.clear();
        state.reset();
    }

    return {
        remoteUserDataRetryDelay,
        hasRemoteUserDataSyncSession: state.hasRemoteUserDataSyncSession,
        hasPendingCanvasProjectChanges: state.hasPendingCanvasProjectChanges,
        setRemoteUserDataSyncEnabled,
        withRemoteUserDataSyncExclusive: state.withRemoteUserDataSyncExclusive,
        initializeRemoteUserDataSession,
        syncRemoteUserData,
        saveRemoteUserDataNow,
        saveRemoteCanvasIfDirty,
        scheduleRemoteUserDataSync,
        installRemoteUserDataAutoSync,
        resetRemoteUserDataSync,
        subscribeRemoteUserDataReady: state.subscribeReady,
        getCanvasSyncOutboxSnapshot,
        subscribeCanvasSyncOutbox,
        resolveCanvasConflictWithRemote,
        ...canvasOps,
    };
}

export type UserDataSyncService = ReturnType<typeof createUserDataSync>;
