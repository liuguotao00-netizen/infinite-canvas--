/**
 * 账号数据同步（对齐影策 user-data-sync 合同）：
 * exclusive → initialize → saveNow(媒体→素材→画布 journal ops) → autoSync / lease proofs。
 */
"use client";

import { readAccessToken } from "@/lib/auth-token";
import { canvasContentHash, sameCanvasContent } from "@/lib/canvas/canvas-content";
import { canvasEditLeaseConflictNodeIds, projectCanvasJournalStagedProjection } from "@/lib/canvas/canvas-sync-journal-projection";
import { rebaseCanvasLocalEdits } from "@/lib/canvas/canvas-sync-rebase";
import { waitForCanvasSync } from "@/lib/canvas/sync-recovery";
import { getActiveUserScope } from "@/lib/user-scope";
import { localForageStorageForScope } from "@/lib/localforage-storage";
import { appQueryClient } from "@/lib/query-client";
import { ApiError } from "@/services/api/request";
import {
    applyRemoteCanvasOperations,
    deleteRemoteAssets,
    getRemoteAssetsByIds,
    getRemoteCanvasProject,
    getRemoteUserDataSnapshot,
    listRemoteAssetsPage,
    upsertRemoteAsset,
    type CanvasOperation,
    type CanvasOperationsRequest,
} from "@/services/api/user-data";
import { parseAssetRecord } from "@/lib/asset-record";
import { canvasEditLeases } from "@/services/canvas-edit-leases";
import { submitCanvasMutationBatches, type CanvasMutationBatchState } from "@/services/canvas-mutation-batches";
import { ensureRemoteResourceReferences, restoreRemoteTextNodeContents } from "@/services/pending-media-sync";
import type { CanvasProject } from "@/types/canvas";
import type { Asset } from "@/types/asset";
import { getAssetStoreBridge, getCanvasStoreBridge } from "@/services/store-bridge";

type RemoteUserDataPhase = "inactive" | "hydrating" | "ready" | "failed";

type PendingCanvasMutation = CanvasMutationBatchState & {
    projectId: string;
    baseline?: CanvasProject;
    prepared: CanvasProject;
    localPrepared: CanvasProject;
    rebaseSource?: CanvasProject;
    editVersions?: Record<string, number>;
    editSession?: string;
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
let incrementalSession = false;
const verifiedProjects = new Set<string>();
const remoteProjectLoadPromises = new Map<string, Promise<CanvasProject | undefined>>();

function newCanvasMutationId() {
    if (typeof crypto !== "undefined" && typeof crypto.randomUUID === "function") return crypto.randomUUID();
    return `mut_${Date.now().toString(36)}_${Math.random().toString(36).slice(2, 10)}`;
}

function setSaveStatus(id: string, status: "idle" | "pending" | "saving" | "saved" | "error", detail?: string) {
    getCanvasStoreBridge().setSaveStatus(id, status, detail);
}

function formatCanvasSyncError(error: unknown): string {
    if (error instanceof ApiError) {
        if (error.reason === "canvas_concurrent_write") return "画布正在更新，将自动重放保存";
        if (error.reason === "canvas_edit_lease_conflict") return "其他窗口正在写入，稍后自动重试";
        if (error.status === 429) return error.message || "请求过于频繁，请稍后再试";
        if (error.status === 401) return "登录已失效，请重新登录后再同步";
        if (error.status === 403) return "当前没有云端写入权限";
        return error.message;
    }
    return error instanceof Error ? error.message : "画布同步失败";
}

function isRetryableRemoteSyncError(error: unknown) {
    if (error instanceof ApiError) {
        return (
            error.status === 429 ||
            error.status === undefined ||
            error.status >= 500 ||
            error.reason === "canvas_edit_lease_conflict" ||
            error.reason === "canvas_concurrent_write" ||
            canReconcileCanvasRejection(error)
        );
    }
    if (error instanceof DOMException && error.name === "AbortError") return false;
    return true;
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
            const taskTime = diff.patch["metadata.taskUpdatedAt"];
            const taskId = previous.metadata?.taskId;
            if (
                typeof taskTime === "string" &&
                taskTime.trim() &&
                typeof taskId === "string" &&
                taskId.trim() &&
                taskId === node.metadata?.taskId &&
                !Object.hasOwn(diff.previous, "metadata.taskId")
            ) {
                diff.previous["metadata.taskId"] = taskId;
            }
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
    let repaired = false;
    for (const entry of entries) {
        if (!(entry?.projectId && entry.request?.mutationId && Array.isArray(entry.request.operations) && entry.localPrepared)) {
            throw new Error("画布待同步请求格式无效，已保留原记录");
        }
        const request = repairPendingCanvasMutationRequest(entry.request, entry.baseline, entry.localPrepared);
        repaired ||= request !== entry.request;
        pendingCanvasMutations.set(entry.projectId, request === entry.request ? entry : { ...entry, request });
    }
    if (repaired) await persistPendingCanvasMutationJournal();
    pendingJournalLoaded = true;
}

export function repairPendingCanvasMutationRequest(request: CanvasOperationsRequest, baseline?: CanvasProject, prepared?: CanvasProject): CanvasOperationsRequest {
    let changed = false;
    const create = request.operations.find((operation) => operation.type === "create_canvas");
    const createdFields = new Set(create && create.type === "create_canvas" ? Object.keys(create.patch || {}) : []);
    const kept = request.operations.filter((operation) => {
        if (!create || operation.type !== "set_field" || !createdFields.has(operation.field)) return true;
        changed = true;
        return false;
    });
    const operations = kept
        .map((operation) => {
            if (operation.type === "patch_node" && (!Object.keys(operation.patch).length || !Object.keys(operation.before || {}).length)) {
                const beforeNode = baseline?.nodes.find((node) => node.id === operation.id);
                const afterNode = prepared?.nodes.find((node) => node.id === operation.id);
                if (beforeNode && afterNode) {
                    const diff = diffCanvasObject(beforeNode as unknown as Record<string, unknown>, afterNode as unknown as Record<string, unknown>);
                    changed = true;
                    if (!Object.keys(diff.patch).length) return undefined;
                    return { ...operation, patch: diff.patch, before: diff.previous };
                }
            }
            if (operation.type !== "set_field") return operation;
            const hasBefore = Object.prototype.hasOwnProperty.call(operation, "beforeValue") && operation.beforeValue !== undefined;
            const hasValue = Object.prototype.hasOwnProperty.call(operation, "value") && operation.value !== undefined;
            if (hasBefore && hasValue) return operation;
            changed = true;
            return {
                ...operation,
                value: hasValue ? operation.value : canvasOperationValue(prepared?.[operation.field]),
                beforeValue: hasBefore ? operation.beforeValue : canvasOperationValue(baseline?.[operation.field]),
            };
        })
        .filter((operation): operation is CanvasOperation => operation !== undefined);
    return changed ? { ...request, operations } : request;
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
            pending.localPrepared = project;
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
            localPrepared: project,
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

            for (const project of getCanvasStoreBridge().getProjects()) {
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
                const dirty = getCanvasStoreBridge().getProjects().some((project) => {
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
            const token = readAccessToken();
            if (!token) throw new Error("请先登录");
            await loadPendingCanvasMutationJournal();
            await loadConfirmedCanvasBaselines();
            const snapshot = await getRemoteUserDataSnapshot(token);
            if (epoch !== sessionEpoch) return;
            const local = getCanvasStoreBridge().getProjects();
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

            getCanvasStoreBridge().setProjects(merged);
            acknowledgedAssets.clear();
            await getAssetStoreBridge().applyRemoteRevisions(snapshot.assetRevisions || []);
            const remoteAssetUpdatedAt = new Map((snapshot.assetRevisions || []).filter((item) => item?.id).map((item) => [item.id, item.updatedAt || ""]));
            for (const asset of getAssetStoreBridge().getAssets()) {
                const remoteAt = remoteAssetUpdatedAt.get(asset.id);
                if (remoteAt === undefined) continue;
                const localAt = Date.parse(asset.updatedAt || "");
                const remoteAtMs = Date.parse(remoteAt);
                if (!Number.isFinite(remoteAtMs) || (Number.isFinite(localAt) && localAt > remoteAtMs)) continue;
                acknowledgedAssets.set(asset.id, asset);
            }
            await persistPendingCanvasMutationJournal();
            await persistConfirmedCanvasBaselines();
            if (epoch !== sessionEpoch) return;
            incrementalSession = true;
            verifiedProjects.clear();
            for (const project of snapshot.projects) verifiedProjects.add(project.id);
            remoteUserDataPhase = "ready";
            notifyReady();
            scheduleRemoteUserDataSync();
        } catch (error) {
            if (epoch === sessionEpoch) {
                remoteUserDataPhase = "failed";
                getAssetStoreBridge().setAccountAssetsReady(true);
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
        send: async (request) => applyCanvasOperationsReplayingConcurrentWrites(entry.projectId, request, assertSession),
    });
}

function canReconcileCanvasRejection(error: unknown) {
    return (
        error instanceof ApiError &&
        [400, 409].includes(error.status || 0) &&
        ["canvas_field_conflict", "canvas_object_missing", "canvas_edit_lease_conflict", "canvas_mutation_id_reused", "canvas_media_assets_pending", "canvas_resources_missing"].includes(error.reason || "")
    );
}

const CANVAS_CONCURRENT_WRITE_REPLAY_DELAYS_MS = [250, 600, 1200] as const;

async function applyCanvasOperationsReplayingConcurrentWrites(projectId: string, request: CanvasOperationsRequest, assertSession: () => void) {
    for (let attempt = 0; ; attempt++) {
        try {
            return await applyRemoteCanvasOperations(projectId, request);
        } catch (error) {
            if (!(error instanceof ApiError) || error.reason !== "canvas_concurrent_write" || attempt >= CANVAS_CONCURRENT_WRITE_REPLAY_DELAYS_MS.length) {
                throw error;
            }
            await new Promise((resolve) => setTimeout(resolve, CANVAS_CONCURRENT_WRITE_REPLAY_DELAYS_MS[attempt]));
            assertSession();
        }
    }
}

async function reconcileCanvasLocalEdits(id: string, rejected?: PendingCanvasMutation) {
    const epoch = sessionEpoch;
    const scope = getActiveUserScope();
    const ensureSession = () => {
        if (epoch !== sessionEpoch || scope !== getActiveUserScope()) throw new Error("账号已切换，已停止画布恢复");
    };
    setSaveStatus(id, "saving", "正在对齐云端画布");
    const remote = await restoreRemoteTextNodeContents((await getRemoteCanvasProject(id)).project);
    ensureSession();
    const hash = await canvasContentHash(remote);
    ensureSession();
    const local = getCanvasStoreBridge().getProjects().find((project) => project.id === id);
    if (!local) throw new Error("画布已关闭");
    const baseline = rejected?.baseline ?? acknowledgedProjects.get(id);
    let project = { ...rebaseCanvasLocalEdits(baseline, remote, local), remoteContentHash: hash };
    const acknowledged = { ...remote, remoteContentHash: hash };
    if (rejected) {
        const prepared = await ensureRemoteResourceReferences(project);
        ensureSession();
        const operations = buildCanvasOperations(acknowledged, prepared as CanvasProject);
        const replacement: PendingCanvasMutation = {
            projectId: id,
            request: { mutationId: newCanvasMutationId(), baseRevision: remote.revision, operations },
            baseline: acknowledged,
            prepared: prepared as CanvasProject,
            localPrepared: project,
            rebaseSource: local,
            editVersions: canvasEditLeases.versions(id),
            editSession: canvasEditLeases.session(),
            createdAt: new Date().toISOString(),
        };
        if (!operations.length) {
            pendingCanvasMutations.delete(id);
        } else {
            pendingCanvasMutations.set(id, replacement);
            try {
                await persistPendingCanvasMutationJournal();
            } catch (error) {
                if (epoch === sessionEpoch && rejected) pendingCanvasMutations.set(id, rejected);
                throw error;
            }
        }
        ensureSession();
        const latest = getCanvasStoreBridge().getProjects().find((item) => item.id === id);
        if (latest && latest !== local) {
            project = { ...rebaseCanvasLocalEdits(local, project, latest), remoteContentHash: hash };
        }
    }
    getCanvasStoreBridge().updateProjects((projects) => projects.map((item) => (item.id === id ? { ...project, viewport: local.viewport || project.viewport } : item)));
    acknowledgedProjects.set(id, acknowledged);
    await persistConfirmedCanvasBaselines();
    verifiedProjects.add(id);
    await getCanvasStoreBridge().flushPersistence();
    ensureSession();
    const latest = getCanvasStoreBridge().getProjects().find((item) => item.id === id);
    if (latest && !sameCanvasContent(acknowledged, latest)) {
        enqueueDirtyProjects([latest]);
        await persistPendingCanvasMutationJournal();
        syncQueued = true;
    }
    setSaveStatus(id, pendingCanvasMutations.has(id) || (latest && !sameCanvasContent(acknowledged, latest)) ? "pending" : "saved");
}

async function drainRemoteUserDataChanges(options: { projectId?: string | readonly string[] } = {}) {
    const filter =
        options.projectId === undefined
            ? undefined
            : new Set(typeof options.projectId === "string" ? [options.projectId] : [...options.projectId]);
    const epoch = sessionEpoch;
    const token = readAccessToken();
    if (!token) throw new Error("请先登录");

    // 1) 媒体先推
    const assetsBefore = getAssetStoreBridge().getAssets();
    const projectsBefore = getCanvasStoreBridge().getProjects().filter((project) => !filter || filter.has(project.id));
    const preparedBundle = await ensureRemoteResourceReferences({ assets: assetsBefore, projects: projectsBefore });
    if (epoch !== sessionEpoch) throw new Error("账号已切换，已停止旧会话保存");
    if (preparedBundle.assets !== assetsBefore) getAssetStoreBridge().setAssets(preparedBundle.assets as Asset[]);
    if (preparedBundle.projects !== projectsBefore) {
        const byId = new Map((preparedBundle.projects as CanvasProject[]).map((project) => [project.id, project]));
        getCanvasStoreBridge().updateProjects((projects) => projects.map((project) => byId.get(project.id) || project));
    }

    // 2) 素材
    for (const asset of getAssetStoreBridge().getAssets()) {
        if (epoch !== sessionEpoch) throw new Error("账号已切换，已停止旧会话保存");
        const baseline = acknowledgedAssets.get(asset.id);
        if (baseline && JSON.stringify(baseline) === JSON.stringify(asset)) continue;
        const ensured = await ensureRemoteResourceReferences(asset);
        await upsertRemoteAsset(ensured, token);
        acknowledgedAssets.set(asset.id, ensured);
        if (ensured !== asset) {
            getAssetStoreBridge().updateAssets((assets) => assets.map((item) => (item.id === asset.id ? ensured : item)));
        }
    }

    // 3) 画布 journal
    const live = getCanvasStoreBridge().getProjects().filter((project) => !filter || filter.has(project.id));
    enqueueDirtyProjects(live);
    await persistPendingCanvasMutationJournal();

    for (const [projectId, entry] of [...pendingCanvasMutations.entries()]) {
        if (filter && !filter.has(projectId)) continue;
        if (epoch !== sessionEpoch) throw new Error("账号已切换，已停止旧会话保存");
        setSaveStatus(projectId, "saving", "正在保存到云端");
        try {
            let current = getCanvasStoreBridge().getProjects().find((project) => project.id === projectId);
            if (!current) throw new Error("画布已关闭，停止提交操作");
            const projected = projectCanvasJournalStagedProjection(entry, current);
            if (projected) {
                getCanvasStoreBridge().updateProjects((projects) =>
                    projects.map((item) => (item.id === projectId ? { ...projected, viewport: current!.viewport || projected.viewport } : item)),
                );
                await getCanvasStoreBridge().flushPersistence();
                if (epoch !== sessionEpoch) throw new Error("账号已切换，已停止旧会话保存");
                current = getCanvasStoreBridge().getProjects().find((project) => project.id === projectId);
                if (!current) throw new Error("画布已关闭，停止提交操作");
            }
            const preparedProject = await ensureRemoteResourceReferences(entry.localPrepared);
            entry.prepared = preparedProject;
            const baseline = entry.baseline || acknowledgedProjects.get(projectId);
            entry.editVersions = entry.editSession === canvasEditLeases.session() ? entry.editVersions : undefined;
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
            getCanvasStoreBridge().updateProjects((projects) => projects.map((item) => (item.id === projectId ? { ...item, ...next, revision } : item)));
            acknowledgedProjects.set(projectId, next);
            pendingCanvasMutations.delete(projectId);
            if (entry.editVersions) canvasEditLeases.acknowledged(projectId, entry.editVersions);
            setSaveStatus(projectId, "saved");
            verifiedProjects.add(projectId);
            await persistPendingCanvasMutationJournal();
            await persistConfirmedCanvasBaselines();
            void canvasEditLeases.yield(projectId);
            void appQueryClient.invalidateQueries({ queryKey: ["canvas-library"] });
        } catch (error) {
            const detail = formatCanvasSyncError(error);
            if (canReconcileCanvasRejection(error)) {
                const rejected = pendingCanvasMutations.get(projectId);
                pendingCanvasMutations.delete(projectId);
                await persistPendingCanvasMutationJournal();
                try {
                    const leaseConflictNodeIds = canvasEditLeaseConflictNodeIds(rejected?.request.editProofs);
                    if (error instanceof ApiError && error.reason === "canvas_edit_lease_conflict" && leaseConflictNodeIds) {
                        canvasEditLeases.invalidate(projectId, leaseConflictNodeIds);
                    }
                    await reconcileCanvasLocalEdits(projectId, rejected);
                    setSaveStatus(projectId, "pending", detail);
                    syncQueued = true;
                } catch {
                    setSaveStatus(projectId, "error", detail);
                }
            } else if (isRetryableRemoteSyncError(error)) {
                setSaveStatus(projectId, "pending", detail);
            } else {
                setSaveStatus(projectId, "error", detail);
            }
            throw error;
        }
    }

    for (const project of live) {
        if (pendingCanvasMutations.has(project.id)) continue;
        const baseline = acknowledgedProjects.get(project.id);
        if (baseline && sameCanvasContent(baseline, project)) setSaveStatus(project.id, "saved");
    }

    await getCanvasStoreBridge().flushPersistence();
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
        if (epoch === sessionEpoch && isRetryableRemoteSyncError(syncError)) scheduleRemoteUserDataRetry(syncError);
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
    const canvasBridge = getCanvasStoreBridge();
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
    getAssetStoreBridge().subscribe(() => {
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
    void appQueryClient.invalidateQueries({ queryKey: ["canvas-library"] });
}

export async function deleteAssetsWithRemoteSync(ids: string[]) {
    const assetIds = [...new Set(ids.map((id) => id.trim()).filter(Boolean))];
    if (!assetIds.length) return;
    for (const id of assetIds) acknowledgedAssets.delete(id);
    const token = readAccessToken();
    if (token) await deleteRemoteAssets(assetIds, token);
    await getAssetStoreBridge().removeAssets(assetIds);
}

export async function deleteAssetWithRemoteSync(id: string) {
    return deleteAssetsWithRemoteSync([id]);
}

export function rememberAssetsForUse(items: Asset[]) {
    if (!items.length) return;
    getAssetStoreBridge().updateAssets((assets) => {
        const current = new Map(assets.map((asset) => [asset.id, asset]));
        let changed = false;
        for (const asset of items) {
            if (!asset?.id || current.has(asset.id)) continue;
            current.set(asset.id, asset);
            if (!acknowledgedAssets.has(asset.id)) acknowledgedAssets.set(asset.id, asset);
            changed = true;
        }
        return changed ? [...current.values()] : assets;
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
    const loaded = new Set(getAssetStoreBridge().getAssets().map((asset) => asset.id));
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
            getAssetStoreBridge().updateAssets((assets) => {
                const current = new Map(assets.map((asset) => [asset.id, asset]));
                for (const asset of parsed) {
                    if (!current.has(asset.id)) current.set(asset.id, asset);
                    acknowledgedAssets.set(asset.id, asset);
                }
                return [...current.values()];
            });
        }
        const available = new Set(getAssetStoreBridge().getAssets().map((asset) => asset.id));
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

export async function loadCanvasProjectForEditing(id: string, options: { onLoad?: (project: CanvasProject) => void } = {}) {
    const existing = remoteProjectLoadPromises.get(id);
    if (existing) {
        return existing.then((loaded) => {
            if (loaded) options.onLoad?.(loaded);
            return loaded;
        });
    }
    const request = withRemoteUserDataSyncExclusive(async () => {
        const local = getCanvasStoreBridge().getProjects().find((project) => project.id === id) || null;
        if (!hasRemoteUserDataSyncSession()) {
            if (local) options.onLoad?.(local);
            return local || undefined;
        }
        const journal = pendingCanvasMutations.get(id);
        if (journal && local) {
            options.onLoad?.(local);
            scheduleRemoteUserDataSync();
            return local;
        }
        let remote: CanvasProject;
        try {
            const knownRemote = verifiedProjects.has(id) ? acknowledgedProjects.get(id) : undefined;
            remote = await restoreRemoteTextNodeContents((await getRemoteCanvasProject(id, knownRemote)).project);
        } catch (error) {
            if (error instanceof ApiError && error.status === 404 && local && (local.revision ?? 0) === 0) {
                options.onLoad?.(local);
                scheduleRemoteUserDataSync();
                return local;
            }
            throw error;
        }
        const hash = await canvasContentHash(remote);
        const cachedClean = Boolean(local?.remoteContentHash && local.remoteContentHash === (await canvasContentHash(local)));
        const dirty = Boolean(local && (!verifiedProjects.has(id) && incrementalSession ? !cachedClean : !sameCanvasContent(acknowledgedProjects.get(id), local)));
        let projected = remote;
        if (dirty && local && !sameCanvasContent(local, remote)) {
            const baseline = acknowledgedProjects.get(id) ?? pendingCanvasMutations.get(id)?.baseline;
            try {
                if (!baseline && incrementalSession && !verifiedProjects.has(id)) {
                    const storage = localForageStorageForScope(getActiveUserScope());
                    const key = `mfncanvas:canvas-unverified-recovery:${id}`;
                    const raw = await storage.getItem(key);
                    const previous: unknown = raw ? JSON.parse(raw) : [];
                    const copies = Array.isArray(previous) ? previous : [];
                    await storage.setItem(key, JSON.stringify([...copies.slice(-2), { project: local, savedAt: new Date().toISOString(), cloudRevision: remote.revision }]));
                }
                projected = { ...rebaseCanvasLocalEdits(baseline, remote, local), remoteContentHash: hash, viewport: local.viewport || remote.viewport };
            } catch (error) {
                throw error instanceof Error ? error : new Error("本地编辑与云端画布存在不可自动合并的冲突");
            }
            options.onLoad?.(projected);
            getCanvasStoreBridge().updateProjects((projects) => (projects.some((item) => item.id === id) ? projects.map((item) => (item.id === id ? projected : item)) : [...projects, projected]));
            acknowledgedProjects.set(id, { ...remote, remoteContentHash: hash });
            verifiedProjects.add(id);
            await getCanvasStoreBridge().flushPersistence();
            await persistConfirmedCanvasBaselines();
            scheduleRemoteUserDataSync();
            return projected;
        }
        const project = { ...remote, viewport: local?.viewport || remote.viewport || { x: 0, y: 0, k: 1 }, remoteContentHash: hash };
        options.onLoad?.(project);
        acknowledgedProjects.set(id, { ...remote, viewport: project.viewport, remoteContentHash: hash });
        verifiedProjects.add(id);
        getCanvasStoreBridge().updateProjects((projects) => (projects.some((item) => item.id === id) ? projects.map((item) => (item.id === id ? project : item)) : [...projects, project]));
        setSaveStatus(id, "saved");
        await getCanvasStoreBridge().flushPersistence();
        await persistConfirmedCanvasBaselines();
        return project;
    });
    remoteProjectLoadPromises.set(id, request);
    void request.then(
        () => {
            if (remoteProjectLoadPromises.get(id) === request) remoteProjectLoadPromises.delete(id);
        },
        () => {
            if (remoteProjectLoadPromises.get(id) === request) remoteProjectLoadPromises.delete(id);
        },
    );
    return request;
}

export async function refreshRemoteCanvasProject(id: string) {
    return waitForCanvasSync(loadCanvasProjectForEditing(id));
}
