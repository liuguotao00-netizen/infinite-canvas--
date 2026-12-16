/**
 * 账号数据同步（对齐影策 user-data-sync 合同）：
 * exclusive → initialize → saveNow(媒体→素材→画布 journal ops) → autoSync / lease proofs。
 */
"use client";

import { canvasContentHash, sameCanvasContent } from "@/lib/canvas/canvas-content";
import { getActiveUserScope } from "@/lib/user-scope";
import { localForageStorageForScope } from "@/lib/localforage-storage";
import { ApiError } from "@/services/api/request";
import {
    applyRemoteCanvasOperations,
    deleteRemoteAssets,
    getRemoteAssetsByIds,
    getRemoteUserDataSnapshot,
    listRemoteAssetsPage,
    upsertRemoteAsset,
    type CanvasOperation,
    type CanvasOperationsRequest,
} from "@/services/api/user-data";
import { parseAssetRecord } from "@/lib/asset-record";
import { canvasEditLeases } from "@/services/canvas-edit-leases";
import { submitCanvasMutationBatches, type CanvasMutationBatchState } from "@/services/canvas-mutation-batches";
import { ensureRemoteResourceReferences } from "@/services/pending-media-sync";
import type { CanvasProject } from "@/app/(user)/canvas/stores/use-canvas-store";
import { flushCanvasStorePersistence, useCanvasStore } from "@/app/(user)/canvas/stores/use-canvas-store";
import { applyRemoteAssetRevisions, useAssetStore, type Asset } from "@/stores/use-asset-store";
import { useUserStore } from "@/stores/use-user-store";

type RemoteUserDataPhase = "inactive" | "hydrating" | "ready" | "failed";

type PendingCanvasMutation = CanvasMutationBatchState & {
    projectId: string;
    baseline?: CanvasProject;
    prepared: CanvasProject;
    editVersions?: Record<string, number>;
    createdAt: string;
};

const JOURNAL_KEY = "mfncanvas:canvas-mutation-journal";
const BASELINE_KEY = "mfncanvas:canvas-confirmed-baselines";
const RETRY_DELAYS_MS = [2_000, 4_000, 8_000, 16_000, 30_000] as const;
const CANVAS_OPERATION_FIELDS = [
    "title",
    "chatSessions",
    "activeChatId",
    "agentConfig",
    "backgroundMode",
    "showImageInfo",
    "sidePanel",
    "agentPanel",
    "autoTitlePending",
    "pendingAgentRequest",
] as const;

let activeRemoteUserId = "";
let remoteUserDataPhase: RemoteUserDataPhase = "inactive";
let sessionEpoch = 0;
let remoteOperationTail: Promise<void> = Promise.resolve();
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

function newCanvasMutationId() {
    if (typeof crypto !== "undefined" && typeof crypto.randomUUID === "function") return crypto.randomUUID();
    return `mut_${Date.now().toString(36)}_${Math.random().toString(36).slice(2, 10)}`;
}

function setSaveStatus(id: string, status: "idle" | "pending" | "saving" | "saved" | "error") {
    useCanvasStore.setState((state) => {
        if (state.saveStatusById[id] === status) return state;
        return { saveStatusById: { ...state.saveStatusById, [id]: status } };
    });
}

export function remoteUserDataRetryDelay(attempt: number) {
    const normalized = Number.isFinite(attempt) ? Math.max(0, Math.floor(attempt)) : 0;
    return RETRY_DELAYS_MS[Math.min(normalized, RETRY_DELAYS_MS.length - 1)];
}

export function hasRemoteUserDataSyncSession() {
    return Boolean(activeRemoteUserId) && remoteUserDataPhase === "ready";
}

export function setRemoteUserDataSyncEnabled(enabled: boolean) {
    syncEnabled = enabled;
    if (enabled && hasRemoteUserDataSyncSession()) scheduleRemoteUserDataSync();
}

export function withRemoteUserDataSyncExclusive<T>(operation: () => Promise<T>): Promise<T> {
    const pending = remoteOperationTail
        .then(
            () => undefined,
            () => undefined,
        )
        .then(operation);
    remoteOperationTail = pending.then(
        () => undefined,
        () => undefined,
    );
    return pending;
}

function requireRemoteUserDataBaseline() {
    if (!activeRemoteUserId || remoteUserDataPhase !== "ready") {
        throw new Error("云端同步会话尚未建立，当前内容已保留在本地");
    }
}

function canvasOperationValue(value: unknown) {
    return value === undefined ? null : value;
}

function canvasOperationValueEqual(left: unknown, right: unknown) {
    return JSON.stringify(left) === JSON.stringify(right);
}

function diffCanvasObject(before: Record<string, unknown>, after: Record<string, unknown>, prefix = "") {
    const patch: Record<string, unknown> = {};
    const previous: Record<string, unknown> = {};
    const keys = [...new Set([...Object.keys(before), ...Object.keys(after)])].sort();
    for (const key of keys) {
        const path = prefix ? `${prefix}.${key}` : key;
        const hasBefore = Object.prototype.hasOwnProperty.call(before, key);
        const hasAfter = Object.prototype.hasOwnProperty.call(after, key);
        const oldValue = before[key];
        const newValue = after[key];
        if (oldValue === undefined && newValue === undefined) continue;
        if (hasBefore && hasAfter && oldValue && newValue && typeof oldValue === "object" && typeof newValue === "object" && !Array.isArray(oldValue) && !Array.isArray(newValue)) {
            const nested = diffCanvasObject(oldValue as Record<string, unknown>, newValue as Record<string, unknown>, path);
            Object.assign(patch, nested.patch);
            Object.assign(previous, nested.previous);
            continue;
        }
        if (canvasOperationValueEqual(canvasOperationValue(oldValue), canvasOperationValue(newValue))) continue;
        previous[path] = canvasOperationValue(oldValue);
        patch[path] = canvasOperationValue(newValue);
    }
    return { patch, previous };
}

export function buildCanvasOperations(base: CanvasProject | undefined, next: CanvasProject): CanvasOperation[] {
    const operations: CanvasOperation[] = [];
    if (!base) {
        operations.push({
            type: "create_canvas",
            id: next.id,
            patch: {
                title: next.title,
                chatSessions: next.chatSessions,
                activeChatId: next.activeChatId,
                agentConfig: next.agentConfig,
                backgroundMode: next.backgroundMode,
                showImageInfo: next.showImageInfo,
                sidePanel: next.sidePanel,
                agentPanel: next.agentPanel,
                autoTitlePending: next.autoTitlePending,
                pendingAgentRequest: next.pendingAgentRequest,
                createdAt: next.createdAt,
                updatedAt: next.updatedAt,
            },
        });
    }
    const baseNodes = new Map((base?.nodes || []).map((node) => [node.id, node]));
    const nextNodes = new Map(next.nodes.map((node) => [node.id, node]));
    for (const node of next.nodes) {
        const previous = baseNodes.get(node.id);
        if (!previous) {
            operations.push({ type: "create_node", node });
            continue;
        }
        const diff = diffCanvasObject(previous as unknown as Record<string, unknown>, node as unknown as Record<string, unknown>);
        if (Object.keys(diff.patch).length) {
            operations.push({ type: "patch_node", id: node.id, patch: diff.patch, before: diff.previous });
        }
    }
    for (const node of base?.nodes || []) {
        if (!nextNodes.has(node.id)) operations.push({ type: "remove_node", id: node.id, expected: node });
    }
    const baseConnections = new Map((base?.connections || []).map((connection) => [connection.id, connection]));
    const nextConnections = new Map(next.connections.map((connection) => [connection.id, connection]));
    for (const connection of next.connections) {
        const previous = baseConnections.get(connection.id);
        if (previous && !canvasOperationValueEqual(previous, connection)) {
            operations.push({ type: "update_connection", id: connection.id, connection, expected: previous });
        } else if (!previous) {
            operations.push({ type: "create_connection", connection });
        }
    }
    for (const connection of base?.connections || []) {
        if (!nextConnections.has(connection.id)) operations.push({ type: "remove_connection", id: connection.id, expected: connection });
    }
    if (!base) return operations;
    for (const field of CANVAS_OPERATION_FIELDS) {
        if ((field === "activeChatId" || field === "pendingAgentRequest") && !base[field] && !next[field]) continue;
        if (field === "chatSessions" && (!base[field] || base[field]?.length === 0) && (!next[field] || next[field]?.length === 0)) continue;
        const previousValue = canvasOperationValue(base[field]);
        const nextValue = canvasOperationValue(next[field]);
        if (!canvasOperationValueEqual(previousValue, nextValue)) {
            operations.push({ type: "set_field", field, value: nextValue, beforeValue: previousValue });
        }
    }
    return operations;
}

async function loadPendingCanvasMutationJournal(scope = getActiveUserScope()) {
    if (pendingJournalLoaded && pendingJournalScope === scope) return;
    pendingJournalScope = scope;
    pendingJournalLoaded = false;
    pendingCanvasMutations.clear();
    const epoch = sessionEpoch;
    const raw = await localForageStorageForScope(scope).getItem(JOURNAL_KEY);
    if (epoch !== sessionEpoch || scope !== getActiveUserScope()) return;
    if (!raw) {
        pendingJournalLoaded = true;
        return;
    }
    const entries = JSON.parse(raw) as PendingCanvasMutation[];
    if (!Array.isArray(entries)) throw new Error("画布待同步记录格式无效，已保留原记录");
    for (const entry of entries) {
        if (!(entry?.projectId && entry.request?.mutationId && Array.isArray(entry.request.operations))) {
            throw new Error("画布待同步请求格式无效，已保留原记录");
        }
        pendingCanvasMutations.set(entry.projectId, entry);
    }
    pendingJournalLoaded = true;
}

async function persistPendingCanvasMutationJournal() {
    await localForageStorageForScope(getActiveUserScope()).setItem(JOURNAL_KEY, JSON.stringify([...pendingCanvasMutations.values()]));
}

async function loadConfirmedCanvasBaselines() {
    acknowledgedProjects.clear();
    const raw = await localForageStorageForScope(getActiveUserScope()).getItem(BASELINE_KEY);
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
    await localForageStorageForScope(getActiveUserScope()).setItem(BASELINE_KEY, JSON.stringify([...acknowledgedProjects.values()]));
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
            pending.request = {
                mutationId: pending.request.mutationId,
                ...(baseline && typeof baseline.revision === "number" ? { baseRevision: baseline.revision } : {}),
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
                mutationId: newCanvasMutationId(),
                ...(baseline && typeof baseline.revision === "number" ? { baseRevision: baseline.revision } : {}),
                operations,
            },
            baseline,
            prepared: project,
            createdAt: new Date().toISOString(),
        });
        setSaveStatus(project.id, "pending");
    }
}

export async function initializeRemoteUserDataSession(userId: string) {
    await withRemoteUserDataSyncExclusive(async () => {
        activeRemoteUserId = userId;
        remoteUserDataPhase = "hydrating";
        const epoch = sessionEpoch;
        try {
            await loadPendingCanvasMutationJournal();
            await loadConfirmedCanvasBaselines();
            if (epoch !== sessionEpoch) return;

            for (const project of useCanvasStore.getState().projects) {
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
            if (pendingCanvasMutations.size) scheduleRemoteUserDataSync();
            else {
                const dirty = useCanvasStore.getState().projects.some((project) => {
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

export async function syncRemoteUserData(userId?: string | null) {
    const uid = userId || activeRemoteUserId;
    if (!uid) return;
    const epoch = sessionEpoch;
    await withRemoteUserDataSyncExclusive(async () => {
        if (epoch !== sessionEpoch) return;
        activeRemoteUserId = uid;
        remoteUserDataPhase = "hydrating";
        try {
            const token = useUserStore.getState().token;
            if (!token) throw new Error("请先登录");
            await loadPendingCanvasMutationJournal();
            await loadConfirmedCanvasBaselines();
            const snapshot = await getRemoteUserDataSnapshot(token);
            if (epoch !== sessionEpoch) return;
            const local = useCanvasStore.getState().projects;
            const remoteById = new Map(snapshot.projects.map((project) => [project.id, project]));
            const merged: CanvasProject[] = [];
            const seen = new Set<string>();

            for (const remote of snapshot.projects) {
                seen.add(remote.id);
                const localProject = local.find((project) => project.id === remote.id);
                if (localProject && !sameCanvasContent(localProject, remote) && Date.parse(localProject.updatedAt || "") > Date.parse(remote.updatedAt || "")) {
                    const withRevision = { ...localProject, revision: remote.revision ?? localProject.revision };
                    merged.push(withRevision);
                    acknowledgedProjects.set(remote.id, remote);
                    enqueueDirtyProjects([withRevision]);
                } else {
                    merged.push(remote);
                    acknowledgedProjects.set(remote.id, remote);
                }
            }
            for (const localProject of local) {
                if (seen.has(localProject.id)) continue;
                merged.push(localProject);
                enqueueDirtyProjects([localProject]);
            }

            useCanvasStore.setState({ projects: merged });
            acknowledgedAssets.clear();
            await applyRemoteAssetRevisions(snapshot.assetRevisions || []);
            await persistPendingCanvasMutationJournal();
            await persistConfirmedCanvasBaselines();
            if (epoch !== sessionEpoch) return;
            remoteUserDataPhase = "ready";
            notifyReady();
            scheduleRemoteUserDataSync();
        } catch (error) {
            if (epoch === sessionEpoch) {
                remoteUserDataPhase = "failed";
                useAssetStore.setState({ accountAssetsReady: true });
                scheduleHydrationRetry();
            }
            throw error;
        }
    });
}

async function submitCanvasMutation(entry: PendingCanvasMutation) {
    const epoch = sessionEpoch;
    const scope = getActiveUserScope();
    const assertSession = () => {
        if (epoch !== sessionEpoch || scope !== getActiveUserScope()) throw new Error("账号已切换，已停止旧会话保存");
    };
    const nodeIds = new Set(
        entry.request.operations.flatMap((operation) => {
            if (operation.type === "create_node") return [operation.node.id];
            if (operation.type === "patch_node" || operation.type === "remove_node") return [operation.id];
            return [];
        }),
    );
    const editProofs = nodeIds.size ? await canvasEditLeases.proofs(entry.projectId, nodeIds, entry.request.editProofs) : [];
    entry.request = { ...entry.request, ...(editProofs.length ? { editProofs } : {}) };
    entry.editVersions = canvasEditLeases.versions(entry.projectId);

    return submitCanvasMutationBatches(entry, {
        persist: persistPendingCanvasMutationJournal,
        assertSession,
        newId: newCanvasMutationId,
        send: async (request) => applyRemoteCanvasOperations(entry.projectId, request),
    });
}

function canReconcileCanvasRejection(error: unknown) {
    return (
        error instanceof ApiError &&
        [400, 409].includes(error.status || 0) &&
        ["canvas_field_conflict", "canvas_object_missing", "canvas_edit_lease_conflict", "canvas_revision_conflict", "canvas_mutation_id_reused"].includes(error.reason || "")
    );
}

async function drainRemoteUserDataChanges(options: { projectId?: string | readonly string[] } = {}) {
    const filter =
        options.projectId === undefined
            ? undefined
            : new Set(typeof options.projectId === "string" ? [options.projectId] : [...options.projectId]);
    const epoch = sessionEpoch;
    const token = useUserStore.getState().token;
    if (!token) throw new Error("请先登录");

    // 1) 媒体先推
    const assetsBefore = useAssetStore.getState().assets;
    const projectsBefore = useCanvasStore.getState().projects.filter((project) => !filter || filter.has(project.id));
    const preparedBundle = await ensureRemoteResourceReferences({ assets: assetsBefore, projects: projectsBefore });
    if (epoch !== sessionEpoch) throw new Error("账号已切换，已停止旧会话保存");
    if (preparedBundle.assets !== assetsBefore) useAssetStore.setState({ assets: preparedBundle.assets as Asset[] });
    if (preparedBundle.projects !== projectsBefore) {
        const byId = new Map((preparedBundle.projects as CanvasProject[]).map((project) => [project.id, project]));
        useCanvasStore.setState((state) => ({
            projects: state.projects.map((project) => byId.get(project.id) || project),
        }));
    }

    // 2) 素材
    for (const asset of useAssetStore.getState().assets) {
        if (epoch !== sessionEpoch) throw new Error("账号已切换，已停止旧会话保存");
        const baseline = acknowledgedAssets.get(asset.id);
        if (baseline && JSON.stringify(baseline) === JSON.stringify(asset)) continue;
        const ensured = await ensureRemoteResourceReferences(asset);
        await upsertRemoteAsset(ensured, token);
        acknowledgedAssets.set(asset.id, ensured);
        if (ensured !== asset) {
            useAssetStore.setState((state) => ({
                assets: state.assets.map((item) => (item.id === asset.id ? ensured : item)),
            }));
        }
    }

    // 3) 画布 journal
    const live = useCanvasStore.getState().projects.filter((project) => !filter || filter.has(project.id));
    enqueueDirtyProjects(live);
    await persistPendingCanvasMutationJournal();

    for (const [projectId, entry] of [...pendingCanvasMutations.entries()]) {
        if (filter && !filter.has(projectId)) continue;
        if (epoch !== sessionEpoch) throw new Error("账号已切换，已停止旧会话保存");
        setSaveStatus(projectId, "saving");
        try {
            const liveProject = useCanvasStore.getState().projects.find((project) => project.id === projectId) || entry.prepared;
            const preparedProject = await ensureRemoteResourceReferences(liveProject);
            entry.prepared = preparedProject;
            const baseline = entry.baseline || acknowledgedProjects.get(projectId);
            entry.request = {
                mutationId: entry.request.mutationId,
                ...(baseline && typeof baseline.revision === "number" ? { baseRevision: baseline.revision } : {}),
                operations: buildCanvasOperations(baseline, preparedProject),
                editProofs: entry.request.editProofs,
            };
            if (!entry.request.operations.length) {
                pendingCanvasMutations.delete(projectId);
                acknowledgedProjects.set(projectId, preparedProject);
                setSaveStatus(projectId, "saved");
                continue;
            }
            const result = await submitCanvasMutation(entry);
            const revision = result.revision || result.project.revision;
            const next: CanvasProject = {
                ...preparedProject,
                ...(result.project || {}),
                revision,
            };
            useCanvasStore.setState((state) => ({
                projects: state.projects.map((item) => (item.id === projectId ? { ...item, ...next, revision } : item)),
            }));
            acknowledgedProjects.set(projectId, next);
            pendingCanvasMutations.delete(projectId);
            if (entry.editVersions) canvasEditLeases.acknowledged(projectId, entry.editVersions);
            setSaveStatus(projectId, "saved");
            await persistPendingCanvasMutationJournal();
            await persistConfirmedCanvasBaselines();
        } catch (error) {
            setSaveStatus(projectId, "error");
            if (canReconcileCanvasRejection(error)) {
                pendingCanvasMutations.delete(projectId);
                await persistPendingCanvasMutationJournal();
                // 冲突后用 snapshot 重建该画基线，本地未提交内容已在 store；下次再 diff
                try {
                    const snapshot = await getRemoteUserDataSnapshot(token);
                    const remote = snapshot.projects.find((project) => project.id === projectId);
                    if (remote) {
                        acknowledgedProjects.set(projectId, remote);
                        await persistConfirmedCanvasBaselines();
                        const local = useCanvasStore.getState().projects.find((project) => project.id === projectId);
                        if (local && !sameCanvasContent(local, remote)) {
                            enqueueDirtyProjects([{ ...local, revision: remote.revision }]);
                            await persistPendingCanvasMutationJournal();
                        }
                    }
                } catch {
                    /* keep error */
                }
            }
            throw error;
        }
    }

    await flushCanvasStorePersistence();
}

export async function saveRemoteUserDataNow(input?: string | readonly string[]) {
    if (!syncEnabled && remoteUserDataPhase !== "ready") return;
    requireRemoteUserDataBaseline();
    const epoch = sessionEpoch;
    const operation = withRemoteUserDataSyncExclusive(async () => {
        requireRemoteUserDataBaseline();
        if (epoch !== sessionEpoch) throw new Error("账号已切换，已停止旧会话保存");
        await drainRemoteUserDataChanges({ projectId: input });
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
        if (epoch === sessionEpoch) scheduleRemoteUserDataRetry();
        throw syncError;
    }
}

export function scheduleRemoteUserDataSync() {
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

function scheduleRemoteUserDataRetry() {
    if (syncTimer) window.clearTimeout(syncTimer);
    const delay = remoteUserDataRetryDelay(syncRetryAttempt++);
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

export function installRemoteUserDataAutoSync() {
    if (subscriptionsInstalled) return;
    subscriptionsInstalled = true;
    if (typeof window !== "undefined") {
        window.addEventListener("online", () => {
            syncRetryAttempt = 0;
            if (remoteUserDataPhase === "ready") scheduleRemoteUserDataSync();
            else if (activeRemoteUserId && remoteUserDataPhase === "failed") void syncRemoteUserData(activeRemoteUserId).catch(() => undefined);
        });
    }
    useCanvasStore.subscribe((state, previous) => {
        if (state.projects === previous.projects) return;
        if (remoteUserDataPhase !== "ready" || !syncEnabled) return;
        const before = new Map(previous.projects.map((project) => [project.id, project]));
        let dirty = false;
        for (const project of state.projects) {
            if (!sameCanvasContent(before.get(project.id), project)) {
                dirty = true;
                setSaveStatus(project.id, "pending");
            }
        }
        if (dirty) scheduleRemoteUserDataSync();
    });
    useAssetStore.subscribe((state, previous) => {
        if (state.assets === previous.assets) return;
        if (remoteUserDataPhase === "ready" && syncEnabled) scheduleRemoteUserDataSync();
    });
}

export function resetRemoteUserDataSync() {
    sessionEpoch += 1;
    remoteOperationTail = Promise.resolve();
    syncPromise = null;
    canvasEditLeases.reset();
    activeRemoteUserId = "";
    remoteUserDataPhase = "inactive";
    acknowledgedAssets.clear();
    acknowledgedProjects.clear();
    pendingCanvasMutations.clear();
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

export function subscribeRemoteUserDataReady(listener: () => void | Promise<void>) {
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

export async function deleteCanvasProjectsWithRemoteSync(ids: string[]) {
    const projectIds = [...new Set(ids.map((id) => id.trim()).filter(Boolean))];
    if (!projectIds.length) return;
    for (const id of projectIds) {
        pendingCanvasMutations.delete(id);
        acknowledgedProjects.delete(id);
        void canvasEditLeases.yield(id);
    }
    await persistPendingCanvasMutationJournal();
    await persistConfirmedCanvasBaselines();
    const { deleteCanvasProjects } = await import("@/services/api/canvas-tasks");
    await deleteCanvasProjects(projectIds);
}

export async function deleteAssetsWithRemoteSync(ids: string[]) {
    const assetIds = [...new Set(ids.map((id) => id.trim()).filter(Boolean))];
    if (!assetIds.length) return;
    for (const id of assetIds) acknowledgedAssets.delete(id);
    const token = useUserStore.getState().token;
    if (token) await deleteRemoteAssets(assetIds, token);
    await useAssetStore.getState().removeAssets(assetIds);
}

export async function deleteAssetWithRemoteSync(id: string) {
    return deleteAssetsWithRemoteSync([id]);
}

export function rememberAssetsForUse(items: Asset[]) {
    if (!items.length) return;
    useAssetStore.setState((state) => {
        const current = new Map(state.assets.map((asset) => [asset.id, asset]));
        let changed = false;
        for (const asset of items) {
            if (!asset?.id || current.has(asset.id)) continue;
            current.set(asset.id, asset);
            if (!acknowledgedAssets.has(asset.id)) acknowledgedAssets.set(asset.id, asset);
            changed = true;
        }
        return changed ? { assets: [...current.values()] } : state;
    });
}

export function localUnsyncedAssets(assets: Asset[]) {
    return assets.filter((asset) => {
        const baseline = acknowledgedAssets.get(asset.id);
        return !baseline || JSON.stringify(baseline) !== JSON.stringify(asset);
    });
}

export async function loadAssetsForUse(ids: Iterable<string>) {
    const requestedIds = [...new Set([...ids].map((id) => id.trim()).filter(Boolean))];
    if (!requestedIds.length) return;
    const loaded = new Set(useAssetStore.getState().assets.map((asset) => asset.id));
    const missing = requestedIds.filter((id) => !loaded.has(id));
    if (!missing.length) return;
    const epoch = sessionEpoch;
    if (!activeRemoteUserId) throw new Error("部分素材不存在或无权访问，请重新选择素材");
    await withRemoteUserDataSyncExclusive(async () => {
        if (epoch !== sessionEpoch) throw new Error("账号已切换，请重新读取素材");
        const { assets } = await getRemoteAssetsByIds(missing);
        if (epoch !== sessionEpoch) throw new Error("账号已切换，请重新读取素材");
        const parsed: Asset[] = [];
        for (const item of assets || []) {
            try {
                parsed.push(parseAssetRecord(item));
            } catch {
                /* skip invalid remote rows */
            }
        }
        if (parsed.length) {
            useAssetStore.setState((state) => {
                const current = new Map(state.assets.map((asset) => [asset.id, asset]));
                for (const asset of parsed) {
                    if (!current.has(asset.id)) current.set(asset.id, asset);
                    acknowledgedAssets.set(asset.id, asset);
                }
                return { assets: [...current.values()] };
            });
        }
        const available = new Set(useAssetStore.getState().assets.map((asset) => asset.id));
        if (requestedIds.some((id) => !available.has(id))) throw new Error("部分素材不存在或无权访问，请重新选择素材");
    });
}

export async function loadAssetLibraryPage(options: Parameters<typeof listRemoteAssetsPage>[0]) {
    const result = await listRemoteAssetsPage(options);
    const assets: Asset[] = [];
    for (const item of result.assets || []) {
        try {
            assets.push(parseAssetRecord(item));
        } catch {
            /* skip invalid list rows */
        }
    }
    return { ...result, assets };
}

export function localSavedRemotePendingMessage(localMessage: string, error: unknown) {
    const reason = error instanceof Error ? error.message : "远端同步失败";
    return `${localMessage}，${reason}`;
}

/** 供调试/测试：当前确认基线是否覆盖某画布。 */
export async function peekCanvasBaselineHash(id: string) {
    const baseline = acknowledgedProjects.get(id);
    return baseline ? canvasContentHash(baseline) : null;
}
