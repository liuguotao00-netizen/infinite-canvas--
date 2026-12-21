import { currentAccountId } from "@/shared/auth/session-snapshot";
/**
 * 账号数据同步（对齐影策 user-data-sync 合同）：
 * exclusive → initialize → saveNow(媒体→素材→画布 journal ops) → autoSync / lease proofs。
 */
"use client";

import { sameCanvasContent } from "@/features/canvas/lib/canvas-content";


import { getActiveUserScope } from "@/shared/lib/user-scope";
import { scopedIndexedDbStorage } from "@/shared/lib/indexed-db-storage";

import { ApiError } from "@/shared/api/client";
import { getRemoteUserDataSnapshot } from "@/shared/api/user-data";

import { canvasEditLeases } from "@/features/canvas/services/canvas-edit-leases";


import type { CanvasProject } from "@/shared/types/canvas";
import type { Asset } from "@/shared/types/asset";
import type { AssetStatePort, CanvasStatePort } from "@/shared/types/state-ports";
import { buildCanvasOperations } from "@/features/canvas/lib/canvas-operations";
import { applyRemoteAssetAcknowledgements, mergeRemoteCanvasSnapshot } from "@/features/canvas/services/sync/hydrate";
import { CANVAS_CONFIRMED_BASELINES_KEY, CANVAS_MUTATION_JOURNAL_KEY, createCanvasMutationId, parsePendingCanvasMutationJournal, quarantineCorruptCanvasMutationJournal, serializePendingCanvasMutations, type PendingCanvasMutation } from "@/features/canvas/services/sync/mutations";
import { isRetryableRemoteSyncError, remoteUserDataRetryDelay } from "@/features/canvas/services/sync/retry";
import { createSyncExclusiveRunner } from "@/features/canvas/services/sync/session";
import { createUserDataSyncCanvasOps } from "@/features/canvas/services/user-data-sync-canvas";
import { createUserDataSyncPipeline } from "@/features/canvas/services/user-data-sync-pipeline";

type RemoteUserDataPhase = "inactive" | "hydrating" | "ready" | "failed";


/**
 * 账号数据同步运行时：所有端口与内部状态都归属该实例，不依赖全局 bridge。
 * 组合根在 store 初始化后创建并注入 CanvasStatePort / AssetStatePort。
 */
export function createUserDataSync(ports: { canvas: CanvasStatePort; asset: AssetStatePort }) {
    let activeRemoteUserId = "";
    let remoteUserDataPhase: RemoteUserDataPhase = "inactive";
    let sessionEpoch = 0;
    const remoteExclusive = createSyncExclusiveRunner();
    let syncTimer: number | null = null;
    let syncPromise: Promise<void> | null = null;
    let syncQueued = false;
    let autoSyncQueued = false;
    let syncRetryAttempt = 0;
    let subscriptionsInstalled = false;
    let syncEnabled = false;
    let pendingJournalScope = "";
    let pendingJournalLoaded = false;

    const pendingCanvasMutations = new Map<string, PendingCanvasMutation>();
    const acknowledgedProjects = new Map<string, CanvasProject>();
    const acknowledgedAssets = new Map<string, Asset>();
    const readyListeners = new Set<() => void | Promise<void>>();
    let incrementalSession = false;
    const verifiedProjects = new Set<string>();
    const remoteProjectLoadPromises = new Map<string, { request: Promise<CanvasProject | undefined> }>();

    function setSaveStatus(id: string, status: "idle" | "pending" | "saving" | "saved" | "error" | "conflict", detail?: string) {
        ports.canvas.setSaveStatus(id, status, detail);
    }

    function hasRemoteUserDataSyncSession() {
        return Boolean(activeRemoteUserId) && remoteUserDataPhase === "ready";
    }

    function setRemoteUserDataSyncEnabled(enabled: boolean) {
        syncEnabled = enabled;
        if (enabled && hasRemoteUserDataSyncSession()) scheduleRemoteUserDataSync();
    }

    function withRemoteUserDataSyncExclusive<T>(operation: () => Promise<T>): Promise<T> {
        return remoteExclusive.run(operation);
    }

    function requireRemoteUserDataBaseline() {
        if (!activeRemoteUserId || remoteUserDataPhase !== "ready") {
            throw new Error("云端同步会话尚未建立，当前内容已保留在本地");
        }
    }

    async function loadPendingCanvasMutationJournal(scope = getActiveUserScope()) {
        if (pendingJournalLoaded && pendingJournalScope === scope) return;
        pendingJournalScope = scope;
        pendingJournalLoaded = false;
        pendingCanvasMutations.clear();
        const epoch = sessionEpoch;
        const raw = await scopedIndexedDbStorage(scope).getItem(CANVAS_MUTATION_JOURNAL_KEY);
        if (epoch !== sessionEpoch || scope !== getActiveUserScope()) return;
        if (!raw) {
            pendingJournalLoaded = true;
            return;
        }
        const storage = scopedIndexedDbStorage(scope);
        let parsed: ReturnType<typeof parsePendingCanvasMutationJournal>;
        try {
            parsed = parsePendingCanvasMutationJournal(raw);
        } catch (error) {
            // 严格格式不兼容旧记录：先隔离备份原始 journal，再重建为空版本继续会话。
            await quarantineCorruptCanvasMutationJournal(storage, raw, error);
            if (epoch !== sessionEpoch || scope !== getActiveUserScope()) return;
            pendingCanvasMutations.clear();
            pendingJournalLoaded = true;
            return;
        }
        const { entries, repaired } = parsed;
        for (const entry of entries) pendingCanvasMutations.set(entry.projectId, entry);
        if (repaired) await persistPendingCanvasMutationJournal();
        pendingJournalLoaded = true;
    }

    async function persistPendingCanvasMutationJournal() {
        await scopedIndexedDbStorage(getActiveUserScope()).setItem(CANVAS_MUTATION_JOURNAL_KEY, serializePendingCanvasMutations(pendingCanvasMutations.values()));
    }

    async function loadConfirmedCanvasBaselines() {
        acknowledgedProjects.clear();
        const raw = await scopedIndexedDbStorage(getActiveUserScope()).getItem(CANVAS_CONFIRMED_BASELINES_KEY);
        if (!raw) return;
        try {
            const entries = JSON.parse(raw) as CanvasProject[];
            if (!Array.isArray(entries)) return;
            for (const project of entries) {
                if (project?.id) acknowledgedProjects.set(project.id, project);
            }
        } catch {
            /* rebuild from snapshot */
        }
    }

    async function persistConfirmedCanvasBaselines() {
        await scopedIndexedDbStorage(getActiveUserScope()).setItem(CANVAS_CONFIRMED_BASELINES_KEY, JSON.stringify([...acknowledgedProjects.values()]));
    }

    function enqueueDirtyProjects(projects: CanvasProject[]) {
        for (const project of projects) {
            if (pendingCanvasMutations.has(project.id)) {
                const pending = pendingCanvasMutations.get(project.id)!;
                const baseline = pending.baseline || acknowledgedProjects.get(project.id);
                const operations = buildCanvasOperations(baseline, project);
                if (!operations.length) {
                    pendingCanvasMutations.delete(project.id);
                    continue;
                }
                pending.prepared = project;
                pending.localPrepared = project;
                pending.request = {
                    mutationId: pending.request.mutationId,
                    operations,
                };
                setSaveStatus(project.id, "pending");
                continue;
            }
            const baseline = acknowledgedProjects.get(project.id);
            if (baseline && sameCanvasContent(baseline, project)) continue;
            const operations = buildCanvasOperations(baseline, project);
            if (!operations.length) continue;
            pendingCanvasMutations.set(project.id, {
                projectId: project.id,
                request: {
                    mutationId: createCanvasMutationId(),
                    operations,
                },
                baseline,
                prepared: project,
                localPrepared: project,
                createdAt: new Date().toISOString(),
            });
            setSaveStatus(project.id, "pending");
        }
    }

    async function initializeRemoteUserDataSession(userId: string) {
        await withRemoteUserDataSyncExclusive(async () => {
            activeRemoteUserId = userId;
            remoteUserDataPhase = "hydrating";
            const epoch = sessionEpoch;
            try {
                await canvasOps.loadPendingCanvasDeletes();
                await loadPendingCanvasMutationJournal();
                await loadConfirmedCanvasBaselines();
                if (epoch !== sessionEpoch) return;

                for (const project of ports.canvas.getProjects()) {
                    if (!acknowledgedProjects.has(project.id) && typeof project.revision === "number") {
                        acknowledgedProjects.set(project.id, project);
                    }
                }
                for (const pending of pendingCanvasMutations.values()) {
                    if (pending.baseline) acknowledgedProjects.set(pending.projectId, pending.baseline);
                }
                if (epoch !== sessionEpoch) return;
                remoteUserDataPhase = "ready";
                notifyReady();
                void canvasOps.retryPendingCanvasDeletes().then(() => scheduleRemoteUserDataSync());
                if (pendingCanvasMutations.size) scheduleRemoteUserDataSync();
                else {
                    const dirty = ports.canvas.getProjects().some((project) => {
                        const baseline = acknowledgedProjects.get(project.id);
                        return !baseline || !sameCanvasContent(baseline, project);
                    });
                    if (dirty) scheduleRemoteUserDataSync();
                }
            } catch (error) {
                if (epoch === sessionEpoch) remoteUserDataPhase = "failed";
                throw error;
            }
        });
    }

    async function syncRemoteUserData(userId?: string | null) {
        const uid = userId || activeRemoteUserId;
        if (!uid) return;
        const epoch = sessionEpoch;
        await withRemoteUserDataSyncExclusive(async () => {
            if (epoch !== sessionEpoch) return;
            activeRemoteUserId = uid;
            remoteUserDataPhase = "hydrating";
            try {
                const token = currentAccountId();
                if (!token) throw new Error("请先登录");
                await canvasOps.loadPendingCanvasDeletes();
                await loadPendingCanvasMutationJournal();
                await loadConfirmedCanvasBaselines();
                const snapshot = await getRemoteUserDataSnapshot();
                if (epoch !== sessionEpoch) return;
                const outboxIds = new Set(canvasOps.listPendingCanvasDeletes().map((entry) => entry.projectId));
                const remoteProjects = snapshot.projects.filter((project) => !outboxIds.has(project.id));
                const local = ports.canvas.getProjects();
                const { merged, acknowledgedRemote, dirtyProjects } = mergeRemoteCanvasSnapshot(local.filter((project) => !outboxIds.has(project.id)), remoteProjects);
                for (const remote of acknowledgedRemote) acknowledgedProjects.set(remote.id, remote);
                if (dirtyProjects.length) enqueueDirtyProjects(dirtyProjects);

                ports.canvas.setProjects(merged);
                await applyRemoteAssetAcknowledgements(ports.asset, snapshot.assetRevisions, acknowledgedAssets);
                await persistPendingCanvasMutationJournal();
                await persistConfirmedCanvasBaselines();
                if (epoch !== sessionEpoch) return;
                incrementalSession = true;
                verifiedProjects.clear();
                for (const project of snapshot.projects) verifiedProjects.add(project.id);
                remoteUserDataPhase = "ready";
                notifyReady();
                void canvasOps.retryPendingCanvasDeletes();
                scheduleRemoteUserDataSync();
            } catch (error) {
                if (epoch === sessionEpoch) {
                    remoteUserDataPhase = "failed";
                    ports.asset.setAccountAssetsReady(true);
                    scheduleHydrationRetry();
                }
                throw error;
            }
        });
    }

    const pipeline = createUserDataSyncPipeline({
        ports,
        getSessionEpoch: () => sessionEpoch,
        setSaveStatus,
        pendingCanvasMutations,
        acknowledgedProjects,
        acknowledgedAssets,
        verifiedProjects,
        persistPendingCanvasMutationJournal,
        persistConfirmedCanvasBaselines,
        enqueueDirtyProjects,
        markSyncQueued: () => {
            syncQueued = true;
        },
    });


    async function saveRemoteUserDataNow(input?: string | readonly string[]) {
        if (!syncEnabled && remoteUserDataPhase !== "ready") return;
        requireRemoteUserDataBaseline();
        const epoch = sessionEpoch;
        const operation = withRemoteUserDataSyncExclusive(async () => {
            requireRemoteUserDataBaseline();
            if (epoch !== sessionEpoch) throw new Error("账号已切换，已停止旧会话保存");
            await pipeline.drainRemoteUserDataChanges({ projectId: input });
        });
        syncPromise = operation.then(
            () => undefined,
            () => undefined,
        );
        let failed = false;
        let syncError: unknown;
        try {
            await operation;
            if (epoch === sessionEpoch) syncRetryAttempt = 0;
        } catch (error) {
            failed = true;
            syncError = error;
        } finally {
            syncPromise = null;
            if (epoch === sessionEpoch && (autoSyncQueued || syncQueued)) scheduleRemoteUserDataSync();
        }
        if (failed) {
            if (epoch === sessionEpoch && isRetryableRemoteSyncError(syncError)) scheduleRemoteUserDataRetry(syncError);
            throw syncError;
        }
    }

    function scheduleRemoteUserDataSync() {
        if (!syncEnabled || !activeRemoteUserId || remoteUserDataPhase !== "ready") return;
        if (syncPromise) {
            autoSyncQueued = true;
            return;
        }
        autoSyncQueued = false;
        syncQueued = true;
        if (syncTimer) window.clearTimeout(syncTimer);
        syncTimer = window.setTimeout(() => {
            syncTimer = null;
            syncQueued = false;
            void saveRemoteUserDataNow().catch(() => undefined);
        }, 400);
    }

    function scheduleRemoteUserDataRetry(error?: unknown) {
        if (error && !isRetryableRemoteSyncError(error)) return;
        if (syncTimer) window.clearTimeout(syncTimer);
        const leaseBackoff = error instanceof ApiError && error.reason === "canvas_edit_lease_conflict" ? 1200 : 0;
        const rateLimitBackoff = error instanceof ApiError && error.status === 429 ? 5000 : 0;
        const delay = Math.max(leaseBackoff, rateLimitBackoff, remoteUserDataRetryDelay(syncRetryAttempt++));
        syncTimer = window.setTimeout(() => {
            syncTimer = null;
            scheduleRemoteUserDataSync();
        }, delay);
    }

    function scheduleHydrationRetry() {
        if (syncTimer) window.clearTimeout(syncTimer);
        const delay = remoteUserDataRetryDelay(syncRetryAttempt++);
        const uid = activeRemoteUserId;
        syncTimer = window.setTimeout(() => {
            syncTimer = null;
            if (uid) void syncRemoteUserData(uid).catch(() => undefined);
        }, delay);
    }

    function installRemoteUserDataAutoSync() {
        if (subscriptionsInstalled) return;
        subscriptionsInstalled = true;
        if (typeof window !== "undefined") {
            window.addEventListener("online", () => {
                syncRetryAttempt = 0;
                if (remoteUserDataPhase === "ready") {
                    void canvasOps.retryPendingCanvasDeletes().then(scheduleRemoteUserDataSync);
                } else if (activeRemoteUserId && remoteUserDataPhase === "failed") void syncRemoteUserData(activeRemoteUserId).catch(() => undefined);
            });
        }
        const canvasBridge = ports.canvas;
        let previousProjects = canvasBridge.getProjects();
        canvasBridge.subscribe((projects) => {
            const previous = previousProjects;
            previousProjects = projects;
            if (remoteUserDataPhase !== "ready" || !syncEnabled) return;
            const before = new Map(previous.map((project) => [project.id, project]));
            let dirty = false;
            for (const project of projects) {
                if (!sameCanvasContent(before.get(project.id), project)) {
                    dirty = true;
                    setSaveStatus(project.id, "pending");
                }
            }
            if (dirty) scheduleRemoteUserDataSync();
        });
        ports.asset.subscribe(() => {
            if (remoteUserDataPhase === "ready" && syncEnabled) scheduleRemoteUserDataSync();
        });
    }

    function resetRemoteUserDataSync() {
        sessionEpoch += 1;
        remoteExclusive.reset();
        syncPromise = null;
        canvasEditLeases.reset();
        activeRemoteUserId = "";
        remoteUserDataPhase = "inactive";
        acknowledgedAssets.clear();
        acknowledgedProjects.clear();
        pendingCanvasMutations.clear();
        verifiedProjects.clear();
        remoteProjectLoadPromises.clear();
        incrementalSession = false;
        pendingJournalScope = "";
        pendingJournalLoaded = false;
        if (syncTimer) {
            window.clearTimeout(syncTimer);
            syncTimer = null;
        }
        syncRetryAttempt = 0;
        syncQueued = false;
        autoSyncQueued = false;
    }

    function subscribeRemoteUserDataReady(listener: () => void | Promise<void>) {
        readyListeners.add(listener);
        if (hasRemoteUserDataSyncSession()) void Promise.resolve().then(listener).catch(() => undefined);
        return () => {
            readyListeners.delete(listener);
        };
    }

    function notifyReady() {
        for (const listener of readyListeners) {
            void Promise.resolve().then(listener).catch(() => undefined);
        }
    }

    // 画布/素材远端同步操作拆到独立模块，这里注入共享状态与辅助函数。
    const canvasOps = createUserDataSyncCanvasOps({
        ports,
        getActiveRemoteUserId: () => activeRemoteUserId,
        getSessionEpoch: () => sessionEpoch,
        isIncrementalSession: () => incrementalSession,
        pendingCanvasMutations,
        acknowledgedProjects,
        acknowledgedAssets,
        verifiedProjects,
        remoteProjectLoadPromises,
        setSaveStatus,
        hasRemoteUserDataSyncSession,
        withRemoteUserDataSyncExclusive,
        scheduleRemoteUserDataSync,
        persistPendingCanvasMutationJournal,
        persistConfirmedCanvasBaselines,
    });

    return {
        remoteUserDataRetryDelay,
        hasRemoteUserDataSyncSession,
        setRemoteUserDataSyncEnabled,
        withRemoteUserDataSyncExclusive,
        initializeRemoteUserDataSession,
        syncRemoteUserData,
        saveRemoteUserDataNow,
        scheduleRemoteUserDataSync,
        installRemoteUserDataAutoSync,
        resetRemoteUserDataSync,
        subscribeRemoteUserDataReady,
        ...canvasOps,
    };
}

export type UserDataSyncService = ReturnType<typeof createUserDataSync>;
