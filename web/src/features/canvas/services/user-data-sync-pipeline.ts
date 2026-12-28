import { currentAccountId } from "@/shared/auth/session-snapshot";
import { isMediaReferencePendingError, remoteErrorInfo, type CanvasRemotePort } from "@/features/canvas/services/ports/canvas-remote";
import { canvasEditLeases } from "@/features/canvas/services/canvas-edit-leases";
import { canvasContentHash, sameCanvasContent } from "@/features/canvas/lib/canvas-content";
import { buildCanvasOperations } from "@/features/canvas/lib/canvas-operations";
import { canvasEditLeaseConflictNodeIds, loadCanvasTextMerger, projectCanvasJournalStagedProjection, rebaseCanvasLocalEdits } from "@/features/canvas/lib/merge";
import { runWithCanvasChangeOrigin } from "@/features/canvas/services/canvas-change-context";
import type { CanvasMediaAssetService } from "@/features/canvas/services/canvas-media-assets";
import { appQueryClient } from "@/shared/lib/query-client";
import { getActiveUserScope } from "@/shared/lib/user-scope";
import { scopedIndexedDbStorage } from "@/shared/lib/indexed-db-storage";
import { collectLocalMediaKeys } from "@/shared/media/media-store";
import { preserveDeletedDraftRecovery, storeUnverifiedCanvasRecovery } from "@/features/canvas/services/sync/recovery";
import { verifyRemoteCanvasExistence, type ConfirmedRemoteCanvasDeletion } from "@/features/canvas/services/sync/remote-delete";
import { applyConfirmedRemoteCanvasDeletion } from "@/features/canvas/services/sync/remote-delete-apply";
import { submitCanvasMutationBatches } from "@/features/canvas/services/canvas-mutation-batches";
import {
    applyCanvasOperationsReplayingConcurrentWrites,
    createCanvasMutationId,
    type PendingCanvasMutation,
} from "@/features/canvas/services/sync/mutations";
import {
    CanvasSyncBlockedError,
    canReconcileCanvasRejection,
    formatCanvasSyncError,
    isCanvasMediaReconcileError,
    isRetryableRemoteSyncError,
} from "@/features/canvas/services/sync/retry";
import type { CanvasOperationsResult } from "@/shared/api/user-data";
import type { CanvasProject } from "@/shared/types/canvas";
import { normalizeCanvasProject } from "@/features/canvas/lib/canvas-metadata";
import type { Asset } from "@/shared/types/asset";
import type { AssetStatePort, CanvasStatePort } from "@/shared/types/state-ports";
import { collectCanvasMediaReferenceSets } from "@/features/canvas/lib/canvas-node-asset";
import { parseAssetRecord } from "@/shared/lib/asset-record";

/** 画布同步保存流水线依赖：由同步工厂注入端口、共享状态与持久化回调。 */
type UserDataSyncPipelineDeps = {
    ports: { canvas: CanvasStatePort; asset: AssetStatePort };
    remote: CanvasRemotePort;
    mediaAssets: CanvasMediaAssetService;
    getSessionEpoch: () => number;
    setSaveStatus: (id: string, status: "idle" | "pending" | "saving" | "saved" | "error" | "conflict", detail?: string) => void;
    pendingCanvasMutations: Map<string, PendingCanvasMutation>;
    acknowledgedProjects: Map<string, CanvasProject>;
    acknowledgedAssets: Map<string, Asset>;
    confirmedRemoteDeletions: Map<string, ConfirmedRemoteCanvasDeletion>;
    verifiedProjects: Set<string>;
    deferredCanvasRefreshes: Map<string, number>;
    persistPendingCanvasMutationJournal: (scope?: string, assertSession?: () => void) => Promise<void>;
    persistConfirmedCanvasBaselines: (scope?: string, assertSession?: () => void) => Promise<void>;
    markBaselineDirty?: (projectId: string) => void;
    markJournalDirty?: (projectId: string) => void;
    invalidateProjectCleanMarker?: (projectId: string) => void;
    enqueueDirtyProjects: (projects: CanvasProject[]) => void;
    markSyncQueued: () => void;
    loadAssetsForUseUnlocked: (ids: Iterable<string>, options?: { refresh?: boolean }) => Promise<void>;
    loadAssetsByResourceKeysUnlocked?: (keys: Iterable<string>) => Promise<Set<string>>;
    flushDeferredCanvasRefreshUnlocked: (projectId: string) => Promise<void>;
};

function collectOperationNodeIds(operations: PendingCanvasMutation["request"]["operations"]) {
    return new Set(
        operations.flatMap((operation) => {
            if (operation.type === "create_node") return [operation.node.id];
            if (operation.type === "patch_node" || operation.type === "remove_node") return [operation.id];
            return [];
        }),
    );
}

function hasFailedResourceKey(nodes: CanvasProject["nodes"], failedKeys: ReadonlySet<string>) {
    if (!failedKeys.size) return false;
    const { resourceKeys } = collectCanvasMediaReferenceSets(nodes);
    return [...resourceKeys].some((key) => failedKeys.has(key));
}

/**
 * 常规快路径确认基线构造：
 * 后端未返回整棵 `project` 时，基于本地发送副本 `prepared` 合并服务端确认的标量元信息，
 * 并同步执行与后端 `document.StripTransientNodeMetadata` / `connectionStyle: null` 一致的清洗，
 * 确保客户端确认基线与服务端持久化投影完全一致。
 */
function buildFastPathAcknowledgedProject(
    prepared: CanvasProject,
    meta: { revision: number; updatedAt?: string; createdAt?: string },
): CanvasProject {
    const next = structuredClone(prepared);
    delete next.remoteContentHash;
    if ((next as { connectionStyle?: unknown }).connectionStyle == null) {
        delete next.connectionStyle;
    }
    for (const node of next.nodes) {
        if (!node.metadata || typeof node.metadata !== "object") continue;
        const metadata = node.metadata as Record<string, unknown>;
        delete metadata.fileUploadProgress;
        delete metadata.progress;
    }
    next.revision = meta.revision;
    if (meta.updatedAt !== undefined) next.updatedAt = meta.updatedAt;
    if (meta.createdAt !== undefined) next.createdAt = meta.createdAt;
    return next;
}

/**
 * 创建画布保存流水线：
 * - 同步前修复未加载素材与媒体绑定并分别确认素材/画布本地持久化；
 * - 素材先于画布同步，发送副本隔离（远端载荷改写不回写实时 Store）；
 * - 封存业务身份（账号+画布+mutationId+baseRevision+操作），editProofs 仅作可重取传输凭证；
 * - 批次 500、拒绝后刷新重绑最多一次、延迟刷新意图统一收口。
 */
export function createUserDataSyncPipeline(deps: UserDataSyncPipelineDeps) {
    const {
        ports,
        remote,
        mediaAssets,
        setSaveStatus,
        pendingCanvasMutations,
        acknowledgedProjects,
        acknowledgedAssets,
        verifiedProjects,
        persistPendingCanvasMutationJournal,
        persistConfirmedCanvasBaselines,
        enqueueDirtyProjects,
    } = deps;
    const loadAssetsByResourceKeysUnlocked = deps.loadAssetsByResourceKeysUnlocked ?? (async () => new Set<string>());

    function sessionAssert(epoch: number, scope: string, token: string) {
        const assertSession = () => {
            if (epoch !== deps.getSessionEpoch() || scope !== getActiveUserScope() || token !== currentAccountId()) throw new Error("账号已切换，已停止旧会话保存");
        };
        return assertSession;
    }

    function setAcknowledgedProject(projectId: string, project: CanvasProject) {
        const previous = acknowledgedProjects.get(projectId);
        // 旧批回执只确认该批，不使已知 revision 倒退。
        if (previous && (previous.revision ?? 0) > (project.revision ?? 0)) return;
        acknowledgedProjects.set(projectId, structuredClone(project));
        deps.markBaselineDirty?.(projectId);
        deps.invalidateProjectCleanMarker?.(projectId);
    }

    async function submitCanvasMutation(entry: PendingCanvasMutation, assertSession: () => void) {
        const assertEntrySession = () => {
            assertSession();
            if (pendingCanvasMutations.get(entry.projectId) !== entry || !ports.canvas.getProjects().some((project) => project.id === entry.projectId)) {
                throw new Error("画布已删除或请求已替换");
            }
        };
        if (!entry.sealed) {
            const nodeIds = collectOperationNodeIds(entry.request.operations);
            const editVersions = canvasEditLeases.versions(entry.projectId);
            const editProofs = nodeIds.size ? await canvasEditLeases.proofs(entry.projectId, nodeIds, entry.request.editProofs) : [];
            assertEntrySession();
            entry.request = structuredClone({ ...entry.request, ...(editProofs.length ? { editProofs } : {}) });
            entry.editVersions = editVersions;
            entry.editSession = canvasEditLeases.session();
            // 业务身份封存后不可更换操作/基线/ID；凭证仍可在同身份重放时重取。
            entry.sealed = true;
            deps.markJournalDirty?.(entry.projectId);
            await persistPendingCanvasMutationJournal();
            assertEntrySession();
        }
        return submitCanvasMutationBatches(entry, {
            persist: async () => {
                deps.markJournalDirty?.(entry.projectId);
                await persistPendingCanvasMutationJournal();
            },
            assertSession: assertEntrySession,
            newId: createCanvasMutationId,
            prepareBatch: async (request) => {
                const batchNodeIds = collectOperationNodeIds(request.operations);
                const proofs = batchNodeIds.size ? await canvasEditLeases.proofs(entry.projectId, batchNodeIds, entry.request.editProofs) : [];
                assertEntrySession();
                return { ...request, ...(proofs.length ? { editProofs: proofs } : {}) };
            },
            send: async (request) => applyCanvasOperationsReplayingConcurrentWrites(entry.projectId, request, assertEntrySession, remote.applyCanvasOperations),
        });
    }

    async function reconcileCanvasLocalEdits(
        id: string,
        rejected?: PendingCanvasMutation,
        options: { mediaRepair?: boolean; repairCount?: number; reconcileCount?: number } = {},
    ): Promise<{ queued: boolean }> {
        const epoch = deps.getSessionEpoch();
        const scope = getActiveUserScope();
        const token = currentAccountId();
        const ensureSession = sessionAssert(epoch, scope, token || "");
        ensureSession();
        setSaveStatus(id, "saving", options.mediaRepair ? "正在刷新素材引用并重绑" : "正在对齐云端画布");
        const failedResourceKeys = new Set<string>();
        if (options.mediaRepair) {
            // 强制刷新引用记录并重绑：先查未加载素材与墓碑，再按最新记录修正节点绑定。
            await mediaAssets.refreshTombstones();
            ensureSession();
            const localBefore = ports.canvas.getProjects().find((item) => item.id === id);
            const localRefs = collectCanvasMediaReferenceSets(localBefore?.nodes || []);
            if (localRefs.assetIds.size) {
                await deps.loadAssetsForUseUnlocked(localRefs.assetIds, { refresh: true });
                ensureSession();
            }
            if (localRefs.resourceKeys.size) {
                for (const key of await loadAssetsByResourceKeysUnlocked(localRefs.resourceKeys)) failedResourceKeys.add(key);
                ensureSession();
            }
        }
        const remoteProject = normalizeCanvasProject(await remote.restoreRemoteTextNodeContents((await remote.getCanvasProject(id)).project));
        ensureSession();
        if (options.mediaRepair) {
            const remoteRefs = collectCanvasMediaReferenceSets(remoteProject.nodes);
            const loaded = new Set(ports.asset.getAssets().map((asset) => asset.id));
            const missing = [...remoteRefs.assetIds].filter((assetId) => !loaded.has(assetId));
            if (missing.length) {
                await deps.loadAssetsForUseUnlocked(missing, { refresh: true });
                ensureSession();
            }
            if (remoteRefs.resourceKeys.size) {
                for (const key of await loadAssetsByResourceKeysUnlocked(remoteRefs.resourceKeys)) failedResourceKeys.add(key);
                ensureSession();
            }
            const remoteBound = mediaAssets.bindNodes({
                canvasId: id,
                previousNodes: [],
                nodes: remoteProject.nodes,
                source: "sync",
                allowRegister: !hasFailedResourceKey(remoteProject.nodes, failedResourceKeys),
            });
            if (remoteBound.changedNodeIds.length) remoteProject.nodes = remoteBound.nodes;
            ensureSession();
        }
        const hash = await canvasContentHash(remoteProject);
        const textMerger = await loadCanvasTextMerger();
        ensureSession();
        const local = ports.canvas.getProjects().find((project) => project.id === id);
        if (!local) throw new Error("画布已关闭");
        const baseline = rejected?.baseline ?? acknowledgedProjects.get(id);
        await preserveDeletedDraftRecovery(id, baseline, remoteProject, local, remoteProject.revision);
        ensureSession();
        let project = { ...rebaseCanvasLocalEdits(baseline, remoteProject, local, textMerger), remoteContentHash: hash };
        const acknowledged: CanvasProject = { ...remoteProject, remoteContentHash: hash };
        if (options.mediaRepair) {
            const bound = mediaAssets.bindNodes({
                canvasId: id,
                previousNodes: local.nodes,
                nodes: project.nodes,
                source: "sync",
                allowRegister: !hasFailedResourceKey(project.nodes, failedResourceKeys),
            });
            if (bound.changedNodeIds.length) project = { ...project, nodes: bound.nodes };
            if (bound.blocked.length) throw new CanvasSyncBlockedError(`素材引用无法修复：${bound.blocked[0].reason}`, "canvas_media_blocked");
            if (bound.pendingMaterializationNodeIds.length) throw new CanvasSyncBlockedError("生成素材尚未物化，无法提交画布", "canvas_media_blocked");
            if (bound.pendingVerificationNodeIds.length) throw new CanvasSyncBlockedError("素材引用尚未核实，已保留本地副本等待处理", "canvas_media_blocked");
            await mediaAssets.flushPersistence();
            ensureSession();
        }
        if (rejected) {
            const prepared = await remote.ensureRemoteResourceReferences(structuredClone(project), undefined, { strict: true });
            ensureSession();
            if (!ports.canvas.getProjects().some((item) => item.id === id) || pendingCanvasMutations.get(id) !== rejected) throw new Error("画布已删除或请求已替换");
            const operations = buildCanvasOperations(acknowledged, prepared as CanvasProject);
            if (!operations.length) {
                pendingCanvasMutations.delete(id);
                try {
                    await persistPendingCanvasMutationJournal();
                } catch (error) {
                    if (epoch === deps.getSessionEpoch() && scope === getActiveUserScope()) pendingCanvasMutations.set(id, rejected);
                    throw error;
                }
            } else {
                const replacement: PendingCanvasMutation = {
                    projectId: id,
                    request: {
                        mutationId: createCanvasMutationId(),
                        baseRevision: acknowledged.revision && acknowledged.revision > 0 ? acknowledged.revision : undefined,
                        operations,
                    },
                    baseline: acknowledged,
                    prepared: prepared as CanvasProject,
                    localPrepared: project,
                    rebaseSource: local,
                    editVersions: canvasEditLeases.versions(id),
                    editSession: canvasEditLeases.session(),
                    repairCount: options.repairCount ?? rejected.repairCount,
                    reconcileCount: options.reconcileCount ?? rejected.reconcileCount,
                    createdAt: new Date().toISOString(),
                };
                pendingCanvasMutations.set(id, replacement);
                deps.markJournalDirty?.(id);
                try {
                    await persistPendingCanvasMutationJournal();
                } catch (error) {
                    if (epoch === deps.getSessionEpoch() && scope === getActiveUserScope()) {
                        pendingCanvasMutations.set(id, rejected);
                        deps.markJournalDirty?.(id);
                    }
                    throw error;
                }
            }
            ensureSession();
            const latest = ports.canvas.getProjects().find((item) => item.id === id);
            if (!latest) throw new Error("画布已删除");
            if (latest !== local) {
                project = { ...rebaseCanvasLocalEdits(local, project, latest, textMerger), remoteContentHash: hash };
            }
        }
        ensureSession();
        runWithCanvasChangeOrigin({ kind: "remote" }, () => {
            ports.canvas.updateProjects((projects) => projects.map((item) => (item.id === id ? { ...project, viewport: item.viewport || project.viewport } : item)));
        });
        setAcknowledgedProject(id, acknowledged);
        await persistConfirmedCanvasBaselines();
        ensureSession();
        verifiedProjects.add(id);
        await ports.canvas.flushPersistence();
        ensureSession();
        const latest = ports.canvas.getProjects().find((item) => item.id === id);
        if (latest && !sameCanvasContent(acknowledged, latest)) {
            enqueueDirtyProjects([latest]);
            await persistPendingCanvasMutationJournal();
            deps.markSyncQueued();
        }
        const queued = pendingCanvasMutations.has(id);
        if (!queued) await deps.flushDeferredCanvasRefreshUnlocked(id);
        setSaveStatus(id, queued ? "pending" : "saved", queued ? (options.mediaRepair ? "素材引用已刷新，等待重新提交" : "已合并云端改动，等待重新提交") : undefined);
        return { queued };
    }

    async function handleReconcileAttempt(
        projectId: string,
        rejected: PendingCanvasMutation | undefined,
        detail: string,
        options: { mediaRepair?: boolean; repairCount?: number; reconcileCount?: number } = {},
    ) {
        const epoch = deps.getSessionEpoch();
        const scope = getActiveUserScope();
        const token = currentAccountId();
        let result: { queued: boolean };
        try {
            result = await reconcileCanvasLocalEdits(projectId, rejected, options);
        } catch (reconcileError) {
            if (epoch !== deps.getSessionEpoch() || scope !== getActiveUserScope() || token !== currentAccountId()) throw reconcileError;
            const liveEntry = pendingCanvasMutations.get(projectId);
            const localExists = ports.canvas.getProjects().some((item) => item.id === projectId);
            if (rejected && localExists && (liveEntry === rejected || !liveEntry)) {
                pendingCanvasMutations.set(projectId, rejected);
                deps.markJournalDirty?.(projectId);
                try {
                    await persistPendingCanvasMutationJournal();
                } catch (persistError) {
                    if (epoch !== deps.getSessionEpoch() || scope !== getActiveUserScope() || token !== currentAccountId()) throw persistError;
                    const message = `本地保存失败，已保留原画布与待同步日志：${persistError instanceof Error ? persistError.message : "未知错误"}`;
                    setSaveStatus(projectId, "error", message);
                    throw new CanvasSyncBlockedError(message, "local_persistence");
                }
            }
            if (epoch !== deps.getSessionEpoch() || scope !== getActiveUserScope() || token !== currentAccountId()) throw reconcileError;
            const blocked =
                reconcileError instanceof CanvasSyncBlockedError
                    ? reconcileError
                    : new CanvasSyncBlockedError(reconcileError instanceof Error && reconcileError.message ? `${detail}（${reconcileError.message}）` : detail, "canvas_reconcile_failed");
            await markConflict(projectId, blocked.message);
            throw blocked;
        }
        if (result.queued) {
            setSaveStatus(projectId, "pending", options.mediaRepair ? "素材引用已刷新，等待重新提交" : "已合并云端改动，等待重新提交");
            deps.markSyncQueued();
            void appQueryClient.invalidateQueries({ queryKey: ["canvas-library"] });
        } else {
            setSaveStatus(projectId, "saved");
            verifiedProjects.add(projectId);
            if (epoch !== deps.getSessionEpoch() || scope !== getActiveUserScope() || token !== currentAccountId()) return;
            await deps.flushDeferredCanvasRefreshUnlocked(projectId);
            void appQueryClient.invalidateQueries({ queryKey: ["canvas-library"] });
        }
    }

    async function handleCanvasWriteNotFound(projectId: string, entry: PendingCanvasMutation, detail: string): Promise<"confirmed_deleted" | "unverified"> {
        const epoch = deps.getSessionEpoch();
        const scope = getActiveUserScope();
        const token = currentAccountId();
        const assertLocalSession = () => {
            if (epoch !== deps.getSessionEpoch() || scope !== getActiveUserScope() || (token && token !== currentAccountId())) {
                throw new Error("账号已切换，已停止旧会话保存");
            }
        };
        assertLocalSession();
        const latest = ports.canvas.getProjects().find((item) => item.id === projectId);
        if (!latest) return "unverified";
        if (entry.request.operations[0]?.type === "create_canvas") {
            setSaveStatus(projectId, "conflict", `云端未确认创建画布，已保留本地草稿与待同步日志待核对：${detail}`);
            return "unverified";
        }
        const baseline = acknowledgedProjects.get(projectId) ?? entry.baseline;
        if (!baseline) {
            setSaveStatus(projectId, "conflict", "云端画布未找到且缺少已确认基线，已保留本地草稿与待同步日志待核对");
            return "unverified";
        }
        const existence = await verifyRemoteCanvasExistence(remote, projectId);
        assertLocalSession();
        if (existence !== "deleted") {
            setSaveStatus(
                projectId,
                "conflict",
                existence === "exists"
                    ? "云端画布写入结果待核对，已保留本地草稿与待同步日志"
                    : "无法确认云端画布删除状态，已保留本地草稿与待同步日志待核对",
            );
            return "unverified";
        }
        try {
            const result = await applyConfirmedRemoteCanvasDeletion(
                {
                    ports: deps.ports,
                    pendingCanvasMutations,
                    acknowledgedProjects,
                    confirmedRemoteDeletions: deps.confirmedRemoteDeletions,
                    verifiedProjects,
                    deferredCanvasRefreshes: deps.deferredCanvasRefreshes,
                    persistPendingCanvasMutationJournal,
                    persistConfirmedCanvasBaselines,
                    setSaveStatus,
                    releaseCanvasLeases: (id) => {
                        void canvasEditLeases.releaseAll(id);
                    },
                },
                { projectId, cloudRevision: baseline.revision, scope, assertSession: assertLocalSession, storage: scopedIndexedDbStorage(scope) },
            );
            if (result.status !== "confirmed_deleted") return "unverified";
            void appQueryClient.invalidateQueries({ queryKey: ["canvas-library"] });
            return "confirmed_deleted";
        } catch (error) {
            if (epoch !== deps.getSessionEpoch() || scope !== getActiveUserScope() || (token && token !== currentAccountId())) {
                throw new Error("账号已切换，已停止旧会话保存");
            }
            if (error instanceof CanvasSyncBlockedError && error.reason === "local_persistence") throw error;
            const message = error instanceof Error ? error.message : "未知错误";
            setSaveStatus(projectId, "error", `本地恢复副本或清理记录写入失败，已保留画布与待同步日志：${message}`);
            throw new CanvasSyncBlockedError(`本地恢复副本或清理记录写入失败，已保留画布与待同步日志：${message}`, "local_persistence");
        }
    }

    async function markConflict(projectId: string, detail: string) {
        const local = ports.canvas.getProjects().find((project) => project.id === projectId);
        if (local) {
            try {
                await storeUnverifiedCanvasRecovery(scopedIndexedDbStorage(getActiveUserScope()), projectId, local, local.revision, "conflict");
            } catch (error) {
                const message = `本地保存失败，冲突恢复副本未写入：${error instanceof Error ? error.message : "未知错误"}`;
                setSaveStatus(projectId, "error", message);
                throw new CanvasSyncBlockedError(message, "local_persistence");
            }
        }
        setSaveStatus(projectId, "conflict", `云端冲突，本地副本已保留：${detail}`);
    }

    async function drainRemoteUserDataChanges(options: { projectId?: string | readonly string[] } = {}) {
        const filter =
            options.projectId === undefined
                ? undefined
                : new Set(typeof options.projectId === "string" ? [options.projectId] : [...options.projectId]);
        const epoch = deps.getSessionEpoch();
        const token = currentAccountId();
        if (!token) throw new Error("请先登录");
        const scope = getActiveUserScope();
        const assertSession = sessionAssert(epoch, scope, token);

        // 0) 分别确认素材与画布本地持久化；写盘失败阻断发送并明确提示本地保存失败。
        try {
            await ports.canvas.flushPersistence();
            await ports.asset.flushPersistence();
        } catch (error) {
            const detail = error instanceof Error ? `本地保存失败：${error.message}` : "本地保存失败";
            for (const project of ports.canvas.getProjects().filter((item) => !filter || filter.has(item.id))) {
                setSaveStatus(project.id, "error", detail);
            }
            throw new CanvasSyncBlockedError(detail, "local_persistence");
        }
        assertSession();

        // 1) 同步前核实未加载素材、修正绑定并确认本地持久化。
        await mediaAssets.refreshTombstones();
        assertSession();
        const scopedProjects = ports.canvas.getProjects().filter((project) => !filter || filter.has(project.id));
        const referencedAssets = new Set<string>();
        const allResourceKeys = new Set<string>();
        const projectResourceKeys = new Map<string, Set<string>>();
        for (const project of scopedProjects) {
            const refs = collectCanvasMediaReferenceSets(project.nodes);
            for (const id of refs.assetIds) referencedAssets.add(id);
            for (const key of refs.resourceKeys) allResourceKeys.add(key);
            projectResourceKeys.set(project.id, refs.resourceKeys);
        }
        const loadedAssets = new Set(ports.asset.getAssets().map((asset) => asset.id));
        const missingAssetIds = new Set([...referencedAssets].filter((id) => !loadedAssets.has(id)));
        const unverifiedAssetIds = new Set<string>();
        if (missingAssetIds.size) {
            try {
                await deps.loadAssetsForUseUnlocked(missingAssetIds);
                assertSession();
            } catch (error) {
                assertSession();
                if (remoteErrorInfo(error) && [401, 403].includes(remoteErrorInfo(error)?.status || 0)) throw error;
                for (const id of missingAssetIds) unverifiedAssetIds.add(id);
            }
        }
        const failedResourceKeys = new Set<string>();
        if (allResourceKeys.size) {
            try {
                for (const key of await loadAssetsByResourceKeysUnlocked(allResourceKeys)) failedResourceKeys.add(key);
                assertSession();
            } catch (error) {
                assertSession();
                if (remoteErrorInfo(error) && [401, 403].includes(remoteErrorInfo(error)?.status || 0)) throw error;
                for (const key of allResourceKeys) failedResourceKeys.add(key);
            }
        }
        for (const project of scopedProjects) {
            assertSession();
            const projectKeys = projectResourceKeys.get(project.id);
            const allowRegister = !projectKeys || ![...projectKeys].some((key) => failedResourceKeys.has(key));
            const bound = mediaAssets.bindNodes({
                canvasId: project.id,
                previousNodes: [],
                nodes: project.nodes,
                source: "sync",
                allowRegister,
            });
            if (bound.changedNodeIds.length) {
                runWithCanvasChangeOrigin({ kind: "asset-repair" }, () => {
                    ports.canvas.updateProjects((projects) => projects.map((item) => (item.id === project.id ? { ...item, nodes: bound.nodes } : item)));
                });
            }
        }
        try {
            await ports.asset.flushPersistence();
            await ports.canvas.flushPersistence();
        } catch (error) {
            const detail = error instanceof Error ? `本地保存失败：${error.message}` : "本地保存失败";
            for (const project of scopedProjects) setSaveStatus(project.id, "error", detail);
            throw new CanvasSyncBlockedError(detail, "local_persistence");
        }
        assertSession();

        // 2) 素材先于画布同步：在独立发送副本上上传/改写；单个素材失败只阻止依赖它的项目。
        const failedAssetIds = new Set<string>();
        const failedMediaKeys = new Set<string>();
        const adoptCanonicalAsset = (oldId: string, canonical: Asset) => {
            ports.asset.updateAssets((assets) => {
                const next: Asset[] = [];
                let replaced = false;
                for (const item of assets) {
                    if (item.id === oldId) {
                        if (!replaced) {
                            next.push(canonical);
                            replaced = true;
                        }
                        continue;
                    }
                    if (item.id === canonical.id) {
                        if (!replaced) {
                            next.push(canonical);
                            replaced = true;
                        }
                        continue;
                    }
                    next.push(item);
                }
                if (!replaced) next.unshift(canonical);
                return next;
            });
            ports.canvas.updateProjects((projects) =>
                projects.map((project) => {
                    let changed = false;
                    const nodes = project.nodes.map((node) => {
                        if (node.metadata?.assetId !== oldId) return node;
                        changed = true;
                        return { ...node, metadata: { ...node.metadata, assetId: canonical.id } };
                    });
                    return changed ? { ...project, nodes } : project;
                }),
            );
            acknowledgedAssets.delete(oldId);
            acknowledgedAssets.set(canonical.id, canonical);
        };
        const loadCanonicalAsset = async (canonicalId: string, fallback: Asset, assertSession: () => void): Promise<Asset> => {
            const response = await remote.getAssetsByIds([canonicalId]);
            assertSession();
            for (const item of response?.assets || []) {
                try {
                    const parsed = parseAssetRecord(item);
                    if (parsed.id === canonicalId) return parsed;
                } catch {
                    /* skip invalid remote rows */
                }
            }
            return { ...fallback, id: canonicalId } as Asset;
        };
        for (const asset of ports.asset.getAssets()) {
            if (epoch !== deps.getSessionEpoch()) throw new Error("账号已切换，已停止旧会话保存");
            const baseline = acknowledgedAssets.get(asset.id);
            if (baseline && JSON.stringify(baseline) === JSON.stringify(asset)) continue;
            try {
                const ensured = await remote.ensureRemoteResourceReferences(asset, undefined, { strict: true });
                assertSession();
                if (!ports.asset.getAssets().includes(asset)) continue;
                const upserted = await remote.upsertAsset(ensured);
                assertSession();
                const canonicalId = typeof upserted?.asset?.id === "string" ? upserted.asset.id.trim() : "";
                if (canonicalId && canonicalId !== asset.id) {
                    // 服务端按账号 + 规范资源身份幂等命中已有素材：本地改用规范素材并同步改写画布节点绑定。
                    const canonical = await loadCanonicalAsset(canonicalId, ensured, assertSession);
                    assertSession();
                    adoptCanonicalAsset(asset.id, canonical);
                    continue;
                }
                acknowledgedAssets.set(asset.id, ensured);
                if (ensured !== asset) {
                    ports.asset.updateAssets((assets) => assets.map((item) => (item === asset ? ensured : item)));
                }
            } catch (error) {
                if (error instanceof DOMException && error.name === "AbortError") throw error;
                assertSession();
                if (remoteErrorInfo(error) && [401, 403].includes(remoteErrorInfo(error)?.status || 0)) throw error;
                failedAssetIds.add(asset.id);
                if (isMediaReferencePendingError(error)) {
                    const keys = (error as Error & { keys?: string[] }).keys || [];
                    for (const key of keys) failedMediaKeys.add(key);
                } else {
                    for (const key of collectLocalMediaKeys(asset)) failedMediaKeys.add(key);
                }
            }
        }
        try {
            await ports.asset.flushPersistence();
        } catch (error) {
            const detail = error instanceof Error ? `本地保存失败：${error.message}` : "本地保存失败";
            for (const project of scopedProjects) setSaveStatus(project.id, "error", detail);
            throw new CanvasSyncBlockedError(detail, "local_persistence");
        }
        assertSession();

        const blockedProjects = new Map<string, string>();
        for (const project of scopedProjects) {
            const nodeAssetIds = project.nodes.map((node) => node.metadata?.assetId).filter((id): id is string => Boolean(id));
            const referencesFailedAsset = nodeAssetIds.some((id) => failedAssetIds.has(id) || unverifiedAssetIds.has(id));
            const referencesFailedKeys = failedMediaKeys.size
                ? [...collectLocalMediaKeys(project)].some((key) => failedMediaKeys.has(key))
                : false;
            if (referencesFailedAsset || referencesFailedKeys) {
                blockedProjects.set(project.id, "本地已保存，等待关联素材同步完成");
            }
        }

        // 3) 画布 journal：按逻辑变更封存并分批提交。
        const live = ports.canvas.getProjects().filter((project) => (!filter || filter.has(project.id)) && !deps.confirmedRemoteDeletions.has(project.id));
        enqueueDirtyProjects(live);
        await persistPendingCanvasMutationJournal();
        assertSession();

        for (const [projectId, entry] of [...pendingCanvasMutations.entries()]) {
            if (filter && !filter.has(projectId)) continue;
            if (deps.confirmedRemoteDeletions.has(projectId)) continue;
            if (epoch !== deps.getSessionEpoch()) throw new Error("账号已切换，已停止旧会话保存");
            assertSession();
            if (pendingCanvasMutations.get(projectId) !== entry) continue;
            const blockedReason = blockedProjects.get(projectId);
            if (blockedReason) {
                setSaveStatus(projectId, "pending", blockedReason);
                continue;
            }
            setSaveStatus(projectId, "saving", "正在保存到云端");
            try {
                const textMerger = await loadCanvasTextMerger();
                assertSession();
                let current = ports.canvas.getProjects().find((project) => project.id === projectId);
                if (!current) throw new Error("画布已关闭，停止提交操作");
                const projected = projectCanvasJournalStagedProjection(entry, current, textMerger);
                if (projected) {
                    runWithCanvasChangeOrigin({ kind: "remote" }, () => {
                        ports.canvas.updateProjects((projects) =>
                            projects.map((item) => (item.id === projectId ? { ...projected, viewport: current!.viewport || projected.viewport } : item)),
                        );
                    });
                    await ports.canvas.flushPersistence();
                    if (epoch !== deps.getSessionEpoch()) throw new Error("账号已切换，已停止旧会话保存");
                    current = ports.canvas.getProjects().find((project) => project.id === projectId);
                    if (!current) throw new Error("画布已关闭，停止提交操作");
                }
                // 仅第一次发送前生成发送副本并改写资源引用；不回写实时 Store，未封存前允许重算。
                if (!entry.sealed) {
                    let prepared: CanvasProject;
                    try {
                        prepared = await remote.ensureRemoteResourceReferences(structuredClone(entry.localPrepared), undefined, { strict: true });
                    } catch (error) {
                        if (isMediaReferencePendingError(error)) {
                            setSaveStatus(projectId, "pending", "素材未完成上传，已阻断发送并保留本地草稿");
                            continue;
                        }
                        throw error;
                    }
                    assertSession();
                    if (pendingCanvasMutations.get(projectId) !== entry || !ports.canvas.getProjects().some((p) => p.id === projectId)) continue;
                    entry.prepared = prepared;
                    const operations = buildCanvasOperations(entry.baseline, prepared);
                    if (JSON.stringify(operations) !== JSON.stringify(entry.request.operations)) {
                        entry.request = { ...entry.request, mutationId: createCanvasMutationId(), operations };
                        deps.markJournalDirty?.(projectId);
                    }
                }
                const result: CanvasOperationsResult = entry.request.operations.length
                    ? await submitCanvasMutation(entry, assertSession)
                    : {
                          project: entry.baseline as (CanvasProject & { revision: number }) | undefined,
                          revision: entry.baseline?.revision ?? 0,
                      };
                assertSession();
                if (pendingCanvasMutations.get(projectId) !== entry) continue;
                let latest = ports.canvas.getProjects().find((item) => item.id === projectId);
                if (!latest) {
                    pendingCanvasMutations.delete(projectId);
                    await persistPendingCanvasMutationJournal();
                    await deps.flushDeferredCanvasRefreshUnlocked(projectId);
                    continue;
                }
                let revision: number;
                let next: CanvasProject;
                if (result.project) {
                    if (result.project.id !== projectId) {
                        throw new CanvasSyncBlockedError("画布回执项目不匹配，已保留本地副本等待处理", "canvas_receipt_mismatch");
                    }
                    revision = result.revision ?? result.project.revision;
                    if (!Number.isSafeInteger(revision)) {
                        throw new CanvasSyncBlockedError("画布回执缺少有效版本，已保留本地副本等待处理", "canvas_receipt_mismatch");
                    }
                    next = structuredClone({ ...result.project, revision });
                } else {
                    revision = result.revision;
                    if (!Number.isSafeInteger(revision) || revision <= 0) {
                        throw new CanvasSyncBlockedError("画布回执缺少有效版本，已保留本地副本等待处理", "canvas_receipt_mismatch");
                    }
                    if (result.merged || result.repaired || result.replayed) {
                        // 服务端合并、断链修复或幂等重放但响应省略了完整文档（例如多批提交尾批走快路径）：
                        // 必须回拉远端权威文档，绝不能拿旧本地副本覆盖服务端合并/修复结果。
                        const fetched = await remote.getCanvasProject(projectId);
                        assertSession();
                        if (pendingCanvasMutations.get(projectId) !== entry) continue;
                        const restored = normalizeCanvasProject(await remote.restoreRemoteTextNodeContents(fetched.project));
                        assertSession();
                        if (pendingCanvasMutations.get(projectId) !== entry) continue;
                        latest = ports.canvas.getProjects().find((item) => item.id === projectId);
                        if (!latest) {
                            pendingCanvasMutations.delete(projectId);
                            await persistPendingCanvasMutationJournal();
                            await deps.flushDeferredCanvasRefreshUnlocked(projectId);
                            continue;
                        }
                        if (!restored || restored.id !== projectId) {
                            throw new CanvasSyncBlockedError("画布回执项目不匹配，已保留本地副本等待处理", "canvas_receipt_mismatch");
                        }
                        revision = Math.max(revision, restored.revision ?? revision);
                        next = structuredClone({ ...restored, revision });
                    } else {
                        if (entry.prepared.id !== projectId) {
                            throw new CanvasSyncBlockedError("画布回执项目不匹配，已保留本地副本等待处理", "canvas_receipt_mismatch");
                        }
                        next = buildFastPathAcknowledgedProject(entry.prepared, {
                            revision,
                            updatedAt: result.updatedAt ?? entry.prepared.updatedAt,
                            createdAt: result.createdAt ?? entry.baseline?.createdAt ?? entry.prepared.createdAt,
                        });
                    }
                }
                // A 的回执只确认 A；以发送时的本地副本为共同祖先，将 A→B 的增量叠到云端结果上。
                const merged = { ...rebaseCanvasLocalEdits(entry.localPrepared, next, latest, textMerger), revision, viewport: latest.viewport ?? next.viewport };
                setAcknowledgedProject(projectId, next);
                pendingCanvasMutations.delete(projectId);
                runWithCanvasChangeOrigin({ kind: "remote" }, () => {
                    ports.canvas.updateProjects((projects) => projects.map((item) => (item.id === projectId ? merged : item)));
                });
                enqueueDirtyProjects([merged]);
                const pending = pendingCanvasMutations.has(projectId);
                if (pending) deps.markSyncQueued();
                if (entry.editVersions) canvasEditLeases.acknowledged(projectId, entry.editVersions);
                setSaveStatus(projectId, pending ? "pending" : "saved");
                verifiedProjects.add(projectId);
                await ports.canvas.flushPersistence();
                assertSession();
                await persistConfirmedCanvasBaselines();
                assertSession();
                await persistPendingCanvasMutationJournal();
                assertSession();
                if (!pending) await deps.flushDeferredCanvasRefreshUnlocked(projectId);
                void appQueryClient.invalidateQueries({ queryKey: ["canvas-library"] });
            } catch (error) {
                assertSession();
                if (pendingCanvasMutations.get(projectId) !== entry) throw error;
                const detail = formatCanvasSyncError(error);
                const errorInfo = remoteErrorInfo(error);
                if (isCanvasMediaReconcileError(error)) {
                    // 素材引用被服务端明确拒绝：强制刷新引用记录并重绑，最多自动修复一次。
                    const rejected = pendingCanvasMutations.get(projectId) ?? entry;
                    const previousRepairs = rejected.repairCount ?? 0;
                    if (previousRepairs >= 1) {
                        const message = `${detail}（已自动修复一次，请手动处理后重试）`;
                        await markConflict(projectId, message);
                        throw new CanvasSyncBlockedError(message, "canvas_media_repair_exhausted");
                    }
                    await handleReconcileAttempt(projectId, rejected, detail, { mediaRepair: true, repairCount: previousRepairs + 1 });
                    continue;
                }
                if (canReconcileCanvasRejection(error) || errorInfo?.reason === "canvas_mutation_id_reused") {
                    const rejected = pendingCanvasMutations.get(projectId) ?? entry;
                    const leaseConflictNodeIds = canvasEditLeaseConflictNodeIds(rejected?.request.editProofs);
                    if (errorInfo?.reason === "canvas_edit_lease_conflict" && leaseConflictNodeIds) {
                        canvasEditLeases.invalidate(projectId, leaseConflictNodeIds);
                    }
                    const previousReconciles = rejected.reconcileCount ?? 0;
                    if (previousReconciles >= 3) {
                        const message = `${detail}（自动合并已重试 3 次，已保留本地副本等待处理）`;
                        await markConflict(projectId, message);
                        throw new CanvasSyncBlockedError(message, "canvas_reconcile_exhausted");
                    }
                    // 同键异参先核对云端结果并重新合并；只有确认产生新请求才生成新 identity，绝不换键盲发。
                    await handleReconcileAttempt(projectId, rejected, detail, { reconcileCount: previousReconciles + 1 });
                    continue;
                }
                if (errorInfo?.status === 404 || errorInfo?.reason === "not_found") {
                    const outcome = await handleCanvasWriteNotFound(projectId, entry, detail);
                    if (outcome === "confirmed_deleted") {
                        throw new CanvasSyncBlockedError("云端画布已删除，本地最新内容已保存为恢复副本", "canvas_remote_deleted");
                    }
                    throw new CanvasSyncBlockedError(detail || "云端画布写入结果待核对，已保留本地草稿与待同步日志", "canvas_remote_delete_unverified");
                }
                if (isRetryableRemoteSyncError(error)) {
                    setSaveStatus(projectId, "pending", detail);
                    throw error;
                } else if (error instanceof CanvasSyncBlockedError) {
                    if (error.reason === "canvas_receipt_mismatch" || error.reason === "canvas_media_repair_exhausted" || error.reason === "canvas_reconcile_exhausted") await markConflict(projectId, error.message);
                    throw error;
                } else if (errorInfo && [400, 409].includes(errorInfo.status || 0)) {
                    await markConflict(projectId, detail);
                    throw new CanvasSyncBlockedError(detail, "canvas_rejected");
                } else {
                    setSaveStatus(projectId, "error", detail);
                    throw error;
                }
            }
        }

        assertSession();
        for (const project of ports.canvas.getProjects().filter((item) => !filter || filter.has(item.id))) {
            if (pendingCanvasMutations.has(project.id)) continue;
            if (blockedProjects.has(project.id)) continue;
            const baseline = acknowledgedProjects.get(project.id);
            if (baseline && sameCanvasContent(baseline, project)) setSaveStatus(project.id, "saved");
        }

        await ports.canvas.flushPersistence();
    }

    return {
        drainRemoteUserDataChanges,
    };
}
