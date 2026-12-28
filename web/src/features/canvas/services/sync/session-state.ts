import { currentAccountId } from "@/shared/auth/session-snapshot";
import { sameCanvasContent } from "@/features/canvas/lib/canvas-content";
import { buildCanvasOperations } from "@/features/canvas/lib/canvas-operations";
import { canvasEditLeases } from "@/features/canvas/services/canvas-edit-leases";
import {
    createCanvasMutationId,
    readConfirmedCanvasBaselinesWithFormat,
    readPendingCanvasMutationJournal,
    resetCorruptCanvasMutationJournal,
    writeConfirmedCanvasBaselines,
    writePendingCanvasMutationJournal,
    type PendingCanvasMutation,
    type ShardedSyncStorage,
} from "@/features/canvas/services/sync/mutations";
import { loadConfirmedRemoteCanvasDeletions, type ConfirmedRemoteCanvasDeletion } from "@/features/canvas/services/sync/remote-delete";
import { CanvasSyncBlockedError } from "@/features/canvas/services/sync/retry";
import { createSyncExclusiveRunner } from "@/features/canvas/services/sync/session";
import { recordClientDiagnostic } from "@/shared/lib/client-diagnostics";
import { scopedIndexedDbStorage } from "@/shared/lib/indexed-db-storage";
import { getActiveUserScope } from "@/shared/lib/user-scope";
import type { Asset } from "@/shared/types/asset";
import type { CanvasProject } from "@/shared/types/canvas";
import type { AssetStatePort, CanvasStatePort } from "@/shared/types/state-ports";

type RemoteUserDataPhase = "inactive" | "hydrating" | "ready" | "failed";

type CleanSnapshotMarker = {
    projectRef: CanvasProject;
    baselineRef: CanvasProject;
    localVersion?: number;
};

/**
 * 账号同步共享会话状态（单一数据源）：
 * - 彻底消除 `user-data-sync.ts` 中 `let canvasOps!` 延迟回填与双向依赖；
 * - 集中维护按 `projectId` 增量分键持久化的基线（`baseline:<id>`）与日志（`journal:<id>`）；
 * - 结合 `localVersion` 脏标记与对象引用快速短路判定，避免每次画布编辑全账号递归 `canonicalize()`。
 */
export function createSyncSessionState(ports: { canvas: CanvasStatePort; asset: AssetStatePort }) {
    let activeRemoteUserId = "";
    let phase: RemoteUserDataPhase = "inactive";
    let sessionEpoch = 0;
    let incrementalSession = false;
    let syncEnabled = false;
    let syncTimer: number | null = null;
    let syncPromise: Promise<void> | null = null;
    let syncQueued = false;
    let autoSyncQueued = false;
    let syncRetryAttempt = 0;
    let pendingJournalScope = "";
    let pendingJournalLoaded = false;

    const remoteExclusive = createSyncExclusiveRunner();
    const pendingCanvasMutations = new Map<string, PendingCanvasMutation>();
    const deferredCanvasRefreshes = new Map<string, number>();
    const acknowledgedProjects = new Map<string, CanvasProject>();
    const acknowledgedAssets = new Map<string, Asset>();
    const confirmedRemoteDeletions = new Map<string, ConfirmedRemoteCanvasDeletion>();
    const readyListeners = new Set<() => void | Promise<void>>();
    const outboxListeners = new Set<() => void>();
    const lastDiagnosticSignatureByProject = new Map<string, string>();
    const verifiedProjects = new Set<string>();
    const remoteProjectLoadPromises = new Map<string, { request: Promise<CanvasProject | undefined> }>();

    // 分键增量持久化追踪：只重序列化实际新增/修改的 projectId，不整包 stringify 全账号所有画布。
    let persistedJournalIds = new Set<string>();
    const dirtyJournalIds = new Set<string>();
    let persistedBaselineIds = new Set<string>();
    const dirtyBaselineIds = new Set<string>();

    // O(1) 内容干净缓存：记录已与 baseline 核对一致的 `(projectRef, localVersion)`，避免重复全量 canonicalize。
    const cleanProjectMarkers = new Map<string, CleanSnapshotMarker>();

    const readLocalVersion = (projectId: string): number | undefined =>
        typeof ports.canvas.getProjectLocalVersion === "function" ? ports.canvas.getProjectLocalVersion(projectId) : undefined;

    function notifyOutboxListeners() {
        for (const listener of outboxListeners) {
            try {
                listener();
            } catch {
                // 忽略单个订阅方异常，避免影响其他监听者。
            }
        }
    }

    function subscribeOutbox(listener: () => void) {
        outboxListeners.add(listener);
        return () => {
            outboxListeners.delete(listener);
        };
    }

    function setSaveStatus(id: string, status: "idle" | "pending" | "saving" | "saved" | "error" | "conflict", detail?: string) {
        ports.canvas.setSaveStatus(id, status, detail);
        if (status === "error" || status === "conflict") {
            const message = detail || (status === "conflict" ? "画布同步冲突" : "画布同步异常");
            const signature = `${status}:${message}`;
            if (lastDiagnosticSignatureByProject.get(id) !== signature) {
                lastDiagnosticSignatureByProject.set(id, signature);
                recordClientDiagnostic({
                    level: "error",
                    category: "sync",
                    code: status,
                    projectId: id,
                    message,
                });
            }
        } else {
            lastDiagnosticSignatureByProject.delete(id);
        }
        notifyOutboxListeners();
    }

    function hasRemoteUserDataSyncSession() {
        return Boolean(activeRemoteUserId) && phase === "ready";
    }

    function withRemoteUserDataSyncExclusive<T>(operation: () => Promise<T>): Promise<T> {
        return remoteExclusive.run(operation);
    }

    function markProjectCleanAgainstBaseline(projectId: string, project: CanvasProject, baseline: CanvasProject) {
        cleanProjectMarkers.set(projectId, {
            projectRef: project,
            baselineRef: baseline,
            localVersion: readLocalVersion(projectId),
        });
    }

    function invalidateProjectCleanMarker(projectId: string) {
        cleanProjectMarkers.delete(projectId);
    }

    function isProjectMatchingBaseline(project: CanvasProject, baseline: CanvasProject | undefined): boolean {
        if (!baseline) return false;
        const marker = cleanProjectMarkers.get(project.id);
        if (marker && marker.baselineRef === baseline) {
            if (marker.projectRef === project) return true;
            const currentVersion = readLocalVersion(project.id);
            // 同一个 localVersion 说明仅有 viewport 等非内容变更，O(1) 判定干净。
            if (currentVersion !== undefined && marker.localVersion !== undefined && currentVersion === marker.localVersion) {
                return true;
            }
        }
        const same = sameCanvasContent(baseline, project);
        if (same) markProjectCleanAgainstBaseline(project.id, project, baseline);
        else cleanProjectMarkers.delete(project.id);
        return same;
    }

    function setAcknowledgedProject(projectId: string, project: CanvasProject, options: { keepHigherRevision?: boolean } = {}) {
        if (options.keepHigherRevision) {
            const previous = acknowledgedProjects.get(projectId);
            if (previous && (previous.revision ?? 0) > (project.revision ?? 0)) return;
        }
        const cloned = structuredClone(project);
        acknowledgedProjects.set(projectId, cloned);
        dirtyBaselineIds.add(projectId);
        cleanProjectMarkers.delete(projectId);
    }

    function deleteAcknowledgedProject(projectId: string): boolean {
        cleanProjectMarkers.delete(projectId);
        dirtyBaselineIds.delete(projectId);
        return acknowledgedProjects.delete(projectId);
    }

    function setPendingCanvasMutation(projectId: string, entry: PendingCanvasMutation) {
        pendingCanvasMutations.set(projectId, entry);
        dirtyJournalIds.add(projectId);
        cleanProjectMarkers.delete(projectId);
        notifyOutboxListeners();
    }

    function deletePendingCanvasMutation(projectId: string): boolean {
        dirtyJournalIds.delete(projectId);
        const deleted = pendingCanvasMutations.delete(projectId);
        if (deleted) notifyOutboxListeners();
        return deleted;
    }

    function markPendingCanvasMutationDirty(projectId: string) {
        if (pendingCanvasMutations.has(projectId)) {
            dirtyJournalIds.add(projectId);
            notifyOutboxListeners();
        }
    }

    function hasPendingCanvasProjectChanges(projectId: string): boolean {
        if (!projectId) return false;
        if (syncPromise || pendingCanvasMutations.has(projectId)) return true;
        const project = ports.canvas.getProjects().find((item) => item.id === projectId);
        if (!project) return false;
        return !isProjectMatchingBaseline(project, acknowledgedProjects.get(projectId));
    }

    function enqueueDirtyProjects(projects: CanvasProject[]) {
        for (const project of projects) {
            // 已确认远端删除的旧 ID 禁止自动重建复活。
            if (confirmedRemoteDeletions.has(project.id)) continue;
            // 已排队的快照只用于原样提交和重放。期间新编辑由回执基于该快照重新入队。
            if (pendingCanvasMutations.has(project.id)) continue;
            const baseline = acknowledgedProjects.get(project.id);
            if (baseline && isProjectMatchingBaseline(project, baseline)) continue;
            const operations = buildCanvasOperations(baseline, project);
            if (!operations.length) {
                if (baseline) markProjectCleanAgainstBaseline(project.id, project, baseline);
                continue;
            }
            setPendingCanvasMutation(
                project.id,
                structuredClone({
                    projectId: project.id,
                    request: {
                        mutationId: createCanvasMutationId(),
                        baseRevision: baseline?.revision,
                        operations,
                    },
                    baseline,
                    prepared: project,
                    localPrepared: project,
                    createdAt: new Date().toISOString(),
                }),
            );
            setSaveStatus(project.id, "pending");
        }
    }

    async function loadConfirmedRemoteDeletionsForScope(scope = getActiveUserScope(), epoch = sessionEpoch) {
        const entries = await loadConfirmedRemoteCanvasDeletions(scopedIndexedDbStorage(scope));
        if (epoch !== sessionEpoch || scope !== getActiveUserScope()) return false;
        for (const entry of entries) confirmedRemoteDeletions.set(entry.projectId, entry);
        return true;
    }

    async function loadPendingCanvasMutationJournal(scope = getActiveUserScope()) {
        if (pendingJournalLoaded && pendingJournalScope === scope) return;
        pendingJournalScope = scope;
        pendingJournalLoaded = false;
        pendingCanvasMutations.clear();
        dirtyJournalIds.clear();
        persistedJournalIds.clear();
        const epoch = sessionEpoch;
        const storage = scopedIndexedDbStorage(scope) as ShardedSyncStorage;
        let parsed: Awaited<ReturnType<typeof readPendingCanvasMutationJournal>>;
        try {
            parsed = await readPendingCanvasMutationJournal(storage);
        } catch {
            if (epoch !== sessionEpoch || scope !== getActiveUserScope()) return;
            await resetCorruptCanvasMutationJournal(storage);
            if (epoch !== sessionEpoch || scope !== getActiveUserScope()) return;
            pendingCanvasMutations.clear();
            pendingJournalLoaded = true;
            return;
        }
        if (epoch !== sessionEpoch || scope !== getActiveUserScope()) return;
        const { entries, repaired, sharded } = parsed;
        let filtered = false;
        for (const entry of entries) {
            if (confirmedRemoteDeletions.has(entry.projectId)) {
                filtered = true;
                continue;
            }
            pendingCanvasMutations.set(entry.projectId, entry);
            if (sharded) persistedJournalIds.add(entry.projectId);
            else dirtyJournalIds.add(entry.projectId);
        }
        if (repaired || filtered) {
            for (const id of pendingCanvasMutations.keys()) dirtyJournalIds.add(id);
            await persistPendingCanvasMutationJournal(scope);
        }
        pendingJournalLoaded = true;
        notifyOutboxListeners();
    }

    async function persistPendingCanvasMutationJournal(scope = getActiveUserScope(), assertSession?: () => void) {
        const token = currentAccountId();
        const assertScope = () => {
            assertSession?.();
            if (scope !== getActiveUserScope() || (token && token !== currentAccountId())) {
                throw new CanvasSyncBlockedError("账号已切换，已停止旧会话保存", "session_changed");
            }
        };
        assertScope();
        const storage = scopedIndexedDbStorage(scope) as ShardedSyncStorage;
        // 若直接通过 Map.set 修改或新增而未经过脏集标记，补齐未落盘过的新 ID。
        const effectiveDirty = new Set(dirtyJournalIds);
        for (const id of pendingCanvasMutations.keys()) {
            if (!persistedJournalIds.has(id)) effectiveDirty.add(id);
        }
        const nextPersisted = await writePendingCanvasMutationJournal(storage, pendingCanvasMutations, {
            previousIds: persistedJournalIds,
            dirtyIds: effectiveDirty,
        });
        assertScope();
        persistedJournalIds = nextPersisted;
        dirtyJournalIds.clear();
        notifyOutboxListeners();
    }

    async function loadConfirmedCanvasBaselines() {
        const epoch = sessionEpoch;
        const scope = getActiveUserScope();
        const storage = scopedIndexedDbStorage(scope) as ShardedSyncStorage;
        let loaded: Awaited<ReturnType<typeof readConfirmedCanvasBaselinesWithFormat>>;
        try {
            loaded = await readConfirmedCanvasBaselinesWithFormat(storage);
        } catch {
            if (epoch !== sessionEpoch || scope !== getActiveUserScope()) return;
            acknowledgedProjects.clear();
            dirtyBaselineIds.clear();
            persistedBaselineIds.clear();
            cleanProjectMarkers.clear();
            return;
        }
        if (epoch !== sessionEpoch || scope !== getActiveUserScope()) return;
        acknowledgedProjects.clear();
        dirtyBaselineIds.clear();
        persistedBaselineIds.clear();
        cleanProjectMarkers.clear();
        let filtered = false;
        for (const project of loaded.projects) {
            if (!project?.id) continue;
            if (confirmedRemoteDeletions.has(project.id)) {
                filtered = true;
                continue;
            }
            acknowledgedProjects.set(project.id, structuredClone(project));
            if (loaded.sharded) persistedBaselineIds.add(project.id);
            else dirtyBaselineIds.add(project.id);
        }
        if (filtered) await persistConfirmedCanvasBaselines(scope);
    }

    async function persistConfirmedCanvasBaselines(scope = getActiveUserScope(), assertSession?: () => void) {
        const token = currentAccountId();
        const assertScope = () => {
            assertSession?.();
            if (scope !== getActiveUserScope() || (token && token !== currentAccountId())) {
                throw new CanvasSyncBlockedError("账号已切换，已停止旧会话保存", "session_changed");
            }
        };
        assertScope();
        const storage = scopedIndexedDbStorage(scope) as ShardedSyncStorage;
        const effectiveDirty = new Set(dirtyBaselineIds);
        for (const id of acknowledgedProjects.keys()) {
            if (!persistedBaselineIds.has(id)) effectiveDirty.add(id);
        }
        const nextPersisted = await writeConfirmedCanvasBaselines(storage, acknowledgedProjects, {
            previousIds: persistedBaselineIds,
            dirtyIds: effectiveDirty,
        });
        assertScope();
        persistedBaselineIds = nextPersisted;
        dirtyBaselineIds.clear();
    }

    function notifyReady() {
        for (const listener of readyListeners) {
            void Promise.resolve().then(listener).catch(() => undefined);
        }
    }

    function subscribeReady(listener: () => void | Promise<void>) {
        readyListeners.add(listener);
        if (hasRemoteUserDataSyncSession()) void Promise.resolve().then(listener).catch(() => undefined);
        return () => {
            readyListeners.delete(listener);
        };
    }

    function clearSyncTimer() {
        if (syncTimer !== null) {
            window.clearTimeout(syncTimer);
            syncTimer = null;
        }
    }

    function reset() {
        sessionEpoch += 1;
        remoteExclusive.reset();
        syncPromise = null;
        canvasEditLeases.reset();
        activeRemoteUserId = "";
        phase = "inactive";
        acknowledgedAssets.clear();
        acknowledgedProjects.clear();
        confirmedRemoteDeletions.clear();
        pendingCanvasMutations.clear();
        deferredCanvasRefreshes.clear();
        verifiedProjects.clear();
        remoteProjectLoadPromises.clear();
        persistedJournalIds.clear();
        dirtyJournalIds.clear();
        persistedBaselineIds.clear();
        dirtyBaselineIds.clear();
        cleanProjectMarkers.clear();
        lastDiagnosticSignatureByProject.clear();
        incrementalSession = false;
        pendingJournalScope = "";
        pendingJournalLoaded = false;
        clearSyncTimer();
        syncRetryAttempt = 0;
        syncQueued = false;
        autoSyncQueued = false;
        notifyOutboxListeners();
    }

    return {
        get activeRemoteUserId() {
            return activeRemoteUserId;
        },
        set activeRemoteUserId(value: string) {
            activeRemoteUserId = value;
        },
        get phase() {
            return phase;
        },
        set phase(value: RemoteUserDataPhase) {
            if (phase === value) return;
            phase = value;
            notifyOutboxListeners();
        },
        get sessionEpoch() {
            return sessionEpoch;
        },
        get incrementalSession() {
            return incrementalSession;
        },
        set incrementalSession(value: boolean) {
            incrementalSession = value;
        },
        get syncEnabled() {
            return syncEnabled;
        },
        set syncEnabled(value: boolean) {
            syncEnabled = value;
        },
        get syncTimer() {
            return syncTimer;
        },
        set syncTimer(value: number | null) {
            syncTimer = value;
        },
        get syncPromise() {
            return syncPromise;
        },
        set syncPromise(value: Promise<void> | null) {
            if (syncPromise === value) return;
            syncPromise = value;
            notifyOutboxListeners();
        },
        get syncQueued() {
            return syncQueued;
        },
        set syncQueued(value: boolean) {
            if (syncQueued === value) return;
            syncQueued = value;
            notifyOutboxListeners();
        },
        get autoSyncQueued() {
            return autoSyncQueued;
        },
        set autoSyncQueued(value: boolean) {
            autoSyncQueued = value;
        },
        get syncRetryAttempt() {
            return syncRetryAttempt;
        },
        set syncRetryAttempt(value: number) {
            if (syncRetryAttempt === value) return;
            syncRetryAttempt = value;
            notifyOutboxListeners();
        },
        pendingCanvasMutations,
        deferredCanvasRefreshes,
        acknowledgedProjects,
        acknowledgedAssets,
        confirmedRemoteDeletions,
        verifiedProjects,
        remoteProjectLoadPromises,
        setSaveStatus,
        hasRemoteUserDataSyncSession,
        withRemoteUserDataSyncExclusive,
        readLocalVersion,
        isProjectMatchingBaseline,
        markProjectCleanAgainstBaseline,
        invalidateProjectCleanMarker,
        setAcknowledgedProject,
        deleteAcknowledgedProject,
        setPendingCanvasMutation,
        deletePendingCanvasMutation,
        markPendingCanvasMutationDirty,
        hasPendingCanvasProjectChanges,
        enqueueDirtyProjects,
        loadConfirmedRemoteDeletionsForScope,
        loadPendingCanvasMutationJournal,
        persistPendingCanvasMutationJournal,
        loadConfirmedCanvasBaselines,
        persistConfirmedCanvasBaselines,
        notifyReady,
        subscribeReady,
        notifyOutboxListeners,
        subscribeOutbox,
        clearSyncTimer,
        reset,
    };
}
